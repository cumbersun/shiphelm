package types

// UserGroupBusinessPermission 用户组与业务线（及可选权限组）绑定，对应 business_user_group_permissions。
// 创建 / PATCH 写入时仅需 businessId 与可选 permissionGroupId；名称类字段由服务端忽略或回填。
type UserGroupBusinessPermission struct {
	BusinessID          string `json:"businessId"`
	BusinessName        string `json:"businessName,optional"`
	ParentBusinessID    string `json:"parentBusinessId,optional"`
	ParentBusinessName  string `json:"parentBusinessName,optional"`
	PermissionGroupID   string `json:"permissionGroupId,optional"`
	PermissionGroupName string `json:"permissionGroupName,optional"`
}

// UserGroup 用户组
type UserGroup struct {
	ID                  string                        `json:"id"`                            // 用户组 ID
	SpaceID             string                        `json:"spaceId,omitempty"`             // 所属空间 ID（NULL 表示系统级）
	SpaceName           string                        `json:"spaceName,omitempty"`           // 空间名称
	Name                string                        `json:"name"`                          // 用户组名称
	Description         string                        `json:"description,omitempty"`         // 用户组描述
	GroupType           string                        `json:"groupType"`                     // 用户组类型：NORMAL/SYSTEM_ADMIN/SPACE_ADMIN
	MemberCount         int64                         `json:"memberCount,omitempty"`         // 成员数量（仅在详情接口返回）
	BusinessPermissions []UserGroupBusinessPermission `json:"businessPermissions,omitempty"` // 业务线绑定（列表/详情/创建/更新返回）
	CreatedBy           string                        `json:"createdBy"`                     // 创建人 ID
	CreatedByName       string                        `json:"createdByName,omitempty"`       // 创建人名称
	CreatedByAvatarURL  string                        `json:"createdByAvatarUrl,omitempty"`  // 创建人头像
	CreatedAt           int64                         `json:"createdAt"`                     // 创建时间（Unix 时间戳）
	UpdatedAt           int64                         `json:"updatedAt"`                     // 更新时间（Unix 时间戳）
}

// UserGroupMember 用户组成员
type UserGroupMember struct {
	ID           string `json:"id"`                     // 成员关系 ID
	UserGroupID  string `json:"userGroupId"`            // 用户组 ID
	UserID       string `json:"userId"`                 // 用户 ID
	UserKey      string `json:"userKey"`                // 用户标识（username）
	Username     string `json:"username"`               // 用户名称
	AvatarURL    string `json:"avatarUrl,omitempty"`    // 头像 URL
	Department   string `json:"department,omitempty"`   // 部门
	JoinedBy     string `json:"joinedBy"`               // 添加人 ID
	JoinedByName string `json:"joinedByName,omitempty"` // 添加人名称
	JoinedAt     int64  `json:"joinedAt"`               // 加入时间（Unix 时间戳）
}

// CreateUserGroupRequest 创建用户组请求
type CreateUserGroupRequest struct {
	SpaceID             string                        `json:"spaceId,omitempty"`            // 所属空间 ID（NULL 表示系统级）
	Name                string                        `json:"name"`                         // 用户组名称
	Description         string                        `json:"description,omitempty"`        // 用户组描述
	GroupType           string                        `json:"groupType,omitempty"`          // 用户组类型：NORMAL/SYSTEM_ADMIN/SPACE_ADMIN
	BusinessPermissions []UserGroupBusinessPermission `json:"businessPermissions,optional"` // 非空时写入 business_user_group_permissions；此时 spaceId 必填
}

// UpdateUserGroupRequest 更新用户组请求（PATCH 部分字段；须带 optional 供 httpx.Parse 识别，否则缺字段会报 "is not set"）
type UpdateUserGroupRequest struct {
	Name        string `json:"name,optional"`        // 用户组名称
	Description string `json:"description,optional"` // 用户组描述
	GroupType   string `json:"groupType,optional"`   // 用户组类型：NORMAL/SYSTEM_ADMIN/SPACE_ADMIN
	// 使用 [] 而非 *[]：go-zero mapping 对 *[]T 会把元素当成「内层切片」解析，导致 PATCH 传 object[] 报 type mismatch。
	BusinessPermissions []UserGroupBusinessPermission `json:"businessPermissions,optional"` // 出现在 JSON 中（含 []）则全量替换绑定；省略则 nil，不修改绑定
}

// AddUserGroupMemberRequest 添加用户组成员请求
type AddUserGroupMemberRequest struct {
	UserID string `json:"userId"` // 用户 ID
}

// UserGroupListResponse 用户组列表响应
type UserGroupListResponse struct {
	List     []UserGroup `json:"list"`
	Total    int64       `json:"total"`
	Page     int         `json:"page"`
	PageSize int         `json:"pageSize"`
}

// UserGroupMemberListResponse 用户组成员列表响应
type UserGroupMemberListResponse struct {
	List     []UserGroupMember `json:"list"`
	Total    int64             `json:"total"`
	Page     int               `json:"page"`
	PageSize int               `json:"pageSize"`
}
