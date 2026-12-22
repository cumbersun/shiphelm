package logic

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
	"gorm.io/gorm"
)

var (
	ErrCannotRemoveSelfSystemAdmin = errors.New("不能移除自己的ADMIN权限,可以由其他ADMIN人员来移除")
	ErrRoleManagementSpaceRequired = errors.New("空间管理员操作角色管理时必须指定空间")
	ErrRoleManagementSpaceDenied   = errors.New("只能管理自己负责空间内的 Owner 角色")
	ErrRoleManagementOwnerOnly     = errors.New("空间管理员只能配置 Owner 角色")
	ErrRoleManagementUserDenied    = errors.New("只能配置当前空间内用户的 Owner 角色")
)

func IsRoleManagementScopeError(err error) bool {
	return errors.Is(err, ErrRoleManagementSpaceRequired) ||
		errors.Is(err, ErrRoleManagementSpaceDenied) ||
		errors.Is(err, ErrRoleManagementOwnerOnly) ||
		errors.Is(err, ErrRoleManagementUserDenied)
}

type UserRoleScopeLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewUserRoleScopeLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UserRoleScopeLogic {
	return &UserRoleScopeLogic{Logger: logx.WithContext(ctx), ctx: ctx, svcCtx: svcCtx}
}

func (l *UserRoleScopeLogic) List(q *types.UserRoleScopesQuery) (*types.UserRoleScopeListResponse, error) {
	if l.svcCtx == nil || l.svcCtx.UsersModel == nil || l.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("database not configured")
	}
	if q == nil {
		q = &types.UserRoleScopesQuery{}
	}

	page := q.Page
	if page <= 0 {
		page = 1
	}
	pageSize := q.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}

	// 空间管理员必须从具体空间进入角色管理，并且只能看到该空间内的用户。
	var managedSpaceIDs []string
	spaceAdminOnly := IsSpaceAdminFromCtx(l.ctx) && !IsSystemAdminFromCtx(l.ctx)
	if spaceAdminOnly {
		actor := strings.TrimSpace(l.actorUserID())
		if l.svcCtx.BusinessScopeRepo == nil {
			return nil, fmt.Errorf("business scope repository not configured")
		}
		resolvedSpaceIDs, scopeErr := l.svcCtx.BusinessScopeRepo.GetManagedSpaceIDs(l.ctx, actor)
		if scopeErr != nil {
			return nil, scopeErr
		}
		requestedSpaceID := strings.TrimSpace(q.SpaceID)
		if requestedSpaceID == "" {
			return nil, ErrRoleManagementSpaceRequired
		}
		if !containsNormalizedID(resolvedSpaceIDs, requestedSpaceID) {
			return nil, ErrRoleManagementSpaceDenied
		}
		managedSpaceIDs = []string{requestedSpaceID}
	}

	// 1) users 基础信息（分页）
	params := repo.UserRoleScopeUserListParams{
		UserID:   strings.TrimSpace(q.UserID),
		Keyword:  strings.TrimSpace(q.Keyword),
		Offset:   (page - 1) * pageSize,
		Limit:    pageSize,
		SpaceIDs: managedSpaceIDs,
	}
	users, total, err := repo.ListUsersForRoleScope(l.ctx, l.svcCtx.UsersModel, params)
	if err != nil {
		return nil, err
	}
	if total == 0 || len(users) == 0 {
		return &types.UserRoleScopeListResponse{
			List:     []types.UserRoleScopeItem{},
			Total:    0,
			Page:     page,
			PageSize: pageSize,
		}, nil
	}

	userIDs := make([]string, 0, len(users))
	for _, u := range users {
		if strings.TrimSpace(u.UserID) != "" {
			userIDs = append(userIDs, u.UserID)
		}
	}

	staffByUser := make(map[string][]types.UserRoleScopeStaffRole)
	adminByUser := make(map[string]*adminScopeAgg)
	if !spaceAdminOnly {
		// 系统管理员保留完整角色视图；空间管理员不返回无权配置的角色信息。
		staffByUser, err = l.loadStaffRoles(userIDs)
		if err != nil {
			return nil, err
		}
		adminByUser, err = l.loadAdminScopes(userIDs)
		if err != nil {
			return nil, err
		}
	}
	ownerByUser, err := l.loadOwnerRoles(userIDs, strings.TrimSpace(q.SpaceID))
	if err != nil {
		return nil, err
	}

	out := make([]types.UserRoleScopeItem, 0, len(users))
	for _, u := range users {
		uid := strings.TrimSpace(u.UserID)
		item := types.UserRoleScopeItem{
			UserID:    uid,
			UserKey:   u.UserKey,
			Username:  u.Username,
			AvatarURL: strings.TrimSpace(u.AvatarURL),
			Roles:     types.UserRoleScopeRoles{},
		}
		if !spaceAdminOnly {
			if a := adminByUser[uid]; a != nil {
				spaceAdmins := a.SpaceAdmins
				if len(managedSpaceIDs) > 0 {
					spaceAdmins = filterUserRoleScopeSpaces(spaceAdmins, managedSpaceIDs)
				}
				item.Roles.SystemAdmin = &types.UserRoleScopeSystemAdmin{
					Enabled: a.IsSystemAdmin,
					Source:  "ROLE_ASSIGNMENT",
				}
				item.Roles.SpaceAdmin = &types.UserRoleScopeSpaceAdmin{
					Spaces: spaceAdmins,
					Source: "ROLE_ASSIGNMENT",
				}
			} else {
				item.Roles.SystemAdmin = &types.UserRoleScopeSystemAdmin{Enabled: false, Source: "ROLE_ASSIGNMENT"}
				item.Roles.SpaceAdmin = &types.UserRoleScopeSpaceAdmin{Spaces: []types.UserRoleScopeSpace{}, Source: "ROLE_ASSIGNMENT"}
			}
		}
		item.Roles.Owner = &types.UserRoleScopeOwner{
			Enabled: ownerByUser[uid],
			Source:  "ROLE_ASSIGNMENT",
		}
		if !spaceAdminOnly {
			item.Roles.Staff = &types.UserRoleScopeStaff{
				Roles:  staffByUser[uid],
				Source: "LOGIN_BIND",
			}
			if item.Roles.Staff.Roles == nil {
				item.Roles.Staff.Roles = []types.UserRoleScopeStaffRole{}
			}
		}
		out = append(out, item)
	}

	return &types.UserRoleScopeListResponse{
		List:     out,
		Total:    total,
		Page:     page,
		PageSize: pageSize,
	}, nil
}

