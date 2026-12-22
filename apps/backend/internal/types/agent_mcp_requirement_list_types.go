package types

type AgentRequirementStatisticsFilter struct {
	Logic    string                             `json:"logic,omitempty"`
	Children []AgentRequirementStatisticsFilter `json:"children,omitempty"`
	Field    string                             `json:"field,omitempty"`
	Operator string                             `json:"operator,omitempty"`
	Value    any                                `json:"value,omitempty"`
}

type AgentRequirementEnteredStages struct {
	From     string   `json:"from"`
	To       string   `json:"to"`
	Statuses []string `json:"statuses"`
}

type AgentStatisticsField struct {
	Key        string   `json:"key"`
	Label      string   `json:"label"`
	DataType   string   `json:"data_type"`
	Filterable bool     `json:"filterable"`
	Groupable  bool     `json:"groupable"`
	Operators  []string `json:"operators,omitempty"`
}

// AgentRequirementListRequest defines the allowlisted filters for the Agent MCP
// requirement list endpoint. Pointer fields distinguish omission from an
// explicitly supplied empty string.
type AgentRequirementListRequest struct {
	IncludeWorkflowStatus bool                              `json:"include_workflow_status,omitempty"`
	SpaceIDs              []string                          `json:"space_ids,omitempty"`
	DescribeStatistics    bool                              `json:"describe_statistics,omitempty"`
	Filter                *AgentRequirementStatisticsFilter `json:"filter,omitempty"`
	EnteredStages         *AgentRequirementEnteredStages    `json:"entered_stages,omitempty"`

	// AllVisibleSpaces opts out of caller-page space narrowing, never of authorization.
	AllVisibleSpaces bool `json:"all_visible_spaces,omitempty"`
	// Statistics dimensions use requirement fields, not priority or phase-code approximations.
	Complexities         []string `json:"complexities,omitempty"`
	WorkflowStatuses     []string `json:"workflow_statuses,omitempty"`
	GroupBy              []string `json:"group_by,omitempty"`
	LeadBusinessIDs      []string `json:"lead_business_ids,omitempty"`
	InitiatorBusinessIDs []string `json:"initiator_business_ids,omitempty"`

	UserID              *string  `json:"user_id,omitempty"`
	SpaceID             *string  `json:"space_id,omitempty"`
	Statuses            []string `json:"statuses,omitempty"`
	Priorities          []string `json:"priorities,omitempty"`
	Keyword             *string  `json:"keyword,omitempty"`
	Title               *string  `json:"title,omitempty"`
	ProjectID           *string  `json:"project_id,omitempty"`
	AvailableForProject *string  `json:"available_for_project,omitempty"`
	ProjectName         *string  `json:"project_name,omitempty"`
	UpdatedAtFrom       *string  `json:"updated_at_from,omitempty"`
	UpdatedAtTo         *string  `json:"updated_at_to,omitempty"`
	ExpectedGoLiveFrom  *string  `json:"expected_go_live_from,omitempty"`
	ExpectedGoLiveTo    *string  `json:"expected_go_live_to,omitempty"`
	// CompletedAtFrom/To 按**实际完成时间**过滤（REQ-3732 8.3 / D16）。
	// 做季度汇总要的是"这个季度完成了什么"，用 updated_at 近似会把
	// 上季度完成、本季度改过标题的需求算进来，口径是错的。
	CompletedAtFrom *string `json:"completed_at_from,omitempty"`
	CompletedAtTo   *string `json:"completed_at_to,omitempty"`
	// ReleasedAtFrom/To 按**实际上线时间**过滤。
	ReleasedAtFrom *string `json:"released_at_from,omitempty"`
	ReleasedAtTo   *string `json:"released_at_to,omitempty"`
	// ReleasedDateFrom/To 按需求管理页的「发布时间」过滤，对应 requirements.released_date。
	// 这一列由「需求发布」节点下全部工作项的计划结束日汇总而来（取 MAX，按 UTC 转 date），
	// 是排期算出来的计划发布日，和人工填写的 expected_release_at（预计上线时间）、
	// 系统写入的 released_at（实际发布时间）都不是一回事，三者不能互相替代。
	// 补这一对的起因：QC 排发版测试计划用的就是页面上的「发布时间」，
	// 而此前 MCP 只有另外三组日期，模型只能退而求其次换一列筛，条数对不上（2026-09-20）。
	ReleasedDateFrom *string `json:"released_date_from,omitempty"`
	ReleasedDateTo   *string `json:"released_date_to,omitempty"`
	Limit            *int    `json:"limit,omitempty"`
	// Cursor 深度翻页游标：把上一次返回的 next_cursor 原样传回来。
	Cursor *string `json:"cursor,omitempty"`
	// SummaryOnly 只要统计不要行（REQ-3774 G-2 R8）：按状态、优先级分组计数，其余过滤条件照常生效。
	SummaryOnly bool `json:"summary_only,omitempty"`
}

// AgentRequirementListResponse is a fixed-field requirement list. Total is the
// full filtered count before the optional result limit is applied.
type AgentRequirementListResponse struct {
	StatisticsFields []AgentStatisticsField `json:"statistics_fields,omitempty"`

	Total        int                        `json:"total"`
	Truncated    bool                       `json:"truncated"`
	Requirements []AgentRequirementListItem `json:"requirements"`
	// NextCursor 还有下一页时非空：用**完全相同的过滤条件** + cursor=这个值再调一次。
	// 为空表示已经是最后一页。与 Truncated 等价，保留两者是为了不破坏既有调用方。
	NextCursor string `json:"next_cursor,omitempty"`
	// Summary 只在 summary_only=true 时出现，此时 requirements 为空数组。
	Summary *AgentListSummary `json:"summary,omitempty"`
}

// AgentRequirementListItem is the fixed basic requirement projection exposed
// to Agent MCP callers.
type AgentRequirementListItem struct {
	WorkflowStatus   *string         `json:"workflow_status,omitempty"`
	ID               string          `json:"id"`
	RequirementNo    string          `json:"requirement_no"`
	Title            string          `json:"title"`
	Summary          string          `json:"summary"`
	Status           string          `json:"status"`
	StatusLabel      string          `json:"status_label"`
	Priority         string          `json:"priority"`
	Owner            *AgentObjectRef `json:"owner"`
	CurrentPhaseCode string          `json:"current_phase_code"`
	CurrentPhaseName string          `json:"current_phase_name"`
	ExpectedGoLive   *string         `json:"expected_go_live"`
	UpdatedAt        string          `json:"updated_at"`
	// CreatedAt is the source creation instant in UTC RFC3339, retaining fractional seconds.
	CreatedAt string `json:"created_at,omitempty"`
}
