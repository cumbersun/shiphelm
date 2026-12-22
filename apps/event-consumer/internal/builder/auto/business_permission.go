package auto

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"gateai_aicp/apps/event-consumer/internal/builder"
	"gateai_aicp/apps/event-consumer/internal/contract"
)

func init() {
	builder.Register("business_permission", buildBusinessPermission)
}

type businessPermissionBusinessRow struct {
	ID        string
	Name      string
	ParentID  sql.NullString
	Status    string
	DeletedAt sql.NullTime
}

type businessPermissionGroupRow struct {
	ID        string
	SpaceID   sql.NullString
	Name      string
	GroupType string
}

type businessPermissionMemberRow struct {
	UserGroupID string
	UserID      string
	UserKey     string
	Username    string
	AvatarURL   sql.NullString
	Department  sql.NullString
	Status      string
}

type businessPermissionRoleRow struct {
	UserGroupID string
	RoleType    string
	ResourceID  sql.NullString
	ExpiresAt   sql.NullTime
}

type businessPermissionUserRoleRow struct {
	UserID   string
	RoleID   string
	RoleKey  string
	RoleName string
}

type businessPermissionBindingRow struct {
	UserGroupID       string
	BusinessID        string
	PermissionGroupID sql.NullString
}

type businessPermissionCatalogRow struct {
	PermissionGroupID string
	GroupKey          string
	GroupName         string
	GroupType         string
	Category          sql.NullString
	GroupOperation    sql.NullString
	PermissionItemID  sql.NullString
	ItemKey           sql.NullString
	ItemName          sql.NullString
	APIPath           sql.NullString
	HTTPMethod        sql.NullString
	ResourceType      sql.NullString
	ItemOperation     sql.NullString
}

type businessPermissionData struct {
	spaceID     string
	business    businessPermissionBusinessRow
	groups      []businessPermissionGroupRow
	members     []businessPermissionMemberRow
	userRoles   []businessPermissionUserRoleRow
	roles       []businessPermissionRoleRow
	bindings    []businessPermissionBindingRow
	permissions []businessPermissionCatalogRow
}

func buildBusinessPermission(
	ctx context.Context,
	bctx *builder.BuilderContext,
	resourceID string,
	_ string,
	base map[string]any,
) (map[string]any, error) {
	businessID := strings.TrimSpace(stringValue(base["businessId"]))
	if businessID == "" {
		businessID = strings.TrimSpace(resourceID)
	}
	data, err := loadBusinessPermission(ctx, bctx, businessID)
	if err != nil {
		return nil, err
	}
	payload := assembleBusinessPermission(data)
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal business permission: %w", err)
	}
	var fields map[string]any
	if err := json.Unmarshal(encoded, &fields); err != nil {
		return nil, fmt.Errorf("decode business permission: %w", err)
	}
	for key, value := range fields {
		base[key] = value
	}
	return base, nil
}

