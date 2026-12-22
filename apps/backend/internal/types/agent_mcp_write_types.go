package types

// AgentRequirementCreateArguments is the complete allowlist accepted from Agent MCP.
// Creator and audit identity are deliberately absent and must come from auth context.
type AgentRequirementCreateArguments struct {
	CollaborationBusinessIDs  []string                 `json:"collaboration_business_ids,omitempty"`
	InfoReviewSites           []string                 `json:"info_review_sites,omitempty"`
	RegionalCollaborationTeam *string                  `json:"regional_collaboration_team,omitempty"`
	RegionalOperations        *string                  `json:"regional_operations,omitempty"`
	RegionalSource            *string                  `json:"regional_source,omitempty"`
	RegionalPublicity         *string                  `json:"regional_publicity,omitempty"`
	RelatedRequirementIDs     []string                 `json:"related_requirement_ids,omitempty"`
	ProjectID                 string                   `json:"project_id"`
	TemplateID                string                   `json:"template_id"`
	Title                     string                   `json:"title"`
	Description               string                   `json:"description"`
	Priority                  string                   `json:"priority"`
	SpaceID                   string                   `json:"space_id,omitempty"`
	BusinessID                string                   `json:"business_id,omitempty"`
	BusinessIDs               []string                 `json:"business_ids,omitempty"`
	OwnerUserID               string                   `json:"owner_user_id,omitempty"`
	ActualProposer            string                   `json:"actual_proposer,omitempty"`
	ExpectedGoLive            string                   `json:"expected_go_live,omitempty"`
	Members                   []AgentRequirementMember `json:"members,omitempty"`
	WatcherUserIDs            []string                 `json:"watcher_user_ids,omitempty"`
}

type AgentRequirementMember struct {
	RoleKey    string   `json:"role_key"`
	MemberType string   `json:"member_type"`
	Users      []string `json:"users"`
}

type AgentRequirementCreateRequest = AgentWriteRequest

type AgentProjectMember struct {
	RoleKey    string   `json:"role_key"`
	MemberType string   `json:"member_type"`
	Users      []string `json:"users"`
}

type AgentProjectCreateArguments struct {
	Name                string                  `json:"name"`
	Description         string                  `json:"description,omitempty"`
	SpaceID             string                  `json:"space_id"`
	BusinessID          string                  `json:"business_id,omitempty"`
	BusinessIDs         []string                `json:"business_ids,omitempty"`
	LeadBusinessID      string                  `json:"lead_business_id"`
	ProjectSource       string                  `json:"project_source,omitempty"`
	Background          string                  `json:"background,omitempty"`
	IncludeScope        string                  `json:"include_scope,omitempty"`
	ExcludeScope        string                  `json:"exclude_scope,omitempty"`
	BusinessGoal        string                  `json:"business_goal,omitempty"`
	Positioning         string                  `json:"positioning,omitempty"`
	OwnerUserIDs        []string                `json:"owner_user_ids,omitempty"`
	ProjectType         string                  `json:"project_type"`
	ProjectLevel        string                  `json:"project_level,omitempty"`
	Priority            string                  `json:"priority"` // Legacy API compatibility; not exposed by project.save.
	PlannedDeliveryDate *LifecycleDateTimeInput `json:"planned_delivery_date,omitempty"`
	PlannedClosedDate   *LifecycleDateTimeInput `json:"planned_closed_date,omitempty"`
	ApprovalDate        *LifecycleDateTimeInput `json:"approval_date,omitempty"`
	Members             []AgentProjectMember    `json:"members,omitempty"`
}

type AgentProjectPatch struct {
	SpaceID             *string                     `json:"space_id,omitempty"`
	Name                *string                     `json:"name,omitempty"`
	Description         *string                     `json:"description,omitempty"`
	LeadBusinessID      *string                     `json:"lead_business_id,omitempty"`
	ProjectSource       *string                     `json:"project_source,omitempty"`
	FiscalQuarter       *string                     `json:"fiscal_quarter,omitempty"`
	Background          *string                     `json:"background,omitempty"`
	IncludeScope        *string                     `json:"include_scope,omitempty"`
	ExcludeScope        *string                     `json:"exclude_scope,omitempty"`
	BusinessGoal        *string                     `json:"business_goal,omitempty"`
	Positioning         *string                     `json:"positioning,omitempty"`
	BenefitAchievement  *string                     `json:"benefit_achievement,omitempty"`
	BusinessID          *string                     `json:"business_id,omitempty"`
	BusinessIDs         *[]string                   `json:"business_ids,omitempty"`
	OwnerUserIDs        *[]string                   `json:"owner_user_ids,omitempty"`
	ProjectType         *string                     `json:"project_type,omitempty"`
	ProjectLevel        *string                     `json:"project_level,omitempty"`
	Priority            *string                     `json:"priority,omitempty"` // Legacy API compatibility.
	Status              *string                     `json:"status,omitempty"`
	ProjectClosed       *bool                       `json:"project_closed,omitempty"`
	PlannedDeliveryDate *LifecycleDateTimeInput     `json:"planned_delivery_date,omitempty"`
	PlannedClosedDate   *LifecycleDateTimeInput     `json:"planned_closed_date,omitempty"`
	ApprovalDate        *LifecycleDateTimeInput     `json:"approval_date,omitempty"`
	MemberChanges       *[]AgentProjectMemberChange `json:"member_changes,omitempty"`
	// TagChanges 与需求 / Bug 侧同形同语义（见 AgentTagChange）。
	TagChanges *[]AgentTagChange `json:"tag_changes,omitempty"`
}

