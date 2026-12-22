package logic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"gateai_aicp/apps/backend/internal/pkg/caseimport"
	"gateai_aicp/apps/backend/internal/pkg/casemerge"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/lib/pq"
	"github.com/zeromicro/go-zero/core/logx"
	"gorm.io/gorm"
)

// 导入（§10-3）：建批次即返回 → 异步解析（PARSING→PREVIEW）→ confirm（commit，
// 按条数分块 ≤500，IMPORTING 互斥）→ revert（仅回退本批 CREATED，软删）。
// 批次一：UPDATED 条目转 CONFLICT 待二 A（§18 CASE_IMPORT_UPDATED_UNSUPPORTED 的预览口径）。

const (
	caseImportMaxBytes  = 20 << 20 // 20MB（2026-10-21 决议）
	caseImportChunkSize = 500
)

var caseImportSources = []string{"MARKDOWN", "MEEGLE", "QCINFRA"}

// caseImportConfirmWait HTTP 确认入口等待后台提交完成的时长：期内完成直接返回最终结果，
// 超时回落 status=IMPORTING 由前端轮询（测试置 0 强制后台路径）。
var caseImportConfirmWait = 3 * time.Second

// CaseImportCreate 建批次：MARKDOWN 直接携带正文；MEEGLE/QCINFRA 存引用由解析器拉取。
func CaseImportCreate(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseImportCreateReq) (*types.CaseImportStatusResp, *CaseError) {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return nil, cerr
	}
	source := strings.ToUpper(strings.TrimSpace(req.Source))
	okSource := false
	for _, s := range caseImportSources {
		if s == source {
			okSource = true
			break
		}
	}
	if !okSource {
		return nil, caseInvalidParam("source 非法", "", caseImportSources...)
	}
	if source == "MARKDOWN" {
		if strings.TrimSpace(req.Content) == "" {
			return nil, caseInvalidParam("content 必填", "MARKDOWN 导入需携带正文")
		}
		if len(req.Content) > caseImportMaxBytes {
			return nil, &CaseError{Status: http.StatusUnprocessableEntity, Code: "CASE_IMPORT_TOO_LARGE",
				Message: "导入内容超出 20MB 上限"}
		}
	} else {
		ref := strings.TrimSpace(req.SourceRef)
		if ref == "" {
			return nil, caseInvalidParam("source_ref 必填", "MEEGLE 传 set_id 或 detail 链接；QCINFRA 传永久链接")
		}
		if cerr := caseImportValidateSourceRef(source, ref); cerr != nil {
			return nil, cerr
		}
	}

	// 目标集合：既有集合 或 新建（请求体业务线判定，§4.0-3 创建类）。
	var setID string
	if strings.TrimSpace(req.SetID) != "" {
		set, cerr := CaseSetGet(ctx, svcCtx, req.SetID)
		if cerr != nil {
			return nil, cerr
		}
		setID = set.ID
	} else if req.NewSet != nil {
		set, cerr := CaseSetCreate(ctx, svcCtx, req.NewSet)
		if cerr != nil {
			return nil, cerr
		}
		setID = set.ID
	} else {
		return nil, caseInvalidParam("目标缺失", "set_id 或 new_set 二选一")
	}

	batch, err := caseImportNewBatch(ctx, svcCtx, uid, source, strings.TrimSpace(req.SourceRef), setID)
	if err != nil {
		return nil, caseSetErr(err)
	}
	// 异步解析（简化版后台任务：进程内 goroutine；trigger_worker 行锁模式随对账任务批次演进）。
	content := req.Content
	go caseImportParse(svcCtx, batch.ID, source, batch.SourceRef, content)

	return caseImportStatus(batch), nil
}

// caseImportNewBatch 落一条 PARSING 状态的导入批次。
func caseImportNewBatch(ctx context.Context, svcCtx *svc.ServiceContext, uid, source, sourceRef, setID string) (*repo.CaseImportBatchRow, error) {
	target, _ := json.Marshal(map[string]string{"set_id": setID})
	batch := repo.CaseImportBatchRow{
		SetID: &setID, Source: source, SourceRef: sourceRef,
		Mode: "DRY_RUN", Status: "PARSING", Stats: []byte(`{}`), Target: target,
		CreatedBy: &uid,
	}
	if err := svcCtx.DefaultDB.WithContext(ctx).Create(&batch).Error; err != nil {
		return nil, err
	}
	return &batch, nil
}

