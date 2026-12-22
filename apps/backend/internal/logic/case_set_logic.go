package logic

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"gorm.io/gorm"
)

// 用例集 logic（§5/§7）。对象级条件（§4.1，决议 #13 角色口径=本平台空间角色）：
// 删除/恢复/归档等管理动作限 创建人 或 空间 Owner 或 系统管理员。

func caseSetErr(err error) *CaseError {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, repo.ErrCaseSetNotFound), errors.Is(err, repo.ErrCaseNotFound):
		return caseNotFound()
	case errors.Is(err, repo.ErrCaseSetNameExists):
		return &CaseError{Status: http.StatusConflict, Code: "CASE_NAME_DUPLICATE", Message: "目标模块已存在同名集合"}
	case errors.Is(err, repo.ErrCaseSetModuleMismatch):
		return &CaseError{Status: http.StatusConflict, Code: "CASE_MODULE_BUSINESS_MISMATCH",
			Message: "目标模块业务线与集合不一致", Hint: "跨业务线请走「迁移归属」（case-converts）"}
	case errors.Is(err, repo.ErrCaseSetBlocked), errors.Is(err, repo.ErrCaseSetBlockingConflict):
		return &CaseError{Status: http.StatusConflict, Code: "CASE_SET_BLOCKED_IMPORTING",
			Message: "集合正被互斥操作占用", Hint: "稍后重试；长期卡住联系管理员 unblock"}
	case errors.Is(err, repo.ErrCaseSetNotDeleted):
		return caseStateInvalid("集合不在回收站", "ACTIVE")
	case errors.Is(err, repo.ErrCaseSetVersionConflict), errors.Is(err, gorm.ErrRecordNotFound):
		return &CaseError{Status: http.StatusConflict, Code: "CASE_CONFLICT_VERSION",
			Message: "集合已被他人修改", Hint: "刷新后以最新 version 重试"}
	default:
		return &CaseError{Status: http.StatusInternalServerError, Code: "CASE_INTERNAL", Message: err.Error()}
	}
}

func strOrEmpty(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func toCaseSetItem(row *repo.CaseSetRow) types.CaseSetItem {
	return types.CaseSetItem{
		ID: row.ID, SpaceID: row.SpaceID, BusinessID: row.BusinessID, ModuleID: row.ModuleID,
		CatalogType: row.CatalogType, RequirementID: strOrEmpty(row.RequirementID),
		Name: row.Name, OwnerID: strOrEmpty(row.OwnerID), Status: row.Status,
		EffectiveReviewStatus: row.EffectiveReviewStatus,
		ActiveCaseCount:       row.ActiveCaseCount, ApprovedEffectiveCount: row.ApprovedEffectiveCount,
		HeadVersion: row.HeadVersion, CommitSeq: row.CommitSeq,
		LastPublishedCommitSeq: row.LastPublishedCommitSeq,
		HasUnpublishedChanges:  row.CommitSeq > row.LastPublishedCommitSeq,
		BlockingOp:             strOrEmpty(row.BlockingOp),
		DocKey:                 strOrEmpty(row.DocKey), MarkdownFormat: strOrEmpty(row.MarkdownFormat),
		MarkdownVersion: row.MarkdownVersion,
		Version:         row.Version, CreatedBy: strOrEmpty(row.CreatedBy),
		UpdatedAt: row.UpdatedAt.Format(time.RFC3339),
	}
}

// caseObjectManageAllowed 管理类对象级条件：创建人 或 空间 Owner 或 系统管理员。
func caseObjectManageAllowed(ctx context.Context, svcCtx *svc.ServiceContext, createdBy *string, spaceID string) bool {
	if caseIsSystemAdmin(ctx) {
		return true
	}
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return false
	}
	if createdBy != nil && *createdBy == uid {
		return true
	}
	if spaceID != "" && svcCtx.RoleAssignmentsModel != nil {
		if ok, err := svcCtx.RoleAssignmentsModel.IsSpaceOwner(ctx, uid, spaceID); err == nil && ok {
			return true
		}
	}
	return false
}