func loadBusinessPermission(ctx context.Context, bctx *builder.BuilderContext, businessID string) (businessPermissionData, error) {
	data := businessPermissionData{}
	db := bctx.DB.WithContext(ctx)
	if err := db.Table("business").
		Select("id, name, parent_id, status, deleted_at").
		Where("id = ?", businessID).
		Take(&data.business).Error; err != nil {
		return data, fmt.Errorf("load business %s: %w", businessID, err)
	}
	if err := db.Table("space_business").
		Select("space_id").
		Where("business_id = ?", businessID).
		Order("CASE WHEN deleted_at IS NULL THEN 0 ELSE 1 END, updated_at DESC").
		Limit(1).
		Row().Scan(&data.spaceID); err != nil {
		return data, fmt.Errorf("resolve business space: %w", err)
	}
	if strings.TrimSpace(data.spaceID) == "" {
		return data, fmt.Errorf("business %s has no space relation", businessID)
	}
	if data.business.DeletedAt.Valid {
		return data, nil
	}
	var spaceDeletedAt sql.NullTime
	if err := db.Table("spaces").Select("deleted_at").Where("id = ?", data.spaceID).Row().Scan(&spaceDeletedAt); err != nil {
		return data, fmt.Errorf("load business space %s: %w", data.spaceID, err)
	}
	if spaceDeletedAt.Valid {
		return data, nil
	}

	if err := db.Table("user_groups ug").
		Select("DISTINCT ug.id, ug.space_id, ug.name, ug.group_type").
		Joins(`LEFT JOIN business_user_group_permissions bugp
			ON bugp.user_group_id = ug.id AND bugp.business_id = ? AND bugp.deleted_at IS NULL`, businessID).
		Joins("LEFT JOIN role_assignments ra ON ra.user_group_id = ug.id AND ra.deleted_at IS NULL AND (ra.expires_at IS NULL OR ra.expires_at > NOW())").
		Where(`ug.deleted_at IS NULL AND (
			bugp.id IS NOT NULL OR
			ra.role_type = 'SYSTEM_ADMIN' OR
			(ra.role_type = 'SPACE_ADMIN' AND ra.resource_id = ?)
		)`, data.spaceID).
		Order("ug.id ASC").
		Scan(&data.groups).Error; err != nil {
		return data, fmt.Errorf("load permission groups: %w", err)
	}
	groupIDs := make([]string, 0, len(data.groups))
	for _, group := range data.groups {
		groupIDs = append(groupIDs, group.ID)
	}
	if len(groupIDs) == 0 {
		return data, nil
	}

	if err := db.Table("user_group_members ugm").
		Select(`ugm.user_group_id, u.id AS user_id, u.user_key, u.username,
			u.avatar_url, u.department, u.status`).
		Joins("JOIN users u ON u.id = ugm.user_id AND u.deleted_at IS NULL AND u.status = 'ACTIVE'").
		Where("ugm.user_group_id IN ? AND ugm.deleted_at IS NULL", groupIDs).
		Order("ugm.user_group_id ASC, u.id ASC").
		Scan(&data.members).Error; err != nil {
		return data, fmt.Errorf("load group members: %w", err)
	}
	userIDs := make([]string, 0)
	for _, member := range data.members {
		userIDs = append(userIDs, member.UserID)
	}
	userIDs = sortedUnique(userIDs)
	if len(userIDs) > 0 {
		if err := db.Table("user_roles ur").
			Select("ur.user_id, r.id AS role_id, r.role_key, r.name AS role_name").
			Joins("JOIN roles r ON r.id = ur.role_id AND r.deleted_at IS NULL AND r.status = 'ACTIVE'").
			Where("ur.user_id IN ? AND ur.deleted_at IS NULL", userIDs).
			Order("ur.user_id ASC, r.sort_order ASC, r.role_key ASC").
			Scan(&data.userRoles).Error; err != nil {
			return data, fmt.Errorf("load user roles: %w", err)
		}
	}
	if err := db.Table("role_assignments").
		Select("user_group_id, role_type, resource_id, expires_at").
		Where("user_group_id IN ? AND deleted_at IS NULL AND (expires_at IS NULL OR expires_at > ?)", groupIDs, time.Now().UTC()).
		Order("user_group_id ASC, role_type ASC, resource_id ASC").
		Scan(&data.roles).Error; err != nil {
		return data, fmt.Errorf("load role assignments: %w", err)
	}
	if err := db.Table("business_user_group_permissions").
		Select("user_group_id, business_id, permission_group_id").
		Where("user_group_id IN ? AND business_id = ? AND deleted_at IS NULL", groupIDs, businessID).
		Order("user_group_id ASC, permission_group_id ASC").
		Scan(&data.bindings).Error; err != nil {
		return data, fmt.Errorf("load business bindings: %w", err)
	}

	permissionGroupIDs := make([]string, 0)
	for _, binding := range data.bindings {
		if binding.PermissionGroupID.Valid {
			permissionGroupIDs = append(permissionGroupIDs, binding.PermissionGroupID.String)
		}
	}
	permissionGroupIDs = sortedUnique(permissionGroupIDs)
	if len(permissionGroupIDs) > 0 {
		if err := db.Table("permission_groups pg").
			Select(`pg.id AS permission_group_id, pg.group_key, pg.name AS group_name,
				pg.group_type, pg.category, pg.operation_type AS group_operation,
				pi.id AS permission_item_id, pi.item_key, pi.name AS item_name,
				pi.api_path, pi.http_method, pi.resource_type,
				pi.operation_type AS item_operation`).
			Joins("LEFT JOIN permission_group_items pgi ON pgi.group_id = pg.id AND pgi.deleted_at IS NULL").
			Joins("LEFT JOIN permission_items pi ON pi.id = pgi.permission_item_id AND pi.deleted_at IS NULL").
			Where("pg.id IN ? AND pg.deleted_at IS NULL", permissionGroupIDs).
			Order("pg.id ASC, pi.item_key ASC, pi.id ASC").
			Scan(&data.permissions).Error; err != nil {
			return data, fmt.Errorf("load permission catalog: %w", err)
		}
	}
	return data, nil
}

