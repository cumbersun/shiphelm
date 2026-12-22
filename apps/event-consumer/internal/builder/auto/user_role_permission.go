package auto

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"gateai_aicp/apps/event-consumer/internal/builder"
	"gateai_aicp/apps/event-consumer/internal/contract"
)

func init() {
	builder.Register("user_role_permission", buildUserRolePermission)
}

type userRolePermissionItem struct {
	UserID string `json:"userId"`
}

type userRolePermissionUserRow struct {
	UserID     string
	UserKey    string
	Username   string
	AvatarURL  sql.NullString
	Department sql.NullString
	Status     string
}

type userRolePermissionAssignmentRow struct {
	UserID           string
	RoleAssignmentID string
	RoleType         string
	ResourceID       sql.NullString
	ResourceName     sql.NullString
	UserGroupID      string
}

type userRolePermissionRoleRow struct {
	UserID   string
	RoleID   string
	RoleKey  string
	RoleName string
}

func buildUserRolePermission(
	ctx context.Context,
	bctx *builder.BuilderContext,
	resourceID string,
	_ string,
	base map[string]any,
) (map[string]any, error) {
	userIDs, err := userRolePermissionUserIDs(base["items"])
	if err != nil {
		return nil, err
	}
	if len(userIDs) == 0 {
		return nil, fmt.Errorf("role management event contains no user ids")
	}

	db := bctx.DB.WithContext(ctx)
	var users []userRolePermissionUserRow
	if err := db.Table("users").
		Select("id AS user_id, user_key, username, avatar_url, department, status").
		Where("id IN ? AND deleted_at IS NULL", userIDs).
		Scan(&users).Error; err != nil {
		return nil, fmt.Errorf("load role management users: %w", err)
	}

	var roles []userRolePermissionRoleRow
	if err := db.Table("user_roles ur").
		Select("ur.user_id, r.id AS role_id, r.role_key, r.name AS role_name").
		Joins("JOIN roles r ON r.id = ur.role_id AND r.deleted_at IS NULL AND r.status = 'ACTIVE'").
		Where("ur.user_id IN ? AND ur.deleted_at IS NULL", userIDs).
		Where("r.role_key <> 'OWNER'").
		Order("ur.user_id ASC, r.sort_order ASC, r.role_key ASC").
		Scan(&roles).Error; err != nil {
		return nil, fmt.Errorf("load role management staff roles: %w", err)
	}

	var assignments []userRolePermissionAssignmentRow
	if err := db.Table("user_group_members ugm").
		Select(`ugm.user_id, ra.id AS role_assignment_id, ra.role_type,
			ra.resource_id, s.name AS resource_name, ra.user_group_id`).
		Joins("JOIN user_groups ug ON ug.id = ugm.user_group_id AND ug.deleted_at IS NULL").
		Joins("JOIN role_assignments ra ON ra.user_group_id = ug.id AND ra.deleted_at IS NULL").
		Joins("LEFT JOIN spaces s ON s.id = ra.resource_id AND s.deleted_at IS NULL").
		Where("ugm.user_id IN ? AND ugm.deleted_at IS NULL", userIDs).
		Where("ra.role_type IN ?", []string{"SYSTEM_ADMIN", "SPACE_ADMIN", "OWNER"}).
		Where("ra.expires_at IS NULL OR ra.expires_at > NOW()").
		Scan(&assignments).Error; err != nil {
		return nil, fmt.Errorf("load managed role assignments: %w", err)
	}

	payload := assembleUserRolePermission(
		strings.TrimSpace(resourceID),
		strings.TrimSpace(stringValue(base["spaceId"])),
		userIDs,
		users,
		roles,
		assignments,
	)
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal user role permission payload: %w", err)
	}
	var fields map[string]any
	if err := json.Unmarshal(encoded, &fields); err != nil {
		return nil, fmt.Errorf("decode user role permission payload: %w", err)
	}
	for key := range base {
		delete(base, key)
	}
	for key, value := range fields {
		base[key] = value
	}
	return base, nil
}