// CaseSetList 集合列表；requirement_id 查询附 restricted_count（无权可见集合数，#AC 需求侧）。
func CaseSetList(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseSetListReq) (*types.CaseSetListResp, *CaseError) {
	if cerr := caseSpaceAccessible(ctx, svcCtx, req.SpaceID); cerr != nil {
		return nil, cerr
	}
	catalog := ""
	if strings.TrimSpace(req.CatalogType) != "" {
		var cerr *CaseError
		catalog, cerr = caseCatalogOrDefault(req.CatalogType)
		if cerr != nil {
			return nil, cerr
		}
	}
	filter := repo.CaseSetFilter{
		SpaceID: req.SpaceID, BusinessID: req.BusinessID, CatalogType: catalog,
		ModuleID: req.ModuleID, RequirementID: req.RequirementID,
		Keyword: req.Keyword, Status: req.Status, Page: req.Page, PageSize: req.PageSize,
	}
	// 点父模块含整棵子树的集合（TC_M01_031）：展开模块子树 id 作过滤。
	if req.ModuleID != "" {
		if ids, err := svcCtx.CaseModuleRepo.SubtreeIDs(ctx, req.ModuleID); err == nil && len(ids) > 0 {
			filter.ModuleIDs = ids
		}
	}
	rows, total, err := svcCtx.CaseSetRepo.List(ctx, filter)
	if err != nil {
		return nil, caseSetErr(err)
	}
	resp := &types.CaseSetListResp{Items: make([]types.CaseSetItem, 0, len(rows)), Total: total}
	for i := range rows {
		resp.Items = append(resp.Items, toCaseSetItem(&rows[i]))
	}
	caseEnrichSetDisplay(ctx, svcCtx, resp.Items)
	if req.RequirementID != "" {
		var all int64
		if err := svcCtx.DefaultDB.WithContext(ctx).Model(&repo.CaseSetRow{}).
			Where("requirement_id = ? and deleted_at is null", req.RequirementID).
			Count(&all).Error; err == nil && all > total {
			resp.RestrictedCount = all - total
		}
	}
	return resp, nil
}

// CaseSetCreate 创建集合（REQUIREMENT 必带关联需求；module 缺省归入「未分类」）。
func CaseSetCreate(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseSetCreateReq) (*types.CaseSetItem, *CaseError) {
	operator, cerr := caseOperator(ctx)
	if cerr != nil {
		return nil, cerr
	}
	if cerr := caseSpaceAccessible(ctx, svcCtx, req.SpaceID); cerr != nil {
		return nil, cerr
	}
	if cerr := caseBusinessAccessible(ctx, svcCtx, req.BusinessID); cerr != nil {
		return nil, cerr
	}
	catalog, cerr := caseCatalogOrDefault(req.CatalogType)
	if cerr != nil {
		return nil, cerr
	}
	if strings.TrimSpace(req.Name) == "" {
		return nil, caseInvalidParam("集合名不能为空", "")
	}
	if cerr := caseNameTooLong(req.Name, caseSetNameMaxRunes, "集合名"); cerr != nil {
		return nil, cerr
	}
	if catalog == "REQUIREMENT" && strings.TrimSpace(req.RequirementID) == "" {
		return nil, caseInvalidParam("需求用例集必须关联需求", "catalog_type=REQUIREMENT 时 requirement_id 必填（只关联 Codrive 平台需求）")
	}
	moduleID := strings.TrimSpace(req.ModuleID)
	if moduleID == "" {
		mod, err := svcCtx.CaseModuleRepo.EnsureSystemDefault(ctx, req.SpaceID, req.BusinessID, catalog, operator)
		if err != nil {
			return nil, caseModuleErr(err)
		}
		moduleID = mod.ID
	} else {
		mod, err := svcCtx.CaseModuleRepo.Get(ctx, moduleID)
		if err != nil {
			return nil, caseModuleErr(err)
		}
		if mod.BusinessID != req.BusinessID || mod.SpaceID != req.SpaceID || mod.CatalogType != catalog {
			return nil, caseSetErr(repo.ErrCaseSetModuleMismatch)
		}
	}
	owner := strings.TrimSpace(req.OwnerID)
	if owner == "" {
		owner = operator
	}
	row := &repo.CaseSetRow{
		SpaceID: req.SpaceID, BusinessID: req.BusinessID, ModuleID: moduleID,
		CatalogType: catalog, Name: strings.TrimSpace(req.Name),
		OwnerID: &owner, Status: "DRAFT", EffectiveReviewStatus: "NONE",
		Version: 1, NextDisplayNo: 1, CreatedBy: &operator, UpdatedBy: &operator,
	}
	if catalog == "REQUIREMENT" {
		rid := strings.TrimSpace(req.RequirementID)
		row.RequirementID = &rid
	}
	if err := svcCtx.CaseSetRepo.Create(ctx, row); err != nil {
		if cerr := caseSetErr(err); cerr.Code == "CASE_NAME_DUPLICATE" {
			cerr.Extra = map[string]any{"suggested_name": caseSuggestName(ctx, svcCtx, moduleID, row.Name)}
			return nil, cerr
		} else {
			return nil, cerr
		}
	}
	item := toCaseSetItem(row)
	return &item, nil
}

