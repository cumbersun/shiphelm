package logic

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"
)

var (
	// ErrKBIDRequired 路径缺少 :id
	ErrKBIDRequired = errors.New("knowledge base id is required")
	// ErrKBNotFound 解析不到所属 project 或 KB 已删
	ErrKBNotFound = errors.New("knowledge base not found")
	// ErrKBPermissionBusinessRequired 请求体里没有合法的 businessIds
	ErrKBPermissionBusinessRequired = errors.New("businessIds is required")
	// ErrKBPermissionAccessDenied 调用者对所属 project 空间无访问权限
	ErrKBPermissionAccessDenied = errors.New("no access to this knowledge base")
)

// GrantKnowledgeBaseBusinessLines 设置 KB 的完整期望 BUSINESS grant 集合。
// server 端做 diff：缺的加、多的软删。idempotent：相同集合再调为 no-op。
//
// 鉴权：路径 :id 反查所属 project → 检查调用者 space scope → 校验每个业务线可选 + 已授权。
// 与 PATCH /api/projects/:id 的业务线校验一致（validateBusinessIDsSelectable + Authorized）。
func (l *LifecycleAPILogic) GrantKnowledgeBaseBusinessLines(
	knowledgeBaseID string,
	req *types.GrantKnowledgeBaseBusinessLinesReq,
) (*types.GrantKnowledgeBaseBusinessLinesRespData, error) {
	knowledgeBaseID = strings.TrimSpace(knowledgeBaseID)
	if knowledgeBaseID == "" {
		return nil, ErrKBIDRequired
	}
	if req == nil {
		return nil, ErrKBPermissionBusinessRequired
	}
	desired := dedupeStrings(req.BusinessIDs)
	if len(desired) == 0 {
		return nil, ErrKBPermissionBusinessRequired
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.KnowledgeBaseRepo == nil || l.svcCtx.KnowledgeBasePermissionRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}

	// 1) KB → project 反查
	projectID, err := l.svcCtx.KnowledgeBaseRepo.GetProjectIDByKnowledgeBaseID(l.ctx, knowledgeBaseID)
	if err != nil {
		return nil, fmt.Errorf("resolve kb project: %w", err)
	}
	if strings.TrimSpace(projectID) == "" {
		return nil, ErrKBNotFound
	}

	// 2) 项目级访问：project 必须存在，且调用者空间 scope 必须包含该项目所在 space。
	if err := l.requireProjectSpaceAccess(l.ctx, projectID); err != nil {
		return nil, err
	}

	// 3) 校验业务线：可选项 + 权限范围
	if err := l.validateBusinessIDsSelectable(desired); err != nil {
		return nil, err
	}
	if err := l.validateBusinessIDsAuthorized(desired); err != nil {
		return nil, err
	}

	// 4) 读 current active BUSINESS grants，做 diff
	current, err := l.svcCtx.KnowledgeBasePermissionRepo.ListGrantedBusinessIDs(l.ctx, knowledgeBaseID)
	if err != nil {
		return nil, fmt.Errorf("list granted business ids: %w", err)
	}
	added, removed := diffStringSets(current, desired)

	actor := strings.TrimSpace(l.resolveActorUserID(""))

	// 5) 顺序：先 grant 后 revoke（与 PATCH 路径语义一致；新业务先获得权限）
	for _, businessID := range added {
		if err := l.svcCtx.KnowledgeBasePermissionRepo.GrantWriters(l.ctx,
			repo.GrantKnowledgeBaseWriterInput{
				KnowledgeBaseID: knowledgeBaseID,
				BusinessID:      businessID,
				GrantedBy:       actor,
			}); err != nil {
			return nil, fmt.Errorf("grant KB business %s: %w", businessID, err)
		}
	}
	for _, businessID := range removed {
		if _, err := l.svcCtx.KnowledgeBasePermissionRepo.RevokeBusinessGrant(l.ctx,
			repo.RevokeKnowledgeBaseBusinessGrantInput{
				KnowledgeBaseID: knowledgeBaseID,
				BusinessID:      businessID,
				RevokedBy:       actor,
			}); err != nil {
			return nil, fmt.Errorf("revoke KB business %s: %w", businessID, err)
		}
	}

	return &types.GrantKnowledgeBaseBusinessLinesRespData{
		GrantedCount: len(added),
		RevokedCount: len(removed),
		ActiveCount:  len(desired),
	}, nil
}

// requireProjectSpaceAccess 校验调用者对 project 所在空间有访问权。
// 实现：ProjectRepo.Get 校验项目存在；从 ctxkey.GetListScope 读出 authorized_space_ids；
// 当 scope 含 space IDs（hasScope=true）时，project.SpaceID 必须在 scope.SpaceIDs 内，
// 否则 403 ErrKBPermissionAccessDenied。scope 未注入时（hasScope=false）放行，
// 与 PATCH /api/projects/:id 的现有行为一致。
func (l *LifecycleAPILogic) requireProjectSpaceAccess(ctx context.Context, projectID string) error {
	if l.svcCtx == nil || l.svcCtx.ProjectRepo == nil {
		return fmt.Errorf("database not configured")
	}
	project, err := l.svcCtx.ProjectRepo.Get(ctx, strings.TrimSpace(projectID))
	if err != nil {
		return ErrKBNotFound
	}
	scope, hasScope := ctxkey.GetListScope(ctx)
	if !hasScope || len(scope.SpaceIDs) == 0 {
		return nil
	}
	for _, sid := range scope.SpaceIDs {
		if strings.TrimSpace(sid) == strings.TrimSpace(project.SpaceID) {
			return nil
		}
	}
	return ErrKBPermissionAccessDenied
}

// diffStringSets 返回 (added, removed) — added 是在 desired 但不在 current 的；removed 反之。
// 输入已经过 dedupe 和 trim（空串已剔除）。
func diffStringSets(current, desired []string) (added, removed []string) {
	currentSet := make(map[string]struct{}, len(current))
	for _, id := range current {
		currentSet[id] = struct{}{}
	}
	desiredSet := make(map[string]struct{}, len(desired))
	for _, id := range desired {
		desiredSet[id] = struct{}{}
	}
	for id := range desiredSet {
		if _, ok := currentSet[id]; !ok {
			added = append(added, id)
		}
	}
	for id := range currentSet {
		if _, ok := desiredSet[id]; !ok {
			removed = append(removed, id)
		}
	}
	return added, removed
}
