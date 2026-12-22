package logic

import (
	"context"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

// 双向转化（§10-4）：COPY=独立副本（清空 approved 锚点，由 CREATE 天然满足）；
// MIGRATE=迁移归属（business/space/module 三字段一致更新，不生成 case_versions）。

type caseConvertPlan struct {
	source     *repo.CaseSetRow
	cases      []repo.CaseRow
	groups     []repo.CaseGroupRow
	tagsByCase map[string][]string
	// 字典映射
	mappings []types.CaseConvertMappingEntry
}

func caseConvertLoad(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseConvertPreviewReq) (*caseConvertPlan, *CaseError) {
	mode := strings.ToUpper(strings.TrimSpace(req.Target.Mode))
	if mode != "COPY" && mode != "MIGRATE" {
		return nil, caseInvalidParam("target.mode 非法", "", "COPY", "MIGRATE")
	}
	source, err := svcCtx.CaseSetRepo.Get(ctx, req.SourceSetID)
	if err != nil {
		return nil, caseSetErr(err)
	}
	if cerr := caseBusinessAccessible(ctx, svcCtx, source.BusinessID); cerr != nil {
		return nil, caseNotFound()
	}
	targetBusiness := strings.TrimSpace(req.Target.BusinessID)
	if targetBusiness == "" {
		targetBusiness = source.BusinessID
	}
	if cerr := caseBusinessAccessible(ctx, svcCtx, targetBusiness); cerr != nil {
		return nil, cerr // 双业务线操作：源与目标都 ∈ 白名单（§4.0-3）
	}
	cases, err := svcCtx.CaseRepo.ListBySet(ctx, req.SourceSetID)
	if err != nil {
		return nil, caseSetErr(err)
	}
	if len(req.CaseIDs) > 0 {
		pick := map[string]bool{}
		for _, id := range req.CaseIDs {
			pick[id] = true
		}
		filtered := cases[:0]
		for i := range cases {
			if pick[cases[i].ID] {
				filtered = append(filtered, cases[i])
			}
		}
		cases = filtered
	}
	groups, err := svcCtx.CaseRepo.ListGroups(ctx, req.SourceSetID)
	if err != nil {
		return nil, caseSetErr(err)
	}
	ids := make([]string, 0, len(cases))
	for i := range cases {
		ids = append(ids, cases[i].ID)
	}
	tags, err := loadCaseTagNames(svcCtx.DefaultDB.WithContext(ctx), ids)
	if err != nil {
		return nil, caseSetErr(err)
	}
	plan := &caseConvertPlan{source: source, cases: cases, groups: groups, tagsByCase: tags}

	// 字典映射：目标业务线标签与字段覆盖检查。
	targetTags := map[string]bool{}
	var tagRows []repo.CaseTagRow
	if err := svcCtx.DefaultDB.WithContext(ctx).
		Where("business_id = ? and deleted_at is null and status <> 'DISABLED'", targetBusiness).
		Find(&tagRows).Error; err != nil {
		return nil, caseSetErr(err)
	}
	for _, t := range tagRows {
		targetTags[strings.ToLower(t.Name)] = true
	}
	sourceDefs, err := loadCaseFieldDefs(ctx, svcCtx.DefaultDB, source.BusinessID)
	if err != nil {
		return nil, caseSetErr(err)
	}
	targetDefs, err := loadCaseFieldDefs(ctx, svcCtx.DefaultDB, targetBusiness)
	if err != nil {
		return nil, caseSetErr(err)
	}
	sourceType := map[string]string{}
	for _, d := range sourceDefs {
		sourceType[d.Key] = string(d.Type)
	}
	targetType := map[string]string{}
	for _, d := range targetDefs {
		if !d.Disabled {
			targetType[d.Key] = string(d.Type)
		}
	}
	seenTag := map[string]bool{}
	seenField := map[string]bool{}
	sameBusiness := targetBusiness == source.BusinessID
	for i := range cases {
		for _, tag := range tags[cases[i].ID] {
			key := strings.ToLower(tag)
			if seenTag[key] {
				continue
			}
			seenTag[key] = true
			status := "OK"
			if !sameBusiness && !targetTags[key] {
				status = "MISSING"
			}
			plan.mappings = append(plan.mappings, types.CaseConvertMappingEntry{Name: tag, Kind: "tag", Status: status})
		}
		cf, _ := rowCustomFields(&cases[i])
		for key := range cf {
			if seenField[key] {
				continue
			}
			seenField[key] = true
			status := "OK"
			if tt, ok := targetType[key]; !ok {
				if !sameBusiness {
					status = "MISSING"
				}
			} else if st, ok2 := sourceType[key]; ok2 && st != tt {
				status = "TYPE_MISMATCH"
			}
			plan.mappings = append(plan.mappings, types.CaseConvertMappingEntry{Name: key, Kind: "custom_field", Status: status})
		}
	}
	return plan, nil
}

// CaseConvertPreview 转化预览（数量/映射表/是否需双侧授权）。
func CaseConvertPreview(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseConvertPreviewReq) (*types.CaseConvertPreviewResp, *CaseError) {
	plan, cerr := caseConvertLoad(ctx, svcCtx, req)
	if cerr != nil {
		return nil, cerr
	}
	targetBusiness := strings.TrimSpace(req.Target.BusinessID)
	return &types.CaseConvertPreviewResp{
		CaseCount: len(plan.cases), GroupCount: len(plan.groups),
		Mappings:      plan.mappings,
		RequiresAdmin: targetBusiness != "" && targetBusiness != plan.source.BusinessID,
	}, nil
}

// CaseConvertCommit 执行转化。
func CaseConvertCommit(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseConvertCommitReq) (*types.CaseConvertCommitResp, *CaseError) {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return nil, cerr
	}
	previewReq := &types.CaseConvertPreviewReq{SourceSetID: req.SourceSetID, Target: req.Target, CaseIDs: req.CaseIDs}
	plan, cerr := caseConvertLoad(ctx, svcCtx, previewReq)
	if cerr != nil {
		return nil, cerr
	}
	mode := strings.ToUpper(strings.TrimSpace(req.Target.Mode))
	if mode == "MIGRATE" {
		return caseConvertMigrate(ctx, svcCtx, uid, plan, req)
	}
	return caseConvertCopy(ctx, svcCtx, uid, plan, req)
}