// caseSuggestName 同名冲突建议名（§4.1 统一规则）：追加 -2/-3… 取首个可用。
func caseSuggestName(ctx context.Context, svcCtx *svc.ServiceContext, moduleID, name string) string {
	for i := 2; i <= 20; i++ {
		candidate := fmt.Sprintf("%s-%d", name, i)
		var count int64
		if err := svcCtx.DefaultDB.WithContext(ctx).Model(&repo.CaseSetRow{}).
			Where("module_id = ? and lower(name) = lower(?) and deleted_at is null", moduleID, candidate).
			Count(&count).Error; err != nil || count == 0 {
			return candidate
		}
	}
	return name + "-" + fmt.Sprint(time.Now().Unix())
}

// CaseSetGet 集合详情（对象引用已由中间件校验放量；此处补授权业务线判定）。
func CaseSetGet(ctx context.Context, svcCtx *svc.ServiceContext, id string) (*types.CaseSetItem, *CaseError) {
	row, err := svcCtx.CaseSetRepo.Get(ctx, id)
	if err != nil {
		return nil, caseSetErr(err)
	}
	if cerr := caseBusinessAccessible(ctx, svcCtx, row.BusinessID); cerr != nil {
		return nil, caseNotFound() // 读路径无权=404（§18）
	}
	item := toCaseSetItem(row)
	// 详情页也需 total_case_count（含草稿/废弃，与脑图节点数一致）；列表走 caseEnrichSetDisplay。
	// md 集合无 cases 行：用例数即推送时解析数（active_case_count）。
	if item.MarkdownVersion > 0 {
		item.TotalCaseCount = item.ActiveCaseCount
		return &item, nil
	}
	var total int64
	if err := svcCtx.DefaultDB.WithContext(ctx).Raw(`select count(*) from cases
		where set_id = ? and deleted_at is null`, id).Scan(&total).Error; err == nil {
		item.TotalCaseCount = int(total)
	}
	return &item, nil
}

