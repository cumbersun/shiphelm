// Package contract contains importable event payload contracts.
//
// Contract source: docs/specs/FEAT-a7c4-nexus-permission-topology.spec.md
// Requirement source: user correction on 2026-08-20: one business mutation
// must only assemble that business line's permission data.
package contract

type BusinessPermissionPayload struct {
	SchemaVersion    string                   `json:"schemaVersion"`
	SpaceID          string                   `json:"spaceId"`
	Business         PermissionBusiness       `json:"business"`
	Users            []PermissionUser         `json:"users"`
	Groups           []PermissionGroupBinding `json:"groups"`
	PermissionGroups []PermissionGroup        `json:"permissionGroups"`
}

type PermissionBusiness struct {
	BusinessID       string                     `json:"businessId"`
	Name             string                     `json:"name"`
	ParentBusinessID string                     `json:"parentBusinessId,omitempty"`
	Status           string                     `json:"status"`
	Deleted          bool                       `json:"deleted"`
	Members          []PermissionBusinessMember `json:"members"`
}

type PermissionUser struct {
	UserID     string `json:"userId"`
	UserKey    string `json:"userKey"`
	Username   string `json:"username"`
	AvatarURL  string `json:"avatarUrl,omitempty"`
	Department string `json:"department,omitempty"`
	Status     string `json:"status"`
}

type PermissionBusinessMember struct {
	UserID             string               `json:"userId"`
	Roles              []PermissionUserRole `json:"roles"`
	AccessSources      []string             `json:"accessSources"`
	UserGroupIDs       []string             `json:"userGroupIds"`
	PermissionGroupIDs []string             `json:"permissionGroupIds"`
	PermissionKeys     []string             `json:"permissionKeys"`
}

type PermissionUserRole struct {
	RoleID   string `json:"roleId"`
	RoleKey  string `json:"roleKey"`
	RoleName string `json:"roleName"`
}

type UserGroupPermissionPayload struct {
	SchemaVersion   string                    `json:"schemaVersion"`
	SpaceID         string                    `json:"spaceId,omitempty"`
	Group           PermissionUserGroup       `json:"group"`
	InheritedAccess PermissionInheritedAccess `json:"inheritedAccess"`
}

type PermissionInheritedAccess struct {
	SystemAdminGroupIDs []string `json:"systemAdminGroupIds"`
	SpaceAdminGroupIDs  []string `json:"spaceAdminGroupIds"`
}

type PermissionUserGroup struct {
	GroupID             string                      `json:"groupId"`
	SpaceID             string                      `json:"spaceId,omitempty"`
	Name                string                      `json:"name"`
	Description         string                      `json:"description,omitempty"`
	GroupType           string                      `json:"groupType"`
	Deleted             bool                        `json:"deleted"`
	Members             []PermissionGroupMember     `json:"members"`
	BusinessPermissions []PermissionBusinessBinding `json:"businessPermissions"`
}

type PermissionGroupMember struct {
	PermissionUser
	Roles []PermissionUserRole `json:"roles"`
}

type PermissionGroupBinding struct {
	GroupID             string                      `json:"groupId"`
	SpaceID             string                      `json:"spaceId,omitempty"`
	Name                string                      `json:"name"`
	GroupType           string                      `json:"groupType"`
	MemberIDs           []string                    `json:"memberIds"`
	RoleAssignments     []PermissionRoleAssignment  `json:"roleAssignments"`
	BusinessPermissions []PermissionBusinessBinding `json:"businessPermissions"`
}

type PermissionRoleAssignment struct {
	RoleType   string `json:"roleType"`
	ResourceID string `json:"resourceId,omitempty"`
	ExpiresAt  *int64 `json:"expiresAt"`
}

type PermissionBusinessBinding struct {
	BusinessID        string `json:"businessId"`
	PermissionGroupID string `json:"permissionGroupId,omitempty"`
}

type PermissionGroup struct {
	PermissionGroupID string           `json:"permissionGroupId"`
	GroupKey          string           `json:"groupKey"`
	Name              string           `json:"name"`
	GroupType         string           `json:"groupType"`
	Category          string           `json:"category,omitempty"`
	OperationType     string           `json:"operationType,omitempty"`
	Permissions       []PermissionItem `json:"permissions"`
}

type PermissionItem struct {
	PermissionItemID string `json:"permissionItemId"`
	ItemKey          string `json:"itemKey"`
	Name             string `json:"name"`
	APIPath          string `json:"apiPath,omitempty"`
	HTTPMethod       string `json:"httpMethod,omitempty"`
	ResourceType     string `json:"resourceType,omitempty"`
	OperationType    string `json:"operationType,omitempty"`
}
