package logic

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"gorm.io/gorm"
)

// 配置组（§7 CASE_CONFIG）：标签字典（含 #99 待审治理）、自定义字段定义、业务线设置。

func toCaseTagItem(row *repo.CaseTagRow) types.CaseTagItem {
	return types.CaseTagItem{
		ID: row.ID, BusinessID: row.BusinessID, Name: row.Name, Status: row.Status,
		MergedInto: strOrEmpty(row.MergedInto), Version: row.Version,
	}
}

// CaseTagList 标签列表（含 PENDING 待审）。
func CaseTagList(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseTagListReq) (*types.CaseTagListResp, *CaseError) {
	if cerr := caseBusinessAccessible(ctx, svcCtx, req.BusinessID); cerr != nil {
		return nil, cerr
	}
	q := svcCtx.DefaultDB.WithContext(ctx).
		Where("business_id = ? and deleted_at is null", req.BusinessID).Order("name")
	if req.Status != "" {
		q = q.Where("status = ?", strings.ToUpper(req.Status))
	}
	var rows []repo.CaseTagRow
	if err := q.Find(&rows).Error; err != nil {
		return nil, caseSetErr(err)
	}
	resp := &types.CaseTagListResp{Tags: make([]types.CaseTagItem, 0, len(rows))}
	for i := range rows {
		resp.Tags = append(resp.Tags, toCaseTagItem(&rows[i]))
	}
	return resp, nil
}

// CaseTagCreate 新建标签（直接 ACTIVE）。
func CaseTagCreate(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseTagCreateReq) (*types.CaseTagItem, *CaseError) {
	operator, cerr := caseOperator(ctx)
	if cerr != nil {
		return nil, cerr
	}
	if cerr := caseBusinessAccessible(ctx, svcCtx, req.BusinessID); cerr != nil {
		return nil, cerr
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, caseInvalidParam("标签名不能为空", "")
	}
	row := repo.CaseTagRow{BusinessID: req.BusinessID, Name: name, Status: "ACTIVE",
		Version: 1, CreatedBy: &operator, UpdatedBy: &operator}
	if err := svcCtx.DefaultDB.WithContext(ctx).Create(&row).Error; err != nil {
		if strings.Contains(err.Error(), "uq_case_tags_business_name") || strings.Contains(err.Error(), "duplicate key") {
			return nil, &CaseError{Status: http.StatusConflict, Code: "CASE_NAME_DUPLICATE", Message: "标签已存在（含待审/停用）"}
		}
		return nil, caseSetErr(err)
	}
	item := toCaseTagItem(&row)
	return &item, nil
}

func caseTagGet(ctx context.Context, svcCtx *svc.ServiceContext, id string) (*repo.CaseTagRow, *CaseError) {
	var row repo.CaseTagRow
	err := svcCtx.DefaultDB.WithContext(ctx).Where("id = ? and deleted_at is null", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, caseNotFound()
	}
	if err != nil {
		return nil, caseSetErr(err)
	}
	return &row, nil
}

// CaseTagPatch 改名（归一比较由唯一索引兜底）；回传更新后标签（含 version+1）。
func CaseTagPatch(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseTagPatchReq) (*types.CaseTagItem, *CaseError) {
	operator, cerr := caseOperator(ctx)
	if cerr != nil {
		return nil, cerr
	}
	if _, cerr := caseTagGet(ctx, svcCtx, req.ID); cerr != nil {
		return nil, cerr
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, caseInvalidParam("标签名不能为空", "")
	}
	res := svcCtx.DefaultDB.WithContext(ctx).Model(&repo.CaseTagRow{}).
		Where("id = ? and version = ? and deleted_at is null", req.ID, req.BaseVersion).
		Updates(map[string]any{"name": name, "updated_by": operator, "updated_at": time.Now(),
			"version": gorm.Expr("version + 1")})
	if res.Error != nil {
		if strings.Contains(res.Error.Error(), "duplicate key") {
			return nil, &CaseError{Status: http.StatusConflict, Code: "CASE_NAME_DUPLICATE", Message: "标签名已存在"}
		}
		return nil, caseSetErr(res.Error)
	}
	if res.RowsAffected == 0 {
		return nil, &CaseError{Status: http.StatusConflict, Code: "CASE_CONFLICT_VERSION", Message: "标签已被他人修改", Hint: "刷新后以最新 version 重试"}
	}
	row, cerr := caseTagGet(ctx, svcCtx, req.ID)
	if cerr != nil {
		return nil, cerr
	}
	item := toCaseTagItem(row)
	return &item, nil
}