// CaseSetPatch 改名/换负责人（乐观锁）。
func CaseSetPatch(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseSetPatchReq) *CaseError {
	operator, cerr := caseOperator(ctx)
	if cerr != nil {
		return cerr
	}
	row, err := svcCtx.CaseSetRepo.Get(ctx, req.ID)
	if err != nil {
		return caseSetErr(err)
	}
	fields := map[string]any{"updated_by": operator}
	if req.Name != nil {
		if strings.TrimSpace(*req.Name) == "" {
			return caseInvalidParam("集合名不能为空", "")
		}
		if cerr := caseNameTooLong(*req.Name, caseSetNameMaxRunes, "集合名"); cerr != nil {
			return cerr
		}
		fields["name"] = strings.TrimSpace(*req.Name)
	}
	if req.OwnerID != nil {
		fields["owner_id"] = repo.NilIfEmpty(strings.TrimSpace(*req.OwnerID))
	}
	if len(fields) == 1 {
		return caseInvalidParam("无可更新字段", "name / owner_id 至少一项")
	}
	if err := svcCtx.CaseSetRepo.UpdateMeta(ctx, req.ID, fields, req.BaseVersion); err != nil {
		if cerr := caseSetErr(err); cerr.Code == "CASE_NAME_DUPLICATE" && req.Name != nil {
			cerr.Extra = map[string]any{"suggested_name": caseSuggestName(ctx, svcCtx, row.ModuleID, strings.TrimSpace(*req.Name))}
			return cerr
		} else {
			return cerr
		}
	}
	return nil
}

// CaseSetMove 移动到同业务线模块（跨业务线拒绝并提示迁移归属）。
func CaseSetMove(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseSetMoveReq) *CaseError {
	operator, cerr := caseOperator(ctx)
	if cerr != nil {
		return cerr
	}
	row, err := svcCtx.CaseSetRepo.Get(ctx, req.ID)
	if err != nil {
		return caseSetErr(err)
	}
	if err := svcCtx.CaseSetRepo.Move(ctx, req.ID, req.TargetModuleID, operator, req.BaseVersion); err != nil {
		if cerr := caseSetErr(err); cerr.Code == "CASE_NAME_DUPLICATE" {
			cerr.Extra = map[string]any{"suggested_name": caseSuggestName(ctx, svcCtx, req.TargetModuleID, row.Name)}
			return cerr
		} else {
			return cerr
		}
	}
	return nil
}

// CaseSetArchive / Unarchive 归档与恢复归档。
func CaseSetArchive(ctx context.Context, svcCtx *svc.ServiceContext, id string, archive bool) *CaseError {
	operator, cerr := caseOperator(ctx)
	if cerr != nil {
		return cerr
	}
	row, err := svcCtx.CaseSetRepo.Get(ctx, id)
	if err != nil {
		return caseSetErr(err)
	}
	if !caseObjectManageAllowed(ctx, svcCtx, row.CreatedBy, row.SpaceID) && strOrEmpty(row.OwnerID) != operator {
		return casePermissionDenied("仅创建人、负责人、空间 Owner 或系统管理员可执行")
	}
	if archive {
		if row.Status == "ARCHIVED" {
			return caseStateInvalid("集合已归档", row.Status)
		}
		// 归档前置：无进行中评审（§5.3）。以实际 OPEN 评审行为准，避免依赖可能滞后的物化状态。
		var openCount int64
		if err := svcCtx.DefaultDB.WithContext(ctx).Model(&repo.CaseReviewRow{}).
			Where("set_id = ? and status = 'OPEN'", id).Count(&openCount).Error; err != nil {
			return caseSetErr(err)
		}
		if openCount > 0 {
			return caseStateInvalid("集合有进行中的评审，不可归档", "IN_REVIEW")
		}
		return caseSetErr(svcCtx.CaseSetRepo.SetStatus(ctx, id, "ARCHIVED", operator))
	}
	if row.Status != "ARCHIVED" {
		return caseStateInvalid("集合未归档", row.Status)
	}
	target := "ACTIVE"
	if row.HeadVersion == 0 {
		target = "DRAFT"
	}
	return caseSetErr(svcCtx.CaseSetRepo.SetStatus(ctx, id, target, operator))
}

