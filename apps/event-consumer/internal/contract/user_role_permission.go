package contract

type UserRolePermissionPayload struct {
	SchemaVersion string                    `json:"schemaVersion"`
	SpaceID       string                    `json:"spaceId,omitempty"`
	ChangeID      string                    `json:"changeId"`
	Users         []UserManagedRoleSnapshot `json:"users"`
	Trigger       UserRolePermissionTrigger `json:"trigger"`
}

type UserManagedRoleSnapshot struct {
	PermissionUser
	Roles       []PermissionUserRole    `json:"roles"`
	Assignments []ManagedRoleAssignment `json:"assignments"`
}

type ManagedRoleAssignment struct {
	RoleAssignmentID string `json:"roleAssignmentId"`
	RoleType         string `json:"roleType"`
	ResourceID       string `json:"resourceId,omitempty"`
	ResourceName     string `json:"resourceName,omitempty"`
	UserGroupID      string `json:"userGroupId"`
}

type UserRolePermissionTrigger struct {
	ResourceType string   `json:"resourceType"`
	ResourceIDs  []string `json:"resourceIds"`
}
