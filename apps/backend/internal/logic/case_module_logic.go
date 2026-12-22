package logic

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"gorm.io/gorm"
)

// 用例模块树 logic（§4.0-6/§5.1）：树按（空间×业务线×目录类型）组织，层级 ≤5。

func caseCatalogOrDefault(catalog string) (string, *CaseError) {
	c := strings.ToUpper(strings.TrimSpace(catalog))
	if c == "" {
		return "REQUIREMENT", nil
	}
	if c != "REQUIREMENT" && c != "BASELINE" {
		return "", caseInvalidParam("catalog_type 非法", "资产分类仅支持两种", "REQUIREMENT", "BASELINE")
	}
	return c, nil
}

func caseModuleErr(err error) *CaseError {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, repo.ErrCaseModuleNotFound):
		return caseNotFound()
	case errors.Is(err, repo.ErrCaseModuleNameExists):
		return &CaseError{Status: http.StatusConflict, Code: "CASE_NAME_DUPLICATE", Message: "同级已存在同名模块"}
	case errors.Is(err, repo.ErrCaseModuleDepthExceeded):
		return &CaseError{Status: http.StatusConflict, Code: "CASE_MODULE_DEPTH_EXCEEDED",
			Message: "模块树层级超出上限", Hint: "模块树最多 5 级（2026-10-21 决议）"}
	case errors.Is(err, repo.ErrCaseModuleCycle):
		return &CaseError{Status: http.StatusConflict, Code: "CASE_MODULE_CYCLE", Message: "移动会形成环"}
	case errors.Is(err, repo.ErrCaseModuleSystem):
		return &CaseError{Status: http.StatusConflict, Code: "CASE_MODULE_SYSTEM",
			Message: "系统「未分类」模块不可删除"}
	case errors.Is(err, gorm.ErrRecordNotFound):
		return &CaseError{Status: http.StatusConflict, Code: "CASE_CONFLICT_VERSION",
			Message: "模块已被他人修改", Hint: "刷新后以最新 version 重试"}
	default:
		return &CaseError{Status: http.StatusInternalServerError, Code: "CASE_INTERNAL", Message: err.Error()}
	}
}

// CaseModuleList 模块树列表（space_id 必填；按授权业务线 ∩ 试点收敛）。
func CaseModuleList(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseModuleListReq) (*types.CaseModuleListResp, *CaseError) {
	if cerr := caseSpaceAccessible(ctx, svcCtx, req.SpaceID); cerr != nil {
		return nil, cerr
	}
	catalog, cerr := caseCatalogOrDefault(req.CatalogType)
	if cerr != nil {
		return nil, cerr
	}
	rows, err := svcCtx.CaseModuleRepo.List(ctx, req.SpaceID, catalog)
	if err != nil {
		return nil, caseModuleErr(err)
	}
	resp := &types.CaseModuleListResp{Modules: make([]types.CaseModuleNode, 0, len(rows))}
	for _, row := range rows {
		if req.BusinessID != "" && row.BusinessID != req.BusinessID {
			continue
		}
		node := types.CaseModuleNode{ID: row.ID, Name: row.Name, IsSystem: row.IsSystem,
			Version: row.Version, Business: row.BusinessID}
		if row.ParentID != nil {
			node.ParentID = *row.ParentID
		}
		resp.Modules = append(resp.Modules, node)
	}
	return resp, nil
}

// CaseModuleCreate 创建模块（创建类路由：目标业务线门禁）。
func CaseModuleCreate(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseModuleCreateReq) (*types.CaseModuleNode, *CaseError) {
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
		return nil, caseInvalidParam("模块名不能为空", "")
	}
	if cerr := caseNameTooLong(req.Name, caseModuleNameMaxRunes, "模块名"); cerr != nil {
		return nil, cerr
	}
	row := &repo.CaseModuleRow{
		SpaceID: req.SpaceID, BusinessID: req.BusinessID, CatalogType: catalog,
		ParentID: req.ParentID, Name: strings.TrimSpace(req.Name), SortKey: "n", Version: 1,
		CreatedBy: &operator, UpdatedBy: &operator,
	}
	if req.ParentID != nil {
		parent, err := svcCtx.CaseModuleRepo.Get(ctx, *req.ParentID)
		if err != nil {
			return nil, caseModuleErr(err)
		}
		if parent.BusinessID != req.BusinessID || parent.SpaceID != req.SpaceID || parent.CatalogType != catalog {
			return nil, caseInvalidParam("父模块与目标（空间×业务线×目录）不一致", "模块树按空间×业务线×目录类型独立组织")
		}
	}
	if err := svcCtx.CaseModuleRepo.Create(ctx, row); err != nil {
		return nil, caseModuleErr(err)
	}
	node := &types.CaseModuleNode{ID: row.ID, Name: row.Name, IsSystem: row.IsSystem, Version: row.Version, Business: row.BusinessID}
	if row.ParentID != nil {
		node.ParentID = *row.ParentID
	}
	return node, nil
}