// caseConvertCopy 独立副本：新建集合 + CREATE 全量（锚点天然清空）。
func caseConvertCopy(ctx context.Context, svcCtx *svc.ServiceContext, uid string, plan *caseConvertPlan, req *types.CaseConvertCommitReq) (*types.CaseConvertCommitResp, *CaseError) {
	if len(plan.cases) == 0 {
		return nil, caseStateInvalid("没有可复制的用例", "EMPTY")
	}
	targetBusiness := strings.TrimSpace(req.Target.BusinessID)
	if targetBusiness == "" {
		targetBusiness = plan.source.BusinessID
	}
	targetSpace := strings.TrimSpace(req.Target.SpaceID)
	if targetSpace == "" {
		targetSpace = plan.source.SpaceID
	}
	catalog, cerr := caseCatalogOrDefault(req.Target.CatalogType)
	if cerr != nil {
		return nil, cerr
	}
	setName := strings.TrimSpace(req.Target.SetName)
	if setName == "" {
		setName = plan.source.Name + "-副本"
	}
	createReq := &types.CaseSetCreateReq{
		SpaceID: targetSpace, BusinessID: targetBusiness, CatalogType: catalog,
		ModuleID: strings.TrimSpace(req.Target.TargetModuleID), Name: setName, OwnerID: uid,
	}
	if catalog == "REQUIREMENT" {
		createReq.RequirementID = strOrEmpty(plan.source.RequirementID)
	}
	newSet, cerr := CaseSetCreate(ctx, svcCtx, createReq)
	if cerr != nil {
		return nil, cerr
	}

	// 分组树：源分组 → 临时 id，依赖闭包一次创建。
	tempOf := map[string]string{}
	var newGroups []CommitNewGroup
	for _, g := range plan.groups {
		tempOf[g.ID] = "tmp-" + g.ID
	}
	for _, g := range plan.groups {
		var parent *string
		if g.ParentID != nil {
			if t, ok := tempOf[*g.ParentID]; ok {
				parent = &t
			}
		}
		temp := tempOf[g.ID]
		newGroups = append(newGroups, CommitNewGroup{TempID: temp, Name: g.Name, ParentID: parent})
	}

	dropped := map[string]bool{}
	var droppedList []string
	for _, m := range plan.mappings {
		decision := strings.ToUpper(req.MappingDecisions[m.Name])
		if m.Status == "TYPE_MISMATCH" || (m.Status == "MISSING" && decision != "NEW") {
			key := m.Kind + ":" + m.Name
			if !dropped[key] {
				dropped[key] = true
				droppedList = append(droppedList, m.Name)
			}
		}
	}

	var ops []CaseWriteOp
	for i := range plan.cases {
		row := &plan.cases[i]
		data, err := rowToCaseData(row)
		if err != nil {
			return nil, caseSetErr(err)
		}
		var keptTags []string
		for _, tag := range plan.tagsByCase[row.ID] {
			if !dropped["tag:"+tag] {
				keptTags = append(keptTags, tag)
			}
		}
		data.Tags = keptTags
		for key := range data.CustomFields {
			if dropped["custom_field:"+key] {
				delete(data.CustomFields, key)
			}
		}
		var group *string
		if row.GroupID != nil {
			if t, ok := tempOf[*row.GroupID]; ok {
				group = &t
			}
		}
		ops = append(ops, CaseWriteOp{Op: CaseOpCreate, GroupID: group, Data: data,
			ExternalSource: "convert:" + plan.source.ID, ExternalID: row.ID})
	}
	defs, err := loadCaseFieldDefs(ctx, svcCtx.DefaultDB, targetBusiness)
	if err != nil {
		return nil, caseSetErr(err)
	}
	eng := newCaseEngine(svcCtx)
	result, err := eng.Commit(ctx, CommitInput{
		SetID: newSet.ID, Source: "CONVERT", Actor: &uid,
		Reason: "转化自集合 " + plan.source.Name, NewGroups: newGroups, Ops: ops, FieldDefs: defs,
		BusinessID: targetBusiness, UnknownTagPolicy: "AUTO_CREATE", // 用户已在映射表确认 NEW/DROP
	})
	if err != nil {
		return nil, caseCommitErr(err)
	}
	return &types.CaseConvertCommitResp{TargetSetID: newSet.ID, Created: len(result.Created), Dropped: droppedList}, nil
}

