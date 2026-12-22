package logic

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
	"golang.org/x/sync/errgroup"
	"gorm.io/gorm"
)

const (
	spaceStatusActive   = "ACTIVE"
	spaceStatusInactive = "INACTIVE"

	// maxConcurrentSpaceAdminLookups 列表回表查询空间管理员时的最大并发，避免压满 DB 连接池。
	maxConcurrentSpaceAdminLookups = 16
)

func (l *LifecycleAPILogic) ListSpaces(q *types.LifecycleSpacesQuery) (*types.LifecycleSpacesResponse, error) {
	if l.svcCtx == nil || l.svcCtx.SpaceRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	if q == nil {
		q = &types.LifecycleSpacesQuery{}
	}

	status, err := normalizeSpaceStatus(q.Status, false)
	if err != nil {
		return nil, err
	}
	page := q.Page
	if page <= 0 {
		page = 1
	}
	pageSize := q.PageSize
	if pageSize <= 0 {
		pageSize = 1000
	}
	if pageSize > 1000 {
		pageSize = 1000
	}

	// 从 context 读取权限范围
	scope, hasScope := ctxkey.GetListScope(l.ctx)

	// 若范围存在但为空，直接返回空列表
	if hasScope && len(scope.SpaceIDs) == 0 {
		return &types.LifecycleSpacesResponse{
			List:     []types.LifecycleSpace{},
			Total:    0,
			Page:     page,
			PageSize: pageSize,
		}, nil
	}

	// 若范围存在且非空，下推 SQL
	filter := repo.SpaceListFilter{
		Status:   status,
		SpaceIDs: scope.SpaceIDs,
		Offset:   (page - 1) * pageSize,
		Limit:    pageSize,
	}
	rows, total, err := l.svcCtx.SpaceRepo.List(l.ctx, filter)
	if err != nil {
		return nil, mapSpaceRepoLogicError(err)
	}

	list := make([]types.LifecycleSpace, 0, len(rows))
	for _, row := range rows {
		list = append(list, l.lifecycleSpaceFromRecord(row))
	}

	userID := strings.TrimSpace(l.resolveActorUserID(""))
	if err := l.fillLifecycleSpacesSpaceAdminConcurrent(userID, list); err != nil {
		return nil, err
	}
	if err := l.fillLifecycleSpaceAdminsOnList(list); err != nil {
		return nil, err
	}

	return &types.LifecycleSpacesResponse{
		List:     list,
		Total:    total,
		Page:     page,
		PageSize: pageSize,
	}, nil
}

// fillLifecycleSpacesSpaceAdminConcurrent 对每个空间并发调用 IsSpaceAdmin，在 Wait 后将结果写回 list。
// userID 为空、list 为空、或 RoleAssignmentsModel 未配置时跳过（保持 false）。
func (l *LifecycleAPILogic) fillLifecycleSpacesSpaceAdminConcurrent(userID string, list []types.LifecycleSpace) error {
	if len(list) == 0 || userID == "" {
		return nil
	}
	if l.svcCtx == nil || l.svcCtx.RoleAssignmentsModel == nil {
		return nil
	}

	flags := make([]bool, len(list))
	sem := make(chan struct{}, maxConcurrentSpaceAdminLookups)
	eg, ctx := errgroup.WithContext(l.ctx)

	for i := range list {
		i := i
		spaceID := strings.TrimSpace(list[i].ID)
		eg.Go(func() error {
			if spaceID == "" {
				return nil
			}
			sem <- struct{}{}
			defer func() { <-sem }()

			ok, err := l.svcCtx.RoleAssignmentsModel.IsSpaceAdmin(ctx, userID, spaceID)
			if err != nil {
				logx.WithContext(ctx).Errorf("[space_list] IsSpaceAdmin 失败 userId=%s spaceId=%s err=%v", userID, spaceID, err)
				return fmt.Errorf("check space admin for space %s: %w", spaceID, err)
			}
			flags[i] = ok
			return nil
		})
	}

	if err := eg.Wait(); err != nil {
		return err
	}
	for i := range list {
		list[i].IsSpaceAdmin = flags[i]
	}
	return nil
}

