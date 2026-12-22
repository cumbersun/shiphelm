package auto

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"gateai_aicp/apps/event-consumer/internal/builder"
	"gateai_aicp/apps/event-consumer/internal/contract"
)

func init() {
	builder.Register("user_group_permission", buildUserGroupPermission)
	builder.Register("space_admin_group_permission", buildSpaceAdminGroupPermission)
}

func buildSpaceAdminGroupPermission(
	ctx context.Context,
	bctx *builder.BuilderContext,
	resourceID string,
	eventType string,
	base map[string]any,
) (map[string]any, error) {
	spaceID := strings.TrimSpace(stringValue(base["spaceId"]))
	if spaceID == "" {
		spaceID = strings.TrimSpace(resourceID)
	}
	var groupID string
	if err := bctx.DB.WithContext(ctx).Table("user_groups").
		Select("id").
		Where("space_id = ? AND group_type = 'SPACE_ADMIN' AND deleted_at IS NULL", spaceID).
		Order("created_at ASC, id ASC").
		Limit(1).
		Row().Scan(&groupID); err != nil {
		return nil, fmt.Errorf("resolve space admin group for %s: %w", spaceID, err)
	}
	base["groupId"] = groupID
	return buildUserGroupPermission(ctx, bctx, groupID, eventType, base)
}

type userGroupPermissionGroupRow struct {
	ID          string
	SpaceID     sql.NullString
	Name        string
	Description string
	GroupType   string
	DeletedAt   sql.NullTime
}

type userGroupPermissionMemberRow struct {
	UserID     string
	UserKey    string
	Username   string
	AvatarURL  sql.NullString
	Department sql.NullString
	Status     string
}

type userGroupPermissionRoleRow struct {
	UserID   string
	RoleID   string
	RoleKey  string
	RoleName string
}

