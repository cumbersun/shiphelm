package logic

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/caseimport"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/storage"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// md 真源集合（技术方案 §21）：一份 md 文档 = 一个用例集。推送/导入落版本行（content 列真源 +
// 可选对象存储镜像登记，照 writeTaskResultObject 顺序，镜像失败整笔回滚）；集合图谱对 md 集合读时解析为
// 与结构化集合同形的 groups/cases；原文按版本下载。不落 cases 行（§21.6 决议 1）。

const (
	caseMarkdownMaxBytes       = caseImportMaxBytes
	caseMarkdownNameMaxRunes   = 120 // case_sets.name varchar(120)
	caseMarkdownKeyMaxRunes    = 200
	caseMarkdownReviewNoteMax  = 500 // 评审结论备注
	caseMarkdownDefaultName    = "未命名用例集"
	caseMarkdownMirrorFilename = "content.md"
	caseMarkdownMediaType      = "text/markdown; charset=utf-8"
)

var (
	caseMarkdownFormats   = []string{string(caseimport.KindCaseDesign), string(caseimport.KindAacw), string(caseimport.KindSevenLevel), string(caseimport.KindPlain)}
	caseMarkdownWorkflows = []string{"ui", "api"}
	caseMarkdownHTTP      = &http.Client{Timeout: 30 * time.Second}
)

// CaseMarkdownImport 推送/导入：doc_key 未见过即建集合（首推必须能定出业务线），见过即追加一个 md 版本。
// 直接带来的正文认不出用例格式时按纯文档（plain）保存：原文照存、用例数 0，页面按 md 文档展示（2026-11-20 决议）。
func CaseMarkdownImport(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseMarkdownImportReq) (*types.CaseMarkdownImportResp, *CaseError) {
	return caseMarkdownImport(ctx, svcCtx, req, false)
}

// caseMarkdownImport inline 只影响普通用例集通道（structured_fallback）：true 时解析与确认在当前调用里做完，不起后台任务——
// Agent 命令把业务写入和幂等回执放在同一个事务里提交，后台任务拿着事务连接跨协程用会出错，也没法一起回滚。
func caseMarkdownImport(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseMarkdownImportReq, inline bool) (*types.CaseMarkdownImportResp, *CaseError) {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return nil, cerr
	}
	md := req.MD
	fetched := false
	if strings.TrimSpace(md) == "" {
		ref := strings.TrimSpace(req.SourceRef)
		if ref == "" {
			return nil, caseInvalidParam("md 必填", "携带 md 原文，或 source_ref 指向 qc-infra 永久链接 / download-markdown 地址")
		}
		body, err := caseMarkdownFetch(svcCtx, ref)
		if err != nil {
			return nil, &CaseError{Status: http.StatusBadGateway, Code: "CASE_MARKDOWN_FETCH_FAILED", Message: "来源拉取失败: " + err.Error()}
		}
		md, fetched = body, true
	}
	if len(md) > caseMarkdownMaxBytes {
		return nil, &CaseError{Status: http.StatusUnprocessableEntity, Code: "CASE_IMPORT_TOO_LARGE", Message: "导入内容超出 20MB 上限"}
	}
	format := strings.ToLower(strings.TrimSpace(req.CaseFormat))
	if format == "" {
		kind, ok := caseimport.Detect([]byte(md), "")
		switch {
		case ok && caseMarkdownFormatValid(string(kind)):
			format = string(kind)
		case ok && req.StructuredFallback:
			// md 集合存不了、导入向导认得的格式（ai-test-kit 新版、Multica 等）：改建普通用例集（2026-12-02 决议）
			return caseMarkdownImportStructured(ctx, svcCtx, req, md, kind, inline)
		case fetched:
			// 链接拉来的内容认不出格式，多半是链接给错了，照旧报错
			return nil, caseInvalidParam("无法识别的用例格式", "支持 case_design / aacw / 七级标题 Markdown", caseMarkdownFormats...)
		default:
			format = string(caseimport.KindPlain)
		}
	} else if !caseMarkdownFormatValid(format) {
		return nil, caseInvalidParam("case_format 非法", "", caseMarkdownFormats...)
	}
	parsed, err := caseimport.Parse(caseimport.Kind(format), []byte(md))
	if err != nil {
		return nil, &CaseError{Status: http.StatusUnprocessableEntity, Code: "CASE_MARKDOWN_PARSE_FAILED", Message: "解析失败: " + err.Error()}
	}
	caseCount := caseMarkdownCountCases(parsed.Groups)
	// 认得出格式却解析不出用例，多半是文档写错了：照旧报错让人改，不兜底成纯文档
	if caseCount == 0 && format != string(caseimport.KindPlain) {
		return nil, &CaseError{Status: http.StatusUnprocessableEntity, Code: "CASE_MARKDOWN_PARSE_FAILED",
			Message: "未解析到任何用例", Hint: "检查标题层级与 TC 编号格式（case_design / aacw / 七级标题）"}
	}
	workflow := strings.ToLower(strings.TrimSpace(req.Workflow))
	if workflow == "" {
		workflow = "ui"
		if format == string(caseimport.KindAacw) {
			workflow = "api"
		}
	}
	if !caseMarkdownWorkflowValid(workflow) {
		return nil, caseInvalidParam("workflow 非法", "", caseMarkdownWorkflows...)
	}
	name := caseMarkdownTruncate(strings.TrimSpace(req.RequirementName), caseMarkdownNameMaxRunes)
	if name == "" {
		name = caseMarkdownTruncate(strings.TrimSpace(parsed.Name), caseMarkdownNameMaxRunes)
	}
	if name == "" {
		name = caseMarkdownDefaultName
	}
	docKey := strings.TrimSpace(req.DocKey)
	if docKey == "" {
		docKey = caseMarkdownGenerateKey(name, workflow)
	} else if cerr := caseMarkdownKeyValid(docKey); cerr != nil {
		return nil, cerr
	}
	operator := strings.TrimSpace(req.Operator)
	if operator == "" {
		operator = uid
	}
	sum := sha256.Sum256([]byte(md))
	sha := hex.EncodeToString(sum[:])

	var out types.CaseMarkdownImportResp
	err = svcCtx.DefaultDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		content, contentSHA := md, sha
		var set repo.CaseSetRow
		res := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("doc_key = ?", docKey).Limit(1).Find(&set)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			created, cerr := caseMarkdownCreateSet(ctx, svcCtx, tx, req, name, docKey, format, uid)
			if cerr != nil {
				return cerr
			}
			set = *created
		} else {
			if set.DeletedAt != nil {
				return &CaseError{Status: http.StatusNotFound, Code: "CASE_NOT_FOUND", Message: "集合已删除", Hint: "在回收站恢复后再推送"}
			}
			if cerr := caseBusinessAccessible(ctx, svcCtx, set.BusinessID); cerr != nil {
				return cerr
			}
			if strOrEmpty(set.MarkdownFormat) != format {
				return &CaseError{Status: http.StatusConflict, Code: "CASE_MARKDOWN_FORMAT_MISMATCH",
					Message: "同一 doc_key 的用例格式不一致", CurrentState: strOrEmpty(set.MarkdownFormat), ValidValues: []string{strOrEmpty(set.MarkdownFormat)}}
			}
			if req.BaseVersion > 0 && req.BaseVersion != set.MarkdownVersion {
				return caseMarkdownConflict(set.MarkdownVersion)
			}
			// 评审标记不被原样重推冲掉（2026-12-02 决议）：推来的正文与当前版本相比只少了一些「用例状态」行（如定稿时重推
			// 评审前的原文）时，当作同内容重推——落库沿用当前正文，sha 不变所以「已通过」不失效。
			// 响应的 case_sha256 仍是所推 md 的指纹，调用方靠它核对本地文件。
			if set.MarkdownVersion > 0 && caseimport.EditSupported(caseimport.Kind(format)) {
				var cur repo.CaseSetMarkdownVersionRow
				if err := tx.Where("set_id = ? and version = ?", set.ID, set.MarkdownVersion).First(&cur).Error; err != nil {
					return err
				}
				if cur.ContentSHA256 != sha && caseimport.OnlyMissingStatusMarks(md, cur.Content) {
					content, contentSHA = cur.Content, cur.ContentSHA256
				}
			}
		}
		version, err := caseMarkdownAppendVersion(ctx, svcCtx, tx, &set, caseMarkdownVersionInput{
			Content: content, SHA256: contentSHA, CaseCount: caseCount, Source: "import", Operator: operator, UID: uid,
		})
		if err != nil {
			return err
		}
		out = types.CaseMarkdownImportResp{
			ID: set.ID, DocKey: docKey, URL: caseMarkdownPageURL(svcCtx, docKey), Workflow: workflow, CaseFormat: format,
			DocVersion: version, CaseCount: caseCount, CaseSHA256: sha,
		}
		return nil
	})
	if err != nil {
		return nil, caseMarkdownErr(err)
	}
	return &out, nil
}

