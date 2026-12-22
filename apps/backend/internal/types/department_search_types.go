package types

// 本文件是 “支持按部门搜索人员” 的可导入类型合约。
// 来源：平台任务 f8607911-8503-43b1-85c2-12eadedb511f
// 对应合约文档：docs/specs/FEAT-2f3a-users-search-by-department.spec.md

// LarkDepartmentAlias 是 lark_department_aliases 表的领域结构（与 GORM model 解耦）。
type LarkDepartmentAlias struct {
	ID               string `json:"id"`
	LarkDepartmentID string `json:"lark_department_id"`
	DepartmentName   string `json:"department_name"`
	DisplayName      string `json:"display_name,omitempty"`
	SortOrder        int    `json:"sort_order"`
	IsActive         bool   `json:"is_active"`
	CreatedAt        string `json:"created_at"`
	UpdatedAt        string `json:"updated_at"`
}

// LarkOpenAPITenantAccessTokenResp is POST /open-apis/auth/v3/tenant_access_token/internal response payload.
// Note: tenant_access_token is sensitive and must never be logged.
type LarkOpenAPITenantAccessTokenResp struct {
	Code              int    `json:"code"`
	Msg               string `json:"msg"`
	TenantAccessToken string `json:"tenant_access_token"`
	Expire            int    `json:"expire"`
}

// LarkOpenAPIResp is a common envelope for Lark Open API responses.
// Some endpoints use msg, others use message; we keep minimal fields used by this feature.
type LarkOpenAPIResp struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
}

// LarkDepartmentUser is the minimal user shape returned by find_by_department that we rely on.
type LarkDepartmentUser struct {
	Name   string `json:"name"`
	EnName string `json:"en_name,omitempty"`
	OpenID string `json:"open_id,omitempty"`
}

type LarkFindUsersByDepartmentData struct {
	HasMore   bool                 `json:"has_more"`
	PageToken string               `json:"page_token,omitempty"`
	Items     []LarkDepartmentUser `json:"items"`
}

// LarkFindUsersByDepartmentResp is GET /open-apis/contact/v3/users/find_by_department response payload.
type LarkFindUsersByDepartmentResp struct {
	Code int                           `json:"code"`
	Msg  string                        `json:"msg"`
	Data LarkFindUsersByDepartmentData `json:"data"`
}