func buildUserGroupPermission(
	ctx context.Context,
	bctx *builder.BuilderContext,
	resourceID string,
	_ string,
	base map[string]any,
) (map[string]any, error) {
	groupID := strings.TrimSpace(stringValue(base["groupId"]))
	if groupID == "" {
		groupID = strings.TrimSpace(resourceID)
	}
	db := bctx.DB.WithContext(ctx)
	var group userGroupPermissionGroupRow
	if err := db.Table("user_groups").
		Select("id, space_id, name, description, group_type, deleted_at").
		Where("id = ?", groupID).
		Take(&group).Error; err != nil {
		return nil, fmt.Errorf("load user group %s: %w", groupID, err)
	}
	payload := contract.UserGroupPermissionPayload{
		SchemaVersion: "1",
		SpaceID:       group.SpaceID.String,
		Group: contract.PermissionUserGroup{
			GroupID: group.ID, SpaceID: group.SpaceID.String, Name: group.Name,
			Description: group.Description, GroupType: group.GroupType, Deleted: group.DeletedAt.Valid,
			Members: []contract.PermissionGroupMember{}, BusinessPermissions: []contract.PermissionBusinessBinding{},
		},
		InheritedAccess: contract.PermissionInheritedAccess{
			SystemAdminGroupIDs: []string{},
			SpaceAdminGroupIDs:  []string{},
		},
	}
	if err := loadInheritedPermissionGroups(ctx, bctx, group, &payload.InheritedAccess); err != nil {
		return nil, err
	}
	if !group.DeletedAt.Valid {
		var members []userGroupPermissionMemberRow
		if err := db.Table("user_group_members ugm").
			Select("u.id AS user_id, u.user_key, u.username, u.avatar_url, u.department, u.status").
			Joins("JOIN users u ON u.id = ugm.user_id AND u.deleted_at IS NULL AND u.status = 'ACTIVE'").
			Where("ugm.user_group_id = ? AND ugm.deleted_at IS NULL", groupID).
			Order("u.id ASC").
			Scan(&members).Error; err != nil {
			return nil, fmt.Errorf("load user group members: %w", err)
		}
		userIDs := make([]string, 0, len(members))
		for _, member := range members {
			userIDs = append(userIDs, member.UserID)
		}
		rolesByUser := make(map[string][]contract.PermissionUserRole)
		if len(userIDs) > 0 {
			var roles []userGroupPermissionRoleRow
			if err := db.Table("user_roles ur").
				Select("ur.user_id, r.id AS role_id, r.role_key, r.name AS role_name").
				Joins("JOIN roles r ON r.id = ur.role_id AND r.deleted_at IS NULL AND r.status = 'ACTIVE'").
				Where("ur.user_id IN ? AND ur.deleted_at IS NULL", userIDs).
				Order("ur.user_id ASC, r.sort_order ASC, r.role_key ASC").
				Scan(&roles).Error; err != nil {
				return nil, fmt.Errorf("load user group member roles: %w", err)
			}
			for _, role := range roles {
				rolesByUser[role.UserID] = append(rolesByUser[role.UserID], contract.PermissionUserRole{
					RoleID: role.RoleID, RoleKey: role.RoleKey, RoleName: role.RoleName,
				})
			}
		}
		for _, member := range members {
			payload.Group.Members = append(payload.Group.Members, contract.PermissionGroupMember{
				PermissionUser: contract.PermissionUser{
					UserID: member.UserID, UserKey: member.UserKey, Username: member.Username,
					AvatarURL: member.AvatarURL.String, Department: member.Department.String, Status: member.Status,
				},
				Roles: nonNilUserRoles(rolesByUser[member.UserID]),
			})
		}

		type bindingRow struct {
			BusinessID        string
			PermissionGroupID sql.NullString
		}
		var bindings []bindingRow
		if err := db.Table("business_user_group_permissions").
			Select("business_id, permission_group_id").
			Where("user_group_id = ? AND deleted_at IS NULL", groupID).
			Order("business_id ASC, permission_group_id ASC").
			Scan(&bindings).Error; err != nil {
			return nil, fmt.Errorf("load user group business bindings: %w", err)
		}
		for _, binding := range bindings {
			payload.Group.BusinessPermissions = append(payload.Group.BusinessPermissions, contract.PermissionBusinessBinding{
				BusinessID: binding.BusinessID, PermissionGroupID: binding.PermissionGroupID.String,
			})
		}
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal user group permission: %w", err)
	}
	var fields map[string]any
	if err := json.Unmarshal(encoded, &fields); err != nil {
		return nil, fmt.Errorf("decode user group permission: %w", err)
	}
	for key, value := range fields {
		base[key] = value
	}
	return base, nil
}

func loadInheritedPermissionGroups(
	ctx context.Context,
	bctx *builder.BuilderContext,
	group userGroupPermissionGroupRow,
	inherited *contract.PermissionInheritedAccess,
) error {
	db := bctx.DB.WithContext(ctx)
	if err := db.Table("user_groups ug").
		Distinct("ug.id").
		Joins("JOIN role_assignments ra ON ra.user_group_id = ug.id").
		Where(`ug.id <> ? AND ug.deleted_at IS NULL
			AND ra.role_type = 'SYSTEM_ADMIN' AND ra.deleted_at IS NULL
			AND (ra.expires_at IS NULL OR ra.expires_at > NOW())`, group.ID).
		Order("ug.id ASC").
		Pluck("ug.id", &inherited.SystemAdminGroupIDs).Error; err != nil {
		return fmt.Errorf("load inherited system admin groups: %w", err)
	}
	if !group.SpaceID.Valid || strings.TrimSpace(group.SpaceID.String) == "" {
		return nil
	}
	if err := db.Table("user_groups ug").
		Distinct("ug.id").
		Joins("JOIN role_assignments ra ON ra.user_group_id = ug.id").
		Where(`ug.id <> ? AND ug.deleted_at IS NULL
			AND ra.role_type = 'SPACE_ADMIN' AND ra.resource_id = ? AND ra.deleted_at IS NULL
			AND (ra.expires_at IS NULL OR ra.expires_at > NOW())`, group.ID, group.SpaceID.String).
		Order("ug.id ASC").
		Pluck("ug.id", &inherited.SpaceAdminGroupIDs).Error; err != nil {
		return fmt.Errorf("load inherited space admin groups: %w", err)
	}
	return nil
}