// caseImportParseAndConfirm 后台把一个 MARKDOWN 批次从解析一路走到确认（列表页「导入」的普通用例集通道，2026-12-02）：
// 解析出预览后直接确认，与向导里人工点「确认导入」是同一个作业。解析失败时批次已是 FAILED；
// 确认前的校验没过时也把批次置 FAILED 并写明原因，调用方只看批次状态即可。ctx 须已脱离请求的取消。
func caseImportParseAndConfirm(ctx context.Context, svcCtx *svc.ServiceContext, batchID, content string) {
	caseImportParse(svcCtx, batchID, "MARKDOWN", "", content)
	job, cerr := caseImportConfirmPrepare(ctx, svcCtx, batchID)
	if cerr != nil {
		logx.Errorf("case import %s auto confirm not started: %s", batchID, cerr.Message)
		stats, _ := json.Marshal(map[string]any{"error": cerr.Message})
		_ = svcCtx.DefaultDB.Model(&repo.CaseImportBatchRow{}).Where("id = ? and status = 'PREVIEW'", batchID).
			Updates(map[string]any{"status": "FAILED", "stats": string(stats), "updated_at": time.Now()}).Error
		return
	}
	if _, cerr := job.run(); cerr != nil {
		logx.Errorf("case import %s auto confirm failed: %s", batchID, cerr.Message)
	}
}

func caseImportStatus(batch *repo.CaseImportBatchRow) *types.CaseImportStatusResp {
	resp := &types.CaseImportStatusResp{
		ID: batch.ID, Status: batch.Status, Source: batch.Source,
		Stats:     batch.Stats,
		CreatedAt: batch.CreatedAt.Format(time.RFC3339), UpdatedAt: batch.UpdatedAt.Format(time.RFC3339),
	}
	if batch.SetID != nil {
		resp.SetID = *batch.SetID
	}
	return resp
}

var meegleSetIDPattern = regexp.MustCompile(`(\d{6,})`)

// caseImportSourceRefMaxLen 与 case_import_batches.source_ref varchar(500) 对齐：超长在这里 400，不让 PG 的 22001 变成 500。
const caseImportSourceRefMaxLen = 500

// caseImportValidateSourceRef 建批次前校验来源引用：只接受单行的链接 / 编号。
// 前端把整篇 Markdown 当成链接塞进 source_ref 时（关键词误判来源），这里同步给出明确提示；
// MEEGLE 还要求能提取 set_id（纯数字或 detail 链接），否则后台拉取必然失败，不如同步拒绝。
func caseImportValidateSourceRef(source, ref string) *CaseError {
	const hint = "MEEGLE 传 set_id 或 detail 链接；QCINFRA 传永久链接；Markdown 正文请放 content 并把 source 设为 MARKDOWN"
	if strings.ContainsAny(ref, "\r\n") || utf8.RuneCountInString(ref) > caseImportSourceRefMaxLen {
		return caseInvalidParam("source_ref 应为单行的链接或编号，不是用例正文", hint)
	}
	if source == "MEEGLE" {
		isURL := strings.HasPrefix(ref, "http://") || strings.HasPrefix(ref, "https://")
		if !isURL && !isAllDigits(ref) {
			return caseInvalidParam("source_ref 应为 Meegle set_id 或 detail 链接", hint)
		}
		if !meegleSetIDPattern.MatchString(ref) {
			return caseInvalidParam("无法从 source_ref 提取 Meegle set_id（至少 6 位数字）", hint)
		}
	}
	return nil
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// caseImportFetch 拉取远端来源内容。
func caseImportFetch(svcCtx *svc.ServiceContext, source, sourceRef string) ([]byte, string, error) {
	client := &http.Client{Timeout: 30 * time.Second}
	base := svcCtx.Conf().CaseQCInfraBaseURL()
	switch source {
	case "MEEGLE":
		m := meegleSetIDPattern.FindStringSubmatch(sourceRef)
		if m == nil {
			return nil, "", fmt.Errorf("无法从 %q 提取 Meegle set_id", sourceRef)
		}
		payload, _ := json.Marshal(map[string]string{"set_id": m[1]})
		resp, err := client.Post(base+"/api/v1/meegle/export_case_json", "application/json", bytes.NewReader(payload))
		if err != nil {
			return nil, "", err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, "", fmt.Errorf("meegle 代理返回 %d", resp.StatusCode)
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, caseImportMaxBytes+1))
		return body, string(caseimport.KindMeegleTree), err
	case "QCINFRA":
		ref := caseImportQcInfraCasesURL(base, sourceRef)
		resp, err := client.Get(ref)
		if err != nil {
			return nil, "", err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, "", fmt.Errorf("qc-infra 返回 %d", resp.StatusCode)
		}
		if ct := resp.Header.Get("Content-Type"); !strings.Contains(strings.ToLower(ct), "json") {
			return nil, "", fmt.Errorf("qc-infra 返回的不是用例 JSON（Content-Type %q），请粘贴脑图永久链接或其 /cases 地址", ct)
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, caseImportMaxBytes+1))
		return body, string(caseimport.KindQcInfra), err
	default:
		return nil, "", fmt.Errorf("source %q 不需要拉取", source)
	}
}