// caseMarkdownImportStructured 列表页「导入」遇到 md 集合存不了、导入向导认得的用例格式时（2026-12-02 决议）：
// 建一个普通用例集，后台走导入向导的解析与确认（与在空集合里「粘贴导入」同一条链路），不再存成纯文档或报无法识别。
// 只在请求带 structured_fallback 时启用，脚本推送的行为不变。能否导入在建集合之前判完：解析不出用例、超出集合上限、
// 没关联需求（普通需求用例集的既有规则）都直接报错，不留下空集合。同模块同名与 md 导入同口径，自动取建议名。
// 普通用例集没有 Markdown 版本链，带了 doc_key / base_version 直接报错。inline 见 caseMarkdownImport：
// true 时在当前调用里解析并确认，响应带导入结果（Agent 通道）；false 时后台导入，调用方轮询批次（页面通道）。
func caseMarkdownImportStructured(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseMarkdownImportReq, md string, kind caseimport.Kind, inline bool) (*types.CaseMarkdownImportResp, *CaseError) {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return nil, cerr
	}
	if strings.TrimSpace(req.DocKey) != "" || req.BaseVersion > 0 {
		return nil, caseInvalidParam("这份内容会导入成普通用例集，不支持 doc_key / base_version", "普通用例集没有 Markdown 版本链：去掉这两个参数后重试")
	}
	parsed, err := caseimport.Parse(kind, []byte(md))
	if err != nil {
		return nil, &CaseError{Status: http.StatusUnprocessableEntity, Code: "CASE_MARKDOWN_PARSE_FAILED", Message: "解析失败: " + err.Error()}
	}
	count := caseMarkdownCountCases(parsed.Groups)
	if count == 0 {
		return nil, &CaseError{Status: http.StatusUnprocessableEntity, Code: "CASE_MARKDOWN_PARSE_FAILED", Message: "未解析到任何用例"}
	}
	if count > CaseSetMaxCases {
		return nil, &CaseError{Status: http.StatusUnprocessableEntity, Code: "CASE_SET_SIZE_EXCEEDED",
			Message: "导入后集合规模将超出上限", Hint: "单个用例集最多 1000 条；请拆分导入或精简",
			Extra: map[string]any{"current": 0, "incoming": count, "limit": CaseSetMaxCases}}
	}
	requirementID := strings.TrimSpace(req.RequirementID)
	if requirementID == "" {
		return nil, &CaseError{Status: http.StatusBadRequest, Code: "CASE_IMPORT_REQUIREMENT_REQUIRED",
			Message: "这份内容会导入成普通用例集，普通用例集必须关联需求", Hint: "选择关联需求后再导入",
			CurrentState: string(kind)}
	}
	if uuid.Validate(requirementID) != nil {
		return nil, caseInvalidParam("requirement_id 非法", "须为 Codrive 需求 uuid")
	}
	businessID := strings.TrimSpace(req.BusinessID)
	if businessID == "" {
		return nil, caseInvalidParam("business_id 必填", "导入需要指定业务线")
	}
	spaceID := strings.TrimSpace(req.SpaceID)
	if spaceID == "" {
		resolved, cerr := caseDefaultSpaceForBusiness(ctx, svcCtx, businessID)
		if cerr != nil {
			return nil, cerr
		}
		spaceID = resolved
	}
	name := caseMarkdownTruncate(strings.TrimSpace(req.RequirementName), caseSetNameMaxRunes)
	if name == "" {
		name = caseMarkdownTruncate(strings.TrimSpace(parsed.Name), caseSetNameMaxRunes)
	}
	if name == "" {
		name = caseMarkdownDefaultName
	}
	create := &types.CaseSetCreateReq{SpaceID: spaceID, BusinessID: businessID, ModuleID: strings.TrimSpace(req.ModuleID),
		RequirementID: requirementID, Name: name}
	set, cerr := CaseSetCreate(ctx, svcCtx, create)
	if cerr != nil && cerr.Code == "CASE_NAME_DUPLICATE" {
		if suggested, _ := cerr.Extra["suggested_name"].(string); suggested != "" {
			create.Name = suggested
			set, cerr = CaseSetCreate(ctx, svcCtx, create)
		}
	}
	if cerr != nil {
		return nil, cerr
	}
	batch, err := caseImportNewBatch(ctx, svcCtx, uid, "MARKDOWN", "", set.ID)
	if err != nil {
		return nil, caseSetErr(err)
	}
	sum := sha256.Sum256([]byte(md))
	resp := &types.CaseMarkdownImportResp{
		ID: set.ID, URL: caseMarkdownPageURL(svcCtx, set.ID), CaseFormat: string(kind), CaseCount: count,
		CaseSHA256: hex.EncodeToString(sum[:]), Structured: true, ImportID: batch.ID,
	}
	if !inline {
		go caseImportParseAndConfirm(context.WithoutCancel(ctx), svcCtx, batch.ID, md)
		return resp, nil
	}
	caseImportParse(svcCtx, batch.ID, "MARKDOWN", "", md)
	job, cerr := caseImportConfirmPrepare(ctx, svcCtx, batch.ID)
	if cerr != nil {
		return nil, cerr
	}
	confirm, cerr := job.run()
	if cerr != nil {
		return nil, cerr
	}
	resp.ImportStatus, resp.PendingFix, resp.CaseCount = confirm.Status, confirm.PendingFix, confirm.Created+confirm.PendingFix
	return resp, nil
}

// caseMarkdownCreateSet 首推建集合：业务线必填并校验授权；空间缺省同 Agent 通道；模块缺省「未分类」；
// 目录固定 REQUIREMENT，需求可后补关联；同模块同名按平台规则取建议名（-2/-3…），状态直接 ACTIVE（md 集合无发布环节）。
func caseMarkdownCreateSet(ctx context.Context, svcCtx *svc.ServiceContext, tx *gorm.DB, req *types.CaseMarkdownImportReq, name, docKey, format, uid string) (*repo.CaseSetRow, *CaseError) {
	businessID := strings.TrimSpace(req.BusinessID)
	if businessID == "" {
		return nil, caseInvalidParam("business_id 必填", "首次推送的 doc_key 需要指定业务线")
	}
	if cerr := caseBusinessAccessible(ctx, svcCtx, businessID); cerr != nil {
		return nil, cerr
	}
	spaceID := strings.TrimSpace(req.SpaceID)
	if spaceID == "" {
		resolved, cerr := caseDefaultSpaceForBusiness(ctx, svcCtx, businessID)
		if cerr != nil {
			return nil, cerr
		}
		spaceID = resolved
	}
	if cerr := caseSpaceAccessible(ctx, svcCtx, spaceID); cerr != nil {
		return nil, cerr
	}
	moduleID := strings.TrimSpace(req.ModuleID)
	if moduleID == "" {
		mod, err := svcCtx.CaseModuleRepo.EnsureSystemDefault(ctx, spaceID, businessID, "REQUIREMENT", uid)
		if err != nil {
			return nil, caseModuleErr(err)
		}
		moduleID = mod.ID
	} else {
		mod, err := svcCtx.CaseModuleRepo.Get(ctx, moduleID)
		if err != nil {
			return nil, caseModuleErr(err)
		}
		if mod.BusinessID != businessID || mod.SpaceID != spaceID || mod.CatalogType != "REQUIREMENT" {
			return nil, caseSetErr(repo.ErrCaseSetModuleMismatch)
		}
	}
	requirementID := strings.TrimSpace(req.RequirementID)
	if requirementID != "" && uuid.Validate(requirementID) != nil {
		return nil, caseInvalidParam("requirement_id 非法", "须为 Codrive 需求 uuid")
	}
	var dup int64
	if err := tx.Model(&repo.CaseSetRow{}).
		Where("module_id = ? and lower(name) = lower(?) and deleted_at is null", moduleID, name).Count(&dup).Error; err != nil {
		return nil, caseSetErr(err)
	}
	if dup > 0 {
		name = caseSuggestName(ctx, svcCtx, moduleID, name)
	}
	row := &repo.CaseSetRow{
		SpaceID: spaceID, BusinessID: businessID, ModuleID: moduleID, CatalogType: "REQUIREMENT", Name: name,
		OwnerID: &uid, Status: "ACTIVE", EffectiveReviewStatus: "NONE", Version: 1, NextDisplayNo: 1,
		DocKey: &docKey, MarkdownFormat: &format, CreatedBy: &uid, UpdatedBy: &uid,
	}
	if requirementID != "" {
		row.RequirementID = &requirementID
	}
	if err := tx.Create(row).Error; err != nil {
		return nil, caseMarkdownErr(err)
	}
	return row, nil
}