func (l *LifecycleAPILogic) fillLifecycleSpaceAdminsOnList(list []types.LifecycleSpace) error {
	if len(list) == 0 || l.svcCtx == nil || l.svcCtx.UserGroupRepo == nil {
		return nil
	}
	ids := make([]string, 0, len(list))
	for _, sp := range list {
		if sid := strings.TrimSpace(sp.ID); sid != "" {
			ids = append(ids, sid)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	m, err := l.svcCtx.UserGroupRepo.ListSpaceAdminMembersBySpaceIDs(l.ctx, ids)
	if err != nil {
		logx.WithContext(l.ctx).Errorf("[space_list] ListSpaceAdminMembersBySpaceIDs 失败 err=%v", err)
		return fmt.Errorf("load space admins: %w", err)
	}
	for i := range list {
		sid := strings.TrimSpace(list[i].ID)
		members := m[sid]
		if members == nil {
			members = []repo.UserGroupMemberWithUser{}
		}
		list[i].SpaceAdmins = lifecycleSpaceAdminsFromMembers(members)
	}
	return nil
}

func lifecycleSpaceAdminUserIDsFromPayload(admins []types.LifecycleSpaceAdminMember) []string {
	ids := make([]string, 0, len(admins))
	for _, m := range admins {
		if id := strings.TrimSpace(m.UserID); id != "" {
			ids = append(ids, id)
		}
	}
	return normalizeSpaceAdminUserIDs(ids)
}

func lifecycleSpaceAdminsFromMembers(members []repo.UserGroupMemberWithUser) []types.LifecycleSpaceAdminMember {
	out := make([]types.LifecycleSpaceAdminMember, 0, len(members))
	for _, m := range members {
		out = append(out, types.LifecycleSpaceAdminMember{
			UserID:     strings.TrimSpace(m.UserID),
			Username:   strings.TrimSpace(m.Username),
			UserKey:    strings.TrimSpace(m.UserKey),
			AvatarURL:  strings.TrimSpace(m.AvatarURL),
			Department: strings.TrimSpace(m.Department),
		})
	}
	return out
}

func (l *LifecycleAPILogic) loadLifecycleSpaceAdmins(spaceID string) ([]types.LifecycleSpaceAdminMember, error) {
	if l.svcCtx == nil || l.svcCtx.UserGroupRepo == nil {
		return nil, nil
	}
	sid := strings.TrimSpace(spaceID)
	if sid == "" {
		return nil, nil
	}
	g, err := l.svcCtx.UserGroupRepo.GetSpaceAdminUserGroup(l.ctx, sid)
	if err != nil {
		if errors.Is(err, repo.ErrUserGroupNotFound) {
			return nil, nil
		}
		logx.WithContext(l.ctx).Errorf("[space_detail] GetSpaceAdminUserGroup 失败 spaceId=%s err=%v", sid, err)
		return nil, fmt.Errorf("get space admin user group: %w", err)
	}
	members, _, err := l.svcCtx.UserGroupRepo.ListMembers(l.ctx, g.ID, repo.MemberListFilter{Offset: 0, Limit: 0})
	if err != nil {
		logx.WithContext(l.ctx).Errorf("[space_detail] ListMembers 失败 userGroupId=%s err=%v", g.ID, err)
		return nil, fmt.Errorf("list space admin members: %w", err)
	}
	return lifecycleSpaceAdminsFromMembers(members), nil
}

func (l *LifecycleAPILogic) loadLifecycleSpaceAdminsBestEffort(spaceID string) []types.LifecycleSpaceAdminMember {
	admins, err := l.loadLifecycleSpaceAdmins(spaceID)
	if err != nil {
		logxWithWebhookError("load space admins for webhook", err)
		return nil
	}
	return admins
}

func (l *LifecycleAPILogic) CreateSpace(req *types.CreateLifecycleSpaceRequest) (*types.LifecycleSpace, error) {
	if l.svcCtx == nil || l.svcCtx.SpaceRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	if req == nil {
		return nil, fmt.Errorf("request body is required")
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, fmt.Errorf("name is required")
	}
	if len(name) > 128 {
		return nil, fmt.Errorf("name length must be <= 128")
	}
	description := strings.TrimSpace(req.Description)
	status, err := normalizeSpaceStatus(req.Status, true)
	if err != nil {
		return nil, err
	}

	actor := strings.TrimSpace(l.resolveActorUserID(""))

	var row repo.SpaceRecord
	if req.SpaceAdmins != nil {
		if l.svcCtx.DefaultDB == nil || l.svcCtx.UserGroupRepo == nil || l.svcCtx.RoleAssignmentRepo == nil {
			return nil, fmt.Errorf("database not configured")
		}
		adminUserIDs := lifecycleSpaceAdminUserIDsFromPayload(req.SpaceAdmins)
		err := l.svcCtx.DefaultDB.WithContext(l.ctx).Transaction(func(tx *gorm.DB) error {
			r, e := createSpaceWithAdminsInTx(l.ctx, tx, repo.CreateSpaceInput{
				Name:        name,
				Description: description,
				Status:      status,
				CreatedBy:   actor,
				UpdatedBy:   actor,
			}, adminUserIDs, actor)
			if e != nil {
				return e
			}
			row = r
			return nil
		})
		if err != nil {
			return nil, mapSpaceCreateWithAdminsError(err)
		}
	} else {
		r, e := l.svcCtx.SpaceRepo.Create(l.ctx, repo.CreateSpaceInput{
			Name:        name,
			Description: description,
			Status:      status,
			CreatedBy:   actor,
			UpdatedBy:   actor,
		})
		if e != nil {
			return nil, mapSpaceRepoLogicError(e)
		}
		row = r
	}

	resp := l.lifecycleSpaceFromRecord(row)
	if err := l.ensureNexusIntegrationForSpace(row); err != nil {
		logxWithWebhookError("initialize nexus integration for space", err)
	}
	var admins []types.LifecycleSpaceAdminMember
	if req.SpaceAdmins != nil {
		admins = l.loadLifecycleSpaceAdminsBestEffort(row.ID)
		resp.SpaceAdmins = admins
	}
	spaceForWebhook := resp
	spaceForWebhook.SpaceAdmins = admins
	l.publishSpaceWebhookEventWithAdminsAsync(spaceForWebhook, "space.created")
	return &resp, nil
}

func (l *LifecycleAPILogic) GetSpace(id string) (*types.LifecycleSpaceDetail, error) {
	if l.svcCtx == nil || l.svcCtx.SpaceRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("space id is required")
	}

	row, err := l.svcCtx.SpaceRepo.Get(l.ctx, id)
	if err != nil {
		return nil, mapSpaceRepoLogicError(err)
	}
	if !callerMayReadSpace(l.ctx, row.ID) {
		return nil, ErrPermSpaceRead
	}
	businessRows, err := l.svcCtx.SpaceRepo.ListBusinesses(l.ctx, id)
	if err != nil {
		return nil, mapSpaceRepoLogicError(err)
	}

	business := make([]types.LifecycleSpaceBusiness, 0, len(businessRows))
	for _, item := range businessRows {
		business = append(business, types.LifecycleSpaceBusiness{
			ID:           item.ID,
			Name:         item.Name,
			ConfiguredAt: item.ConfiguredAt.UTC().Unix(),
		})
	}

	detail := &types.LifecycleSpaceDetail{
		ID:                 row.ID,
		Name:               row.Name,
		Description:        row.Description,
		Status:             row.Status,
		Business:           business,
		CreatedBy:          row.CreatedBy,
		CreatedByName:      l.resolveLifecycleUserDisplayName(row.CreatedBy),
		CreatedByAvatarURL: l.resolveLifecycleUserAvatar(row.CreatedBy),
		CreatedAt:          row.CreatedAt.UTC().Unix(),
		UpdatedAt:          row.UpdatedAt.UTC().Unix(),
	}
	admins, err := l.loadLifecycleSpaceAdmins(id)
	if err != nil {
		return nil, err
	}
	detail.SpaceAdmins = admins
	return detail, nil
}

func (l *LifecycleAPILogic) PatchSpace(id string, req *types.PatchLifecycleSpaceRequest) (*types.LifecycleSpacePatchResult, error) {
	if l.svcCtx == nil || l.svcCtx.SpaceRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("space id is required")
	}
	if req == nil {
		return nil, fmt.Errorf("request body is required")
	}

	current, err := l.svcCtx.SpaceRepo.Get(l.ctx, id)
	if err != nil {
		return nil, mapSpaceRepoLogicError(err)
	}

	name := current.Name
	if req.Name != nil {
		name = strings.TrimSpace(*req.Name)
		if name == "" {
			return nil, fmt.Errorf("name is required")
		}
		if len(name) > 128 {
			return nil, fmt.Errorf("name length must be <= 128")
		}
	}
	description := current.Description
	if req.Description != nil {
		description = strings.TrimSpace(*req.Description)
	}
	status := current.Status
	if req.Status != nil {
		status, err = normalizeSpaceStatus(*req.Status, false)
		if err != nil {
			return nil, err
		}
	}

	actor := strings.TrimSpace(l.resolveActorUserID(""))
	updateIn := repo.UpdateSpaceInput{
		ID:          id,
		Name:        name,
		Description: description,
		Status:      status,
		UpdatedBy:   actor,
	}

	var updated repo.SpaceRecord
	if req.SpaceAdmins != nil {
		if l.svcCtx.DefaultDB == nil || l.svcCtx.UserGroupRepo == nil || l.svcCtx.RoleAssignmentRepo == nil {
			return nil, fmt.Errorf("database not configured")
		}
		adminUserIDs := lifecycleSpaceAdminUserIDsFromPayload(req.SpaceAdmins)
		u, err := patchSpaceAndAdminsInTx(l.ctx, l.svcCtx.DefaultDB, updateIn, true, adminUserIDs, actor)
		if err != nil {
			return nil, mapSpaceCreateWithAdminsError(err)
		}
		updated = u
	} else {
		u, err := l.svcCtx.SpaceRepo.Update(l.ctx, updateIn)
		if err != nil {
			return nil, mapSpaceRepoLogicError(err)
		}
		updated = u
	}

	out := &types.LifecycleSpacePatchResult{
		ID:            updated.ID,
		Name:          updated.Name,
		Description:   updated.Description,
		Status:        updated.Status,
		UpdatedBy:     updated.UpdatedBy,
		UpdatedByName: l.resolveLifecycleUserDisplayName(updated.UpdatedBy),
		UpdatedAt:     updated.UpdatedAt.UTC().Unix(),
	}
	var admins []types.LifecycleSpaceAdminMember
	if req.SpaceAdmins != nil {
		admins = l.loadLifecycleSpaceAdminsBestEffort(id)
		out.SpaceAdmins = admins
	}
	spaceForWebhook := types.LifecycleSpace{
		ID:                 updated.ID,
		Name:               updated.Name,
		Description:        updated.Description,
		Status:             updated.Status,
		CreatedBy:          current.CreatedBy,
		CreatedByName:      l.resolveLifecycleUserDisplayName(current.CreatedBy),
		CreatedByAvatarURL: l.resolveLifecycleUserAvatar(current.CreatedBy),
		CreatedAt:          current.CreatedAt.UTC().Unix(),
		UpdatedAt:          updated.UpdatedAt.UTC().Unix(),
		SpaceAdmins:        admins,
	}
	l.publishSpaceWebhookEventWithAdminsAsync(spaceForWebhook, "space.updated")
	return out, nil
}