func userRolePermissionUserIDs(value any) ([]string, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("marshal role management items: %w", err)
	}
	var items []userRolePermissionItem
	if err := json.Unmarshal(encoded, &items); err != nil {
		return nil, fmt.Errorf("decode role management items: %w", err)
	}
	seen := make(map[string]struct{}, len(items))
	userIDs := make([]string, 0, len(items))
	for _, item := range items {
		userID := strings.TrimSpace(item.UserID)
		if userID == "" {
			continue
		}
		if _, ok := seen[userID]; ok {
			continue
		}
		seen[userID] = struct{}{}
		userIDs = append(userIDs, userID)
	}
	return userIDs, nil
}

func assembleUserRolePermission(
	changeID string,
	spaceID string,
	userIDs []string,
	users []userRolePermissionUserRow,
	roles []userRolePermissionRoleRow,
	assignments []userRolePermissionAssignmentRow,
) contract.UserRolePermissionPayload {
	usersByID := make(map[string]userRolePermissionUserRow, len(users))
	for _, user := range users {
		usersByID[user.UserID] = user
	}
	rolesByUser := make(map[string][]contract.PermissionUserRole, len(userIDs))
	for _, role := range roles {
		rolesByUser[role.UserID] = append(rolesByUser[role.UserID], contract.PermissionUserRole{
			RoleID: role.RoleID, RoleKey: role.RoleKey, RoleName: role.RoleName,
		})
	}
	assignmentsByUser := make(map[string][]contract.ManagedRoleAssignment, len(userIDs))
	seenAssignments := make(map[string]struct{}, len(assignments))
	for _, assignment := range assignments {
		key := assignment.UserID + "\x00" + assignment.RoleAssignmentID
		if _, ok := seenAssignments[key]; ok {
			continue
		}
		seenAssignments[key] = struct{}{}
		assignmentsByUser[assignment.UserID] = append(assignmentsByUser[assignment.UserID], contract.ManagedRoleAssignment{
			RoleAssignmentID: assignment.RoleAssignmentID,
			RoleType:         assignment.RoleType,
			ResourceID:       assignment.ResourceID.String,
			ResourceName:     assignment.ResourceName.String,
			UserGroupID:      assignment.UserGroupID,
		})
	}
	for userID := range assignmentsByUser {
		sort.Slice(assignmentsByUser[userID], func(i, j int) bool {
			left, right := assignmentsByUser[userID][i], assignmentsByUser[userID][j]
			if left.RoleType != right.RoleType {
				return left.RoleType < right.RoleType
			}
			if left.ResourceID != right.ResourceID {
				return left.ResourceID < right.ResourceID
			}
			return left.RoleAssignmentID < right.RoleAssignmentID
		})
	}

	payload := contract.UserRolePermissionPayload{
		SchemaVersion: "1",
		SpaceID:       spaceID,
		ChangeID:      changeID,
		Users:         make([]contract.UserManagedRoleSnapshot, 0, len(userIDs)),
		Trigger: contract.UserRolePermissionTrigger{
			ResourceType: "user_role_scope",
			ResourceIDs:  append([]string(nil), userIDs...),
		},
	}
	for _, userID := range userIDs {
		user := usersByID[userID]
		roleAssignments := assignmentsByUser[userID]
		if roleAssignments == nil {
			roleAssignments = []contract.ManagedRoleAssignment{}
		}
		staffRoles := rolesByUser[userID]
		if staffRoles == nil {
			staffRoles = []contract.PermissionUserRole{}
		}
		payload.Users = append(payload.Users, contract.UserManagedRoleSnapshot{
			PermissionUser: contract.PermissionUser{
				UserID: userID, UserKey: user.UserKey, Username: user.Username,
				AvatarURL: user.AvatarURL.String, Department: user.Department.String, Status: user.Status,
			},
			Roles:       staffRoles,
			Assignments: roleAssignments,
		})
	}
	return payload
}