// caseDefaultSpaceForBusiness 机器通道的空间缺省：caller space → 业务线首个可访问空间（space_business 创建时间序，确定性）。
func caseDefaultSpaceForBusiness(ctx context.Context, svcCtx *svc.ServiceContext, businessID string) (string, *CaseError) {
	if spaceID := ctxkey.GetCallerSpaceID(ctx); spaceID != "" {
		return spaceID, nil
	}
	var row struct {
		SpaceID string `gorm:"column:space_id"`
	}
	if err := svcCtx.DefaultDB.WithContext(ctx).Raw(`select space_id from space_business
		where business_id = ? order by created_at limit 1`, businessID).Scan(&row).Error; err != nil || row.SpaceID == "" {
		return "", caseInvalidParam("无法确定目标空间", "business 未挂任何空间：请显式传 space_id")
	}
	return row.SpaceID, nil
}

// caseMarkdownVersionInput 追加版本的入参。
type caseMarkdownVersionInput struct {
	Content   string
	SHA256    string // 空则现算
	CaseCount int
	Source    string // import | edit | rollback
	Operator  string // 显示名（脚本推送带来）；页面编辑留空，created_by 即操作人
	OpsJSON   json.RawMessage
	UID       string
}

// caseMarkdownAppendVersion 事务内追加一个 md 版本：插版本行 → 镜像登记回填 → 更新集合的
// markdown_version / active_case_count（md 集合无 cases 行，列表与详情的用例数列靠它）。
// 版本链只追加（回滚也是新版本），set.MarkdownVersion 随之更新。
func caseMarkdownAppendVersion(ctx context.Context, svcCtx *svc.ServiceContext, tx *gorm.DB, set *repo.CaseSetRow, in caseMarkdownVersionInput) (int64, error) {
	sha := in.SHA256
	if sha == "" {
		sum := sha256.Sum256([]byte(in.Content))
		sha = hex.EncodeToString(sum[:])
	}
	version := set.MarkdownVersion + 1
	row := repo.CaseSetMarkdownVersionRow{
		SetID: set.ID, Version: version, Content: in.Content, ContentSHA256: sha, CaseCount: in.CaseCount,
		Source: in.Source, Operator: caseMarkdownTruncate(in.Operator, 200), CreatedBy: &in.UID,
	}
	if err := tx.Omit("ops_json").Create(&row).Error; err != nil {
		return 0, err
	}
	if len(in.OpsJSON) > 0 {
		if err := tx.Exec(`update case_set_markdown_versions set ops_json = ?::jsonb where id = ?`, string(in.OpsJSON), row.ID).Error; err != nil {
			return 0, err
		}
	}
	objectID, err := caseMarkdownMirror(ctx, svcCtx, set, &row, in.UID)
	if err != nil {
		return 0, err
	}
	if objectID != "" {
		if err := tx.Model(&repo.CaseSetMarkdownVersionRow{}).Where("id = ?", row.ID).Update("storage_object_id", objectID).Error; err != nil {
			return 0, err
		}
	}
	updates := map[string]any{
		"markdown_version": version, "active_case_count": in.CaseCount, "updated_by": in.UID, "updated_at": time.Now(),
	}
	// 评审结论只对给结论时的那一版成立（2026-11-25 决议）：内容变了「已通过」退回「未评审」；
	// 同 sha256 重推（如定稿时重推同样的内容）不算变；「待修复」保留到下次给结论。调用方都已锁集合行，set 是最新值。
	if set.EffectiveReviewStatus == "APPROVED" && set.MarkdownVersion > 0 {
		var prevSHA string
		if err := tx.Raw(`select content_sha256 from case_set_markdown_versions where set_id = ? and version = ?`,
			set.ID, set.MarkdownVersion).Scan(&prevSHA).Error; err != nil {
			return 0, err
		}
		if prevSHA != sha {
			updates["effective_review_status"] = "NONE"
		}
	}
	if err := tx.Model(&repo.CaseSetRow{}).Where("id = ?", set.ID).Updates(updates).Error; err != nil {
		return 0, err
	}
	set.MarkdownVersion = version
	return version, nil
}

// CaseMarkdownApplyOps 脑图编辑保存（§21.5）：整批结构化操作作用在当前版本正文上，落为一个新版本（source=edit）。
// base_version 乐观锁：不等于当前 markdown_version 即 409，不做合并。
func CaseMarkdownApplyOps(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseMarkdownOpsReq) (*types.CaseMarkdownOpsResp, *CaseError) {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return nil, cerr
	}
	if len(req.Ops) == 0 {
		return nil, caseInvalidParam("ops 不能为空", "")
	}
	if req.BaseVersion <= 0 {
		return nil, caseInvalidParam("base_version 必填", "取集合当前 markdown_version")
	}
	set, cerr := caseMarkdownSet(ctx, svcCtx, req.ID)
	if cerr != nil {
		return nil, cerr
	}
	kind := caseimport.Kind(strOrEmpty(set.MarkdownFormat))
	if !caseimport.EditSupported(kind) {
		return nil, &CaseError{Status: http.StatusUnprocessableEntity, Code: "CASE_MARKDOWN_EDIT_UNSUPPORTED",
			Message: "该用例格式暂不支持脑图编辑", CurrentState: string(kind), ValidValues: []string{string(caseimport.KindCaseDesign), string(caseimport.KindAacw)}}
	}
	ops := make([]caseimport.Op, 0, len(req.Ops))
	for _, o := range req.Ops {
		ops = append(ops, caseimport.Op{Op: o.Op, GroupID: o.GroupID, ParentID: o.ParentID, AfterID: o.AfterID,
			CaseID: o.CaseID, TempID: o.TempID, Name: o.Name, Title: o.Title, Raw: o.Raw})
	}
	var out types.CaseMarkdownOpsResp
	err := svcCtx.DefaultDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		locked, cerr := caseMarkdownLock(tx, set.ID)
		if cerr != nil {
			return cerr
		}
		if locked.MarkdownVersion != req.BaseVersion {
			return caseMarkdownConflict(locked.MarkdownVersion)
		}
		var cur repo.CaseSetMarkdownVersionRow
		if err := tx.Where("set_id = ? and version = ?", locked.ID, locked.MarkdownVersion).First(&cur).Error; err != nil {
			return err
		}
		newText, res, err := caseimport.ApplyOps(kind, cur.Content, ops)
		if err != nil {
			return &CaseError{Status: http.StatusUnprocessableEntity, Code: "CASE_MARKDOWN_OPS_INVALID", Message: "操作无法执行: " + err.Error(),
				Hint: "刷新脑图后重做：分组/用例 id 只在当前版本内有效"}
		}
		parsed, err := caseimport.Parse(kind, []byte(newText))
		if err != nil {
			return &CaseError{Status: http.StatusUnprocessableEntity, Code: "CASE_MARKDOWN_PARSE_FAILED", Message: "编辑结果无法解析: " + err.Error()}
		}
		opsJSON, _ := json.Marshal(ops)
		count := caseMarkdownCountCases(parsed.Groups)
		version, err := caseMarkdownAppendVersion(ctx, svcCtx, tx, locked, caseMarkdownVersionInput{
			Content: newText, CaseCount: count, Source: "edit", OpsJSON: opsJSON, UID: uid,
		})
		if err != nil {
			return err
		}
		if err := caseMarkdownDropDraft(tx, locked.ID, uid); err != nil {
			return err
		}
		out = types.CaseMarkdownOpsResp{MarkdownVersion: version, CaseCount: count, Added: res.Added, Renamed: res.Renamed, Deleted: res.Deleted, Updated: res.Updated}
		if out.Deleted == nil {
			out.Deleted = []string{}
		}
		if out.Updated == nil {
			out.Updated = []string{}
		}
		return nil
	})
	if err != nil {
		return nil, caseMarkdownErr(err)
	}
	return &out, nil
}