// CaseTagDisable 停用标签（存量绑定保留，提交校验按停用键规则）。
func CaseTagDisable(ctx context.Context, svcCtx *svc.ServiceContext, id string) (*types.CaseTagItem, *CaseError) {
	operator, cerr := caseOperator(ctx)
	if cerr != nil {
		return nil, cerr
	}
	row, cerr := caseTagGet(ctx, svcCtx, id)
	if cerr != nil {
		return nil, cerr
	}
	if row.Status == "DISABLED" {
		return nil, caseStateInvalid("标签已停用", row.Status)
	}
	if err := svcCtx.DefaultDB.WithContext(ctx).Model(&repo.CaseTagRow{}).
		Where("id = ?", id).
		Updates(map[string]any{"status": "DISABLED", "updated_by": operator, "updated_at": time.Now(),
			"version": gorm.Expr("version + 1")}).Error; err != nil {
		return nil, caseSetErr(err)
	}
	fresh, cerr := caseTagGet(ctx, svcCtx, id)
	if cerr != nil {
		return nil, cerr
	}
	item := toCaseTagItem(fresh)
	return &item, nil
}

// caseTagMergeInto 合并标签：绑定迁移到目标，源标记 merged_into + DISABLED。
func caseTagMergeInto(ctx context.Context, svcCtx *svc.ServiceContext, operator, sourceID, targetID string) *CaseError {
	if sourceID == targetID {
		return caseInvalidParam("不能合并到自身", "")
	}
	source, cerr := caseTagGet(ctx, svcCtx, sourceID)
	if cerr != nil {
		return cerr
	}
	target, cerr := caseTagGet(ctx, svcCtx, targetID)
	if cerr != nil {
		return cerr
	}
	if source.BusinessID != target.BusinessID {
		return caseInvalidParam("跨业务线标签不可合并", "")
	}
	return caseSetErr(svcCtx.DefaultDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 迁移绑定（目标已有绑定时自然去重：先删冲突行）。
		if err := tx.Exec(`delete from case_tag_bindings b where b.tag_id = ?
			and exists (select 1 from case_tag_bindings t where t.case_id = b.case_id and t.tag_id = ?)`,
			sourceID, targetID).Error; err != nil {
			return err
		}
		if err := tx.Exec(`update case_tag_bindings set tag_id = ? where tag_id = ?`, targetID, sourceID).Error; err != nil {
			return err
		}
		return tx.Model(&repo.CaseTagRow{}).Where("id = ?", sourceID).
			Updates(map[string]any{"status": "DISABLED", "merged_into": targetID,
				"updated_by": operator, "updated_at": time.Now(), "version": gorm.Expr("version + 1")}).Error
	}))
}

// CaseTagMerge 人工合并入口。
func CaseTagMerge(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseTagMergeReq) *CaseError {
	operator, cerr := caseOperator(ctx)
	if cerr != nil {
		return cerr
	}
	return caseTagMergeInto(ctx, svcCtx, operator, req.ID, req.TargetID)
}

// CaseTagApprove 待审标签治理（#99）：APPROVE 转正 / MERGE 并入既有 / REJECT 保留并置 DISABLED。
func CaseTagApprove(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseTagApproveReq) *CaseError {
	operator, cerr := caseOperator(ctx)
	if cerr != nil {
		return cerr
	}
	row, cerr := caseTagGet(ctx, svcCtx, req.ID)
	if cerr != nil {
		return cerr
	}
	if row.Status != "PENDING" {
		return caseStateInvalid("仅待审标签可治理", row.Status)
	}
	switch strings.ToUpper(req.Action) {
	case "APPROVE":
		return caseSetErr(svcCtx.DefaultDB.WithContext(ctx).Model(&repo.CaseTagRow{}).
			Where("id = ?", req.ID).
			Updates(map[string]any{"status": "ACTIVE", "updated_by": operator, "updated_at": time.Now(),
				"version": gorm.Expr("version + 1")}).Error)
	case "MERGE":
		if strings.TrimSpace(req.TargetID) == "" {
			return caseInvalidParam("target_id 必填", "MERGE 动作需要目标标签")
		}
		return caseTagMergeInto(ctx, svcCtx, operator, req.ID, req.TargetID)
	case "REJECT":
		// 拒绝 = 保留标签并置 DISABLED（存量绑定保留），不删除，使其仍可在列表回读（v3）。
		return caseSetErr(svcCtx.DefaultDB.WithContext(ctx).Model(&repo.CaseTagRow{}).
			Where("id = ?", req.ID).
			Updates(map[string]any{"status": "DISABLED", "updated_by": operator,
				"updated_at": time.Now(), "version": gorm.Expr("version + 1")}).Error)
	default:
		return caseInvalidParam("action 非法", "", "APPROVE", "MERGE", "REJECT")
	}
}