func filterUserRoleScopeSpaces(spaces []types.UserRoleScopeSpace, allowedIDs []string) []types.UserRoleScopeSpace {
	allowed := make(map[string]struct{}, len(allowedIDs))
	for _, id := range allowedIDs {
		allowed[strings.TrimSpace(id)] = struct{}{}
	}
	filtered := make([]types.UserRoleScopeSpace, 0, len(spaces))
	for _, space := range spaces {
		if _, ok := allowed[strings.TrimSpace(space.SpaceID)]; ok {
			filtered = append(filtered, space)
		}
	}
	return filtered
}

func (l *UserRoleScopeLogic) BatchPut(req *types.BatchPutUserRoleScopesRequest) (*types.BatchPutUserRoleScopesResponse, error) {
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("database not configured")
	}
	if req == nil || len(req.Items) == 0 {
		return &types.BatchPutUserRoleScopesResponse{Results: []types.BatchPutUserRoleScopeResult{}}, nil
	}

	spaceAdminOnly := IsSpaceAdminFromCtx(l.ctx) && !IsSystemAdminFromCtx(l.ctx)
	managedSpaceID := strings.TrimSpace(req.SpaceID)
	if spaceAdminOnly {
		if l.svcCtx.BusinessScopeRepo == nil || l.svcCtx.UsersModel == nil {
			return nil, fmt.Errorf("role management scope repositories not configured")
		}
		if managedSpaceID == "" {
			return nil, ErrRoleManagementSpaceRequired
		}
		resolvedSpaceIDs, err := l.svcCtx.BusinessScopeRepo.GetManagedSpaceIDs(l.ctx, strings.TrimSpace(l.actorUserID()))
		if err != nil {
			return nil, err
		}
		if !containsNormalizedID(resolvedSpaceIDs, managedSpaceID) {
			return nil, ErrRoleManagementSpaceDenied
		}
	}

	// 方案 B：原子语义。先做全量校验，校验不通过则整体失败，不返回部分成功。
	actor := strings.TrimSpace(l.actorUserID())
	for _, it := range req.Items {
		uid := strings.TrimSpace(it.UserID)
		if uid == "" {
			return nil, fmt.Errorf("userId is required")
		}
		if _, err := uuid.Parse(uid); err != nil {
			return nil, fmt.Errorf("invalid userId")
		}

		if spaceAdminOnly {
			if it.Owner == nil || it.SystemAdmin || len(normalizeIDs(it.SpaceAdminSpaceIDs)) > 0 {
				return nil, ErrRoleManagementOwnerOnly
			}
			_, total, err := repo.ListUsersForRoleScope(l.ctx, l.svcCtx.UsersModel, repo.UserRoleScopeUserListParams{
				UserID: uid, SpaceIDs: []string{managedSpaceID}, Limit: 1,
			})
			if err != nil {
				return nil, err
			}
			if total == 0 {
				return nil, ErrRoleManagementUserDenied
			}
		} else if actor != "" && uid == actor && !it.SystemAdmin {
			// 强规则：系统管理员不可将自己移除（避免保存后立即失去权限导致无法恢复）。
			return nil, ErrCannotRemoveSelfSystemAdmin
		}
		if it.Owner != nil && managedSpaceID == "" {
			return nil, ErrRoleManagementSpaceRequired
		}
	}

	results := make([]types.BatchPutUserRoleScopeResult, 0, len(req.Items))
	for _, it := range req.Items {
		uid := strings.TrimSpace(it.UserID)
		res := types.BatchPutUserRoleScopeResult{UserID: uid, Ok: false}

		err := l.svcCtx.DefaultDB.WithContext(l.ctx).Transaction(func(tx *gorm.DB) error {
			ugRepo := repo.NewUserGroupRepository(tx)
			raRepo := repo.NewRoleAssignmentRepository(tx)
			if spaceAdminOnly {
				return replaceOwnerMembership(l.ctx, tx, ugRepo, raRepo, uid, managedSpaceID, *it.Owner, actor)
			}

			// 1) 覆盖式设置 SYSTEM_ADMIN
			if err := ensureSystemAdminMembership(l.ctx, tx, ugRepo, raRepo, uid, it.SystemAdmin, actor); err != nil {
				return err
			}

			// 2) 覆盖式设置 SPACE_ADMIN（按 spaceId 列表）
			desired := normalizeIDs(it.SpaceAdminSpaceIDs)
			if err := replaceSpaceAdminMembership(l.ctx, tx, ugRepo, raRepo, uid, desired, actor); err != nil {
				return err
			}

			// 3) 覆盖式设置当前空间的 OWNER 角色。
			// owner 省略时保持现状，兼容尚未升级的调用方。
			if it.Owner != nil {
				if err := replaceOwnerMembership(l.ctx, tx, ugRepo, raRepo, uid, managedSpaceID, *it.Owner, actor); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			// 原子语义：任一条失败则整体失败
			return nil, err
		}

		res.Ok = true
		results = append(results, res)
	}

	return &types.BatchPutUserRoleScopesResponse{Results: results}, nil
}

func (l *UserRoleScopeLogic) actorUserID() string {
	v := l.ctx.Value(ctxkey.UserIDKey)
	if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
		return s
	}
	// 兜底：不应为空（鉴权中间件会注入 userId），为空时写入占位，避免 DB NOT NULL/审计字段报错。
	return "00000000-0000-0000-0000-000000000000"
}