// CaseMarkdownRollback 回滚到指定版本：追加一个内容等于该版本的新版本（source=rollback），版本链不回退。
func CaseMarkdownRollback(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseMarkdownRollbackReq) (*types.CaseMarkdownRollbackResp, *CaseError) {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return nil, cerr
	}
	if req.ToVersion <= 0 {
		return nil, caseInvalidParam("to_version 必填", "")
	}
	set, cerr := caseMarkdownSet(ctx, svcCtx, req.ID)
	if cerr != nil {
		return nil, cerr
	}
	var out types.CaseMarkdownRollbackResp
	err := svcCtx.DefaultDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		locked, cerr := caseMarkdownLock(tx, set.ID)
		if cerr != nil {
			return cerr
		}
		if req.ToVersion == locked.MarkdownVersion {
			return caseInvalidParam("已是当前版本", "")
		}
		var src repo.CaseSetMarkdownVersionRow
		res := tx.Where("set_id = ? and version = ?", locked.ID, req.ToVersion).Limit(1).Find(&src)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return &CaseError{Status: http.StatusNotFound, Code: "CASE_VERSION_NOT_FOUND", Message: "指定的 md 版本不存在"}
		}
		version, err := caseMarkdownAppendVersion(ctx, svcCtx, tx, locked, caseMarkdownVersionInput{
			Content: src.Content, SHA256: src.ContentSHA256, CaseCount: src.CaseCount, Source: "rollback",
			OpsJSON: json.RawMessage(fmt.Sprintf(`[{"op":"rollback","to":%d}]`, req.ToVersion)), UID: uid,
		})
		if err != nil {
			return err
		}
		if err := caseMarkdownDropDraft(tx, locked.ID, uid); err != nil {
			return err
		}
		out = types.CaseMarkdownRollbackResp{MarkdownVersion: version, CaseCount: src.CaseCount}
		return nil
	})
	if err != nil {
		return nil, caseMarkdownErr(err)
	}
	return &out, nil
}

// CaseMarkdownReview md 集合评审结论（2026-11-25 决议）：逐条结论照 qc-infra 写在正文「用例状态」里，这里给整份集合下结论。
// 能看到集合的人都能点「评审通过 / 需修改」；base_version 须等于当前 markdown_version（不对着旧内容下结论）。
// 结论写进 case_sets.effective_review_status（列表与页头的评审状态），并记一条已关闭的 case_reviews 行：谁、哪个版本、备注。
// 之后内容变了，caseMarkdownAppendVersion 把「已通过」退回「未评审」。
// 「评审通过」同时把未标状态的用例写上「通过」（2026-12-02 决议，caseMarkdownMarkPassed）：正文因此落成新版本时，结论记在新版本上。
func CaseMarkdownReview(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseMarkdownReviewReq) (*types.CaseMarkdownReviewResp, *CaseError) {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return nil, cerr
	}
	decision := strings.ToUpper(strings.TrimSpace(req.Decision))
	if decision != "APPROVED" && decision != "NEED_FIX" {
		return nil, caseInvalidParam("decision 非法", "", "APPROVED", "NEED_FIX")
	}
	if req.BaseVersion <= 0 {
		return nil, caseInvalidParam("base_version 必填", "取集合当前 markdown_version")
	}
	note := strings.TrimSpace(req.Note)
	if cerr := caseNameTooLong(note, caseMarkdownReviewNoteMax, "备注"); cerr != nil {
		return nil, cerr
	}
	set, cerr := caseMarkdownSet(ctx, svcCtx, req.ID)
	if cerr != nil {
		return nil, cerr
	}
	kind := caseimport.Kind(strOrEmpty(set.MarkdownFormat))
	if !caseimport.EditSupported(kind) {
		return nil, &CaseError{Status: http.StatusUnprocessableEntity, Code: "CASE_MARKDOWN_REVIEW_UNSUPPORTED",
			Message: "该用例格式不能标用例状态，暂不支持评审", CurrentState: string(kind), ValidValues: []string{string(caseimport.KindCaseDesign), string(caseimport.KindAacw)}}
	}
	var out types.CaseMarkdownReviewResp
	err := svcCtx.DefaultDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		locked, cerr := caseMarkdownLock(tx, set.ID)
		if cerr != nil {
			return cerr
		}
		if locked.MarkdownVersion != req.BaseVersion {
			return caseMarkdownConflict(locked.MarkdownVersion)
		}
		marked := 0
		if decision == "APPROVED" {
			n, err := caseMarkdownMarkPassed(ctx, svcCtx, tx, locked, kind, uid)
			if err != nil {
				return err
			}
			marked = n
		}
		scope, _ := json.Marshal(map[string]any{"kind": "markdown", "markdown_version": locked.MarkdownVersion})
		summary, _ := json.Marshal(map[string]string{"decision": decision, "note": note})
		row := repo.CaseReviewRow{SetID: locked.ID, OwnerID: uid, PassRule: "OWNER_DECIDE", Status: "CLOSED",
			CreatedBy: &uid, Scope: scope, Summary: summary}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		if err := tx.Model(&repo.CaseSetRow{}).Where("id = ?", locked.ID).
			Updates(map[string]any{"effective_review_status": decision, "updated_at": time.Now()}).Error; err != nil {
			return err
		}
		var name string
		if err := tx.Raw(`select coalesce(username, '') from users where id = ?`, uid).Scan(&name).Error; err != nil {
			return err
		}
		out = types.CaseMarkdownReviewResp{EffectiveReviewStatus: decision, MarkedCount: marked, Review: types.CaseMarkdownReviewItem{
			ID: row.ID, Decision: decision, MarkdownVersion: locked.MarkdownVersion, Note: note,
			CreatedBy: uid, CreatedByName: name, CreatedAt: row.CreatedAt.Format(time.RFC3339),
		}}
		return nil
	})
	if err != nil {
		return nil, caseMarkdownErr(err)
	}
	return &out, nil
}

// caseMarkdownMarkPassed 「评审通过」时把未标状态的用例写上「通过」（2026-12-02 决议）：和逐条标状态一样写进正文，
// 落成一个新版本（source=edit，ops_json 记 review_mark 与被标的用例编号），返回被标的条数；没有可标的不出版本。
// 已标了别的状态的用例不动。调用方已锁集合行，set.MarkdownVersion 随新版本前进。
func caseMarkdownMarkPassed(ctx context.Context, svcCtx *svc.ServiceContext, tx *gorm.DB, set *repo.CaseSetRow, kind caseimport.Kind, uid string) (int, error) {
	var cur repo.CaseSetMarkdownVersionRow
	if err := tx.Where("set_id = ? and version = ?", set.ID, set.MarkdownVersion).First(&cur).Error; err != nil {
		return 0, err
	}
	text, ids, err := caseimport.MarkUnmarkedCases(kind, cur.Content, caseimport.CaseStatusPassed)
	if err != nil {
		return 0, &CaseError{Status: http.StatusUnprocessableEntity, Code: "CASE_MARKDOWN_PARSE_FAILED", Message: "给未标的用例写「通过」失败: " + err.Error()}
	}
	if len(ids) == 0 {
		return 0, nil
	}
	opsJSON, _ := json.Marshal([]map[string]any{{"op": "review_mark", "status": caseimport.CaseStatusPassed, "cases": ids}})
	if _, err := caseMarkdownAppendVersion(ctx, svcCtx, tx, set, caseMarkdownVersionInput{
		Content: text, CaseCount: cur.CaseCount, Source: "edit", OpsJSON: opsJSON, UID: uid,
	}); err != nil {
		return 0, err
	}
	return len(ids), nil
}