// CaseSetDelete 软删（回收站 90 天）。
func CaseSetDelete(ctx context.Context, svcCtx *svc.ServiceContext, id string) *CaseError {
	operator, cerr := caseOperator(ctx)
	if cerr != nil {
		return cerr
	}
	row, err := svcCtx.CaseSetRepo.Get(ctx, id)
	if err != nil {
		return caseSetErr(err)
	}
	if !caseObjectManageAllowed(ctx, svcCtx, row.CreatedBy, row.SpaceID) && strOrEmpty(row.OwnerID) != operator {
		return casePermissionDenied("仅创建人、负责人、空间 Owner 或系统管理员可删除")
	}
	if row.BlockingOp != nil {
		return caseSetErr(repo.ErrCaseSetBlocked)
	}
	// 删除集合时撤回其进行中的评审（TC_M01_038：否则恢复后评审仍 OPEN、面板进行中）。
	return caseSetErr(svcCtx.DefaultDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`update case_reviews set status = 'WITHDRAWN', updated_at = now()
			where set_id = ? and status = 'OPEN'`, id).Error; err != nil {
			return err
		}
		now := time.Now()
		res := tx.Model(&repo.CaseSetRow{}).Where("id = ? and deleted_at is null", id).
			Updates(map[string]any{"deleted_at": now, "updated_by": repo.NilIfEmpty(operator), "updated_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return repo.ErrCaseSetNotFound
		}
		return nil
	}))
}

// CaseSetRestore 从回收站恢复（同名冲突带建议名）。
func CaseSetRestore(ctx context.Context, svcCtx *svc.ServiceContext, id string) *CaseError {
	operator, cerr := caseOperator(ctx)
	if cerr != nil {
		return cerr
	}
	row, err := svcCtx.CaseSetRepo.GetIncludingDeleted(ctx, id)
	if err != nil {
		return caseSetErr(err)
	}
	if row.DeletedAt == nil {
		return caseStateInvalid("集合不在回收站", row.Status)
	}
	if !caseObjectManageAllowed(ctx, svcCtx, row.CreatedBy, row.SpaceID) && strOrEmpty(row.OwnerID) != operator {
		return casePermissionDenied("仅创建人、负责人、空间 Owner 或系统管理员可恢复")
	}
	// 原模块已删时集合会恢复成「挂在不可见模块下、任何模块都看不到」（TC_M04_005）。
	// 恢复前若原模块已失效：优先挂到最近的存活上级模块，全链皆删才落系统「未分类」。
	// 软删态下 UpdateMeta 的 deleted_at 守卫拦截改模块，故在恢复语句里一并完成。
	targetModule := ""
	if _, merr := svcCtx.CaseModuleRepo.Get(ctx, row.ModuleID); errors.Is(merr, repo.ErrCaseModuleNotFound) {
		ancestor, aerr := svcCtx.CaseModuleRepo.NearestLivingAncestor(ctx, row.ModuleID)
		if aerr != nil {
			return caseModuleErr(aerr)
		}
		if ancestor != "" {
			targetModule = ancestor
		} else {
			fallback, ferr := svcCtx.CaseModuleRepo.EnsureSystemDefault(ctx, row.SpaceID, row.BusinessID, row.CatalogType, operator)
			if ferr != nil {
				return caseModuleErr(ferr)
			}
			targetModule = fallback.ID
		}
	}
	if err := svcCtx.CaseSetRepo.RestoreToModule(ctx, id, operator, targetModule); err != nil {
		if cerr := caseSetErr(err); cerr.Code == "CASE_NAME_DUPLICATE" {
			cerr.Extra = map[string]any{"suggested_name": caseSuggestName(ctx, svcCtx, row.ModuleID, row.Name)}
			return cerr
		} else {
			return cerr
		}
	}
	return nil
}