// ===== 字段定义 =====

func toCaseFieldDefItem(row *repo.CaseFieldDefRow) types.CaseFieldDefItem {
	var options []string
	_ = json.Unmarshal(row.Options, &options)
	return types.CaseFieldDefItem{
		ID: row.ID, BusinessID: row.BusinessID, FieldKey: row.FieldKey, FieldType: row.FieldType,
		Required: row.Required, Options: options, DefaultValue: row.DefaultValue,
		Disabled: row.Disabled, FillGuide: row.FillGuide, Version: row.Version,
	}
}

// CaseFieldDefList 字段定义列表。
func CaseFieldDefList(ctx context.Context, svcCtx *svc.ServiceContext, businessID string) (*types.CaseFieldDefListResp, *CaseError) {
	if cerr := caseBusinessAccessible(ctx, svcCtx, businessID); cerr != nil {
		return nil, cerr
	}
	var rows []repo.CaseFieldDefRow
	if err := svcCtx.DefaultDB.WithContext(ctx).
		Where("business_id = ? and deleted_at is null", businessID).Order("field_key").Find(&rows).Error; err != nil {
		return nil, caseSetErr(err)
	}
	resp := &types.CaseFieldDefListResp{Fields: make([]types.CaseFieldDefItem, 0, len(rows))}
	for i := range rows {
		resp.Fields = append(resp.Fields, toCaseFieldDefItem(&rows[i]))
	}
	return resp, nil
}

var caseFieldTypes = []string{"text", "select", "multi", "date"}

// CaseFieldDefCreate 新增字段定义（改类型=新键启用旧键只读，§7：类型不可改）。
func CaseFieldDefCreate(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseFieldDefCreateReq) (*types.CaseFieldDefItem, *CaseError) {
	operator, cerr := caseOperator(ctx)
	if cerr != nil {
		return nil, cerr
	}
	if cerr := caseBusinessAccessible(ctx, svcCtx, req.BusinessID); cerr != nil {
		return nil, cerr
	}
	key := strings.TrimSpace(req.FieldKey)
	if key == "" {
		return nil, caseInvalidParam("field_key 不能为空", "")
	}
	typeOK := false
	for _, t := range caseFieldTypes {
		if req.FieldType == t {
			typeOK = true
			break
		}
	}
	if !typeOK {
		return nil, caseInvalidParam("field_type 非法", "", caseFieldTypes...)
	}
	if (req.FieldType == "select" || req.FieldType == "multi") && len(req.Options) == 0 {
		return nil, caseInvalidParam("枚举字段必须提供 options", "")
	}
	optionsJSON, _ := json.Marshal(req.Options)
	if req.Options == nil {
		optionsJSON = []byte(`[]`)
	}
	row := repo.CaseFieldDefRow{
		BusinessID: req.BusinessID, FieldKey: key, FieldType: req.FieldType,
		Required: req.Required, Options: optionsJSON, DefaultValue: req.DefaultValue,
		FillGuide: req.FillGuide, Version: 1, CreatedBy: &operator, UpdatedBy: &operator,
	}
	if err := svcCtx.DefaultDB.WithContext(ctx).Create(&row).Error; err != nil {
		if strings.Contains(err.Error(), "duplicate key") {
			return nil, &CaseError{Status: http.StatusConflict, Code: "CASE_NAME_DUPLICATE", Message: "字段键已存在"}
		}
		return nil, caseSetErr(err)
	}
	item := toCaseFieldDefItem(&row)
	return &item, nil
}