// caseImportQcInfraCasesURL 把 QCINFRA 的 source_ref 规整为用例 JSON 端点。
// 永久链接是脑图页 {base}/api/v1/case-mindmap/{docKey}（返回 HTML），用例 JSON 在其下 /cases；
// 兼容裸 docKey、无 scheme 的路径、浏览器复制的解码链接与已带 /cases 的地址；query/fragment 丢弃。
func caseImportQcInfraCasesURL(base, ref string) string {
	ref = strings.TrimSpace(ref)
	u, err := url.Parse(ref)
	if err != nil || u.Scheme == "" || u.Host == "" {
		p := strings.Trim(ref, "/")
		if !strings.Contains(p, "/") {
			p = "api/v1/case-mindmap/" + p
		}
		if u, err = url.Parse(strings.TrimRight(base, "/") + "/" + p); err != nil {
			return ref
		}
	}
	u.RawQuery, u.Fragment, u.RawPath = "", "", ""
	u.Path = strings.TrimRight(u.Path, "/")
	if !strings.HasSuffix(u.Path, "/cases") {
		u.Path += "/cases"
	}
	return u.String()
}

// caseImportParse 后台解析：Detect→Parse→写 items + stats → PREVIEW / FAILED。
func caseImportParse(svcCtx *svc.ServiceContext, batchID, source, sourceRef, content string) {
	db := svcCtx.DefaultDB
	fail := func(reason string) {
		stats, _ := json.Marshal(map[string]any{"error": reason})
		_ = db.Model(&repo.CaseImportBatchRow{}).Where("id = ?", batchID).
			Updates(map[string]any{"status": "FAILED", "stats": string(stats), "updated_at": time.Now()}).Error
	}
	var raw []byte
	hint := ""
	if source == "MARKDOWN" {
		raw = []byte(content)
	} else {
		fetched, kindHint, err := caseImportFetch(svcCtx, source, sourceRef)
		if err != nil {
			logx.Errorf("case import %s fetch failed: %v", batchID, err)
			fail("来源拉取失败: " + err.Error())
			return
		}
		if len(fetched) > caseImportMaxBytes {
			fail("来源内容超出 20MB 上限")
			return
		}
		raw = fetched
		hint = kindHint
	}
	kind, ok := caseimport.Detect(raw, hint)
	if !ok {
		fail("无法识别的用例格式（支持 case_design / aacw / 七级标题 / Multica 用例集 / ai-test-kit 用例 / Meegle 树 / qc-infra JSON）")
		return
	}
	parsed, err := caseimport.Parse(kind, raw)
	if err != nil {
		fail("解析失败: " + err.Error())
		return
	}

	var batch repo.CaseImportBatchRow
	if err := db.Where("id = ?", batchID).First(&batch).Error; err != nil {
		logx.Errorf("case import %s reload failed: %v", batchID, err)
		return
	}
	setID := ""
	if batch.SetID != nil {
		setID = *batch.SetID
	}

	type flatCase struct {
		groupPath []string
		c         caseimport.Case
	}
	var flat []flatCase
	var walk func(groups []*caseimport.Group, path []string)
	walk = func(groups []*caseimport.Group, path []string) {
		for _, g := range groups {
			current := append(append([]string(nil), path...), g.Name)
			for _, c := range g.Cases {
				flat = append(flat, flatCase{groupPath: current, c: c})
			}
			walk(g.Children, current)
		}
	}
	walk(parsed.Groups, nil)

	stats := map[string]int{"total": len(flat), "created": 0, "conflict": 0, "pending_fix": 0}
	// 一次性预载该集合已存在的 external_id（同 source），内存判重，避免逐条 FindByExternal
	// 的 N 次跨库往返（1001 条导入解析此前约 2 分钟，TC_M03_019）。
	existingExternal := map[string]bool{}
	if setID != "" {
		var ids []string
		if err := db.Raw(`select external_id from cases
			where set_id = ? and external_source = ? and external_id <> '' and deleted_at is null`,
			setID, string(kind)).Scan(&ids).Error; err == nil {
			for _, id := range ids {
				existingExternal[id] = true
			}
		}
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`delete from case_import_items where batch_id = ?`, batchID).Error; err != nil {
			return err
		}
		itemRows := make([]repo.CaseImportItemRow, 0, len(flat))
		for idx, fc := range flat {
			result := "CREATED"
			warnings := fc.c.Warnings
			if fc.c.Incomplete {
				result = "PENDING_FIX"
				stats["pending_fix"]++
			}
			if fc.c.ExternalID != "" && existingExternal[fc.c.ExternalID] {
				// 批次一：UPDATED 一律转 CONFLICT 待二 A 处理。
				result = "CONFLICT"
				warnings = append(warnings, "同 external_id 已存在：批次一不支持更新式导入")
				stats["conflict"]++
			}
			if result == "CREATED" {
				stats["created"]++
			}
			parsedJSON, _ := json.Marshal(map[string]any{
				"group_path": fc.groupPath,
				"data":       caseImportToData(fc.c),
			})
			warnJSON, _ := json.Marshal(warnings)
			if warnings == nil {
				warnJSON = []byte(`[]`)
			}
			itemRows = append(itemRows, repo.CaseImportItemRow{
				BatchID: batchID, Idx: idx, ExternalID: fc.c.ExternalID,
				Parsed: parsedJSON, Result: result, Warnings: warnJSON,
			})
		}
		// 批量插入（每批 200 行），避免 1001 次单行 INSERT 的往返开销（TC_M03_019）。
		if len(itemRows) > 0 {
			if err := tx.CreateInBatches(itemRows, 200).Error; err != nil {
				return err
			}
		}
		// 冲突检测用解析出的 kind 作 external_source（§5.1 同来源再导入复活）；确认导入必须用同一值，
		// 否则预览判无冲突、确认时 external_source 对不上又撞唯一索引 500（TC 重复导入）。
		// source 列有枚举 CHECK，kind（case_design 等）存进 stats.kind，confirm 读回。
		statsMap := map[string]any{"total": stats["total"], "created": stats["created"],
			"conflict": stats["conflict"], "pending_fix": stats["pending_fix"], "kind": string(kind)}
		statsJSON, _ := json.Marshal(statsMap)
		return tx.Model(&repo.CaseImportBatchRow{}).Where("id = ?", batchID).
			Updates(map[string]any{"status": "PREVIEW", "stats": string(statsJSON), "updated_at": time.Now()}).Error
	})
	if err != nil {
		logx.Errorf("case import %s persist failed: %v", batchID, err)
		fail("解析结果落库失败: " + err.Error())
	}
}