// CaseMarkdownReviews md 集合评审结论历史（最近 20 条，新的在前）。
func CaseMarkdownReviews(ctx context.Context, svcCtx *svc.ServiceContext, idOrKey string) (*types.CaseMarkdownReviewListResp, *CaseError) {
	set, cerr := caseMarkdownSet(ctx, svcCtx, idOrKey)
	if cerr != nil {
		return nil, cerr
	}
	var rows []struct {
		ID              string    `gorm:"column:id"`
		Decision        string    `gorm:"column:decision"`
		MarkdownVersion int64     `gorm:"column:markdown_version"`
		Note            string    `gorm:"column:note"`
		CreatedBy       string    `gorm:"column:created_by"`
		CreatedByName   string    `gorm:"column:created_by_name"`
		CreatedAt       time.Time `gorm:"column:created_at"`
	}
	if err := svcCtx.DefaultDB.WithContext(ctx).Raw(`select r.id::text as id, r.summary->>'decision' as decision,
			(r.scope->>'markdown_version')::bigint as markdown_version, coalesce(r.summary->>'note', '') as note,
			coalesce(r.created_by::text, '') as created_by, coalesce(u.username, '') as created_by_name, r.created_at
		from case_reviews r left join users u on u.id = r.created_by
		where r.set_id = ? and r.scope->>'kind' = 'markdown'
		order by r.created_at desc limit 20`, set.ID).Scan(&rows).Error; err != nil {
		return nil, caseSetErr(err)
	}
	items := make([]types.CaseMarkdownReviewItem, 0, len(rows))
	for _, r := range rows {
		items = append(items, types.CaseMarkdownReviewItem{ID: r.ID, Decision: r.Decision, MarkdownVersion: r.MarkdownVersion,
			Note: r.Note, CreatedBy: r.CreatedBy, CreatedByName: r.CreatedByName, CreatedAt: r.CreatedAt.Format(time.RFC3339)})
	}
	return &types.CaseMarkdownReviewListResp{Items: items}, nil
}

// CaseMarkdownContent 读某版本 md 全文（全文编辑的初值；version=0 最新）。
func CaseMarkdownContent(ctx context.Context, svcCtx *svc.ServiceContext, idOrKey string, version int64) (*types.CaseMarkdownContentResp, *CaseError) {
	set, cerr := caseMarkdownSet(ctx, svcCtx, idOrKey)
	if cerr != nil {
		return nil, cerr
	}
	row, cerr := caseMarkdownVersionRow(ctx, svcCtx, set.ID, version)
	if cerr != nil {
		return nil, cerr
	}
	return &types.CaseMarkdownContentResp{MarkdownVersion: set.MarkdownVersion, Version: row.Version, Content: row.Content, CaseCount: row.CaseCount}, nil
}

// CaseMarkdownReplaceContent 全文替换（§21.5 二期提前）：整篇 md 落为一个新版本（source=edit，ops_json 记 replace_content）。
// 内容须能按集合方言解析；与当前版本逐字相同则拒绝；base_version 乐观锁。
func CaseMarkdownReplaceContent(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseMarkdownReplaceReq) (*types.CaseMarkdownReplaceResp, *CaseError) {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return nil, cerr
	}
	if strings.TrimSpace(req.Content) == "" {
		return nil, caseInvalidParam("正文不能为空", "")
	}
	if len(req.Content) > caseMarkdownMaxBytes {
		return nil, &CaseError{Status: http.StatusUnprocessableEntity, Code: "CASE_IMPORT_TOO_LARGE", Message: "内容超出 20MB 上限"}
	}
	if req.BaseVersion <= 0 {
		return nil, caseInvalidParam("base_version 必填", "取集合当前 markdown_version")
	}
	set, cerr := caseMarkdownSet(ctx, svcCtx, req.ID)
	if cerr != nil {
		return nil, cerr
	}
	kind := caseimport.Kind(strOrEmpty(set.MarkdownFormat))
	parsed, err := caseimport.Parse(kind, []byte(req.Content))
	if err != nil {
		return nil, &CaseError{Status: http.StatusUnprocessableEntity, Code: "CASE_MARKDOWN_PARSE_FAILED", Message: "解析失败: " + err.Error()}
	}
	count := caseMarkdownCountCases(parsed.Groups)
	if count == 0 && kind != caseimport.KindPlain {
		// 与导入「无法识别的用例格式」同口径：整篇替换成解析不出用例的文字会把集合清空，拦下（纯文档本来就没有用例，不拦）。
		return nil, &CaseError{Status: http.StatusUnprocessableEntity, Code: "CASE_MARKDOWN_NO_CASES", Message: "内容里没有解析出任何用例，请检查用例格式（标题 / 模块 / `#### TC_…` 用例段）"}
	}
	var out types.CaseMarkdownReplaceResp
	err = svcCtx.DefaultDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		locked, cerr := caseMarkdownLock(tx, set.ID)
		if cerr != nil {
			return cerr
		}
		if locked.MarkdownVersion != req.BaseVersion {
			return caseMarkdownConflict(locked.MarkdownVersion)
		}
		var cur repo.CaseSetMarkdownVersionRow
		if err := tx.Select("id, content").Where("set_id = ? and version = ?", locked.ID, locked.MarkdownVersion).First(&cur).Error; err != nil {
			return err
		}
		if cur.Content == req.Content {
			return caseInvalidParam("内容没有变化", "")
		}
		version, err := caseMarkdownAppendVersion(ctx, svcCtx, tx, locked, caseMarkdownVersionInput{
			Content: req.Content, CaseCount: count, Source: "edit", OpsJSON: json.RawMessage(`[{"op":"replace_content"}]`), UID: uid,
		})
		if err != nil {
			return err
		}
		if err := caseMarkdownDropDraft(tx, locked.ID, uid); err != nil {
			return err
		}
		out = types.CaseMarkdownReplaceResp{MarkdownVersion: version, CaseCount: count}
		return nil
	})
	if err != nil {
		return nil, caseMarkdownErr(err)
	}
	return &out, nil
}

// CaseMarkdownCases /cases 载荷（对齐 qc-infra，version=0 最新）：两 md 方言可用。
func CaseMarkdownCases(ctx context.Context, svcCtx *svc.ServiceContext, idOrKey string, version int64) (*caseimport.CasesPayload, *CaseError) {
	set, cerr := caseMarkdownSet(ctx, svcCtx, idOrKey)
	if cerr != nil {
		return nil, cerr
	}
	kind := caseimport.Kind(strOrEmpty(set.MarkdownFormat))
	if !caseimport.EditSupported(kind) {
		return nil, &CaseError{Status: http.StatusUnprocessableEntity, Code: "CASE_MARKDOWN_CASES_UNSUPPORTED",
			Message: "该用例格式没有 qc-infra 形态的 cases 载荷", CurrentState: string(kind)}
	}
	row, cerr := caseMarkdownVersionRow(ctx, svcCtx, set.ID, version)
	if cerr != nil {
		return nil, cerr
	}
	parsed, err := caseimport.Parse(kind, []byte(row.Content))
	if err != nil {
		return nil, &CaseError{Status: http.StatusUnprocessableEntity, Code: "CASE_MARKDOWN_PARSE_FAILED", Message: "解析失败: " + err.Error()}
	}
	return caseimport.BuildCasesPayload(parsed, row.Content, caseimport.CasesPayloadInput{
		DocKey: strOrEmpty(set.DocKey), TaskName: set.Name, DocVersion: row.Version,
	}), nil
}

