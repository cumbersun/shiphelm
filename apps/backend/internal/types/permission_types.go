package types

// PermissionGroup 权限组
type PermissionGroup struct {
	ID                string             `json:"id"`                // 权限组 ID
	GroupKey          string             `json:"groupKey"`          // 权限组唯一标识
	Name              string             `json:"name"`              // 权限组名称
	GroupType         string             `json:"groupType"`         // 分组类型：RESOURCE/OPERATION/CUSTOM
	Category          string             `json:"category,omitempty"` // 资源分类（group_type=RESOURCE 时使用）
	OperationType     string             `json:"operationType,omitempty"` // 操作类型（group_type=OPERATION 时使用）
	Description       string             `json:"description,omitempty"`   // 权限组描述
	PermissionItemCount int64            `json:"permissionItemCount,omitempty"` // 权限项数量（仅在详情接口返回）
	PermissionItems   []PermissionItem   `json:"permissionItems,omitempty"`   // 权限项列表（仅在详情接口返回）
	CreatedAt         int64              `json:"createdAt"`         // 创建时间（Unix 时间戳）
	UpdatedAt         int64              `json:"updatedAt"`         // 更新时间（Unix 时间戳）
}

// PermissionItem 权限项
type PermissionItem struct {
	ID             string `json:"id"`             // 权限项 ID
	ItemKey        string `json:"itemKey"`        // 权限项唯一标识
	Name           string `json:"name"`           // 权限项名称
	APIPath        string `json:"apiPath"`        // API 路径
	HTTPMethod     string `json:"httpMethod"`     // HTTP 方法
	ResourceType   string `json:"resourceType"`   // 资源类型
	OperationType  string `json:"operationType"`  // 操作类型
	Description    string `json:"description,omitempty"` // 权限项描述
	CreatedAt      int64  `json:"createdAt"`      // 创建时间（Unix 时间戳）
	UpdatedAt      int64  `json:"updatedAt"`      // 更新时间（Unix 时间戳）
}

// CreatePermissionGroupRequest 创建权限组请求
type CreatePermissionGroupRequest struct {
	GroupKey      string `json:"groupKey"`      // 权限组唯一标识
	Name          string `json:"name"`          // 权限组名称
	GroupType     string `json:"groupType"`     // 分组类型：RESOURCE/OPERATION/CUSTOM
	Category      string `json:"category,omitempty"`      // 资源分类（group_type=RESOURCE 时必填）
	OperationType string `json:"operationType,omitempty"` // 操作类型（group_type=OPERATION 时必填）
	Description   string `json:"description,omitempty"`   // 权限组描述
}

// UpdatePermissionGroupRequest 更新权限组请求（PATCH；字段须 optional 供 httpx.Parse）
type UpdatePermissionGroupRequest struct {
	Name        string `json:"name,optional"`        // 权限组名称
	Description string `json:"description,optional"` // 权限组描述
}

// AddPermissionItemToGroupRequest 添加权限项到权限组请求
type AddPermissionItemToGroupRequest struct {
	PermissionItemID string `json:"permissionItemId"` // 权限项 ID
}

// PermissionGroupListResponse 权限组列表响应
type PermissionGroupListResponse struct {
	List     []PermissionGroup `json:"list"`
	Total    int64             `json:"total"`
	Page     int               `json:"page"`
	PageSize int               `json:"pageSize"`
}

// PermissionItemListResponse 权限项列表响应
type PermissionItemListResponse struct {
	List     []PermissionItem `json:"list"`
	Total    int64            `json:"total"`
	Page     int              `json:"page"`
	PageSize int              `json:"pageSize"`
}