// caseImportToData caseimport.Case → casemerge.CaseData。
func caseImportToData(c caseimport.Case) casemerge.CaseData {
	steps := make([]casemerge.Step, 0, len(c.Steps))
	for _, s := range c.Steps {
		steps = append(steps, casemerge.Step{Step: s.Step, Expected: s.Expected})
	}
	cf := c.CustomFields
	if cf == nil {
		cf = map[string]string{}
	}
	return casemerge.CaseData{
		Title: c.Title, Precondition: c.Precondition, Steps: steps,
		Level: c.Level, TestObject: c.TestObject, TestType: c.TestType, CustomFields: cf,
	}
}

func caseImportGetBatch(ctx context.Context, svcCtx *svc.ServiceContext, id string) (*repo.CaseImportBatchRow, *CaseError) {
	var batch repo.CaseImportBatchRow
	err := svcCtx.DefaultDB.WithContext(ctx).Where("id = ?", id).First(&batch).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, caseNotFound()
	}
	if err != nil {
		return nil, caseSetErr(err)
	}
	if batch.SetID != nil {
		if _, cerr := CaseSetGet(ctx, svcCtx, *batch.SetID); cerr != nil {
			return nil, cerr
		}
	}
	return &batch, nil
}

// CaseImportGet 批次状态。
func CaseImportGet(ctx context.Context, svcCtx *svc.ServiceContext, id string) (*types.CaseImportStatusResp, *CaseError) {
	batch, cerr := caseImportGetBatch(ctx, svcCtx, id)
	if cerr != nil {
		return nil, cerr
	}
	return caseImportStatus(batch), nil
}

