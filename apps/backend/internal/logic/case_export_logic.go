package logic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/caseimport"
	"gateai_aicp/apps/backend/internal/pkg/casemerge"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/storage"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
	"gorm.io/gorm"
)

// 异步导出（批次二 A，§7）：建任务即返回，后台渲染上传。
// 批次一/二 A 交付 MD（§15 UI 方言，与导入同方言往返保真）；XLSX/XMIND 规格保留、实现待续。

type CaseExportCreateReq struct {
	ID      string `path:"id"`
	Scope   string `json:"scope,optional"`  // PUBLISHED（缺省）| WORKING
	Format  string `json:"format,optional"` // MD（缺省）
	Version int64  `json:"version,optional"`
	IncludeDraft      bool `json:"include_draft,optional"`
	IncludeDeprecated bool `json:"include_deprecated,optional"`
}

type CaseExportStatusResp struct {
	ID          string `json:"id"`
	Status      string `json:"status"`
	Format      string `json:"format"`
	Scope       string `json:"scope"`
	ObjectKey   string `json:"object_key,omitempty"`
	DownloadURL string `json:"download_url,omitempty"`
	Error       string `json:"error,omitempty"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

// CaseExportCreate 建导出任务。
func CaseExportCreate(ctx context.Context, svcCtx *svc.ServiceContext, req *CaseExportCreateReq) (*CaseExportStatusResp, *CaseError) {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return nil, cerr
	}
	set, cerr := CaseSetGet(ctx, svcCtx, req.ID)
	if cerr != nil {
		return nil, cerr
	}
	scope := strings.ToUpper(strings.TrimSpace(req.Scope))
	if scope == "" {
		scope = "PUBLISHED"
	}
	if scope != "PUBLISHED" && scope != "WORKING" {
		return nil, caseInvalidParam("scope 非法", "", "PUBLISHED", "WORKING")
	}
	format := strings.ToUpper(strings.TrimSpace(req.Format))
	if format == "" {
		format = "MD"
	}
	if format != "MD" {
		return nil, caseInvalidParam("format 暂仅支持 MD", "XLSX/XMIND 规格已冻结、实现待续", "MD")
	}
	version := req.Version
	if scope == "PUBLISHED" {
		if set.HeadVersion == 0 {
			return nil, &CaseError{Status: http.StatusUnprocessableEntity, Code: "CASE_SET_UNPUBLISHED",
				Message: "集合尚未发布", Hint: "改用 scope=WORKING 导出工作副本"}
		}
		if version == 0 {
			version = set.HeadVersion
		}
	}
	rangeSpec, _ := json.Marshal(map[string]any{
		"include_draft": req.IncludeDraft, "include_deprecated": req.IncludeDeprecated, "version": version,
	})
	task := repo.CaseExportTaskRow{SetID: req.ID, Scope: scope, Format: format,
		Status: "QUEUED", RangeSpec: rangeSpec, CreatedBy: &uid}
	if version > 0 {
		task.SetVersion = &version
	}
	if err := svcCtx.DefaultDB.WithContext(ctx).Create(&task).Error; err != nil {
		return nil, caseSetErr(err)
	}
	go caseExportRun(svcCtx, task.ID)
	return caseExportStatus(ctx, svcCtx, &task), nil
}

func caseExportStatus(ctx context.Context, svcCtx *svc.ServiceContext, task *repo.CaseExportTaskRow) *CaseExportStatusResp {
	resp := &CaseExportStatusResp{
		ID: task.ID, Status: task.Status, Format: task.Format, Scope: task.Scope,
		ObjectKey: task.ObjectKey, Error: task.Error,
		CreatedAt: task.CreatedAt.Format(time.RFC3339), UpdatedAt: task.UpdatedAt.Format(time.RFC3339),
	}
	if task.Status == "DONE" && task.ObjectKey != "" && svcCtx.StorageClient != nil {
		if url, err := svcCtx.StorageClient.SignDownloadURL(ctx, task.ObjectKey, 3600,
			`attachment; filename="case-export.md"`, "text/markdown"); err == nil {
			resp.DownloadURL = url
		}
	}
	return resp
}

// CaseExportGet 任务状态。
func CaseExportGet(ctx context.Context, svcCtx *svc.ServiceContext, id string) (*CaseExportStatusResp, *CaseError) {
	var task repo.CaseExportTaskRow
	err := svcCtx.DefaultDB.WithContext(ctx).Where("id = ?", id).First(&task).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, caseNotFound()
	}
	if err != nil {
		return nil, caseSetErr(err)
	}
	if _, cerr := CaseSetGet(ctx, svcCtx, task.SetID); cerr != nil {
		return nil, cerr
	}
	return caseExportStatus(ctx, svcCtx, &task), nil
}

// caseExportRun 后台渲染并上传。
func caseExportRun(svcCtx *svc.ServiceContext, taskID string) {
	ctx := context.Background()
	db := svcCtx.DefaultDB
	fail := func(reason string) {
		_ = db.Model(&repo.CaseExportTaskRow{}).Where("id = ?", taskID).
			Updates(map[string]any{"status": "FAILED", "error": reason, "updated_at": time.Now()}).Error
	}
	var task repo.CaseExportTaskRow
	if err := db.Where("id = ?", taskID).First(&task).Error; err != nil {
		return
	}
	if err := db.Model(&repo.CaseExportTaskRow{}).Where("id = ? and status = 'QUEUED'", taskID).
		Update("status", "RUNNING").Error; err != nil {
		return
	}
	var set repo.CaseSetRow
	if err := db.Where("id = ?", task.SetID).First(&set).Error; err != nil {
		fail("集合读取失败: " + err.Error())
		return
	}
	var rangeSpec struct {
		IncludeDraft      bool  `json:"include_draft"`
		IncludeDeprecated bool  `json:"include_deprecated"`
		Version           int64 `json:"version"`
	}
	_ = json.Unmarshal(task.RangeSpec, &rangeSpec)

	md, err := caseExportRenderMD(ctx, svcCtx, &set, task.Scope, rangeSpec.Version,
		rangeSpec.IncludeDraft, rangeSpec.IncludeDeprecated)
	if err != nil {
		fail("渲染失败: " + err.Error())
		return
	}
	if svcCtx.StorageClient == nil {
		fail("对象存储未启用")
		return
	}
	key := fmt.Sprintf("case-exports/%s/%s.md", task.SetID, taskID)
	if _, err := svcCtx.StorageClient.Put(ctx, storage.PutObjectInput{
		Key: key, ContentType: "text/markdown; charset=utf-8", Body: []byte(md),
	}); err != nil {
		fail("上传失败: " + err.Error())
		return
	}
	if err := db.Model(&repo.CaseExportTaskRow{}).Where("id = ?", taskID).
		Updates(map[string]any{"status": "DONE", "object_key": key, "updated_at": time.Now()}).Error; err != nil {
		logx.Errorf("case export %s finalize failed: %v", taskID, err)
	}
}

// caseExportCase 导出范围内的一条用例（工作副本或已发布快照）。
type caseExportCase struct {
	id        string
	displayNo int64
	lifecycle string
	data      casemerge.CaseData
	groupID   string
}

// caseExportCollect 读导出范围内的用例与分组名 / 父分组：按草稿、废弃开关过滤，按 display_no 排序。
// 已发布范围的版本不存在时返回 gorm.ErrRecordNotFound。
func caseExportCollect(ctx context.Context, svcCtx *svc.ServiceContext, set *repo.CaseSetRow,
	scope string, version int64, includeDraft, includeDeprecated bool) ([]caseExportCase, map[string]string, map[string]string, error) {
	var cases []caseExportCase
	groupName := map[string]string{}
	groupParent := map[string]string{}

	if scope == "WORKING" {
		rows, err := svcCtx.CaseRepo.ListBySet(ctx, set.ID)
		if err != nil {
			return nil, nil, nil, err
		}
		ids := make([]string, 0, len(rows))
		for i := range rows {
			ids = append(ids, rows[i].ID)
		}
		tags, err := loadCaseTagNames(svcCtx.DefaultDB.WithContext(ctx), ids)
		if err != nil {
			return nil, nil, nil, err
		}
		for i := range rows {
			data, err := rowToCaseData(&rows[i])
			if err != nil {
				return nil, nil, nil, err
			}
			data.Tags = tags[rows[i].ID]
			gid := ""
			if rows[i].GroupID != nil {
				gid = *rows[i].GroupID
			}
			cases = append(cases, caseExportCase{id: rows[i].ID, displayNo: rows[i].DisplayNo,
				lifecycle: rows[i].Lifecycle, data: data, groupID: gid})
		}
		groups, err := svcCtx.CaseRepo.ListGroups(ctx, set.ID)
		if err != nil {
			return nil, nil, nil, err
		}
		for _, g := range groups {
			groupName[g.ID] = g.Name
			if g.ParentID != nil {
				groupParent[g.ID] = *g.ParentID
			}
		}
	} else {
		var verRow repo.CaseSetVersionRow
		if err := svcCtx.DefaultDB.WithContext(ctx).
			Where("set_id = ? and version = ?", set.ID, version).First(&verRow).Error; err != nil {
			return nil, nil, nil, err
		}
		var snap struct {
			Groups []struct {
				ID       string  `json:"id"`
				ParentID *string `json:"parent_id"`
				Name     string  `json:"name"`
			} `json:"groups"`
			Cases map[string]struct {
				Version   int64   `json:"version"`
				GroupID   *string `json:"group_id"`
				Lifecycle string  `json:"lifecycle"`
				DisplayNo int64   `json:"display_no"`
			} `json:"cases"`
		}
		if err := json.Unmarshal(verRow.Snapshot, &snap); err != nil {
			return nil, nil, nil, err
		}
		for _, g := range snap.Groups {
			groupName[g.ID] = g.Name
			if g.ParentID != nil {
				groupParent[g.ID] = *g.ParentID
			}
		}
		for caseID, sc := range snap.Cases {
			verRec, err := svcCtx.CaseRepo.GetVersion(ctx, caseID, sc.Version)
			if err != nil {
				return nil, nil, nil, err
			}
			data, err := contentToCaseData(verRec.Content)
			if err != nil {
				return nil, nil, nil, err
			}
			gid := ""
			if sc.GroupID != nil {
				gid = *sc.GroupID
			}
			cases = append(cases, caseExportCase{id: caseID, displayNo: sc.DisplayNo,
				lifecycle: sc.Lifecycle, data: data, groupID: gid})
		}
	}

	filtered := cases[:0]
	for _, c := range cases {
		if c.lifecycle == "DRAFT" && !includeDraft {
			continue
		}
		if c.lifecycle == "DEPRECATED" && !includeDeprecated {
			continue
		}
		filtered = append(filtered, c)
	}
	cases = filtered
	sort.Slice(cases, func(i, j int) bool { return cases[i].displayNo < cases[j].displayNo })
	return cases, groupName, groupParent, nil
}

// caseExportRenderMD 渲染 §15 UI 方言（case_design 族），与 caseimport 解析器往返保真。
func caseExportRenderMD(ctx context.Context, svcCtx *svc.ServiceContext, set *repo.CaseSetRow,
	scope string, version int64, includeDraft, includeDeprecated bool) (string, error) {
	cases, groupName, groupParent, err := caseExportCollect(ctx, svcCtx, set, scope, version, includeDraft, includeDeprecated)
	if err != nil {
		return "", err
	}
	return caseExportRenderCollected(set, cases, groupName, groupParent), nil
}

// caseExportRenderCollected 把已读出的用例按 §15 UI 方言渲染成 md（分组按路径压平成二级标题）。
func caseExportRenderCollected(set *repo.CaseSetRow, cases []caseExportCase, groupName, groupParent map[string]string) string {

	groupPath := func(gid string) string {
		if gid == "" {
			return "未分组"
		}
		var parts []string
		for cur := gid; cur != ""; cur = groupParent[cur] {
			parts = append([]string{groupName[cur]}, parts...)
			if len(parts) > 10 {
				break
			}
		}
		return strings.Join(parts, " / ")
	}
	byGroup := map[string][]caseExportCase{}
	var groupOrder []string
	for _, c := range cases {
		key := groupPath(c.groupID)
		if _, ok := byGroup[key]; !ok {
			groupOrder = append(groupOrder, key)
		}
		byGroup[key] = append(byGroup[key], c)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "# %s - 测试用例\n\n", set.Name)
	fmt.Fprintf(&b, "## 测试用例文档信息\n- **项目名称**: %s\n- **生成方式**: codrive 用例管理平台导出\n- **用例数**: %d\n\n", set.Name, len(cases))
	for _, gkey := range groupOrder {
		fmt.Fprintf(&b, "## %s\n\n", gkey)
		for _, c := range byGroup[gkey] {
			no := fmt.Sprintf("TC_%04d", c.displayNo)
			fmt.Fprintf(&b, "#### %s: %s\n", no, c.data.Title)
			fmt.Fprintf(&b, "**用例编号**: %s\n", no)
			if c.data.Level != "" {
				fmt.Fprintf(&b, "**优先级**: %s\n", c.data.Level)
			}
			if c.data.Precondition != "" {
				fmt.Fprintf(&b, "**前置条件**: %s\n", strings.ReplaceAll(c.data.Precondition, "\n", "；"))
			}
			if len(c.data.Steps) > 0 {
				b.WriteString("**测试步骤**:\n")
				for i, s := range c.data.Steps {
					fmt.Fprintf(&b, "%d. %s\n", i+1, s.Step)
				}
				b.WriteString("\n**预期结果**:\n")
				for i, s := range c.data.Steps {
					fmt.Fprintf(&b, "%d. %s\n", i+1, s.Expected)
				}
			}
			if c.data.TestObject != "" {
				fmt.Fprintf(&b, "\n**测试对象**: %s\n", c.data.TestObject)
			}
			if c.data.TestType != "" {
				fmt.Fprintf(&b, "**覆盖维度**: %s\n", c.data.TestType)
			}
			cfKeys := make([]string, 0, len(c.data.CustomFields))
			for k := range c.data.CustomFields {
				cfKeys = append(cfKeys, k)
			}
			sort.Strings(cfKeys)
			for _, k := range cfKeys {
				if v := c.data.CustomFields[k]; v != "" {
					fmt.Fprintf(&b, "**%s**: %s\n", k, v)
				}
			}
			if len(c.data.Tags) > 0 {
				fmt.Fprintf(&b, "**标签**: %s\n", strings.Join(c.data.Tags, ", "))
			}
			if c.lifecycle != "ACTIVE" {
				fmt.Fprintf(&b, "**状态**: %s\n", caseExportLifecycleLabel(c.lifecycle))
			}
			b.WriteString("\n---\n\n")
		}
	}
	return b.String()
}

// caseExportBuildXMind 普通集合 → XMind：模块按分组父子关系还原成树（md 受方言所限压平成路径），
// 用例节点与 md 集合的 XMind 同一套规则（编号 + 标题、前置条件、步骤挂预期、其余字段进备注）。
func caseExportBuildXMind(cases []caseExportCase, groupName, groupParent map[string]string, title string) ([]byte, error) {
	set := &caseimport.Set{Kind: caseimport.KindCaseDesign, Name: title}
	nodes := map[string]*caseimport.Group{}
	var ensure func(gid string, seen map[string]bool) *caseimport.Group
	ensure = func(gid string, seen map[string]bool) *caseimport.Group {
		if g, ok := nodes[gid]; ok {
			return g
		}
		g := &caseimport.Group{Name: groupName[gid]}
		if gid == "" {
			g.Name = "未分组"
		}
		nodes[gid] = g
		seen[gid] = true
		// 父分组按需补建；遇到成环的脏数据就挂到根上，不画成无限深的树
		if parent := groupParent[gid]; parent != "" && !seen[parent] {
			p := ensure(parent, seen)
			p.Children = append(p.Children, g)
		} else {
			set.Groups = append(set.Groups, g)
		}
		return g
	}
	for _, c := range cases {
		g := ensure(c.groupID, map[string]bool{})
		g.Cases = append(g.Cases, caseExportImportCase(c))
	}
	return caseimport.BuildXMind(set, title)
}

// caseExportImportCase 导出用例 → XMind 用的解析层用例：编号与 md 导出同为 TC_{display_no}，标签、非 ACTIVE 状态同 md 一样落进字段。
func caseExportImportCase(c caseExportCase) caseimport.Case {
	out := caseimport.Case{
		ExternalID: fmt.Sprintf("TC_%04d", c.displayNo), Title: c.data.Title, Precondition: c.data.Precondition,
		Level: c.data.Level, TestObject: c.data.TestObject, TestType: c.data.TestType, CustomFields: map[string]string{},
	}
	for _, s := range c.data.Steps {
		out.Steps = append(out.Steps, caseimport.Step{Step: s.Step, Expected: s.Expected})
	}
	for k, v := range c.data.CustomFields {
		out.CustomFields[k] = v
	}
	if len(c.data.Tags) > 0 {
		out.CustomFields["标签"] = strings.Join(c.data.Tags, ", ")
	}
	if c.lifecycle != "ACTIVE" {
		out.CustomFields["状态"] = caseExportLifecycleLabel(c.lifecycle)
	}
	return out
}

// caseExportLifecycleLabel 非 ACTIVE 用例在导出里的状态写法。
func caseExportLifecycleLabel(lifecycle string) string {
	switch lifecycle {
	case "DRAFT":
		return "草稿"
	case "DEPRECATED":
		return "已废弃"
	}
	return lifecycle
}

// caseStructuredExportSet 路径段是普通集合（非 md 真源）的 uuid 时返回该集合，业务线无权按 404；
// md 集合与 doc_key 返回 nil，由调用方走 md 原文下载。
func caseStructuredExportSet(ctx context.Context, svcCtx *svc.ServiceContext, idOrKey string) (*repo.CaseSetRow, *CaseError) {
	idOrKey = strings.TrimSpace(idOrKey)
	if uuid.Validate(idOrKey) != nil {
		return nil, nil
	}
	set, err := svcCtx.CaseSetRepo.Get(ctx, idOrKey)
	if err != nil {
		return nil, caseSetErr(err)
	}
	if set.MarkdownVersion > 0 {
		return nil, nil
	}
	if cerr := caseBusinessAccessible(ctx, svcCtx, set.BusinessID); cerr != nil {
		return nil, caseNotFound()
	}
	return set, nil
}

// caseStructuredExport 普通集合下载的数据范围：version=0 工作副本，>0 已发布版本；草稿、废弃用例一并带上（与脑图所见一致）。
func caseStructuredExport(ctx context.Context, svcCtx *svc.ServiceContext, set *repo.CaseSetRow, version int64) ([]caseExportCase, map[string]string, map[string]string, *CaseError) {
	scope := "WORKING"
	if version > 0 {
		scope = "PUBLISHED"
	}
	cases, groupName, groupParent, err := caseExportCollect(ctx, svcCtx, set, scope, version, true, true)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil, nil, &CaseError{Status: http.StatusNotFound, Code: "CASE_VERSION_NOT_FOUND", Message: "指定的版本不存在"}
	}
	if err != nil {
		return nil, nil, nil, caseSetErr(err)
	}
	return cases, groupName, groupParent, nil
}