// caseConvertMigrate 迁移归属（三字段一致更新；评审中禁迁移；字典必须覆盖）。
func caseConvertMigrate(ctx context.Context, svcCtx *svc.ServiceContext, uid string, plan *caseConvertPlan, req *types.CaseConvertCommitReq) (*types.CaseConvertCommitResp, *CaseError) {
	source := plan.source
	if source.EffectiveReviewStatus == "IN_REVIEW" {
		return nil, caseStateInvalid("评审进行中禁止迁移归属", source.EffectiveReviewStatus)
	}
	if source.BlockingOp != nil {
		return nil, caseSetErr(repo.ErrCaseSetBlocked)
	}
	if !caseObjectManageAllowed(ctx, svcCtx, source.CreatedBy, source.SpaceID) {
		return nil, casePermissionDenied("迁移归属限业务线负责人（空间 Owner）或系统管理员")
	}
	moduleID := strings.TrimSpace(req.Target.TargetModuleID)
	if moduleID == "" {
		return nil, caseInvalidParam("target_module_id 必填", "迁移归属必须指定目标模块")
	}
	module, err := svcCtx.CaseModuleRepo.Get(ctx, moduleID)
	if err != nil {
		return nil, caseModuleErr(err)
	}
	targetBusiness := strings.TrimSpace(req.Target.BusinessID)
	if targetBusiness == "" {
		targetBusiness = module.BusinessID
	}
	if module.BusinessID != targetBusiness {
		return nil, caseSetErr(repo.ErrCaseSetModuleMismatch)
	}
	// 跨业务线：目标侧也需管理权（双侧授权）。
	if targetBusiness != source.BusinessID {
		if !caseIsSystemAdmin(ctx) {
			if ok, err := svcCtx.RoleAssignmentsModel.IsSpaceOwner(ctx, uid, module.SpaceID); err != nil || !ok {
				return nil, casePermissionDenied("跨业务线迁移需要目标空间 Owner 或系统管理员")
			}
		}
	}
	// 字典覆盖前置校验（标签 + 字段）。
	var uncovered []string
	for _, m := range plan.mappings {
		if m.Status != "OK" {
			uncovered = append(uncovered, m.Kind+":"+m.Name)
		}
	}
	if targetBusiness != source.BusinessID && len(uncovered) > 0 {
		return nil, &CaseError{Status: http.StatusConflict, Code: "CASE_TRANSFER_DICT_UNCOVERED",
			Message: "目标业务线字典未覆盖源集合的标签/字段", Hint: "先在目标业务线补齐字典或改用 COPY 副本",
			ValidValues: uncovered}
	}
	// 迁移归属 = 在目标目录生成副本（评审态清零、映射丢弃与 COPY 一致）后退役源集合，
	// 其用例随之迁入目标；原地改 module_id 既不换 catalog_type 也不清锚点，故改为副本+退役（v3）。
	resp, cerr := caseConvertCopy(ctx, svcCtx, uid, plan, req)
	if cerr != nil {
		return nil, cerr
	}
	if err := svcCtx.CaseSetRepo.SoftDelete(ctx, source.ID, uid); err != nil {
		return nil, caseSetErr(err)
	}
	return resp, nil
}
