package types

// UserRoleScopesQuery is GET /api/user-role-scopes query.
type UserRoleScopesQuery struct {
	UserID   string
	Keyword  string
	SpaceID  string
	Page     int
	PageSize int
}

type UserRoleScopeStaffRole struct {
	RoleID   string `json:"roleId"`
	RoleKey  string `json:"roleKey"`
	RoleName string `json:"roleName"`
}

type UserRoleScopeSpace struct {
	SpaceID   string `json:"spaceId"`
	SpaceName string `json:"spaceName,omitempty"`
}

type UserRoleScopeRoles struct {
	SystemAdmin *UserRoleScopeSystemAdmin `json:"systemAdmin,omitempty"`
	SpaceAdmin  *UserRoleScopeSpaceAdmin  `json:"spaceAdmin,omitempty"`
	Owner       *UserRoleScopeOwner       `json:"owner,omitempty"`
	Staff       *UserRoleScopeStaff       `json:"staff,omitempty"`
}

type UserRoleScopeSystemAdmin struct {
	Enabled bool   `json:"enabled"`
	Source  string `json:"source"` // ROLE_ASSIGNMENT
}

type UserRoleScopeSpaceAdmin struct {
	Spaces []UserRoleScopeSpace `json:"spaces"`
	Source string               `json:"source"` // ROLE_ASSIGNMENT
}

type UserRoleScopeOwner struct {
	Enabled bool   `json:"enabled"`
	Source  string `json:"source"` // ROLE_ASSIGNMENT
}

type UserRoleScopeStaff struct {
	Roles  []UserRoleScopeStaffRole `json:"roles"`
	Source string                   `json:"source"` // LOGIN_BIND
}

type UserRoleScopeItem struct {
	UserID    string             `json:"userId"`
	UserKey   string             `json:"userKey"`
	Username  string             `json:"username"`
	AvatarURL string             `json:"avatarUrl,omitempty"`
	Roles     UserRoleScopeRoles `json:"roles"`
}

type UserRoleScopeListResponse struct {
	List     []UserRoleScopeItem `json:"list"`
	Total    int64               `json:"total"`
	Page     int                 `json:"page,omitempty"`
	PageSize int                 `json:"pageSize,omitempty"`
}

type BatchPutUserRoleScopesRequest struct {
	SpaceID string                      `json:"spaceId,optional"`
	Items   []BatchPutUserRoleScopeItem `json:"items"`
}

type BatchPutUserRoleScopeItem struct {
	UserID             string   `json:"userId"`
	SystemAdmin        bool     `json:"systemAdmin"`
	SpaceAdminSpaceIDs []string `json:"spaceAdminSpaceIds,omitempty"`
	Owner              *bool    `json:"owner,omitempty"`
}

type BatchPutUserRoleScopesResponse struct {
	Results []BatchPutUserRoleScopeResult `json:"results"`
}

type BatchPutUserRoleScopeResult struct {
	UserID string                      `json:"userId"`
	Ok     bool                        `json:"ok"`
	Error  *BatchPutUserRoleScopeError `json:"error,omitempty"`
}

type BatchPutUserRoleScopeError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}