// --- internal loaders ---

type adminScopeAgg struct {
	IsSystemAdmin bool
	SpaceAdmins   []types.UserRoleScopeSpace
}

func (l *UserRoleScopeLogic) loadStaffRoles(userIDs []string) (map[string][]types.UserRoleScopeStaffRole, error) {
	out := make(map[string][]types.UserRoleScopeStaffRole)
	if len(userIDs) == 0 {
		return out, nil
	}
	type row struct {
		UserID   string `gorm:"column:user_id"`
		RoleID   string `gorm:"column:role_id"`
		RoleKey  string `gorm:"column:role_key"`
		RoleName string `gorm:"column:role_name"`
	}
	var rows []row
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("user_roles ur").
		Joins(`JOIN roles r ON r.id = ur.role_id AND r.deleted_at IS NULL AND r.status = 'ACTIVE'`).
		Where("ur.deleted_at IS NULL AND ur.user_id IN ? AND r.role_key <> 'OWNER'", userIDs).
		Select("ur.user_id, r.id as role_id, r.role_key as role_key, r.name as role_name").
		Order("ur.user_id ASC, r.sort_order ASC, r.created_at DESC").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		uid := strings.TrimSpace(r.UserID)
		if uid == "" {
			continue
		}
		out[uid] = append(out[uid], types.UserRoleScopeStaffRole{
			RoleID:   strings.TrimSpace(r.RoleID),
			RoleKey:  strings.TrimSpace(r.RoleKey),
			RoleName: strings.TrimSpace(r.RoleName),
		})
	}
	return out, nil
}