// CaseMarkdownDownloadXMind 某版本的 XMind 导出（两 md 方言；version=0 最新），返回文件名与 zip 字节；
// 普通集合按模块树现生成（version=0 工作副本，>0 已发布版本）。
func CaseMarkdownDownloadXMind(ctx context.Context, svcCtx *svc.ServiceContext, idOrKey string, version int64) (string, []byte, *CaseError) {
	// 普通集合：按模块树现生成，version 含义同脑图页（0 工作副本，>0 已发布版本）
	structured, cerr := caseStructuredExportSet(ctx, svcCtx, idOrKey)
	if cerr != nil {
		return "", nil, cerr
	}
	if structured != nil {
		cases, groupName, groupParent, cerr := caseStructuredExport(ctx, svcCtx, structured, version)
		if cerr != nil {
			return "", nil, cerr
		}
		data, err := caseExportBuildXMind(cases, groupName, groupParent, structured.Name)
		if err != nil {
			return "", nil, caseSetErr(err)
		}
		return structured.Name + ".xmind", data, nil
	}
	set, cerr := caseMarkdownSet(ctx, svcCtx, idOrKey)
	if cerr != nil {
		return "", nil, cerr
	}
	kind := caseimport.Kind(strOrEmpty(set.MarkdownFormat))
	if !caseimport.XMindSupported(kind) {
		return "", nil, &CaseError{Status: http.StatusUnprocessableEntity, Code: "CASE_MARKDOWN_XMIND_UNSUPPORTED",
			Message: "该用例格式不支持 XMind 导出", CurrentState: string(kind)}
	}
	row, cerr := caseMarkdownVersionRow(ctx, svcCtx, set.ID, version)
	if cerr != nil {
		return "", nil, cerr
	}
	parsed, err := caseimport.Parse(kind, []byte(row.Content))
	if err != nil {
		return "", nil, &CaseError{Status: http.StatusUnprocessableEntity, Code: "CASE_MARKDOWN_PARSE_FAILED", Message: "解析失败: " + err.Error()}
	}
	data, err := caseimport.BuildXMind(parsed, set.Name)
	if err != nil {
		return "", nil, caseSetErr(err)
	}
	return set.Name + ".xmind", data, nil
}

// ===== 草稿（§21.5）：未保存的 ops 队列按人一份，不进版本链 =====

// CaseMarkdownDraftGet 读本人草稿；基于旧版本的草稿已无意义（id 只在当前版本内有效），读到即删并按不存在返回。
func CaseMarkdownDraftGet(ctx context.Context, svcCtx *svc.ServiceContext, idOrKey string) (*types.CaseMarkdownDraftResp, *CaseError) {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return nil, cerr
	}
	set, cerr := caseMarkdownSet(ctx, svcCtx, idOrKey)
	if cerr != nil {
		return nil, cerr
	}
	empty := &types.CaseMarkdownDraftResp{Ops: []types.CaseMarkdownOp{}, TempKinds: []types.CaseMarkdownTempKind{}}
	var row repo.CaseSetMarkdownDraftRow
	res := svcCtx.DefaultDB.WithContext(ctx).Where("set_id = ? and user_id = ?", set.ID, uid).Limit(1).Find(&row)
	if res.Error != nil {
		return nil, caseSetErr(res.Error)
	}
	if res.RowsAffected == 0 {
		return empty, nil
	}
	if row.BaseVersion != set.MarkdownVersion {
		if err := caseMarkdownDropDraft(svcCtx.DefaultDB.WithContext(ctx), set.ID, uid); err != nil {
			return nil, caseSetErr(err)
		}
		return empty, nil
	}
	out := &types.CaseMarkdownDraftResp{Exists: true, BaseVersion: row.BaseVersion, UpdatedAt: row.UpdatedAt.Format(time.RFC3339),
		Ops: []types.CaseMarkdownOp{}, TempKinds: []types.CaseMarkdownTempKind{}}
	_ = json.Unmarshal(row.Ops, &out.Ops)
	_ = json.Unmarshal(row.TempKinds, &out.TempKinds)
	return out, nil
}

// CaseMarkdownDraftPut 保存本人草稿（前端防抖）：ops 为空即删；base_version 须等于当前 markdown_version。
func CaseMarkdownDraftPut(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseMarkdownDraftPutReq) (*types.CaseMarkdownDraftResp, *CaseError) {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return nil, cerr
	}
	set, cerr := caseMarkdownSet(ctx, svcCtx, req.ID)
	if cerr != nil {
		return nil, cerr
	}
	db := svcCtx.DefaultDB.WithContext(ctx)
	if len(req.Ops) == 0 {
		if err := caseMarkdownDropDraft(db, set.ID, uid); err != nil {
			return nil, caseSetErr(err)
		}
		return &types.CaseMarkdownDraftResp{Ops: []types.CaseMarkdownOp{}, TempKinds: []types.CaseMarkdownTempKind{}}, nil
	}
	if req.BaseVersion != set.MarkdownVersion {
		return nil, caseMarkdownConflict(set.MarkdownVersion)
	}
	opsJSON, _ := json.Marshal(req.Ops)
	kinds := req.TempKinds
	if kinds == nil {
		kinds = []types.CaseMarkdownTempKind{}
	}
	kindsJSON, _ := json.Marshal(kinds)
	if err := db.Exec(`insert into case_set_markdown_drafts (set_id, user_id, base_version, ops, temp_kinds)
		values (?, ?, ?, ?::jsonb, ?::jsonb)
		on conflict (set_id, user_id) do update set base_version = excluded.base_version, ops = excluded.ops,
			temp_kinds = excluded.temp_kinds, updated_at = now()`,
		set.ID, uid, req.BaseVersion, string(opsJSON), string(kindsJSON)).Error; err != nil {
		return nil, caseSetErr(err)
	}
	return &types.CaseMarkdownDraftResp{Exists: true, BaseVersion: req.BaseVersion, Ops: req.Ops, TempKinds: kinds, UpdatedAt: time.Now().Format(time.RFC3339)}, nil
}

// CaseMarkdownDraftDelete 丢弃本人草稿。
func CaseMarkdownDraftDelete(ctx context.Context, svcCtx *svc.ServiceContext, idOrKey string) *CaseError {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return cerr
	}
	set, cerr := caseMarkdownSet(ctx, svcCtx, idOrKey)
	if cerr != nil {
		return cerr
	}
	if err := caseMarkdownDropDraft(svcCtx.DefaultDB.WithContext(ctx), set.ID, uid); err != nil {
		return caseSetErr(err)
	}
	return nil
}

func caseMarkdownDropDraft(db *gorm.DB, setID, uid string) error {
	return db.Exec(`delete from case_set_markdown_drafts where set_id = ? and user_id = ?`, setID, uid).Error
}

// caseMarkdownLock 事务内按 id 锁集合行（排除软删）。
func caseMarkdownLock(tx *gorm.DB, setID string) (*repo.CaseSetRow, *CaseError) {
	var locked repo.CaseSetRow
	res := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? and deleted_at is null", setID).Limit(1).Find(&locked)
	if res.Error != nil {
		return nil, caseSetErr(res.Error)
	}
	if res.RowsAffected == 0 {
		return nil, caseNotFound()
	}
	return &locked, nil
}

func caseMarkdownConflict(current int64) *CaseError {
	return &CaseError{Status: http.StatusConflict, Code: "CASE_MARKDOWN_VERSION_CONFLICT",
		Message: "集合已有更新的 md 版本", Hint: "以最新 markdown_version 为 base_version 重试", CurrentState: strconv.FormatInt(current, 10)}
}