// CaseFieldDefPatch 修改字段定义（类型不可改；新增必填只约束新提交——引擎 Validate 带基准天然满足）。
func CaseFieldDefPatch(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseFieldDefPatchReq) (*types.CaseFieldDefItem, *CaseError) {
	operator, cerr := caseOperator(ctx)
	if cerr != nil {
		return nil, cerr
	}
	var row repo.CaseFieldDefRow
	err := svcCtx.DefaultDB.WithContext(ctx).Where("id = ? and deleted_at is null", req.ID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, caseNotFound()
	}
	if err != nil {
		return nil, caseSetErr(err)
	}
	fields := map[string]any{"updated_by": operator, "updated_at": time.Now(), "version": gorm.Expr("version + 1")}
	if req.Required != nil {
		fields["required"] = *req.Required
	}
	if len(req.Options) > 0 {
		raw, _ := json.Marshal(req.Options)
		fields["options"] = string(raw)
	}
	if req.DefaultValue != nil {
		fields["default_value"] = *req.DefaultValue
	}
	if req.Disabled != nil {
		fields["disabled"] = *req.Disabled
	}
	if req.FillGuide != nil {
		fields["fill_guide"] = *req.FillGuide
	}
	res := svcCtx.DefaultDB.WithContext(ctx).Model(&repo.CaseFieldDefRow{}).
		Where("id = ? and version = ? and deleted_at is null", req.ID, req.BaseVersion).Updates(fields)
	if res.Error != nil {
		return nil, caseSetErr(res.Error)
	}
	if res.RowsAffected == 0 {
		return nil, &CaseError{Status: http.StatusConflict, Code: "CASE_CONFLICT_VERSION", Message: "字段定义已被他人修改", Hint: "刷新后以最新 version 重试"}
	}
	var updated repo.CaseFieldDefRow
	if err := svcCtx.DefaultDB.WithContext(ctx).Where("id = ?", req.ID).First(&updated).Error; err != nil {
		return nil, caseSetErr(err)
	}
	item := toCaseFieldDefItem(&updated)
	return &item, nil
}

// CaseFieldDefDelete 删除=停用（§7：删除=停用不清值）。
func CaseFieldDefDelete(ctx context.Context, svcCtx *svc.ServiceContext, id string) *CaseError {
	operator, cerr := caseOperator(ctx)
	if cerr != nil {
		return cerr
	}
	res := svcCtx.DefaultDB.WithContext(ctx).Model(&repo.CaseFieldDefRow{}).
		Where("id = ? and deleted_at is null", id).
		Updates(map[string]any{"disabled": true, "updated_by": operator, "updated_at": time.Now(),
			"version": gorm.Expr("version + 1")})
	if res.Error != nil {
		return caseSetErr(res.Error)
	}
	if res.RowsAffected == 0 {
		return caseNotFound()
	}
	return nil
}

// ===== 业务线设置 =====

var caseTagPolicies = []string{"AUTO_CREATE", "REJECT", "PENDING_REVIEW"}

// CaseBusinessSettingsGet 读取（无行返回缺省 PENDING_REVIEW）。
func CaseBusinessSettingsGet(ctx context.Context, svcCtx *svc.ServiceContext, businessID string) (*types.CaseBusinessSettingsResp, *CaseError) {
	if cerr := caseBusinessAccessible(ctx, svcCtx, businessID); cerr != nil {
		return nil, cerr
	}
	return &types.CaseBusinessSettingsResp{
		BusinessID:       businessID,
		UnknownTagPolicy: loadCaseTagPolicy(ctx, svcCtx.DefaultDB, businessID),
	}, nil
}

// CaseBusinessSettingsPut 更新（upsert）。
func CaseBusinessSettingsPut(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseBusinessSettingsPutReq) *CaseError {
	operator, cerr := caseOperator(ctx)
	if cerr != nil {
		return cerr
	}
	if cerr := caseBusinessAccessible(ctx, svcCtx, req.BusinessID); cerr != nil {
		return cerr
	}
	policy := strings.ToUpper(strings.TrimSpace(req.UnknownTagPolicy))
	ok := false
	for _, p := range caseTagPolicies {
		if p == policy {
			ok = true
			break
		}
	}
	if !ok {
		return caseInvalidParam("unknown_tag_policy 非法", "未知标签处理策略", caseTagPolicies...)
	}
	return caseSetErr(svcCtx.DefaultDB.WithContext(ctx).Exec(`
		insert into case_business_settings (business_id, unknown_tag_policy, updated_by, updated_at)
		values (?, ?, ?, now())
		on conflict (business_id) do update set unknown_tag_policy = excluded.unknown_tag_policy,
			updated_by = excluded.updated_by, updated_at = now()`,
		req.BusinessID, policy, operator).Error)
}