func (l *LifecycleAPILogic) DeleteSpace(id string) (map[string]any, error) {
	if l.svcCtx == nil || l.svcCtx.SpaceRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("space id is required")
	}

	current, err := l.svcCtx.SpaceRepo.Get(l.ctx, id)
	if err != nil {
		return nil, mapSpaceRepoLogicError(err)
	}
	if err := l.svcCtx.SpaceRepo.Delete(l.ctx, id, strings.TrimSpace(l.resolveActorUserID(""))); err != nil {
		return nil, mapSpaceRepoLogicError(err)
	}
	spaceForWebhook := l.lifecycleSpaceFromRecord(current)
	spaceForWebhook.Status = "deleted"
	spaceForWebhook.UpdatedAt = time.Now().UTC().Unix()
	l.publishSpaceWebhookEventWithAdminsAsync(spaceForWebhook, "space.deleted")
	return map[string]any{
		"id":      id,
		"message": "deleted successfully",
	}, nil
}

func normalizeSpaceStatus(raw string, allowDefault bool) (string, error) {
	status := strings.ToUpper(strings.TrimSpace(raw))
	if status == "" {
		if allowDefault {
			return spaceStatusActive, nil
		}
		return "", nil
	}
	if status != spaceStatusActive && status != spaceStatusInactive {
		return "", fmt.Errorf("status must be ACTIVE or INACTIVE")
	}
	return status, nil
}