// CaseImportPreview 解析预览。
func CaseImportPreview(ctx context.Context, svcCtx *svc.ServiceContext, id string) (*types.CaseImportPreviewResp, *CaseError) {
	batch, cerr := caseImportGetBatch(ctx, svcCtx, id)
	if cerr != nil {
		return nil, cerr
	}
	var items []repo.CaseImportItemRow
	if err := svcCtx.DefaultDB.WithContext(ctx).
		Where("batch_id = ?", id).Order("idx").Limit(1100).Find(&items).Error; err != nil {
		return nil, caseSetErr(err)
	}
	resp := &types.CaseImportPreviewResp{ID: batch.ID, Status: batch.Status, Stats: batch.Stats}
	for _, item := range items {
		var parsed struct {
			GroupPath []string           `json:"group_path"`
			Data      casemerge.CaseData `json:"data"`
		}
		_ = json.Unmarshal(item.Parsed, &parsed)
		var warnings []string
		_ = json.Unmarshal(item.Warnings, &warnings)
		resp.Items = append(resp.Items, types.CaseImportPreviewItem{
			Idx: item.Idx, ExternalID: item.ExternalID, GroupPath: parsed.GroupPath,
			Data: parsed.Data, Result: item.Result, Warnings: warnings,
		})
	}
	return resp, nil
}

// CaseImportConfirm 确认导入：IMPORTING 互斥 + 按条数分块 commit + 条目回填 case_id。
// caseImportConfirmJob 确认导入作业：校验与 IMPORTING 抢占在请求内完成（prepare），
// 分块提交脱离请求 ctx 执行（run）。整批提交可能耗时（远端库 99 条实测 62s），
// 同步等待会撞上 30s 请求超时：HTTP 入口改为后台执行 + 批次状态轮询（CaseImportConfirmStart）。
type caseImportConfirmJob struct {
	svcCtx         *svc.ServiceContext
	id             string
	uid            string
	setID          string
	set            *repo.CaseSetRow
	externalSource string
	items          []repo.CaseImportItemRow
	created        int
	failErr        error // 引擎原始错误，写入 stats.error 便于排查
}

// CaseImportConfirm 同步确认导入：校验、抢占并在当前调用内完成提交（测试与内部调用）。
func CaseImportConfirm(ctx context.Context, svcCtx *svc.ServiceContext, id string) (*types.CaseImportConfirmResp, *CaseError) {
	job, cerr := caseImportConfirmPrepare(ctx, svcCtx, id)
	if cerr != nil {
		return nil, cerr
	}
	return job.run()
}

// CaseImportConfirmStart HTTP 入口：校验并抢占 IMPORTING 后在后台 goroutine 提交；
// caseImportConfirmWait 内完成直接返回最终结果（含失败），否则返回 status=IMPORTING，
// 调用方轮询 GET /api/case-imports/:id 至 DONE / AWAITING_RESOLUTION / FAILED。
func CaseImportConfirmStart(ctx context.Context, svcCtx *svc.ServiceContext, id string) (*types.CaseImportConfirmResp, *CaseError) {
	job, cerr := caseImportConfirmPrepare(ctx, svcCtx, id)
	if cerr != nil {
		return nil, cerr
	}
	type outcome struct {
		resp *types.CaseImportConfirmResp
		cerr *CaseError
	}
	done := make(chan outcome, 1)
	go func() {
		resp, cerr := job.run()
		if cerr != nil {
			logx.Errorf("case import %s background confirm failed: %s", id, cerr.Message)
		}
		done <- outcome{resp: resp, cerr: cerr}
	}()
	if caseImportConfirmWait > 0 {
		select {
		case o := <-done:
			return o.resp, o.cerr
		case <-time.After(caseImportConfirmWait):
		}
	}
	return &types.CaseImportConfirmResp{ID: id, Status: "IMPORTING"}, nil
}