func (l *UserRoleScopeLogic) loadOwnerRoles(userIDs []string, spaceID string) (map[string]bool, error) {
	out := make(map[string]bool, len(userIDs))
	spaceID = strings.TrimSpace(spaceID)
	if len(userIDs) == 0 || spaceID == "" {
		return out, nil
	}
	type row struct {
		UserID string `gorm:"column:user_id"`
	}
	var rows []row
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("role_assignments ra").
		Joins(`JOIN user_group_members ugm ON ugm.user_group_id = ra.user_group_id AND ugm.deleted_at IS NULL`).
		Where("ra.deleted_at IS NULL AND ra.role_type = 'OWNER' AND ra.resource_id = ? AND ugm.user_id IN ?", spaceID, userIDs).
		Select("ugm.user_id").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		if uid := strings.TrimSpace(r.UserID); uid != "" {
			out[uid] = true
		}
	}
	return out, nil
}

func (l *UserRoleScopeLogic) loadAdminScopes(userIDs []string) (map[string]*adminScopeAgg, error) {
	out := make(map[string]*adminScopeAgg)
	if len(userIDs) == 0 {
		return out, nil
	}
	for _, uid := range userIDs {
		out[uid] = &adminScopeAgg{IsSystemAdmin: false, SpaceAdmins: []types.UserRoleScopeSpace{}}
	}

	type row struct {
		UserID     string         `gorm:"column:user_id"`
		RoleType   string         `gorm:"column:role_type"`
		ResourceID sql.NullString `gorm:"column:resource_id"`
		SpaceName  sql.NullString `gorm:"column:space_name"`
	}
	var rows []row
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("role_assignments ra").
		Joins(`JOIN user_group_members ugm ON ugm.user_group_id = ra.user_group_id AND ugm.deleted_at IS NULL`).
		Joins(`LEFT JOIN spaces s ON s.id = ra.resource_id AND s.deleted_at IS NULL`).
		Where("ra.deleted_at IS NULL AND ugm.user_id IN ? AND ra.role_type IN ('SYSTEM_ADMIN','SPACE_ADMIN')", userIDs).
		Select("ugm.user_id, ra.role_type, ra.resource_id, s.name as space_name").
		Order("ugm.user_id ASC, ra.role_type ASC").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}

	for _, r := range rows {
		uid := strings.TrimSpace(r.UserID)
		if uid == "" {
			continue
		}
		agg := out[uid]
		if agg == nil {
			agg = &adminScopeAgg{IsSystemAdmin: false, SpaceAdmins: []types.UserRoleScopeSpace{}}
			out[uid] = agg
		}
		switch strings.TrimSpace(r.RoleType) {
		case "SYSTEM_ADMIN":
			agg.IsSystemAdmin = true
		case "SPACE_ADMIN":
			sid := ""
			if r.ResourceID.Valid {
				sid = strings.TrimSpace(r.ResourceID.String)
			}
			if sid == "" {
				continue
			}
			name := ""
			if r.SpaceName.Valid {
				name = strings.TrimSpace(r.SpaceName.String)
			}
			agg.SpaceAdmins = append(agg.SpaceAdmins, types.UserRoleScopeSpace{SpaceID: sid, SpaceName: name})
		}
	}
	return out, nil
}

// --- write helpers (transactions) ---