// CaseModuleRename 改名（乐观锁）。
func CaseModuleRename(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseModulePatchReq) (*types.CaseModuleNode, *CaseError) {
	operator, cerr := caseOperator(ctx)
	if cerr != nil {
		return nil, cerr
	}
	if strings.TrimSpace(req.Name) == "" {
		return nil, caseInvalidParam("模块名不能为空", "")
	}
	if cerr := caseNameTooLong(req.Name, caseModuleNameMaxRunes, "模块名"); cerr != nil {
		return nil, cerr
	}
	if err := svcCtx.CaseModuleRepo.Rename(ctx, req.ID, strings.TrimSpace(req.Name), operator, req.BaseVersion); err != nil {
		return nil, caseModuleErr(err)
	}
	row, err := svcCtx.CaseModuleRepo.Get(ctx, req.ID)
	if err != nil {
		return nil, caseModuleErr(err)
	}
	node := &types.CaseModuleNode{ID: row.ID, Name: row.Name, IsSystem: row.IsSystem, Version: row.Version, Business: row.BusinessID}
	if row.ParentID != nil {
		node.ParentID = *row.ParentID
	}
	return node, nil
}

// CaseModuleMove 移动（环/深度检测）。
func CaseModuleMove(ctx context.Context, svcCtx *svc.ServiceContext, req *types.CaseModuleMoveReq) (*types.CaseModuleNode, *CaseError) {
	operator, cerr := caseOperator(ctx)
	if cerr != nil {
		return nil, cerr
	}
	if req.NewParentID != nil {
		cur, err := svcCtx.CaseModuleRepo.Get(ctx, req.ID)
		if err != nil {
			return nil, caseModuleErr(err)
		}
		parent, err := svcCtx.CaseModuleRepo.Get(ctx, *req.NewParentID)
		if err != nil {
			return nil, caseModuleErr(err)
		}
		if parent.BusinessID != cur.BusinessID || parent.SpaceID != cur.SpaceID || parent.CatalogType != cur.CatalogType {
			return nil, caseInvalidParam("目标父模块与当前模块不在同一棵树", "模块树按空间×业务线×目录类型独立组织")
		}
	}
	if err := svcCtx.CaseModuleRepo.Move(ctx, req.ID, req.NewParentID, operator, req.BaseVersion); err != nil {
		return nil, caseModuleErr(err)
	}
	row, err := svcCtx.CaseModuleRepo.Get(ctx, req.ID)
	if err != nil {
		return nil, caseModuleErr(err)
	}
	node := &types.CaseModuleNode{ID: row.ID, Name: row.Name, IsSystem: row.IsSystem, Version: row.Version, Business: row.BusinessID}
	if row.ParentID != nil {
		node.ParentID = *row.ParentID
	}
	return node, nil
}

// CaseModuleDeleteCheck 删除前置检查。
func CaseModuleDeleteCheck(ctx context.Context, svcCtx *svc.ServiceContext, id string) (*repo.CaseModuleConflicts, *CaseError) {
	if _, err := svcCtx.CaseModuleRepo.Get(ctx, id); err != nil {
		return nil, caseModuleErr(err)
	}
	out, err := svcCtx.CaseModuleRepo.DeleteCheck(ctx, id)
	if err != nil {
		return nil, caseModuleErr(err)
	}
	return out, nil
}

// CaseModuleDelete 删除（空模块才可删；系统模块拒绝）。
func CaseModuleDelete(ctx context.Context, svcCtx *svc.ServiceContext, id string) *CaseError {
	operator, cerr := caseOperator(ctx)
	if cerr != nil {
		return cerr
	}
	conflicts, cerr2 := CaseModuleDeleteCheck(ctx, svcCtx, id)
	if cerr2 != nil {
		return cerr2
	}
	if conflicts.ChildrenCount > 0 || conflicts.CaseSetCount > 0 {
		return &CaseError{Status: http.StatusConflict, Code: "CASE_MODULE_NOT_EMPTY",
			Message: "模块下仍有子模块或用例集", Hint: "先移走子模块与用例集再删除",
			Extra: map[string]any{"children_count": conflicts.ChildrenCount, "case_set_count": conflicts.CaseSetCount}}
	}
	return caseModuleErr(svcCtx.CaseModuleRepo.SoftDelete(ctx, id, operator))
}