func (l *LifecycleAPILogic) lifecycleSpaceFromRecord(row repo.SpaceRecord) types.LifecycleSpace {
	return types.LifecycleSpace{
		ID:                 row.ID,
		Name:               row.Name,
		Description:        row.Description,
		Status:             row.Status,
		CreatedBy:          row.CreatedBy,
		CreatedByName:      l.resolveLifecycleUserDisplayName(row.CreatedBy),
		CreatedByAvatarURL: l.resolveLifecycleUserAvatar(row.CreatedBy),
		CreatedAt:          row.CreatedAt.UTC().Unix(),
		UpdatedAt:          row.UpdatedAt.UTC().Unix(),
	}
}

func mapSpaceRepoLogicError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, repo.ErrSpaceNotFound):
		return fmt.Errorf("space not found")
	case errors.Is(err, repo.ErrSpaceAlreadyExists):
		return fmt.Errorf("space already exists")
	case errors.Is(err, repo.ErrSpaceRepositoryNotConfigured):
		return fmt.Errorf("database not configured")
	default:
		return err
	}
}

func mapSpaceCreateWithAdminsError(err error) error {
	if err == nil {
		return nil
	}
	if e := mapSpaceRepoLogicError(err); e != nil {
		switch e.Error() {
		case "space not found", "space already exists", "database not configured":
			return e
		}
	}
	if errors.Is(err, repo.ErrUserGroupAlreadyExists) {
		return fmt.Errorf("space admin user group already exists")
	}
	if errors.Is(err, repo.ErrRoleAssignmentAlreadyExists) {
		return fmt.Errorf("space admin role assignment already exists")
	}
	if errors.Is(err, repo.ErrUserGroupMemberAlreadyExists) {
		return fmt.Errorf("space admin member already exists")
	}
	return err
}