// caseImportConfirmPrepare 请求内校验：批次状态、目标集合、可导条目、规模上限，然后抢占 IMPORTING 并置位批次。
func caseImportConfirmPrepare(ctx context.Context, svcCtx *svc.ServiceContext, id string) (*caseImportConfirmJob, *CaseError) {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return nil, cerr
	}
	batch, cerr := caseImportGetBatch(ctx, svcCtx, id)
	if cerr != nil {
		return nil, cerr
	}
	if batch.Status != "PREVIEW" {
		return nil, caseStateInvalid("批次不在可确认状态", batch.Status)
	}
	if batch.SetID == nil {
		return nil, caseStateInvalid("批次无目标集合", batch.Status)
	}
	setID := *batch.SetID
	set, err := svcCtx.CaseSetRepo.Get(ctx, setID)
	if err != nil {
		return nil, caseSetErr(err)
	}
	// external_source 用解析时记入 stats.kind 的值，与预览冲突检测一致（TC 重复导入）。
	externalSource := string(detectKindOf(batch))
	var statsKind struct {
		Kind string `json:"kind"`
	}
	if json.Unmarshal(batch.Stats, &statsKind) == nil && statsKind.Kind != "" {
		externalSource = statsKind.Kind
	}
	var items []repo.CaseImportItemRow
	if err := svcCtx.DefaultDB.WithContext(ctx).
		Where("batch_id = ? and result in ('CREATED','PENDING_FIX')", id).Order("idx").Find(&items).Error; err != nil {
		return nil, caseSetErr(err)
	}
	if len(items) == 0 {
		return nil, caseStateInvalid("没有可导入的条目", batch.Status)
	}
	// 规模上限前置校验（TC 1001 条导入）：现有有效用例 + 本批导入 > 1000 直接拒绝，
	// 给出明确 CASE_SET_SIZE_EXCEEDED，而不是跑到引擎里才撞上或超时。
	if set.ActiveCaseCount+len(items) > CaseSetMaxCases {
		return nil, &CaseError{Status: http.StatusUnprocessableEntity, Code: "CASE_SET_SIZE_EXCEEDED",
			Message: "导入后集合规模将超出上限", Hint: "单个用例集最多 1000 条；请拆分导入或精简",
			Extra: map[string]any{"current": set.ActiveCaseCount, "incoming": len(items), "limit": CaseSetMaxCases}}
	}

	// IMPORTING 互斥（原子抢占，任务 id = 批次 id）。抢占与置位用后台 ctx：请求取消不得把状态留在中间态。
	bgCtx := context.Background()
	if err := svcCtx.CaseSetRepo.AcquireBlocking(bgCtx, setID, "IMPORTING", id); err != nil {
		return nil, caseSetErr(err)
	}
	if err := svcCtx.DefaultDB.WithContext(bgCtx).Model(&repo.CaseImportBatchRow{}).
		Where("id = ?", id).Updates(map[string]any{"status": "IMPORTING", "updated_at": time.Now()}).Error; err != nil {
		if rerr := svcCtx.CaseSetRepo.ReleaseBlocking(bgCtx, setID, id); rerr != nil {
			logx.Errorf("case import %s release blocking failed: %v", id, rerr)
		}
		return nil, caseSetErr(err)
	}
	return &caseImportConfirmJob{svcCtx: svcCtx, id: id, uid: uid, setID: setID, set: set,
		externalSource: externalSource, items: items}, nil
}

// run 脱离请求 ctx 分块提交并收敛批次状态：任何失败都把批次置 FAILED（stats.error + 已建条数），
// 后台执行同样可观测；无论成败都释放 IMPORTING 互斥。
func (job *caseImportConfirmJob) run() (*types.CaseImportConfirmResp, *CaseError) {
	ctx := context.Background()
	svcCtx, id := job.svcCtx, job.id
	defer func() {
		if err := svcCtx.CaseSetRepo.ReleaseBlocking(ctx, job.setID, id); err != nil {
			logx.Errorf("case import %s release blocking failed: %v", id, err)
		}
	}()
	resp, cerr := job.commit(ctx)
	if cerr != nil {
		reason := cerr.Message
		if job.failErr != nil {
			reason = job.failErr.Error()
		}
		stats, _ := json.Marshal(map[string]any{"error": reason, "created": job.created})
		_ = svcCtx.DefaultDB.Model(&repo.CaseImportBatchRow{}).Where("id = ?", id).
			Updates(map[string]any{"status": "FAILED", "stats": string(stats), "updated_at": time.Now()}).Error
		return nil, cerr
	}
	return resp, nil
}