func normalizeIDs(in []string) []string {
	seen := make(map[string]struct{})
	out := make([]string, 0, len(in))
	for _, raw := range in {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}

func containsNormalizedID(ids []string, target string) bool {
	target = strings.TrimSpace(target)
	for _, id := range ids {
		if strings.TrimSpace(id) == target {
			return true
		}
	}
	return false
}

func replaceOwnerMembership(ctx context.Context, tx *gorm.DB, ugRepo repo.UserGroupRepository, raRepo repo.RoleAssignmentRepository, userID, spaceID string, enabled bool, actor string) error {
	uid := strings.TrimSpace(userID)
	spaceID = strings.TrimSpace(spaceID)
	if uid == "" {
		return fmt.Errorf("userId is required")
	}
	if spaceID == "" {
		return ErrRoleManagementSpaceRequired
	}

	var roleCount int64
	err := tx.WithContext(ctx).
		Table("roles").
		Where("role_key = 'OWNER' AND status = 'ACTIVE' AND deleted_at IS NULL").
		Count(&roleCount).Error
	if err != nil {
		return err
	}
	if roleCount == 0 {
		if enabled {
			return fmt.Errorf("OWNER role is not configured")
		}
		return nil
	}

	if enabled {
		groupID, err := getOrCreateOwnerUserGroup(ctx, tx, ugRepo, raRepo, spaceID, actor)
		if err != nil {
			return err
		}
		_, err = ugRepo.AddMember(ctx, repo.AddUserGroupMemberInput{UserGroupID: groupID, UserID: uid, JoinedBy: actor})
		if err != nil && !errors.Is(err, repo.ErrUserGroupMemberAlreadyExists) {
			return err
		}
		return nil
	}

	type row struct {
		GroupID string `gorm:"column:user_group_id"`
	}
	var rows []row
	if err := tx.WithContext(ctx).
		Table("role_assignments ra").
		Joins(`JOIN user_group_members ugm ON ugm.user_group_id = ra.user_group_id AND ugm.deleted_at IS NULL`).
		Where("ra.deleted_at IS NULL AND ra.role_type = 'OWNER' AND ra.resource_id = ? AND ugm.user_id = ?", spaceID, uid).
		Select("ra.user_group_id").
		Scan(&rows).Error; err != nil {
		return err
	}
	for _, r := range rows {
		groupID := strings.TrimSpace(r.GroupID)
		if groupID == "" {
			continue
		}
		if err := ugRepo.RemoveMember(ctx, groupID, uid); err != nil && !errors.Is(err, repo.ErrUserGroupMemberNotFound) {
			return err
		}
	}
	return nil
}

func getOrCreateOwnerUserGroup(ctx context.Context, tx *gorm.DB, ugRepo repo.UserGroupRepository, raRepo repo.RoleAssignmentRepository, spaceID, actor string) (string, error) {
	spaceID = strings.TrimSpace(spaceID)
	if spaceID == "" {
		return "", ErrRoleManagementSpaceRequired
	}
	type row struct {
		ID string `gorm:"column:id"`
	}
	var group row
	err := tx.WithContext(ctx).
		Table("user_groups").
		Select("id").
		Where("group_type = 'OWNER' AND space_id = ? AND deleted_at IS NULL", spaceID).
		Order("created_at ASC").
		Take(&group).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		created, createErr := ugRepo.Create(ctx, repo.CreateUserGroupInput{
			SpaceID:     spaceID,
			Name:        loadSpaceName(ctx, tx, spaceID) + " Owner 角色组",
			Description: "系统自动创建的空间级 Owner 用户组",
			GroupType:   "OWNER",
			CreatedBy:   actor,
		})
		if createErr != nil {
			return "", createErr
		}
		group.ID = created.ID
	} else if err != nil {
		return "", err
	}
	groupID := strings.TrimSpace(group.ID)
	if groupID == "" {
		return "", fmt.Errorf("owner group id missing")
	}

	var assignmentCount int64
	if err := tx.WithContext(ctx).
		Table("role_assignments").
		Where("role_type = 'OWNER' AND user_group_id = ? AND deleted_at IS NULL", groupID).
		Count(&assignmentCount).Error; err != nil {
		return "", err
	}
	if assignmentCount == 0 {
		_, err := raRepo.Create(ctx, repo.CreateRoleAssignmentInput{
			RoleType:    "OWNER",
			ResourceID:  spaceID,
			UserGroupID: groupID,
			ExpiresAt:   sql.NullTime{},
			GrantedBy:   actor,
		})
		if err != nil && !errors.Is(err, repo.ErrRoleAssignmentAlreadyExists) {
			return "", err
		}
	}
	return groupID, nil
}