func assembleBusinessPermission(data businessPermissionData) contract.BusinessPermissionPayload {
	payload := contract.BusinessPermissionPayload{
		SchemaVersion: "1",
		SpaceID:       data.spaceID,
		Business: contract.PermissionBusiness{
			BusinessID:       data.business.ID,
			Name:             data.business.Name,
			ParentBusinessID: data.business.ParentID.String,
			Status:           data.business.Status,
			Deleted:          data.business.DeletedAt.Valid,
			Members:          []contract.PermissionBusinessMember{},
		},
		Users:            []contract.PermissionUser{},
		Groups:           []contract.PermissionGroupBinding{},
		PermissionGroups: []contract.PermissionGroup{},
	}
	if data.business.DeletedAt.Valid {
		return payload
	}

	usersByID := make(map[string]contract.PermissionUser)
	membersByGroup := make(map[string][]string)
	userRolesByUser := make(map[string][]contract.PermissionUserRole)
	for _, member := range data.members {
		usersByID[member.UserID] = contract.PermissionUser{
			UserID: member.UserID, UserKey: member.UserKey, Username: member.Username,
			AvatarURL: member.AvatarURL.String, Department: member.Department.String, Status: member.Status,
		}
		membersByGroup[member.UserGroupID] = append(membersByGroup[member.UserGroupID], member.UserID)
	}
	for _, role := range data.userRoles {
		userRolesByUser[role.UserID] = append(userRolesByUser[role.UserID], contract.PermissionUserRole{
			RoleID: role.RoleID, RoleKey: role.RoleKey, RoleName: role.RoleName,
		})
	}

	rolesByGroup := make(map[string][]contract.PermissionRoleAssignment)
	for _, role := range data.roles {
		var expiresAt *int64
		if role.ExpiresAt.Valid {
			value := role.ExpiresAt.Time.UTC().Unix()
			expiresAt = &value
		}
		rolesByGroup[role.UserGroupID] = append(rolesByGroup[role.UserGroupID], contract.PermissionRoleAssignment{
			RoleType: role.RoleType, ResourceID: role.ResourceID.String, ExpiresAt: expiresAt,
		})
	}
	bindingsByGroup := make(map[string][]contract.PermissionBusinessBinding)
	for _, binding := range data.bindings {
		bindingsByGroup[binding.UserGroupID] = append(bindingsByGroup[binding.UserGroupID], contract.PermissionBusinessBinding{
			BusinessID: binding.BusinessID, PermissionGroupID: binding.PermissionGroupID.String,
		})
	}
	for _, group := range data.groups {
		roles := rolesByGroup[group.ID]
		if roles == nil {
			roles = []contract.PermissionRoleAssignment{}
		}
		bindings := bindingsByGroup[group.ID]
		if bindings == nil {
			bindings = []contract.PermissionBusinessBinding{}
		}
		payload.Groups = append(payload.Groups, contract.PermissionGroupBinding{
			GroupID: group.ID, SpaceID: group.SpaceID.String, Name: group.Name, GroupType: group.GroupType,
			MemberIDs: sortedUnique(membersByGroup[group.ID]), RoleAssignments: roles, BusinessPermissions: bindings,
		})
	}

	permissionKeysByGroup := make(map[string][]string)
	permissionGroupIndexes := make(map[string]int)
	for _, row := range data.permissions {
		index, exists := permissionGroupIndexes[row.PermissionGroupID]
		if !exists {
			index = len(payload.PermissionGroups)
			permissionGroupIndexes[row.PermissionGroupID] = index
			payload.PermissionGroups = append(payload.PermissionGroups, contract.PermissionGroup{
				PermissionGroupID: row.PermissionGroupID, GroupKey: row.GroupKey, Name: row.GroupName,
				GroupType: row.GroupType, Category: row.Category.String, OperationType: row.GroupOperation.String,
				Permissions: []contract.PermissionItem{},
			})
		}
		if !row.PermissionItemID.Valid {
			continue
		}
		payload.PermissionGroups[index].Permissions = append(payload.PermissionGroups[index].Permissions, contract.PermissionItem{
			PermissionItemID: row.PermissionItemID.String, ItemKey: row.ItemKey.String, Name: row.ItemName.String,
			APIPath: row.APIPath.String, HTTPMethod: row.HTTPMethod.String,
			ResourceType: row.ResourceType.String, OperationType: row.ItemOperation.String,
		})
		permissionKeysByGroup[row.PermissionGroupID] = append(permissionKeysByGroup[row.PermissionGroupID], row.ItemKey.String)
	}

	type access struct{ sources, groups, permissionGroups, permissionKeys []string }
	accessByUser := make(map[string]*access)
	add := func(userID, groupID, source, permissionGroupID string) {
		item := accessByUser[userID]
		if item == nil {
			item = &access{}
			accessByUser[userID] = item
		}
		item.sources = append(item.sources, source)
		item.groups = append(item.groups, groupID)
		if permissionGroupID != "" {
			item.permissionGroups = append(item.permissionGroups, permissionGroupID)
			item.permissionKeys = append(item.permissionKeys, permissionKeysByGroup[permissionGroupID]...)
		}
	}
	for _, binding := range data.bindings {
		for _, userID := range membersByGroup[binding.UserGroupID] {
			add(userID, binding.UserGroupID, "BUSINESS_GROUP", binding.PermissionGroupID.String)
		}
	}
	for _, role := range data.roles {
		source := ""
		if role.RoleType == "SYSTEM_ADMIN" {
			source = "SYSTEM_ADMIN"
		} else if role.RoleType == "SPACE_ADMIN" && role.ResourceID.Valid && role.ResourceID.String == data.spaceID {
			source = "SPACE_ADMIN"
		}
		if source != "" {
			for _, userID := range membersByGroup[role.UserGroupID] {
				add(userID, role.UserGroupID, source, "")
			}
		}
	}
	userIDs := make([]string, 0, len(accessByUser))
	for userID := range accessByUser {
		userIDs = append(userIDs, userID)
	}
	sort.Strings(userIDs)
	for _, userID := range userIDs {
		item := accessByUser[userID]
		payload.Users = append(payload.Users, usersByID[userID])
		payload.Business.Members = append(payload.Business.Members, contract.PermissionBusinessMember{
			UserID: userID, Roles: nonNilUserRoles(userRolesByUser[userID]), AccessSources: sortedUnique(item.sources), UserGroupIDs: sortedUnique(item.groups),
			PermissionGroupIDs: sortedUnique(item.permissionGroups), PermissionKeys: sortedUnique(item.permissionKeys),
		})
	}
	return payload
}

func nonNilUserRoles(roles []contract.PermissionUserRole) []contract.PermissionUserRole {
	if roles == nil {
		return []contract.PermissionUserRole{}
	}
	return roles
}

func sortedUnique(values []string) []string {
	result := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}