// CaseSetLinkRequirement 关联/解除关联需求（REQUIREMENT 集合）。
func CaseSetLinkRequirement(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseSetLinkRequirementReq) *CaseError {
	operator, cerr := caseOperator(ctx)
	if cerr != nil {
		return cerr
	}
	row, err := svcCtx.CaseSetRepo.Get(ctx, req.ID)
	if err != nil {
		return caseSetErr(err)
	}
	if row.CatalogType != "REQUIREMENT" {
		return caseStateInvalid("基线集合不关联需求", row.CatalogType)
	}
	rid := strings.TrimSpace(req.RequirementID)
	if rid == "" {
		return caseInvalidParam("requirement_id 必填", "需求用例集必须保持关联（解除请改为关联新需求）")
	}
	return caseSetErr(svcCtx.CaseSetRepo.UpdateMeta(ctx, req.ID,
		map[string]any{"requirement_id": rid, "updated_by": operator}, req.BaseVersion))
}

// CaseSetUnblock 平台管理员清除互斥占用（#91；记结构日志审计）。
func CaseSetUnblock(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseSetUnblockReq) *CaseError {
	operator, cerr := caseOperator(ctx)
	if cerr != nil {
		return cerr
	}
	if !caseIsSystemAdmin(ctx) {
		return caseNotFound() // 非管理员隐藏运维口（§18 口径）
	}
	row, err := svcCtx.CaseSetRepo.Get(ctx, req.ID)
	if err != nil {
		return caseSetErr(err)
	}
	if row.BlockingOp == nil {
		return caseStateInvalid("集合未被互斥操作占用", "NONE")
	}
	return caseSetErr(svcCtx.DefaultDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`update case_sets set blocking_op = null, blocking_since = null, blocking_task_id = null,
			updated_by = ?, updated_at = now() where id = ?`, operator, req.ID).Error; err != nil {
			return err
		}
		ops := fmt.Sprintf(`[{"op":"UNBLOCK","was":%q,"task_id":%q,"reason":%q}]`,
			strOrEmpty(row.BlockingOp), strOrEmpty(row.BlockingTaskID), req.Reason)
		return tx.Exec(`insert into case_set_structure_log (set_id, commit_seq, ops, actor)
			values (?, ?, ?::jsonb, ?)`, req.ID, row.CommitSeq, ops, operator).Error
	}))
}

// CaseSetVersions 已发布版本列表。
func CaseSetVersions(ctx context.Context, svcCtx *svc.ServiceContext, id string) (*types.CaseSetVersionsResp, *CaseError) {
	set, cerr := CaseSetGet(ctx, svcCtx, id)
	if cerr != nil {
		return nil, cerr
	}
	if set.MarkdownVersion > 0 {
		return caseMarkdownVersions(ctx, svcCtx, set.ID)
	}
	var rows []repo.CaseSetVersionRow
	if err := svcCtx.DefaultDB.WithContext(ctx).
		Where("set_id = ?", id).Order("version desc").Limit(100).Find(&rows).Error; err != nil {
		return nil, caseSetErr(err)
	}
	resp := &types.CaseSetVersionsResp{Versions: make([]types.CaseSetVersionItem, 0, len(rows))}
	for _, row := range rows {
		resp.Versions = append(resp.Versions, types.CaseSetVersionItem{
			Version: row.Version, CreatedBy: strOrEmpty(row.CreatedBy),
			CreatedAt: row.CreatedAt.Format(time.RFC3339),
		})
	}
	return resp, nil
}

// CaseSetChanges 自某 commit_seq 起的增量（≤500 条/次）。
func CaseSetChanges(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseChangesReq) (*types.CaseChangesResp, *CaseError) {
	set, cerr := CaseSetGet(ctx, svcCtx, req.ID)
	if cerr != nil {
		return nil, cerr
	}
	commits, touched, err := svcCtx.CaseRepo.ListCommitsSince(ctx, req.ID, req.SinceCommitSeq, req.Limit)
	if err != nil {
		return nil, caseSetErr(err)
	}
	resp := &types.CaseChangesResp{HeadSeq: set.CommitSeq}
	for _, c := range commits {
		resp.Commits = append(resp.Commits, types.CaseChangeCommit{
			CommitSeq: c.CommitSeq, Source: c.Source, Actor: strOrEmpty(c.Actor),
			TouchedCount: c.TouchedCount, CaseIDs: touched[c.CommitSeq],
			CreatedAt: c.CreatedAt.Format(time.RFC3339),
		})
	}
	if len(commits) > 0 {
		resp.HasMore = commits[len(commits)-1].CommitSeq < set.CommitSeq
	}
	return resp, nil
}

