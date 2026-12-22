package types

// RoleAssignment 角色授权（授权给用户组，不直接给用户）
type RoleAssignment struct {
	ID            string  `json:"id"`                      // 授权 ID
	RoleType      string  `json:"roleType"`                // 授权类型：SYSTEM_ADMIN/SPACE_ADMIN
	ResourceID    string  `json:"resourceId,omitempty"`    // 资源 ID（SPACE_ADMIN 时为空间 ID）
	ResourceName  string  `json:"resourceName,omitempty"`  // 资源名称
	UserGroupID   string  `json:"userGroupId"`             // 关联的用户组 ID（必填）
	UserGroupName string  `json:"userGroupName,omitempty"` // 用户组名称
	GrantedBy     string  `json:"grantedBy"`               // 授权人 ID
	GrantedByName string  `json:"grantedByName,omitempty"` // 授权人名称
	GrantedAt     int64   `json:"grantedAt"`               // 授权时间（Unix 时间戳）
	ExpiresAt     *int64  `json:"expiresAt,omitempty"`     // 过期时间（NULL 表示永不过期）
}

// CreateRoleAssignmentRequest 添加角色授权请求（授权给用户组）
type CreateRoleAssignmentRequest struct {
	RoleType    string `json:"roleType"`              // 授权类型：SYSTEM_ADMIN/SPACE_ADMIN（必填）
	ResourceID  string `json:"resourceId,omitempty"`  // 资源 ID（SPACE_ADMIN 时必填）
	UserGroupID string `json:"userGroupId"`           // 关联的用户组 ID（必填）
	ExpiresAt   *int64 `json:"expiresAt,omitempty"`   // 过期时间（秒级时间戳）
}

// RoleAssignmentListResponse 角色授权列表响应
type RoleAssignmentListResponse struct {
	List     []RoleAssignment `json:"list"`
	Total    int64            `json:"total"`
	Page     int              `json:"page"`
	PageSize int              `json:"pageSize"`
}

// UserRole 用户角色（用于查询用户的角色列表）
type UserRole struct {
	ID            string  `json:"id"`                      // 授权 ID
	RoleType      string  `json:"roleType"`                // 授权类型
	ResourceID    string  `json:"resourceId,omitempty"`    // 资源 ID
	ResourceName  string  `json:"resourceName,omitempty"`  // 资源名称
	UserGroupID   string  `json:"userGroupId,omitempty"`   // 关联的用户组 ID
	UserGroupName string  `json:"userGroupName,omitempty"` // 用户组名称
	GrantedAt     int64   `json:"grantedAt"`               // 授权时间
	ExpiresAt     *int64  `json:"expiresAt,omitempty"`     // 过期时间
}

// UserRoleListResponse 用户角色列表响应
type UserRoleListResponse struct {
	List []UserRole `json:"list"`
}
