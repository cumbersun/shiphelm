package logic

import (
	"context"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"strings"
)

type BusinessModuleLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewBusinessModuleLogic(ctx context.Context, s *svc.ServiceContext) *BusinessModuleLogic {
	return &BusinessModuleLogic{ctx: ctx, svcCtx: s}
}
func (l *BusinessModuleLogic) allowed(b repo.BusinessRecord) bool {
	return IsSystemAdminFromCtx(l.ctx) || IsManagedSpaceFromCtx(l.ctx, b.SpaceID) || (IsOwnerFromCtx(l.ctx) && ownerHasBusiness(l.ctx, b.ID))
}
func ownerHasBusiness(ctx context.Context, id string) bool {
	m, _ := ctx.Value(ctxkey.PermissionDataKey).(map[string]interface{})
	for _, k := range []string{"owner_authorized_business_ids", "authorized_business_ids"} {
		if a, ok := m[k].([]string); ok {
			for _, v := range a {
				if v == id {
					return true
				}
			}
		}
	}
	return false
}
func moduleType(r repo.BusinessModule) types.BusinessModule {
	return types.BusinessModule{ID: r.ID.String(), SpaceID: r.SpaceID.String(), BusinessID: r.BusinessID.String(), Name: r.Name, Description: r.Description, Status: string(r.Status), Version: r.Version}
}
func (l *BusinessModuleLogic) List(bid string) (*types.BusinessModuleListResponse, error) {
	if l.svcCtx == nil || l.svcCtx.BusinessModuleRepo == nil {
		return nil, errors.New("database not configured")
	}
	b, e := l.svcCtx.BusinessRepo.Get(l.ctx, bid)
	if e != nil {
		return nil, e
	}
	if !l.allowed(b) {
		return nil, ErrPermBusinessConfigList
	}
	rows, e := l.svcCtx.BusinessModuleRepo.List(l.ctx, bid)
	if e != nil {
		return nil, e
	}
	out := &types.BusinessModuleListResponse{Items: make([]types.BusinessModule, 0, len(rows)), Total: len(rows)}
	for _, r := range rows {
		out.Items = append(out.Items, moduleType(r))
	}
	return out, nil
}
func (l *BusinessModuleLogic) Create(bid string, in *types.BusinessModuleCreateRequest) (types.BusinessModule, error) {
	if l.svcCtx == nil || l.svcCtx.BusinessModuleRepo == nil {
		return types.BusinessModule{}, errors.New("database not configured")
	}
	b, e := l.svcCtx.BusinessRepo.Get(l.ctx, bid)
	if e != nil {
		return types.BusinessModule{}, e
	}
	if err := requireBusinessStructureMaintainer(l.ctx); err != nil {
		return types.BusinessModule{}, err
	}
	if rows, e := l.svcCtx.BusinessRepo.ListChildrenByParentIDs(l.ctx, []string{bid}, ""); e != nil {
		return types.BusinessModule{}, e
	} else if len(rows) > 0 {
		return types.BusinessModule{}, repo.ErrBusinessModuleParentHasChildren
	}
	space := b.SpaceID
	row, e := l.svcCtx.BusinessModuleRepo.Create(l.ctx, repo.BusinessModuleInput{SpaceID: space, BusinessID: bid, Name: in.Name, Description: in.Description, Status: repo.BusinessModuleStatus(in.Status), UpdatedBy: userID(l.ctx)})
	return moduleType(row), e
}
func userID(ctx context.Context) string {
	if v, ok := ctx.Value(ctxkey.UserIDKey).(string); ok {
		return v
	}
	return ""
}
func (l *BusinessModuleLogic) Patch(id string, in *types.BusinessModulePatchRequest) (types.BusinessModule, error) {
	if err := requireBusinessStructureMaintainer(l.ctx); err != nil {
		return types.BusinessModule{}, err
	}
	if l.svcCtx == nil || l.svcCtx.BusinessModuleRepo == nil {
		return types.BusinessModule{}, errors.New("database not configured")
	}
	p := repo.BusinessModulePatch{BusinessID: in.BusinessID, Name: in.Name, Description: in.Description, UpdatedBy: userID(l.ctx)}
	if in.Status != nil {
		s := repo.BusinessModuleStatus(*in.Status)
		p.Status = &s
	}
	row, e := l.svcCtx.BusinessModuleRepo.Update(l.ctx, id, p)
	return moduleType(row), e
}
func (l *BusinessModuleLogic) Status(id string, s string) (types.BusinessModule, error) {
	if err := requireBusinessStructureMaintainer(l.ctx); err != nil {
		return types.BusinessModule{}, err
	}
	if l.svcCtx == nil || l.svcCtx.BusinessModuleRepo == nil {
		return types.BusinessModule{}, errors.New("database not configured")
	}
	st := repo.BusinessModuleStatus(s)
	row, e := l.svcCtx.BusinessModuleRepo.SetStatus(l.ctx, id, st, userID(l.ctx))
	return moduleType(row), e
}
func (l *BusinessModuleLogic) Delete(id string) (repo.BusinessModuleConflictCounts, error) {
	if err := requireBusinessStructureMaintainer(l.ctx); err != nil {
		return repo.BusinessModuleConflictCounts{}, err
	}
	if l.svcCtx == nil || l.svcCtx.BusinessModuleRepo == nil {
		return repo.BusinessModuleConflictCounts{}, errors.New("database not configured")
	}
	return l.svcCtx.BusinessModuleRepo.Delete(l.ctx, id, userID(l.ctx))
}

func (l *BusinessModuleLogic) CheckDelete(businessID, moduleID string) (repo.BusinessModuleConflictCounts, error) {
	if l.svcCtx == nil || l.svcCtx.BusinessModuleRepo == nil || l.svcCtx.BusinessRepo == nil {
		return repo.BusinessModuleConflictCounts{}, errors.New("database not configured")
	}
	if _, err := l.svcCtx.BusinessRepo.Get(l.ctx, businessID); err != nil {
		return repo.BusinessModuleConflictCounts{}, err
	}
	if err := requireBusinessStructureMaintainer(l.ctx); err != nil {
		return repo.BusinessModuleConflictCounts{}, err
	}
	return l.svcCtx.BusinessModuleRepo.CheckDelete(l.ctx, businessID, moduleID)
}

var _ = fmt.Sprintf

func init() { _ = strings.TrimSpace }