func ensureSystemAdminMembership(ctx context.Context, tx *gorm.DB, ugRepo repo.UserGroupRepository, raRepo repo.RoleAssignmentRepository, userID string, enabled bool, actor string) error {
	if enabled {
		// enabled=true：找到（或创建）系统管理员用户组（系统级，space_id=NULL，group_type=SYSTEM_ADMIN），并确保成员关系存在（含软删复活）
		grp, err := getOrCreateSystemAdminUserGroup(ctx, tx, ugRepo, raRepo, actor)
		if err != nil {
			return err
		}
		groupID := strings.TrimSpace(grp.ID)
		if groupID == "" {
			return fmt.Errorf("system admin group id missing")
		}
		// AddMember：若该用户在该组下已有软删成员行，会把 deleted_at 置为 NULL 恢复为有效成员，再插入仅当历史上无此行。
		_, err = ugRepo.AddMember(ctx, repo.AddUserGroupMemberInput{UserGroupID: groupID, UserID: userID, JoinedBy: actor})
		if err != nil && !errors.Is(err, repo.ErrUserGroupMemberAlreadyExists) {
			return err
		}
		return nil
	}

	// enabled=false：覆盖式清理该用户所有 SYSTEM_ADMIN 授权链路（历史上可能存在多个系统管理员组）。
	// 说明：SYSTEM_ADMIN 判断路径为 role_assignments(role_type=SYSTEM_ADMIN) + user_group_members(active)。
	type row struct {
		GroupID string `gorm:"column:user_group_id"`
	}
	var rows []row
	err := tx.WithContext(ctx).
		Table("role_assignments ra").
		Joins(`JOIN user_group_members ugm ON ugm.user_group_id = ra.user_group_id AND ugm.deleted_at IS NULL`).
		Where("ra.deleted_at IS NULL AND ra.role_type = 'SYSTEM_ADMIN' AND ugm.user_id = ?", strings.TrimSpace(userID)).
		Select("ra.user_group_id").
		Scan(&rows).Error
	if err != nil {
		return err
	}
	seen := make(map[string]struct{})
	for _, r := range rows {
		gid := strings.TrimSpace(r.GroupID)
		if gid == "" {
			continue
		}
		if _, ok := seen[gid]; ok {
			continue
		}
		seen[gid] = struct{}{}
		if err := ugRepo.RemoveMember(ctx, gid, userID); err != nil && !errors.Is(err, repo.ErrUserGroupMemberNotFound) {
			return err
		}
	}
	return nil
}

func getOrCreateSystemAdminUserGroup(ctx context.Context, tx *gorm.DB, ugRepo repo.UserGroupRepository, raRepo repo.RoleAssignmentRepository, actor string) (repo.UserGroupRecord, error) {
	// 约定：系统管理员组是系统级（space_id NULL）且 group_type=SYSTEM_ADMIN 的最早创建一条。
	grp, err := ugRepo.GetSystemAdminUserGroup(ctx)
	if err == nil {
		return grp, ensureSystemAdminRoleAssignment(ctx, tx, raRepo, grp.ID, actor)
	}
	if !errors.Is(err, repo.ErrUserGroupNotFound) {
		return repo.UserGroupRecord{}, err
	}

	created, err := ugRepo.Create(ctx, repo.CreateUserGroupInput{
		SpaceID:     "",
		Name:        "系统管理员组",
		Description: "系统自动创建的系统管理员用户组",
		GroupType:   "SYSTEM_ADMIN",
		CreatedBy:   actor,
	})
	if err != nil {
		return repo.UserGroupRecord{}, err
	}
	if err := ensureSystemAdminRoleAssignment(ctx, tx, raRepo, created.ID, actor); err != nil {
		return repo.UserGroupRecord{}, err
	}
	return created, nil
}