// CaseRecycleList 回收站（90 天内软删对象）。
func CaseRecycleList(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseRecycleReq) (*types.CaseRecycleResp, *CaseError) {
	kind := strings.ToLower(strings.TrimSpace(req.Type))
	if kind == "" {
		kind = "set"
	}
	if kind != "set" && kind != "case" {
		return nil, caseInvalidParam("type 非法", "", "set", "case")
	}
	resp := &types.CaseRecycleResp{Items: []types.CaseRecycleItem{}}
	if kind == "set" {
		rows, err := svcCtx.CaseSetRepo.ListRecycle(ctx, req.SpaceID, 200)
		if err != nil {
			return nil, caseSetErr(err)
		}
		for _, row := range rows {
			resp.Items = append(resp.Items, types.CaseRecycleItem{
				ID: row.ID, Type: "set", Name: row.Name, BusinessID: row.BusinessID,
				DeletedAt: row.DeletedAt.Format(time.RFC3339), DeletedBy: strOrEmpty(row.UpdatedBy),
			})
		}
		caseEnrichRecycleDeleter(ctx, svcCtx, resp.Items)
		return resp, nil
	}
	// case 维度：软删 90 天内、集合仍可见。
	var rows []struct {
		repo.CaseRow
		SetBusinessID string `gorm:"column:set_business_id"`
	}
	q := repo.ScopeAuthorizedBusiness(ctx,
		svcCtx.DefaultDB.WithContext(ctx).Table("cases").
			Select("cases.*, case_sets.business_id as set_business_id").
			Joins("join case_sets on case_sets.id = cases.set_id and case_sets.deleted_at is null")).
		Where("cases.deleted_at is not null and cases.deleted_at > ?", time.Now().AddDate(0, 0, -90)).
		Order("cases.deleted_at desc").Limit(500)
	if req.SpaceID != "" {
		q = q.Where("case_sets.space_id = ?", req.SpaceID)
	}
	if err := q.Scan(&rows).Error; err != nil {
		return nil, caseSetErr(err)
	}
	for _, row := range rows {
		resp.Items = append(resp.Items, types.CaseRecycleItem{
			ID: row.ID, Type: "case", Name: row.Title, SetID: row.SetID, BusinessID: row.SetBusinessID,
			DeletedAt: row.DeletedAt.Format(time.RFC3339), DeletedBy: strOrEmpty(row.UpdatedBy),
		})
	}
	caseEnrichRecycleDeleter(ctx, svcCtx, resp.Items)
	return resp, nil
}

