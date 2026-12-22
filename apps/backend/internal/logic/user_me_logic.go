package logic

import (
	"context"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
)

type UserMeLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewUserMeLogic(ctx context.Context, svcCtx *svc.ServiceContext) *UserMeLogic {
	return &UserMeLogic{Logger: logx.WithContext(ctx), ctx: ctx, svcCtx: svcCtx}
}

func hasHrOrPmoAccess(isSuperAdmin bool, resourcePoolAccess bool) bool {
	return isSuperAdmin || resourcePoolAccess
}

func (l *UserMeLogic) Me(userID string) (*types.AuthMeData, error) {
	if l == nil || l.svcCtx == nil {
		return nil, model.ErrNotFound
	}
	if l.svcCtx.Conf().Auth.DisableMiddleware && l.svcCtx.UsersModel == nil {
		return l.localAuthDisabledUser(userID), nil
	}
	row, err := l.svcCtx.UsersModel.FindOne(l.ctx, userID)
	if err != nil {
		if err == model.ErrNotFound {
			if l.svcCtx.Conf().Auth.DisableMiddleware {
				return l.localAuthDisabledUser(userID), nil
			}
			return nil, err
		}
		return nil, err
	}
	dept := ""
	if row.Department.Valid {
		dept = row.Department.String
	}
	var last *string
	if row.LastLoginAt.Valid {
		s := row.LastLoginAt.Time.UTC().Format(time.RFC3339Nano)
		last = &s
	}
	username := row.Username
	if strings.TrimSpace(username) == "" {
		username = row.UserKey
	}
	avatarURL := ""
	if row.AvatarURL.Valid {
		avatarURL = strings.TrimSpace(row.AvatarURL.String)
	}

	userKey := strings.TrimSpace(row.UserKey)
	roles := []string{}
	if userKey != "" {
		prov := newUserProfileProvider(l.svcCtx)
		res, err := prov.GetByUserKey(l.ctx, userKey)
		if err != nil {
			return nil, err
		}
		for _, ri := range res.RoleList {
			if k := strings.TrimSpace(ri.RoleKey); k != "" {
				roles = append(roles, k)
			}
		}
		if err := prov.ScheduleSyncFromLarkWithResolvedRoles(l.ctx, userKey); err != nil {
			logx.WithContext(l.ctx).Errorf("[user/me] schedule profile sync: %v", err)
		}
	}

	isSuperAdmin, err := l.svcCtx.RoleAssignmentsModel.IsSystemAdmin(l.ctx, userID)
	if err != nil {
		return nil, err
	}

	adminSpaceIDs := make([]string, 0)
	if !isSuperAdmin && l.svcCtx.RoleAssignmentsModel != nil {
		// 查询用户有空间管理员的空间 IDs
		ids, listErr := l.svcCtx.RoleAssignmentsModel.ListSpaceAdminSpaceIDs(l.ctx, strings.TrimSpace(userID))
		if listErr != nil {
			return nil, listErr
		}
		adminSpaceIDs = ids
	}
	ownerSpaceIDs := []string{}
	if l.svcCtx.DefaultDB != nil {
		if err := l.svcCtx.DefaultDB.WithContext(l.ctx).
			Table("role_assignments ra").
			Distinct("ra.resource_id").
			Joins("JOIN user_group_members ugm ON ugm.user_group_id = ra.user_group_id AND ugm.deleted_at IS NULL").
			Where("ugm.user_id = ? AND ra.role_type = 'OWNER' AND ra.resource_id IS NOT NULL AND ra.deleted_at IS NULL", userID).
			Order("ra.resource_id ASC").
			Pluck("ra.resource_id", &ownerSpaceIDs).Error; err != nil {
			return nil, err
		}
	}

	// REQ-5211 §4.1：系统管理员与资源池 HR/PMO 角色均可访问；白名单用于指定测试账号。
	allowedUserIDs := l.svcCtx.Config.ResourcePoolSync.HRPMOUserIDs
	resourcePoolAccess := model.HasResourcePoolAccess(row.Id, false, allowedUserIDs)
	isHrOrPmo := hasHrOrPmoAccess(isSuperAdmin, resourcePoolAccess)
	if !isHrOrPmo && l.svcCtx.ResourcePoolProfilesRepo != nil {
		profileUserID, parseErr := uuid.Parse(row.Id)
		if parseErr != nil {
			logx.WithContext(l.ctx).Errorf("[user/me] invalid local user id for resource pool permission: %v", parseErr)
		} else if roleAllowed, roleErr := l.svcCtx.ResourcePoolProfilesRepo.IsHrOrPmo(l.ctx, profileUserID); roleErr != nil {
			// 权限查询失败时保持拒绝，不让资源池查询故障阻断 SSO 登录。
			logx.WithContext(l.ctx).Errorf("[user/me] resolve resource pool permission: %v", roleErr)
		} else {
			resourcePoolAccess = model.HasResourcePoolAccess(row.Id, roleAllowed, allowedUserIDs)
			isHrOrPmo = hasHrOrPmoAccess(isSuperAdmin, resourcePoolAccess)
		}
	}

	// REQ-9603：与创建项目的后端拦截同一个判定函数。
	// 查询失败时保持拒绝并记日志，不让它阻断登录；真去创建时后端仍会再判一次。
	canCreateProject, createErr := userMayCreateProject(l.ctx, l.svcCtx, row.Id, isSuperAdmin)
	if createErr != nil {
		logx.WithContext(l.ctx).Errorf("[user/me] resolve project create permission: %v", createErr)
		canCreateProject = false
	}

	return &types.AuthMeData{
		UserID:           row.Id,
		UserKey:          userKey,
		Username:         username,
		AvatarURL:        avatarURL,
		Department:       dept,
		Roles:            roles,
		IsSuperAdmin:     isSuperAdmin,
		IsHrOrPmo:        isHrOrPmo,
		CanCreateProject: canCreateProject,
		AdminSpaceIDs:    adminSpaceIDs,
		OwnerSpaceIDs:    ownerSpaceIDs,
		LastUsedAt:       last,
		Features: types.AuthMeFeatures{
			McpSkillMenuVisible: l.svcCtx.ConfPtr().ShowMcpSkillMenu(),
			ISHAdmin:            l.svcCtx.Conf().ISHAdmin.Enabled,
		},
	}, nil
}

func (l *UserMeLogic) localAuthDisabledUser(userID string) *types.AuthMeData {
	uid := strings.TrimSpace(userID)
	if uid == "" {
		uid = strings.TrimSpace(l.svcCtx.Conf().Auth.HookUserId)
	}
	if uid == "" {
		uid = "local-dev-user"
	}
	resourcePoolAccess := model.HasResourcePoolAccess(uid, false, l.svcCtx.Config.ResourcePoolSync.HRPMOUserIDs)
	return &types.AuthMeData{
		UserID:           uid,
		UserKey:          "local-dev",
		Username:         "Local Dev",
		AvatarURL:        "",
		Roles:            []string{"system_admin"},
		IsSuperAdmin:     true,
		IsHrOrPmo:        hasHrOrPmoAccess(true, resourcePoolAccess),
		CanCreateProject: true,
		AdminSpaceIDs:    []string{},
		OwnerSpaceIDs:    []string{},
		Features: types.AuthMeFeatures{
			McpSkillMenuVisible: l.svcCtx.ConfPtr().ShowMcpSkillMenu(),
			ISHAdmin:            l.svcCtx.Conf().ISHAdmin.Enabled,
		},
	}
}