func ensureSystemAdminRoleAssignment(ctx context.Context, tx *gorm.DB, raRepo repo.RoleAssignmentRepository, groupID string, actor string) error {
	gid := strings.TrimSpace(groupID)
	if gid == "" {
		return fmt.Errorf("system admin group id is empty")
	}
	var exists int64
	if err := tx.WithContext(ctx).
		Table("role_assignments").
		Where("deleted_at IS NULL AND role_type = 'SYSTEM_ADMIN' AND user_group_id = ?", gid).
		Count(&exists).Error; err != nil {
		return err
	}
	if exists > 0 {
		return nil
	}
	_, err := raRepo.Create(ctx, repo.CreateRoleAssignmentInput{
		RoleType:    "SYSTEM_ADMIN",
		ResourceID:  "",
		UserGroupID: gid,
		ExpiresAt:   sql.NullTime{},
		GrantedBy:   actor,
	})
	if err != nil && !errors.Is(err, repo.ErrRoleAssignmentAlreadyExists) {
		return err
	}
	return nil
}

func replaceSpaceAdminMembership(ctx context.Context, tx *gorm.DB, ugRepo repo.UserGroupRepository, raRepo repo.RoleAssignmentRepository, userID string, desiredSpaceIDs []string, actor string) error {
	// current: 查询该用户当前的 SPACE_ADMIN spaceId 集合
	type curRow struct {
		SpaceID string `gorm:"column:space_id"`
	}
	var cur []curRow
	err := tx.WithContext(ctx).
		Table("role_assignments ra").
		Joins(`JOIN user_group_members ugm ON ugm.user_group_id = ra.user_group_id AND ugm.deleted_at IS NULL`).
		Where("ra.deleted_at IS NULL AND ugm.user_id = ? AND ra.role_type = 'SPACE_ADMIN'", strings.TrimSpace(userID)).
		Select("ra.resource_id as space_id").
		Scan(&cur).Error
	if err != nil {
		return err
	}
	current := make(map[string]struct{})
	for _, r := range cur {
		if sid := strings.TrimSpace(r.SpaceID); sid != "" {
			current[sid] = struct{}{}
		}
	}
	want := make(map[string]struct{})
	for _, sid := range desiredSpaceIDs {
		want[sid] = struct{}{}
	}

	// remove: current - want
	for sid := range current {
		if _, ok := want[sid]; ok {
			continue
		}
		grp, err := ugRepo.GetSpaceAdminUserGroup(ctx, sid)
		if err != nil {
			if errors.Is(err, repo.ErrUserGroupNotFound) {
				continue
			}
			return err
		}
		if err := ugRepo.RemoveMember(ctx, grp.ID, userID); err != nil && !errors.Is(err, repo.ErrUserGroupMemberNotFound) {
			return err
		}
	}

	// add: want - current
	for sid := range want {
		if _, ok := current[sid]; ok {
			continue
		}
		// 确保该空间 SPACE_ADMIN 组存在：没有则创建组+role_assignment（复用 space_admin_tx 同策略）
		grp, err := ugRepo.GetSpaceAdminUserGroup(ctx, sid)
		if err != nil {
			if errors.Is(err, repo.ErrUserGroupNotFound) {
				spaceName := loadSpaceName(ctx, tx, sid)
				if err := createSpaceAdminGroupRoleAndMembers(ctx, ugRepo, raRepo, sid, spaceName, []string{userID}, actor); err != nil {
					return err
				}
				continue
			}
			return err
		}
		_, err = ugRepo.AddMember(ctx, repo.AddUserGroupMemberInput{UserGroupID: grp.ID, UserID: userID, JoinedBy: actor})
		if err != nil && !errors.Is(err, repo.ErrUserGroupMemberAlreadyExists) {
			return err
		}
	}
	return nil
}

func loadSpaceName(ctx context.Context, tx *gorm.DB, spaceID string) string {
	type row struct{ Name string }
	var r row
	if err := tx.WithContext(ctx).Table("spaces").Select("name").Where("id = ? AND deleted_at IS NULL", strings.TrimSpace(spaceID)).Take(&r).Error; err != nil {
		return ""
	}
	return strings.TrimSpace(r.Name)
}
