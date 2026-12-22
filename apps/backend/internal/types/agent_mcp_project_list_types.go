package types

// AgentProjectListRequest defines the allowlisted filters for the unpaginated
// Agent MCP project list endpoint.
type AgentProjectListRequest struct {
	View          *string  `json:"view,omitempty"`
	Statuses      []string `json:"statuses,omitempty"`
	Priorities    []string `json:"priorities,omitempty"` // Legacy API compatibility.
	ProjectLevels []string `json:"project_levels,omitempty"`
	Name          *string  `json:"name,omitempty"`
	ProjectID     *string  `json:"project_id,omitempty"`
	SpaceID       *string  `json:"space_id,omitempty"`
	BusinessID    *string  `json:"business_id,omitempty"`
	// REQ-9603：以下筛选支撑「最近两周新增 / 存在风险 / 和某主题相关」三类问法。
	// CreatedFrom / CreatedTo 是 YYYY-MM-DD 的闭区间，按 Asia/Shanghai 的自然日比较。
	CreatedFrom    *string  `json:"created_from,omitempty"`
	CreatedTo      *string  `json:"created_to,omitempty"`
	HealthStatuses []string `json:"health_statuses,omitempty"`
	// Keyword 在名称、描述、背景、业务目标里做不分大小写的子串匹配（不是语义检索）。
	Keyword *string `json:"keyword,omitempty"`
	// Sort 取 updated_at（默认）或 created_at，均为倒序。
	Sort *string `json:"sort,omitempty"`
	// SpaceScope 决定不传 space_id 时查哪些空间：all=调用者有权限的全部空间，current=当前页面所在空间。
	// 不传时：带创建日期/健康度/关键词筛选（或按 project_id 精确查）默认 all，其余默认 current。
	// 这是提需求的 PMO 定的口径：这三类问题默认跨空间看，只看某个空间时会明确说。
	SpaceScope *string `json:"space_scope,omitempty"`
}

// AgentProjectListResponse is an unpaginated, fixed-field project list.
type AgentProjectListResponse struct {
	Total    int                    `json:"total"`
	Projects []AgentProjectListItem `json:"projects"`
	// SpaceScope 回显这次实际查的范围：all=有权限的全部空间，space=单个空间。
	// 不回显的话，模型只能猜，会把跨空间结果说成"当前空间下"。
	SpaceScope string `json:"space_scope"`
	// ScopeNote 只在服务端改写了调用方给的范围时出现，告诉模型发生了什么、想要另一种范围该怎么传。
	ScopeNote string `json:"scope_note,omitempty"`
}

// AgentProjectListItem is the fixed basic project projection exposed to MCP
// callers. It intentionally excludes members and extra payloads; the
// description is only an excerpt here (full text lives in project.get).
type AgentProjectListItem struct {
	ID           string `json:"id"`
	ProjectKey   string `json:"project_key"`
	ProjectCode  string `json:"project_code"`
	Name         string `json:"name"`
	Status       string `json:"status"`
	Priority     string `json:"-"` // Legacy internal projection; projects expose their level.
	ProjectLevel string `json:"project_level"`
	ProjectType  string `json:"project_type"`
	// Space 用指针：库里存在 space_id 为 NULL 的历史项目（test 库 697 条里有 3 条）。
	// 原先无条件构造 AgentObjectRef，空 space_id 会变成 {"id":""}，而 MCP 侧
	// stableObjectRef 要求 id 非空，一条脏数据就让整个 project.list 响应被判非法、
	// 工具彻底不可用（2026-09-02 实测 INTERNAL_ERROR）。没有归属空间就如实给 null。
	Space *AgentObjectRef `json:"space"`
	// Business 保留为发起业务线的兼容字段，新调用方应使用 InitiatingBusiness。
	Business                *AgentObjectRef  `json:"business"`
	InitiatingBusiness      *AgentObjectRef  `json:"initiating_business"`
	LeadBusiness            *AgentObjectRef  `json:"lead_business"`
	CollaborationBusinesses []AgentObjectRef `json:"collaboration_businesses"`
	OwnerUserID             *string          `json:"owner_user_id"`
	PlannedDeliveryDate     *string          `json:"planned_delivery_date"`
	UpdatedAt               string           `json:"updated_at"`
	// REQ-9603：列表直接带出创建时间、健康度、收益达成与描述摘要，
	// 否则「最近新增 / 存在风险」只能筛不能答，模型还得逐个 project.get。
	CreatedAt string `json:"created_at"`
	// HealthStatus 取 enum_configs project/healthStatus 的 key；库里为空按 normal 给。
	HealthStatus string `json:"health_status"`
	// BenefitAchievement 未评估时是空串。
	BenefitAchievement string `json:"benefit_achievement"`
	// Description 在列表里最多 200 个字符，超出以 … 结尾；project.get 返回全文。
	Description string `json:"description"`
}