// caseMarkdownMirror 照 writeTaskResultObject：Put 镜像 → 登记 storage_objects(ACTIVE)；
// 对象存储未启用（StorageClient/StorageObjectsModel 为空）时跳过只写库；Put/登记失败返回错误由调用方整笔回滚。
func caseMarkdownMirror(ctx context.Context, svcCtx *svc.ServiceContext, set *repo.CaseSetRow, row *repo.CaseSetMarkdownVersionRow, uid string) (string, error) {
	if svcCtx.StorageClient == nil || svcCtx.StorageObjectsModel == nil {
		return "", nil
	}
	objectID := uuid.NewString()
	key := storage.CaseSetMarkdownObjectKey(set.SpaceID, set.ID, row.Version, objectID, caseMarkdownMirrorFilename)
	info, err := svcCtx.StorageClient.Put(ctx, storage.PutObjectInput{
		Key:         key,
		ContentType: caseMarkdownMediaType,
		Body:        []byte(row.Content),
	})
	if err != nil {
		return "", fmt.Errorf("mirror case set markdown: %w", err)
	}
	now := time.Now().UTC()
	extra, _ := json.Marshal(map[string]any{
		"setId": set.ID, "docKey": strOrEmpty(set.DocKey), "version": row.Version, "filename": caseMarkdownMirrorFilename,
	})
	obj := &model.StorageObject{
		Id:          objectID,
		Provider:    firstNonEmpty(info.Provider, "s3"),
		Bucket:      firstNonEmpty(info.Bucket, svcCtx.Conf().ObjectStorage.Bucket),
		ObjectKey:   firstNonEmpty(info.Key, key),
		ContentType: sql.NullString{String: firstNonEmpty(info.ContentType, caseMarkdownMediaType), Valid: true},
		SizeBytes:   sql.NullInt64{Int64: int64(len(row.Content)), Valid: true},
		Checksum:    sql.NullString{String: info.Checksum, Valid: info.Checksum != ""},
		Status:      "ACTIVE",
		CreatedAt:   now,
		UpdatedAt:   now,
		CreatedBy:   sql.NullString{String: uid, Valid: uid != ""},
		UpdatedBy:   sql.NullString{String: uid, Valid: uid != ""},
		Extra:       string(extra),
	}
	if err := svcCtx.StorageObjectsModel.Insert(ctx, obj); err != nil {
		return "", fmt.Errorf("register case set markdown mirror: %w", err)
	}
	return objectID, nil
}

// CaseMarkdownDownload 原文下载：集合 uuid 或 doc_key，返回文件名与该版本 content 列原文（字节与推送时相同）；
// 普通集合按导出口径现生成 md（version=0 工作副本，>0 已发布版本）。
func CaseMarkdownDownload(ctx context.Context, svcCtx *svc.ServiceContext, idOrKey string, version int64) (string, string, *CaseError) {
	// 普通集合（「新建」出来的，不存 md）：按导出口径现生成，version 含义同脑图页（0 工作副本，>0 已发布版本）
	structured, cerr := caseStructuredExportSet(ctx, svcCtx, idOrKey)
	if cerr != nil {
		return "", "", cerr
	}
	if structured != nil {
		cases, groupName, groupParent, cerr := caseStructuredExport(ctx, svcCtx, structured, version)
		if cerr != nil {
			return "", "", cerr
		}
		return structured.Name + ".md", caseExportRenderCollected(structured, cases, groupName, groupParent), nil
	}
	set, cerr := caseMarkdownSet(ctx, svcCtx, idOrKey)
	if cerr != nil {
		return "", "", cerr
	}
	row, cerr := caseMarkdownVersionRow(ctx, svcCtx, set.ID, version)
	if cerr != nil {
		return "", "", cerr
	}
	return set.Name + ".md", row.Content, nil
}

// caseMarkdownGraph md 集合的图谱（CaseGraph 分支）：读指定/最新 md 版本，解析为与结构化集合同形的 groups/cases。
func caseMarkdownGraph(ctx context.Context, svcCtx *svc.ServiceContext, set *types.CaseSetItem, version int64) (*types.CaseGraphResp, *CaseError) {
	row, cerr := caseMarkdownVersionRow(ctx, svcCtx, set.ID, version)
	if cerr != nil {
		return nil, cerr
	}
	parsed, err := caseimport.Parse(caseimport.Kind(set.MarkdownFormat), []byte(row.Content))
	if err != nil {
		return nil, &CaseError{Status: http.StatusUnprocessableEntity, Code: "CASE_MARKDOWN_PARSE_FAILED", Message: "解析失败: " + err.Error()}
	}
	groups, cases := caseMarkdownGraphItems(parsed)
	if timeline, err := caseMarkdownTimeline(ctx, svcCtx, set, row.Version); err == nil {
		for i := range cases {
			if at, ok := timeline[cases[i].ExternalID]; ok {
				cases[i].UpdatedVersion = at.version
				cases[i].UpdatedAt = at.createdAt.Format(time.RFC3339)
			}
		}
	}
	return &types.CaseGraphResp{Set: *set, View: "markdown", Version: row.Version, Groups: groups, Cases: cases}, nil
}

type caseMarkdownChange struct {
	version   int64
	createdAt time.Time
}

// caseMarkdownTimeline 用例时间线（照 qc-infra 的 __TIMELINE）：按版本链从 v1 走到目标版本，
// 用例（按外部编号）标题或正文与上一版不同（含首次出现）即记一次更新，返回每条用例最近一次更新所在版本。
// 解析失败的版本跳过；版本数与文档都不大，读时现算不缓存。
func caseMarkdownTimeline(ctx context.Context, svcCtx *svc.ServiceContext, set *types.CaseSetItem, upTo int64) (map[string]caseMarkdownChange, error) {
	var rows []repo.CaseSetMarkdownVersionRow
	if err := svcCtx.DefaultDB.WithContext(ctx).
		Select("version, content, created_at").
		Where("set_id = ? and version <= ?", set.ID, upTo).Order("version asc").Find(&rows).Error; err != nil {
		return nil, err
	}
	last := map[string]caseMarkdownChange{}
	prev := map[string]string{}
	for i := range rows {
		parsed, err := caseimport.Parse(caseimport.Kind(set.MarkdownFormat), []byte(rows[i].Content))
		if err != nil {
			continue
		}
		cur := map[string]string{}
		var walk func(list []*caseimport.Group)
		walk = func(list []*caseimport.Group) {
			for _, g := range list {
				for _, c := range g.Cases {
					if c.ExternalID == "" {
						continue
					}
					cur[c.ExternalID] = c.Title + "\n" + c.Raw
				}
				walk(g.Children)
			}
		}
		walk(parsed.Groups)
		for id, sig := range cur {
			if before, ok := prev[id]; !ok || before != sig {
				last[id] = caseMarkdownChange{version: rows[i].Version, createdAt: rows[i].CreatedAt}
			}
		}
		prev = cur
	}
	return last, nil
}

// caseMarkdownVersions md 集合的版本列表（CaseSetVersions 分支，新→旧，不带正文）。
func caseMarkdownVersions(ctx context.Context, svcCtx *svc.ServiceContext, setID string) (*types.CaseSetVersionsResp, *CaseError) {
	var rows []repo.CaseSetMarkdownVersionRow
	if err := svcCtx.DefaultDB.WithContext(ctx).
		Select("id, set_id, version, content_sha256, case_count, source, storage_object_id, operator, created_by, created_at").
		Where("set_id = ?", setID).Order("version desc").Limit(100).Find(&rows).Error; err != nil {
		return nil, caseSetErr(err)
	}
	resp := &types.CaseSetVersionsResp{Versions: make([]types.CaseSetVersionItem, 0, len(rows))}
	for i := range rows {
		r := &rows[i]
		resp.Versions = append(resp.Versions, types.CaseSetVersionItem{
			Version: r.Version, CreatedBy: strOrEmpty(r.CreatedBy), CreatedAt: r.CreatedAt.Format(time.RFC3339),
			Source: r.Source, CaseCount: r.CaseCount, Operator: r.Operator, ContentSHA256: r.ContentSHA256,
		})
	}
	return resp, nil
}

// ===== 内部 =====

// caseMarkdownSet 按 uuid 或 doc_key 读 md 集合（排除软删；业务线无权 → 404，读路径口径 §18）。
func caseMarkdownSet(ctx context.Context, svcCtx *svc.ServiceContext, idOrKey string) (*repo.CaseSetRow, *CaseError) {
	idOrKey = strings.TrimSpace(idOrKey)
	if idOrKey == "" {
		return nil, caseNotFound()
	}
	q := svcCtx.DefaultDB.WithContext(ctx).Where("deleted_at is null")
	if uuid.Validate(idOrKey) == nil {
		q = q.Where("id = ?", idOrKey)
	} else {
		q = q.Where("doc_key = ?", idOrKey)
	}
	var set repo.CaseSetRow
	res := q.Limit(1).Find(&set)
	if res.Error != nil {
		return nil, caseSetErr(res.Error)
	}
	if res.RowsAffected == 0 || set.MarkdownVersion == 0 {
		return nil, caseNotFound()
	}
	if cerr := caseBusinessAccessible(ctx, svcCtx, set.BusinessID); cerr != nil {
		return nil, caseNotFound()
	}
	return &set, nil
}