func (job *caseImportConfirmJob) commit(ctx context.Context) (*types.CaseImportConfirmResp, *CaseError) {
	svcCtx, id, uid, setID, set, externalSource, items := job.svcCtx, job.id, job.uid, job.setID, job.set, job.externalSource, job.items

	defs, err := loadCaseFieldDefs(ctx, svcCtx.DefaultDB, set.BusinessID)
	if err != nil {
		return nil, caseSetErr(err)
	}
	policy := loadCaseTagPolicy(ctx, svcCtx.DefaultDB, set.BusinessID)
	eng := newCaseEngine(svcCtx)

	// 既有分组按 (parent,name) 复用；缺失分组经依赖闭包随块创建。
	existingGroups, err := svcCtx.CaseRepo.ListGroups(ctx, setID)
	if err != nil {
		return nil, caseSetErr(err)
	}
	type groupKey struct{ parent, name string }
	groupIDByKey := map[groupKey]string{}
	for _, g := range existingGroups {
		parent := ""
		if g.ParentID != nil {
			parent = *g.ParentID
		}
		groupIDByKey[groupKey{parent, g.Name}] = g.ID
	}

	for chunkStart := 0; chunkStart < len(items); chunkStart += caseImportChunkSize {
		end := chunkStart + caseImportChunkSize
		if end > len(items) {
			end = len(items)
		}
		chunk := items[chunkStart:end]

		var newGroups []CommitNewGroup
		tempByKey := map[groupKey]string{}
		resolvePath := func(path []string) *string {
			parent := "" // 真实 id 或 temp id
			for _, name := range path {
				key := groupKey{parent, name}
				if id, ok := groupIDByKey[key]; ok {
					parent = id
					continue
				}
				if temp, ok := tempByKey[key]; ok {
					parent = temp
					continue
				}
				temp := fmt.Sprintf("tmp-g-%d", len(tempByKey)+1)
				var parentRef *string
				if parent != "" {
					p := parent
					parentRef = &p
				}
				newGroups = append(newGroups, CommitNewGroup{TempID: temp, Name: name, ParentID: parentRef})
				tempByKey[key] = temp
				parent = temp
			}
			if parent == "" {
				return nil
			}
			out := parent
			return &out
		}

		var ops []CaseWriteOp
		for _, item := range chunk {
			var parsed struct {
				GroupPath []string           `json:"group_path"`
				Data      casemerge.CaseData `json:"data"`
			}
			if err := json.Unmarshal(item.Parsed, &parsed); err != nil {
				return nil, caseSetErr(err)
			}
			ops = append(ops, CaseWriteOp{
				Op: CaseOpCreate, GroupID: resolvePath(parsed.GroupPath), Data: parsed.Data,
				ExternalSource: externalSource, ExternalID: item.ExternalID,
			})
		}
		result, err := eng.Commit(ctx, CommitInput{
			SetID: setID, Source: "IMPORT", Actor: &uid, Reason: "导入批次 " + id, CommitRef: id,
			NewGroups: newGroups, Ops: ops, FieldDefs: defs,
			BusinessID: set.BusinessID, UnknownTagPolicy: policy,
			BlockingTaskID: id, // confirm 自身持有 IMPORTING 互斥（§5.3）
		})
		if err != nil {
			job.failErr = err
			return nil, caseCommitErr(err)
		}
		// temp 分组转正，供后续块复用。
		for key, temp := range tempByKey {
			if real, ok := result.NewGroupIDs[temp]; ok {
				groupIDByKey[key] = real
			}
		}
		// 回填条目 case_id：result.Created 与 chunk 同序，按位置配对后一条语句写回。
		itemIDs := make([]string, 0, len(chunk))
		caseIDs := make([]string, 0, len(chunk))
		for i, item := range chunk {
			if i < len(result.Created) {
				itemIDs = append(itemIDs, item.ID)
				caseIDs = append(caseIDs, result.Created[i])
				// created 只计 result=CREATED 的条目；PENDING_FIX（缺预期入库为 DRAFT）单独计，
				// 二者互斥、相加=本次入库总数（TC：created+pending 不得超过 total）。
				if item.Result == "CREATED" {
					job.created++
				}
			}
		}
		if len(itemIDs) > 0 {
			if err := svcCtx.DefaultDB.WithContext(ctx).Exec(`update case_import_items i set case_id = m.case_id
				from unnest(?::uuid[], ?::uuid[]) as m(item_id, case_id) where i.id = m.item_id`,
				pq.Array(itemIDs), pq.Array(caseIDs)).Error; err != nil {
				return nil, caseSetErr(err)
			}
		}
	}

	var counts struct {
		Conflict   int64 `gorm:"column:conflict"`
		PendingFix int64 `gorm:"column:pending_fix"`
	}
	svcCtx.DefaultDB.WithContext(ctx).Raw(`select count(*) filter (where result = 'CONFLICT') as conflict,
		count(*) filter (where result = 'PENDING_FIX') as pending_fix
		from case_import_items where batch_id = ?`, id).Scan(&counts)
	conflictCount, pendingCount := counts.Conflict, counts.PendingFix
	stats, _ := json.Marshal(map[string]any{
		"created": job.created, "conflict": conflictCount, "pending_fix": pendingCount,
	})
	status := "DONE"
	if conflictCount > 0 {
		status = "AWAITING_RESOLUTION"
	}
	if err := svcCtx.DefaultDB.WithContext(ctx).Model(&repo.CaseImportBatchRow{}).
		Where("id = ?", id).Updates(map[string]any{"status": status, "mode": "COMMIT",
		"stats": string(stats), "updated_at": time.Now()}).Error; err != nil {
		return nil, caseSetErr(err)
	}
	return &types.CaseImportConfirmResp{ID: id, Status: status, Created: job.created,
		Conflicts: int(conflictCount), PendingFix: int(pendingCount)}, nil
}