type AgentProjectMemberChange struct {
	Operation      string   `json:"operation"`
	RoleKey        string   `json:"role_key"`
	MemberType     string   `json:"member_type"`
	UserIDs        []string `json:"user_ids,omitempty"`
	UseCurrentUser bool     `json:"use_current_user,omitempty"`
}

type AgentProjectUpdateArguments struct {
	ProjectID string            `json:"project_id"`
	Patch     AgentProjectPatch `json:"patch"`
}

type AgentProjectCreateRequest = AgentWriteRequest
type AgentProjectUpdateRequest = AgentWriteRequest

type AgentProjectRequirementsLinkArguments struct {
	ProjectID           string            `json:"project_id"`
	RequirementIDs      []string          `json:"requirement_ids"`
	RequirementVersions map[string]string `json:"requirement_versions,omitempty"`
}

type AgentProjectRequirementsLinkRequest = AgentWriteRequest

type AgentNodeAssignment struct {
	NodeID        string   `json:"node_id"`
	MemberUserIDs []string `json:"member_user_ids"`
}

type AgentNodeAssignArguments struct {
	RequirementID string                `json:"requirement_id"`
	Assignments   []AgentNodeAssignment `json:"assignments"`
}

type AgentNodeAssignRequest = AgentWriteRequest

// AgentReviewActWriteRequest REQ-3774 E：审查处理动作的写信封。
// arguments 里**没有** guard 四字段——服务端自己现算，模型不该拿也猜不出。
type AgentReviewActWriteRequest = AgentWriteRequest

type AgentNodeTransitionArguments struct {
	PreviewToken   string `json:"preview_token,omitempty"`
	RollbackReason string `json:"rollback_reason,omitempty"`
	ReasonDetail   string `json:"reason_detail,omitempty"`
	RequirementID  string `json:"requirement_id"`
	NodeID         string `json:"node_id"`
	Transition     string `json:"transition"`
	CompletionNote string `json:"completion_note,omitempty"`
}

type AgentNodeTransitionRequest = AgentWriteRequest

type AgentWorkItemCreateArguments struct {
	RequirementID  string   `json:"requirement_id"`
	NodeID         string   `json:"node_id"`
	Title          string   `json:"title"`
	Description    string   `json:"description,omitempty"`
	Priority       string   `json:"priority,omitempty"`
	AssigneeUserID string   `json:"assignee_user_id"`
	PlannedStartAt string   `json:"planned_start_at,omitempty"`
	PlannedEndAt   string   `json:"planned_end_at,omitempty"`
	EstimateDays   *float64 `json:"estimate_days,omitempty"`
}

type AgentWorkItemPatch struct {
	Title          *string  `json:"title,omitempty"`
	Description    *string  `json:"description,omitempty"`
	Priority       *string  `json:"priority,omitempty"`
	AssigneeUserID *string  `json:"assignee_user_id,omitempty"`
	Status         *string  `json:"status,omitempty"`
	PlannedStartAt *string  `json:"planned_start_at,omitempty"`
	PlannedEndAt   *string  `json:"planned_end_at,omitempty"`
	EstimateDays   *float64 `json:"estimate_days,omitempty"`
}

type AgentWorkItemUpdateArguments struct {
	WorkItemID string             `json:"work_item_id"`
	Patch      AgentWorkItemPatch `json:"patch"`
}

type AgentWorkItemDeleteArguments struct {
	WorkItemID string `json:"work_item_id"`
}

type AgentWorkItemCreateRequest = AgentWriteRequest
type AgentWorkItemUpdateRequest = AgentWriteRequest
type AgentWorkItemDeleteRequest = AgentWriteRequest
