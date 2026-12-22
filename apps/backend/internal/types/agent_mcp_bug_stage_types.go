package types

type AgentBugSearchRequest struct {
	Page           int      `json:"page,omitempty"`
	PageSize       int      `json:"page_size,omitempty"`
	RequirementID  string   `json:"requirement_id,omitempty"`
	ProjectID      string   `json:"project_id,omitempty"`
	Statuses       []string `json:"statuses,omitempty"`
	Severities     []string `json:"severities,omitempty"`
	AssigneeID     string   `json:"assignee_user_id,omitempty"`
	Keyword        string   `json:"keyword,omitempty"`
	OpenOnly       bool     `json:"open_only,omitempty"`
	CreatedBy      string   `json:"created_by,omitempty"`
	CreatedAtStart string   `json:"created_at_start,omitempty"`
	CreatedAtEnd   string   `json:"created_at_end,omitempty"`
	OrderBy        string   `json:"order_by,omitempty"`
	// SummaryOnly 只要统计不要行（REQ-3774 G-2 R8）：按状态、严重级别分组计数，其余过滤条件照常生效。
	SummaryOnly bool `json:"summary_only,omitempty"`
}

type AgentBugListItem struct {
	ID                  string                  `json:"id"`
	BugNo               string                  `json:"bug_no"`
	Title               string                  `json:"title"`
	Severity            string                  `json:"severity"`
	SeverityLabel       string                  `json:"severity_label"`
	BugType             string                  `json:"bug_type"`
	BugTypeLabel        string                  `json:"bug_type_label"`
	Status              string                  `json:"status"`
	StatusLabel         string                  `json:"status_label"`
	Assignees           []AssigneeInfo          `json:"assignees,omitempty"`
	CreatedByID         string                  `json:"created_by_id,omitempty"`
	CreatedByName       string                  `json:"created_by_name,omitempty"`
	CreatedByAvatarURL  string                  `json:"created_by_avatar_url,omitempty"`
	CreatedByLarkOpenID string                  `json:"created_by_lark_open_id,omitempty"`
	AssigneeProfiles    []*AgentWorkbenchPerson `json:"assignee_profiles,omitempty"`
	RequirementID       string                  `json:"requirement_id,omitempty"`
	RequirementNo       string                  `json:"requirement_no,omitempty"`
	RequirementTitle    string                  `json:"requirement_title,omitempty"`
	ProjectName         string                  `json:"project_name,omitempty"`
	PrimaryBusiness     string                  `json:"primary_business_name,omitempty"`
	CreatedAt           string                  `json:"created_at"`
	UpdatedAt           string                  `json:"updated_at"`
}

type AgentBugSearchScope struct {
	Kind    string `json:"kind"`
	SpaceID string `json:"space_id,omitempty"`
}

type AgentBugSearchResponse struct {
	AppliedScope *AgentBugSearchScope `json:"applied_scope,omitempty"`
	Page         int                  `json:"page,omitempty"`
	PageSize     int                  `json:"page_size,omitempty"`
	HasMore      *bool                `json:"has_more,omitempty"`
	Items        []AgentBugListItem   `json:"items"`
	Total        int                  `json:"total"`
	OpenCount    int                  `json:"open_count"`
	// Summary 只在 summary_only=true 时出现，此时 items 为空数组。
	Summary *AgentListSummary `json:"summary,omitempty"`
}

type AgentBugRemindCandidateRequest struct {
	RequirementID string `json:"requirement_id"`
}

type AgentBugRemindCandidateItem struct {
	BugID         string         `json:"bug_id"`
	BugNo         string         `json:"bug_no"`
	Title         string         `json:"title"`
	Severity      string         `json:"severity"`
	SeverityLabel string         `json:"severity_label"`
	Status        string         `json:"status"`
	StatusLabel   string         `json:"status_label"`
	Assignees     []AssigneeInfo `json:"assignees"`
	CreatedAt     string         `json:"created_at"`
}

type AgentBugRemindCandidateResponse struct {
	Items []AgentBugRemindCandidateItem `json:"items"`
	Total int                           `json:"total"`
}