// caseEnrichSetDisplay 批量补全集合列表的展示字段（需求编号/标题、业务线名、负责人姓名），
// 一次性批查避免 N+1；查不到的留空（前端回退显示 id）。TC_M01_023/025/M04_001。
func caseEnrichSetDisplay(ctx context.Context, svcCtx *svc.ServiceContext, items []types.CaseSetItem) {
	if len(items) == 0 {
		return
	}
	reqIDs, bizIDs, userIDs := map[string]struct{}{}, map[string]struct{}{}, map[string]struct{}{}
	for _, it := range items {
		if it.RequirementID != "" {
			reqIDs[it.RequirementID] = struct{}{}
		}
		if it.BusinessID != "" {
			bizIDs[it.BusinessID] = struct{}{}
		}
		if it.OwnerID != "" {
			userIDs[it.OwnerID] = struct{}{}
		}
	}
	db := svcCtx.DefaultDB.WithContext(ctx)
	reqNo, reqTitle := map[string]string{}, map[string]string{}
	if ids := keysOf(reqIDs); len(ids) > 0 {
		var rows []struct {
			ID            string `gorm:"column:id"`
			RequirementNo string `gorm:"column:requirement_no"`
			Title         string `gorm:"column:title"`
		}
		if err := db.Raw(`select id::text, requirement_no, title from requirements where id in ?`, ids).Scan(&rows).Error; err == nil {
			for _, r := range rows {
				reqNo[r.ID], reqTitle[r.ID] = r.RequirementNo, r.Title
			}
		}
	}
	bizName := map[string]string{}
	if ids := keysOf(bizIDs); len(ids) > 0 {
		var rows []struct {
			ID   string `gorm:"column:id"`
			Name string `gorm:"column:name"`
		}
		if err := db.Raw(`select id::text, name from business where id in ?`, ids).Scan(&rows).Error; err == nil {
			for _, r := range rows {
				bizName[r.ID] = r.Name
			}
		}
	}
	userName := map[string]string{}
	if ids := keysOf(userIDs); len(ids) > 0 {
		var rows []struct {
			ID       string `gorm:"column:id"`
			Username string `gorm:"column:username"`
		}
		if err := db.Raw(`select id::text, username from users where id in ?`, ids).Scan(&rows).Error; err == nil {
			for _, r := range rows {
				userName[r.ID] = r.Username
			}
		}
	}
	// 总用例数（含草稿/废弃，与脑图节点数一致）：按集合批量 group by。
	totalByset := map[string]int{}
	setIDs := make([]string, 0, len(items))
	for _, it := range items {
		setIDs = append(setIDs, it.ID)
	}
	if len(setIDs) > 0 {
		var rows []struct {
			SetID string `gorm:"column:set_id"`
			Cnt   int    `gorm:"column:cnt"`
		}
		if err := db.Raw(`select set_id::text, count(*) as cnt from cases
			where set_id in ? and deleted_at is null group by set_id`, setIDs).Scan(&rows).Error; err == nil {
			for _, r := range rows {
				totalByset[r.SetID] = r.Cnt
			}
		}
	}
	for i := range items {
		items[i].RequirementNo = reqNo[items[i].RequirementID]
		items[i].RequirementTitle = reqTitle[items[i].RequirementID]
		items[i].BusinessName = bizName[items[i].BusinessID]
		items[i].OwnerName = userName[items[i].OwnerID]
		items[i].TotalCaseCount = totalByset[items[i].ID]
		if items[i].MarkdownVersion > 0 { // md 集合无 cases 行：用例数即推送时解析数
			items[i].TotalCaseCount = items[i].ActiveCaseCount
		}
	}
}

// keysOf 复用 lark_doc_subscribe.go 的同名实现（master 合并后两处重名，保留排序版）。

// caseEnrichRecycleDeleter 把回收站「删除人」从用户 id 批量换成姓名（TC_M04_001）。
func caseEnrichRecycleDeleter(ctx context.Context, svcCtx *svc.ServiceContext, items []types.CaseRecycleItem) {
	ids := map[string]struct{}{}
	for _, it := range items {
		if it.DeletedBy != "" {
			ids[it.DeletedBy] = struct{}{}
		}
	}
	list := keysOf(ids)
	if len(list) == 0 {
		return
	}
	name := map[string]string{}
	var rows []struct {
		ID       string `gorm:"column:id"`
		Username string `gorm:"column:username"`
	}
	if err := svcCtx.DefaultDB.WithContext(ctx).Raw(`select id::text, username from users where id in ?`, list).Scan(&rows).Error; err == nil {
		for _, r := range rows {
			name[r.ID] = r.Username
		}
	}
	for i := range items {
		if n := name[items[i].DeletedBy]; n != "" {
			items[i].DeletedBy = n
		}
	}
}