func detectKindOf(batch *repo.CaseImportBatchRow) caseimport.Kind {
	switch batch.Source {
	case "MEEGLE":
		return caseimport.KindMeegleTree
	case "QCINFRA":
		return caseimport.KindQcInfra
	default:
		return caseimport.Kind("markdown")
	}
}

// CaseImportRevert 撤销本批 CREATED（人工改过的跳过，列 SKIPPED_MODIFIED）。
func CaseImportRevert(ctx context.Context, svcCtx *svc.ServiceContext, id string) (*types.CaseImportConfirmResp, *CaseError) {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return nil, cerr
	}
	batch, cerr := caseImportGetBatch(ctx, svcCtx, id)
	if cerr != nil {
		return nil, cerr
	}
	if batch.Status != "DONE" && batch.Status != "AWAITING_RESOLUTION" {
		return nil, caseStateInvalid("批次未完成导入，无可撤销内容", batch.Status)
	}
	if batch.SetID == nil {
		return nil, caseStateInvalid("批次无目标集合", batch.Status)
	}
	setID := *batch.SetID
	set, err := svcCtx.CaseSetRepo.Get(ctx, setID)
	if err != nil {
		return nil, caseSetErr(err)
	}
	// 对象级条件：批次发起人或集合管理方。
	if strOrEmpty(batch.CreatedBy) != uid &&
		!caseObjectManageAllowed(ctx, svcCtx, set.CreatedBy, set.SpaceID) && strOrEmpty(set.OwnerID) != uid {
		return nil, casePermissionDenied("仅批次发起人或集合负责方可撤销导入")
	}
	var items []repo.CaseImportItemRow
	if err := svcCtx.DefaultDB.WithContext(ctx).
		Where("batch_id = ? and case_id is not null", id).Order("idx").Find(&items).Error; err != nil {
		return nil, caseSetErr(err)
	}
	if len(items) == 0 {
		return nil, caseStateInvalid("本批没有已入库条目", batch.Status)
	}
	caseIDs := make([]string, 0, len(items))
	for _, item := range items {
		caseIDs = append(caseIDs, *item.CaseID)
	}
	rows, err := svcCtx.CaseRepo.ListByIDs(ctx, caseIDs)
	if err != nil {
		return nil, caseSetErr(err)
	}
	var ops []CaseWriteOp
	skipped := 0
	for i := range rows {
		if rows[i].Version > 1 { // 导入后被人工修改：跳过（SKIPPED_MODIFIED）
			skipped++
			_ = svcCtx.DefaultDB.WithContext(ctx).Model(&repo.CaseImportItemRow{}).
				Where("batch_id = ? and case_id = ?", id, rows[i].ID).Update("result", "SKIPPED").Error
			continue
		}
		ops = append(ops, CaseWriteOp{Op: CaseOpDelete, CaseID: rows[i].ID,
			BaseVersion: rows[i].Version, DeleteReason: "导入撤销 " + id})
	}
	reverted := 0
	if len(ops) > 0 {
		eng := newCaseEngine(svcCtx)
		result, err := eng.Commit(ctx, CommitInput{
			SetID: setID, Source: "IMPORT_REVERT", Actor: &uid, Reason: "撤销导入批次 " + id, CommitRef: id,
			Ops: ops, BusinessID: set.BusinessID,
		})
		if err != nil {
			return nil, caseCommitErr(err)
		}
		reverted = len(result.Deleted)
	}
	stats, _ := json.Marshal(map[string]any{"reverted": reverted, "skipped_modified": skipped})
	if err := svcCtx.DefaultDB.WithContext(ctx).Model(&repo.CaseImportBatchRow{}).
		Where("id = ?", id).Updates(map[string]any{"status": "CANCELLED", "stats": string(stats),
		"updated_at": time.Now()}).Error; err != nil {
		return nil, caseSetErr(err)
	}
	return &types.CaseImportConfirmResp{ID: id, Status: "CANCELLED", Created: reverted}, nil
}