type AgentBugCreateArguments struct {
	RequirementID            string   `json:"requirement_id,omitempty"`
	SpaceID                  string   `json:"space_id,omitempty"`
	Title                    string   `json:"title"`
	Description              string   `json:"description"`
	Severity                 string   `json:"severity"`
	BugType                  string   `json:"bug_type"`
	ClientTypes              []string `json:"client_types"`
	DiscoveryMethod          string   `json:"discovery_method"`
	DiscoveryPhase           string   `json:"discovery_phase"`
	PrimaryBusinessID        string   `json:"primary_business_id"`
	CollaborationBusinessIDs []string `json:"collaboration_business_ids,omitempty"`
	AssigneeUserIDs          []string `json:"assignee_user_ids"`
	Reproducible             string   `json:"reproducible"`
	AutoSource               string   `json:"auto_source,omitempty"`
	AttachmentUploadIDs      []string `json:"attachment_upload_ids,omitempty"`
}

type AgentBugAssigneeChange struct {
	Operation     string   `json:"operation"`
	UserIDs       []string `json:"user_ids,omitempty"`
	RemoveUserIDs []string `json:"remove_user_ids,omitempty"`
	AddUserIDs    []string `json:"add_user_ids,omitempty"`
}

type AgentBugUpdatePatch struct {
	Title                    string                  `json:"title,omitempty"`
	Description              string                  `json:"description,omitempty"`
	Severity                 string                  `json:"severity,omitempty"`
	BugType                  string                  `json:"bug_type,omitempty"`
	ClientTypes              []string                `json:"client_types,omitempty"`
	DiscoveryMethod          string                  `json:"discovery_method,omitempty"`
	DiscoveryPhase           string                  `json:"discovery_phase,omitempty"`
	Reproducible             string                  `json:"reproducible,omitempty"`
	AutoSource               string                  `json:"auto_source,omitempty"`
	ExpectedResult           string                  `json:"expected_result,omitempty"`
	ActualResult             string                  `json:"actual_result,omitempty"`
	RequirementID            *string                 `json:"requirement_id,omitempty"`
	PrimaryBusinessID        string                  `json:"primary_business_id,omitempty"`
	CollaborationBusinessIDs *[]string               `json:"collaboration_business_ids,omitempty"`
	Status                   string                  `json:"status,omitempty"`
	Resolution               *BugResolution          `json:"resolution,omitempty"`
	AssigneeChange           *AgentBugAssigneeChange `json:"assignee_change,omitempty"`
	WatcherChange            *AgentBugAssigneeChange `json:"watcher_change,omitempty"`
	AttachmentUploadIDs      []string                `json:"attachment_upload_ids,omitempty"`
	// TagChanges 与需求侧同形同语义（见 AgentTagChange）：增量 add/remove，
	// 没提到的标签原样保留。
	TagChanges *[]AgentTagChange `json:"tag_changes,omitempty"`
}

type AgentBugUpdateArguments struct {
	BugID string              `json:"bug_id"`
	Patch AgentBugUpdatePatch `json:"patch"`
}

type AgentBugRemindArguments struct {
	BugID string `json:"bug_id"`
	Note  string `json:"note,omitempty"`
}

type AgentBugCreateRequest = AgentWriteRequest
type AgentBugUpdateRequest = AgentWriteRequest
type AgentBugRemindRequest = AgentWriteRequest

type AgentStageAdvanceArguments struct {
	RequirementID  string `json:"requirement_id"`
	PhaseCode      string `json:"phase_code"`
	NodeID         string `json:"node_id"`
	CompletionNote string `json:"completion_note,omitempty"`
}

type AgentGatePassArguments struct {
	RequirementID string `json:"requirement_id"`
	NodeID        string `json:"node_id"`
	Decision      string `json:"decision"`
	Note          string `json:"note,omitempty"`
}

type AgentStageAdvanceRequest = AgentWriteRequest
type AgentGatePassRequest = AgentWriteRequest