func caseMarkdownVersionRow(ctx context.Context, svcCtx *svc.ServiceContext, setID string, version int64) (*repo.CaseSetMarkdownVersionRow, *CaseError) {
	q := svcCtx.DefaultDB.WithContext(ctx).Where("set_id = ?", setID)
	if version > 0 {
		q = q.Where("version = ?", version)
	} else {
		q = q.Order("version desc")
	}
	var row repo.CaseSetMarkdownVersionRow
	res := q.Limit(1).Find(&row)
	if res.Error != nil {
		return nil, caseSetErr(res.Error)
	}
	if res.RowsAffected == 0 {
		return nil, &CaseError{Status: http.StatusNotFound, Code: "CASE_VERSION_NOT_FOUND", Message: "指定的 md 版本不存在"}
	}
	return &row, nil
}

// caseMarkdownGraphItems 分组按深度优先遍历合成 id（g1、g1-2…），用例 id 挂在分组 id 下；
// sort_key 为父内序号零填充，display_no 全文递增；Incomplete → DRAFT 灰显；Raw 带原文块供抽屉展示。
func caseMarkdownGraphItems(parsed *caseimport.Set) ([]types.CaseGraphGroup, []types.CaseGraphCase) {
	groups := make([]types.CaseGraphGroup, 0)
	cases := make([]types.CaseGraphCase, 0)
	displayNo := int64(0)
	var walk func(parentID string, list []*caseimport.Group)
	walk = func(parentID string, list []*caseimport.Group) {
		for i, g := range list {
			id := "g" + strconv.Itoa(i+1)
			if parentID != "" {
				id = parentID + "-" + strconv.Itoa(i+1)
			}
			groups = append(groups, types.CaseGraphGroup{ID: id, ParentID: parentID, Name: g.Name, Desc: g.Description, SortKey: caseMarkdownSortKey(i)})
			for j, c := range g.Cases {
				displayNo++
				lifecycle := "ACTIVE"
				if c.Incomplete {
					lifecycle = "DRAFT"
				}
				cases = append(cases, types.CaseGraphCase{
					ID: id + "-c" + strconv.Itoa(j+1), GroupID: id, DisplayNo: displayNo, Data: caseImportToData(c),
					Lifecycle: lifecycle, SortKey: caseMarkdownSortKey(j), ExternalSource: string(parsed.Kind), ExternalID: c.ExternalID, Raw: c.Raw,
				})
			}
			walk(id, g.Children)
		}
	}
	walk("", parsed.Groups)
	return groups, cases
}

func caseMarkdownSortKey(index int) string { return fmt.Sprintf("%06d", index+1) }

func caseMarkdownCountCases(groups []*caseimport.Group) int {
	n := 0
	for _, g := range groups {
		n += len(g.Cases) + caseMarkdownCountCases(g.Children)
	}
	return n
}

func caseMarkdownFormatValid(format string) bool {
	for _, f := range caseMarkdownFormats {
		if f == format {
			return true
		}
	}
	return false
}

func caseMarkdownWorkflowValid(workflow string) bool {
	for _, w := range caseMarkdownWorkflows {
		if w == workflow {
			return true
		}
	}
	return false
}

// caseMarkdownKeyValid doc_key 进路径段：不得含路径/查询分隔符与空白，长度 ≤200，且不得与 uuid 同形。
func caseMarkdownKeyValid(key string) *CaseError {
	if len([]rune(key)) > caseMarkdownKeyMaxRunes {
		return caseInvalidParam("doc_key 过长", "最多 200 字符")
	}
	for _, r := range key {
		if unicode.IsSpace(r) || unicode.IsControl(r) || strings.ContainsRune(`/\?#%`, r) {
			return caseInvalidParam("doc_key 含非法字符", "不得含空白、控制字符或 / \\ ? # %")
		}
	}
	if uuid.Validate(key) == nil {
		return caseInvalidParam("doc_key 不能是 uuid 形态", "路径段按 uuid 解析为集合 id")
	}
	return nil
}

// caseMarkdownGenerateKey 照推送脚本形态：MM-{安全名}-{workflow}-{时间戳}-{rand4}。
func caseMarkdownGenerateKey(name, workflow string) string {
	var rnd [2]byte
	_, _ = rand.Read(rnd[:])
	return fmt.Sprintf("MM-%s-%s-%s-%s", caseMarkdownSafeName(name), workflow, time.Now().Format("20060102150405"), hex.EncodeToString(rnd[:]))
}

func caseMarkdownSafeName(name string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(name) {
		if unicode.IsSpace(r) || unicode.IsControl(r) || strings.ContainsRune(`/\?#%&=:*"<>|`, r) {
			b.WriteRune('_')
		} else {
			b.WriteRune(r)
		}
	}
	safe := strings.Trim(b.String(), "_")
	if safe == "" {
		safe = "doc"
	}
	return caseMarkdownTruncate(safe, 60)
}

func caseMarkdownTruncate(s string, maxRunes int) string {
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes])
}

// caseMarkdownPageURL 集合脑图页链接（路径段用 doc_key，便于下载脚本从链接取回 doc_key）；
// WebBaseURL 未配置时返回相对路径（与 webhook 链接口径一致）。
func caseMarkdownPageURL(svcCtx *svc.ServiceContext, docKey string) string {
	p := "/test-cases/sets/" + url.PathEscape(docKey)
	base := strings.TrimRight(strings.TrimSpace(svcCtx.Conf().Webhook.UserSubscriptions.WebBaseURL), "/")
	if base == "" {
		return p
	}
	return base + p
}

// caseMarkdownFetch 链接导入：拉取 download-markdown 原文（非 HTML）。
func caseMarkdownFetch(svcCtx *svc.ServiceContext, ref string) (string, error) {
	target := caseMarkdownSourceURL(svcCtx.Conf().CaseQCInfraBaseURL(), ref)
	resp, err := caseMarkdownHTTP.Get(target)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("来源返回 %d", resp.StatusCode)
	}
	if ct := strings.ToLower(resp.Header.Get("Content-Type")); strings.Contains(ct, "html") {
		return "", fmt.Errorf("来源返回的是页面而不是 markdown（Content-Type %q）", ct)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, caseMarkdownMaxBytes+1))
	if err != nil {
		return "", err
	}
	return string(body), nil
}

// caseMarkdownSourceURL 把 qc-infra 永久链接 / 裸 docKey / 已带 download-markdown 或 /cases 的地址规整为
// download-markdown 端点；query 仅保留 version。
func caseMarkdownSourceURL(base, ref string) string {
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
	version := u.Query().Get("version")
	u.RawQuery, u.Fragment, u.RawPath = "", "", ""
	u.Path = strings.TrimRight(u.Path, "/")
	u.Path = strings.TrimSuffix(strings.TrimSuffix(u.Path, "/cases"), "/config")
	if !strings.HasSuffix(u.Path, "/download-markdown") {
		u.Path += "/download-markdown"
	}
	if version != "" {
		u.RawQuery = "version=" + url.QueryEscape(version)
	}
	return u.String()
}

// caseMarkdownErr 事务内抛出的 CaseError 原样透出；doc_key / 同模块集合名并发撞唯一键按 409。
func caseMarkdownErr(err error) *CaseError {
	var cerr *CaseError
	if errors.As(err, &cerr) {
		return cerr
	}
	if s := strings.ToLower(err.Error()); strings.Contains(s, "duplicate key") || strings.Contains(s, "unique constraint") {
		return &CaseError{Status: http.StatusConflict, Code: "CASE_MARKDOWN_KEY_CONFLICT", Message: "doc_key 或集合名已被并发创建", Hint: "重试即可"}
	}
	return caseSetErr(err)
}
