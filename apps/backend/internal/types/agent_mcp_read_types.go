package types

import "encoding/json"

// AgentNodeSummary is the allowlisted node view exposed to Agent MCP.
type AgentNodeSummary struct {
	ID             string `json:"id"`
	Code           string `json:"code"`
	Title          string `json:"title"`
	Description    string `json:"description,omitempty"`
	PhaseID        string `json:"phase_id"`
	PhaseCode      string `json:"phase_code"`
	RoleID         string `json:"role_id"`
	AssigneeUserID string `json:"assignee_user_id,omitempty"`
	Status         string `json:"status"`
	StatusLabel    string `json:"status_label,omitempty"`
	// IsCurrent 这一节点是不是流程里第一个未完成的节点（页面高亮那一个）。
	IsCurrent      bool    `json:"is_current,omitempty"`
	SortOrder      int64   `json:"sort_order"`
	CanSkip        bool    `json:"can_skip"`
	PlannedStartAt *string `json:"planned_start_at"`
	PlannedEndAt   *string `json:"planned_end_at"`
	StartedAt      *string `json:"started_at"`
	CompletedAt    *string `json:"completed_at"`
	UpdatedAt      string  `json:"updated_at"`
}

// AgentWorkItemSummary is the allowlisted work-item view exposed to Agent MCP.
type AgentWorkItemSummary struct {
	ID string `json:"id"`
	// No 同 AgentWorkItemSearchItem.No：行自己的可读编号，不许只给裸 uuid。
	No             string  `json:"no,omitempty"`
	RequirementID  string  `json:"requirement_id"`
	NodeID         string  `json:"node_id"`
	Type           string  `json:"type"`
	Title          string  `json:"title"`
	AssigneeUserID string  `json:"assignee_user_id,omitempty"`
	AssigneeName   string  `json:"assignee_name,omitempty"`
	Status         string  `json:"status"`
	StatusLabel    string  `json:"status_label,omitempty"`
	PlannedStartAt *string `json:"planned_start_at"`
	PlannedEndAt   *string `json:"planned_end_at"`
	// 排期日历日期与页面同为东八区；保留原始时间戳供既有调用方使用。
	PlannedStartDate string   `json:"planned_start_date,omitempty"`
	PlannedEndDate   string   `json:"planned_end_date,omitempty"`
	EstimateDays     *float64 `json:"estimate_days"`
	StartedAt        *string  `json:"started_at"`
	CompletedAt      *string  `json:"completed_at"`
	UpdatedAt        string   `json:"updated_at"`
}

// AgentBlocker is a stable, actionable blocker summary.
type AgentBlocker struct {
	Type            string `json:"type"`
	ID              string `json:"id"`
	Title           string `json:"title"`
	Reason          string `json:"reason"`
	SuggestedAction string `json:"suggested_action"`
}

// AgentAuditSummary omits raw audit context and previous-state payloads.
type AgentAuditSummary struct {
	ID         string `json:"id"`
	ActionType string `json:"action_type"`
	ActorID    string `json:"actor_id,omitempty"`
	ActorName  string `json:"actor_name,omitempty"`
	CreatedAt  string `json:"created_at"`
}

// AgentEntityResolveRequest scopes natural-language resolution before matching.
type AgentEntityResolveRequest struct {
	Query         string   `json:"query"`
	EntityTypes   []string `json:"entity_types"`
	RequirementID string   `json:"requirement_id,omitempty"`
	ProjectID     string   `json:"project_id,omitempty"`
	SpaceID       string   `json:"space_id,omitempty"`
	Limit         int      `json:"limit,omitempty"`
}

// AgentEntityCandidate is the common allowlisted entity view returned by resolution.
type AgentEntityCandidate struct {
	EntityType          string          `json:"entity_type"`
	ID                  string          `json:"id"`
	DisplayName         string          `json:"display_name"`
	SecondaryText       string          `json:"secondary_text,omitempty"`
	Parent              *AgentObjectRef `json:"parent,omitempty"`
	CurrentStatus       string          `json:"current_status,omitempty"`
	AllowedNextStatuses []string        `json:"allowed_next_statuses,omitempty"`
	// NodeCode T101（任务跳转报错）：work_item 专属，前端拼 requirement_node_tasks 路由需要
	// 需求节点的 node_code 锚点（不是 requirement_node_id 这个内部 UUID）。其它实体类型不填。
	NodeCode string `json:"node_code,omitempty"`
}

// AgentEntityResolveResponse never guesses when more than one entity matches.
type AgentEntityResolveResponse struct {
	Resolution string                 `json:"resolution"`
	Entity     *AgentEntityCandidate  `json:"entity,omitempty"`
	Candidates []AgentEntityCandidate `json:"candidates"`
}

// AgentUserSearchRequest is the private Agent user-directory contract.
type AgentUserSearchRequest struct {
	Keyword   string `json:"keyword"`
	SpaceID   string `json:"space_id,omitempty"`
	ProjectID string `json:"project_id,omitempty"`
	RoleKey   string `json:"role_key,omitempty"`
	Status    string `json:"status,omitempty"`
	Page      int    `json:"page,omitempty"`
	PageSize  int    `json:"page_size,omitempty"`
}

// AgentUserRoleSummary omits role permissions and internal configuration.
type AgentUserRoleSummary struct {
	RoleID  string `json:"role_id"`
	RoleKey string `json:"role_key"`
}

// AgentUserSearchItem is the allowlisted person view exposed to Agent MCP.
type AgentUserSearchItem struct {
	ID         string                 `json:"id"`
	Name       string                 `json:"name"`
	Department string                 `json:"department,omitempty"`
	Roles      []AgentUserRoleSummary `json:"roles"`
	Assignable bool                   `json:"assignable"`
}

type AgentUserSearchResponse struct {
	Items    []AgentUserSearchItem `json:"items"`
	Total    int                   `json:"total"`
	Page     int                   `json:"page"`
	PageSize int                   `json:"page_size"`
}

// AgentWorkItemSearchRequest is the strict private Agent work-item query contract.
// AgentCountBucket 聚合统计的一个分组：码 + 标签 + 条数（REQ-3774 G-2 R8）。
type AgentCountBucket struct {
	Key   string `json:"key"`
	Label string `json:"label,omitempty"`
	Count int    `json:"count"`
}

type AgentSummaryDimension struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

type AgentSummaryGroup struct {
	Dimensions map[string]AgentSummaryDimension `json:"dimensions"`
	Count      int                              `json:"count"`
}

// AgentListSummary 列表类读工具 summary_only=true 时的聚合结果。
// 只给计数不给行，不必把几百上千行拉回来自己数（REQ-3774 G-2 R8）。
type AgentListSummary struct {
	CountBasis string `json:"count_basis,omitempty"`

	GroupBy []string            `json:"group_by,omitempty"`
	Groups  []AgentSummaryGroup `json:"groups,omitempty"`

	Total      int                `json:"total"`
	ByStatus   []AgentCountBucket `json:"by_status"`
	ByPriority []AgentCountBucket `json:"by_priority,omitempty"`
	BySeverity []AgentCountBucket `json:"by_severity,omitempty"`
	OpenCount  *int               `json:"open_count,omitempty"`
}

type AgentWorkItemSearchRequest struct {
	// SummaryOnly 只要统计不要行（R8）：按状态、优先级分组计数。
	SummaryOnly    bool   `json:"summary_only,omitempty"`
	RequirementID  string `json:"requirement_id,omitempty"`
	NodeID         string `json:"node_id,omitempty"`
	AssigneeUserID string `json:"assignee_user_id,omitempty"`
	Status         string `json:"status,omitempty"`
	Priority       string `json:"priority,omitempty"`
	Keyword        string `json:"keyword,omitempty"`
	PlannedEndFrom string `json:"planned_end_from,omitempty"`
	PlannedEndTo   string `json:"planned_end_to,omitempty"`
	OverdueOnly    bool   `json:"overdue_only,omitempty"`
	Sort           string `json:"sort,omitempty"`
	Page           int    `json:"page,omitempty"`
	PageSize       int    `json:"page_size,omitempty"`
}

// AgentWorkItemSearchItem omits work-item extra and generated artifact bodies.
type AgentWorkItemSearchItem struct {
	ID string `json:"id"`
	// No 是这一行自己的可读编号（WI-123）。
	//
	// PRD §11 横切规则第 2 条「id 必配名 / 编号，不许退回裸 id」——那条规则举的例子
	// 全是"这一行关联到的别的对象"（业务线、迭代、父需求…），于是第一版只给关联对象
	// 配了名，**行自己的主 id 退回了裸 uuid**。后果是子需求 A 的主要价值落空：
	// 模型从 search 只能拿到 36 位 uuid，后续动作还得原样抄，而"别让模型抄 36 位"
	// 正是加这套编号的初衷。列表与搜索才是模型拿标识的地方，单条详情不是。
	No             string         `json:"no,omitempty"`
	Title          string         `json:"title"`
	Type           string         `json:"type"`
	Status         string         `json:"status"`
	Priority       string         `json:"priority"`
	AssigneeUserID string         `json:"assignee_user_id,omitempty"`
	AssigneeName   string         `json:"assignee_name,omitempty"`
	Requirement    AgentObjectRef `json:"requirement"`
	Node           AgentObjectRef `json:"node"`
	PlannedStartAt *string        `json:"planned_start_at"`
	PlannedEndAt   *string        `json:"planned_end_at"`
	EstimateDays   *float64       `json:"estimate_days"`
	StartedAt      *string        `json:"started_at"`
	CompletedAt    *string        `json:"completed_at"`
	UpdatedAt      string         `json:"updated_at"`
}

type AgentWorkItemSearchResponse struct {
	Items    []AgentWorkItemSearchItem `json:"items"`
	Total    int                       `json:"total"`
	Page     int                       `json:"page"`
	PageSize int                       `json:"page_size"`
	// Summary 只在 summary_only=true 时出现，此时 items 为空数组。
	Summary *AgentListSummary `json:"summary,omitempty"`
}

// AgentWorkItemUrgeCandidateRequest is the authenticated requirement PM/PMO due-work pagination contract.
// AgentRequirementNodeSearchRequest is the strict private Agent node query contract.
// AssigneeUserID is an explicit filter supplied by the trusted caller; backend
// authentication and requirement visibility remain authoritative.
type AgentRequirementNodeSearchRequest struct {
	AssigneeUserID string   `json:"assignee_user_id"`
	RoleKeys       []string `json:"role_keys,omitempty"`
	Statuses       []string `json:"statuses,omitempty"`
	NodeCode       string   `json:"node_code,omitempty"`
	Page           int      `json:"page,omitempty"`
	PageSize       int      `json:"page_size,omitempty"`
}

// AgentRequirementNodeSearchItem is the allowlisted node projection exposed to Agent MCP.
type AgentRequirementNodeSearchItem struct {
	ID             string         `json:"id"`
	NodeCode       string         `json:"node_code"`
	Title          string         `json:"title"`
	Status         string         `json:"status"`
	RoleKey        string         `json:"role_key"`
	AssigneeUserID string         `json:"assignee_user_id"`
	Requirement    AgentObjectRef `json:"requirement"`
	RequirementNo  string         `json:"requirement_no"`
	PlannedStartAt *string        `json:"planned_start_at"`
	PlannedEndAt   *string        `json:"planned_end_at"`
	StartedAt      *string        `json:"started_at"`
	UpdatedAt      string         `json:"updated_at"`
}

type AgentRequirementNodeSearchResponse struct {
	Items    []AgentRequirementNodeSearchItem `json:"items"`
	Total    int                              `json:"total"`
	Page     int                              `json:"page"`
	PageSize int                              `json:"page_size"`
}

// AgentAuditSearchRequest is the strict private Agent audit query contract.
type AgentAuditSearchRequest struct {
	RequirementID  string `json:"requirement_id,omitempty"`
	ActionID       string `json:"action_id,omitempty"`
	OperatorUserID string `json:"operator_user_id,omitempty"`
	Action         string `json:"action,omitempty"`
	TimeFrom       string `json:"time_from,omitempty"`
	TimeTo         string `json:"time_to,omitempty"`
	Page           int    `json:"page,omitempty"`
	PageSize       int    `json:"page_size,omitempty"`
}

type AgentAuditResourceRef struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

// AgentAuditSearchItem is intentionally decoded from an allowlist of audit fields.
type AgentAuditSearchItem struct {
	ID              string                `json:"id"`
	Resource        AgentAuditResourceRef `json:"resource"`
	Operator        AgentUserSummary      `json:"operator"`
	Action          string                `json:"action"`
	Time            string                `json:"time"`
	Source          string                `json:"source"`
	ExecutionStatus string                `json:"execution_status"`
	ResultSummary   string                `json:"result_summary"`
	ChangeRecords   []AgentChangeRecord   `json:"change_records"`
}

type AgentAuditSearchResponse struct {
	Items    []AgentAuditSearchItem `json:"items"`
	Total    int                    `json:"total"`
	Page     int                    `json:"page"`
	PageSize int                    `json:"page_size"`
}

// AgentRefView 是"给了 id 就必须给名字或编号"这条规则的载体（REQ-3774 §2 整形规则 2）。
// 三个可选字段按对象类型择一使用：人和空间之类用 name，需求 / Bug / 工作项用 no + title。
// 光给一串 uuid，模型没法向用户复述自己在说的是哪个东西。
type AgentRefView struct {
	ID    string `json:"id"`
	Name  string `json:"name,omitempty"`
	No    string `json:"no,omitempty"`
	Title string `json:"title,omitempty"`
}

// AgentNodeRefView 是节点对外的唯一标识形状（REQ-3774 §2 整形规则 1）。
//
// node_id 是 requirement_nodes.id，node_code 是需求内唯一的编码（design_2、P3、start_1）。
// 节点没有全局编号，人和模型引用它的方式一直是"需求 + node_code"，所以两个都要给：
// 写工具要 node_id，向用户复述要 node_code。
// **绝不输出 cardId / requirementNodeId**——它们和 node_id 是同一行的三种叫法。
type AgentNodeRefView struct {
	NodeID   string `json:"node_id"`
	NodeCode string `json:"node_code,omitempty"`
	Title    string `json:"title,omitempty"`
}

// AgentWorkItemDetail 是单条工作项的完整视图（REQ-3774 G-1）。
//
// 与人工的 WorkItemResponse 的差别不在字段多少，在形状：节点只保留 node_id + node_code
// 两个标识（源结构里 requirementNodeId 与页面用的 cardId 是同一行的两种叫法），
// 需求、经办人、产物生产者都是"id 配名字"的引用，状态码旁边带中文标签。
type AgentWorkItemDetail struct {
	WorkItemID string `json:"work_item_id"`
	// No 是可读编号（WI-123）。子需求 A 的编号列落地前恒为空，届时无需改动调用方。
	No             string                  `json:"no,omitempty"`
	Title          string                  `json:"title"`
	Description    string                  `json:"description"`
	WorkItemType   string                  `json:"work_item_type"`
	Priority       string                  `json:"priority,omitempty"`
	Status         string                  `json:"status"`
	StatusLabel    string                  `json:"status_label,omitempty"`
	Readiness      string                  `json:"readiness,omitempty"`
	Requirement    *AgentRefView           `json:"requirement,omitempty"`
	Node           *AgentNodeRefView       `json:"node,omitempty"`
	Assignee       *AgentRefView           `json:"assignee,omitempty"`
	BlockedBy      []AgentWorkItemBlocker  `json:"blocked_by"`
	FinalArtifacts []AgentWorkItemArtifact `json:"final_artifacts"`
	Review         *AgentWorkItemReview    `json:"review,omitempty"`
	PlannedStartAt string                  `json:"planned_start_at,omitempty"`
	PlannedEndAt   string                  `json:"planned_end_at,omitempty"`
	EstimateDays   *float64                `json:"estimate_days,omitempty"`
	StartedAt      string                  `json:"started_at,omitempty"`
	CompletedAt    string                  `json:"completed_at,omitempty"`
	CreatedAt      string                  `json:"created_at,omitempty"`
	UpdatedAt      string                  `json:"updated_at,omitempty"`
}

// AgentWorkItemBlocker 挡住本工作项的前置节点。
type AgentWorkItemBlocker struct {
	Node        *AgentNodeRefView `json:"node,omitempty"`
	Status      string            `json:"status"`
	StatusLabel string            `json:"status_label,omitempty"`
}

// AgentWorkItemArtifact 终稿产物摘要。刻意不含下载地址：
// 产物正文走 codrive.artifact.get，签名地址一律不进任何列表返回体。
type AgentWorkItemArtifact struct {
	ArtifactID string        `json:"artifact_id"`
	FileName   string        `json:"file_name"`
	Title      string        `json:"title,omitempty"`
	Format     string        `json:"format,omitempty"`
	MimeType   string        `json:"mime_type,omitempty"`
	SizeBytes  int64         `json:"size_bytes,omitempty"`
	Producer   *AgentRefView `json:"producer,omitempty"`
	CreatedAt  string        `json:"created_at,omitempty"`
	UpdatedAt  string        `json:"updated_at,omitempty"`
}

// AgentWorkItemReview 审查类工作项的性质。guard 类字段一律不外泄。
type AgentWorkItemReview struct {
	ReviewType     string `json:"review_type"`
	SystemManaged  bool   `json:"system_managed"`
	BlocksNextNode bool   `json:"blocks_next_node"`
}

// AgentWorkbenchBoardRequest 是「我的工作」看板的 Agent 入参（REQ-3774 G-1）。
// 刻意**没有** user_id：「我的」由服务端取登录用户定，让调用方指定"谁的工作台"
// 等于把越权读做成一个入参。
type AgentWorkbenchBoardRequest struct {
	ResourceTypes []string `json:"resource_types,omitempty"`
	// Status 指定只翻哪一列（pending / in_progress / pending_review / completed）。
	// 留空返回全部四列，与页面打开时看到的一致。
	Status   string `json:"status"`
	Cursor   string `json:"cursor"`
	PageSize int    `json:"page_size"`
}

type AgentWorkbenchBoardResponse struct {
	Columns     []AgentWorkbenchColumn `json:"columns"`
	GeneratedAt string                 `json:"generated_at,omitempty"`
	CurrentUser *AgentWorkbenchPerson  `json:"current_user,omitempty"`
}

// AgentWorkbenchPerson is optional presentation data, not an authorization identity.
type AgentWorkbenchPerson struct {
	ID         string `json:"id"`
	Name       string `json:"name,omitempty"`
	AvatarURL  string `json:"avatar_url,omitempty"`
	LarkOpenID string `json:"lark_open_id,omitempty"`
}

type AgentWorkbenchColumn struct {
	ResourceCounts map[string]int64    `json:"resource_counts,omitempty"`
	Status         string              `json:"status"`
	StatusLabel    string              `json:"status_label,omitempty"`
	Count          int                 `json:"count"`
	Rows           []AgentWorkbenchRow `json:"rows"`
	NextCursor     string              `json:"next_cursor,omitempty"`
}

// AgentWorkbenchRow 是看板上的一张卡片被摊平后的样子。
// 页面那套「列 → 需求分组 → 卡片」的三层结构是渲染树，模型要的是"我手上有哪些活"，
// 因此分组降级成一个 group_key（需求编号），行本身自带需求引用。
type AgentWorkbenchRow struct {
	EntityType   string                `json:"entity_type,omitempty"`
	EntityID     string                `json:"entity_id,omitempty"`
	EntityNo     string                `json:"entity_no,omitempty"`
	SpaceID      string                `json:"space_id,omitempty"`
	URL          string                `json:"url,omitempty"`
	MissionID    string                `json:"mission_id,omitempty"`
	MissionNo    string                `json:"mission_no,omitempty"`
	Kind         string                `json:"kind"`
	WorkItemID   string                `json:"work_item_id,omitempty"`
	Title        string                `json:"title"`
	Priority     string                `json:"priority,omitempty"`
	Status       string                `json:"status"`
	StatusLabel  string                `json:"status_label,omitempty"`
	OverdueHint  bool                  `json:"overdue_hint"`
	HasMaterials bool                  `json:"has_materials"`
	PlannedStart string                `json:"planned_start,omitempty"`
	PlannedEnd   string                `json:"planned_end,omitempty"`
	CompletedAt  string                `json:"completed_at,omitempty"`
	UpdatedAt    string                `json:"updated_at,omitempty"`
	Requirement  *AgentRefView         `json:"requirement,omitempty"`
	Assignee     *AgentRefView         `json:"assignee,omitempty"`
	PD           *AgentWorkbenchPerson `json:"pd,omitempty"`
	BugCreator   *AgentWorkbenchPerson `json:"bug_creator,omitempty"`
	// WorkItemNo 是工作项卡自己的可读编号（WI-123）。与下面 Bug 卡的 BugNo 同一套
	// 做法：模型要把这一行讲给人听、或拿去做下一步动作，编号比 uuid 稳得多。
	WorkItemNo string `json:"work_item_no,omitempty"`
	// Bug 卡摊平：编号与严重级别提到行上，模型不必再下钻一层对象。
	BugID         string `json:"bug_id,omitempty"`
	BugNo         string `json:"bug_no,omitempty"`
	Severity      string `json:"severity,omitempty"`
	SeverityLabel string `json:"severity_label,omitempty"`
	GroupKey      string `json:"group_key,omitempty"`
}

type AgentWorkbenchMentionsResponse struct {
	Items       []AgentWorkbenchMention `json:"items"`
	UnreadCount int                     `json:"unread_count"`
}

type AgentWorkbenchMention struct {
	CommentID string                      `json:"comment_id"`
	Object    AgentWorkbenchMentionObject `json:"object"`
	Author    *AgentRefView               `json:"author,omitempty"`
	Excerpt   string                      `json:"excerpt"`
	CreatedAt string                      `json:"created_at,omitempty"`
	Read      bool                        `json:"read"`
}

type AgentWorkbenchMentionObject struct {
	Type  string `json:"type"`
	ID    string `json:"id"`
	No    string `json:"no,omitempty"`
	Title string `json:"title,omitempty"`
}

// AgentRequirementNodeDetail 是 requirement.context(node=…) 附加的节点明细（REQ-3774 G-1）。
//
// 标识只有 node_id + node_code 两个——源结构里的 id 与 cardId 是同一行的两种叫法。
// 正文、文档、任务、成员进度四块都要在 include_sections 里显式点名才返回：
// 它们各自都可能很长，默认全给会把上下文吃光。
type AgentRequirementNodeDetail struct {
	RollbackPreview map[string]any `json:"rollback_preview,omitempty"`
	NodeID          string         `json:"node_id"`
	NodeCode        string         `json:"node_code,omitempty"`
	Title           string         `json:"title"`
	NodeType        string         `json:"node_type,omitempty"`
	Status          string         `json:"status"`
	StatusLabel     string         `json:"status_label,omitempty"`
	Phase           AgentRefView   `json:"phase"`
	Role            *AgentRefView  `json:"role,omitempty"`
	Assignee        *AgentRefView  `json:"assignee,omitempty"`
	CanSkip         bool           `json:"can_skip"`
	Description     string         `json:"description,omitempty"`
	InputContext    any            `json:"input_context,omitempty"`
	OutputSummary   any            `json:"output_summary,omitempty"`

	Documents []AgentRequirementNodeDocument `json:"documents,omitempty"`
	Tasks     []AgentRequirementNodeTask     `json:"tasks,omitempty"`
	Progress  *AgentRequirementNodeProgress  `json:"progress,omitempty"`
}

// AgentRequirementNodeDocument 节点下的文档清单。刻意不含正文与下载地址：
// 正文走 codrive.artifact.get，签名地址一律不进任何列表返回体。
type AgentRequirementNodeDocument struct {
	DocumentID string `json:"document_id,omitempty"`
	TaskID     string `json:"task_id,omitempty"`
	WorkItemID string `json:"work_item_id,omitempty"`
	ArtifactID string `json:"artifact_id,omitempty"`
	Name       string `json:"name"`
	FileName   string `json:"file_name,omitempty"`
	Format     string `json:"format,omitempty"`
	MimeType   string `json:"mime_type,omitempty"`
	SizeBytes  int64  `json:"size_bytes,omitempty"`
}

// AgentRequirementNodeTask 节点下的任务摘要。
// prompt / input_payload / generated_material 一律不外泄——它们是任务的内部输入与产物正文。
type AgentRequirementNodeTask struct {
	TaskID        string        `json:"task_id"`
	TaskNo        string        `json:"task_no,omitempty"`
	TaskType      string        `json:"task_type,omitempty"`
	Status        string        `json:"status"`
	StatusLabel   string        `json:"status_label,omitempty"`
	ResultSummary string        `json:"result_summary,omitempty"`
	Assignee      *AgentRefView `json:"assignee,omitempty"`
}

// AgentRequirementNodeProgress 节点成员进度。
// codrive.node.assign 是**整体替换**语义，改派前先读这一段才知道会顶掉谁。
type AgentRequirementNodeProgress struct {
	Mode               string                       `json:"mode,omitempty"`
	TotalAssignees     int                          `json:"total_assignees"`
	CompletedAssignees int                          `json:"completed_assignees"`
	ProgressText       string                       `json:"progress_text,omitempty"`
	Members            []AgentRequirementNodeMember `json:"members"`
}

type AgentRequirementNodeMember struct {
	User       *AgentRefView `json:"user,omitempty"`
	RoleKey    string        `json:"role_key,omitempty"`
	RoleName   string        `json:"role_name,omitempty"`
	PartStatus string        `json:"part_status,omitempty"`
	PartLabel  string        `json:"part_status_label,omitempty"`
	TaskCount  int           `json:"task_count"`
}

// AgentReviewView 是两种需求审查（信息审查 / 质量审查）对 Agent 的统一视图（REQ-3774 E）。
//
// **不含 cycleId / roundId / expectedArtifactId / expectedChecksum 这四个乐观锁字段。**
// 它们是人工前端用的，模型既猜不出也不该拿——一旦出现在返回体里，模型下一步就会试着
// 把它们回填进写请求，而它们每轮都在变，抄过去就是抄旧的。服务端在写的时候自己现算。
type AgentReviewView struct {
	// Kind 是 quality 或 info。模型只需要传 work_item，由服务端分流到对应模块。
	Kind       string `json:"kind"`
	WorkItemID string `json:"work_item_id"`
	// WorkItemNo 是可读编号（WI-123，REQ-3774 A）。回填前可能为空。
	WorkItemNo string               `json:"work_item_no,omitempty"`
	Round      AgentReviewRound     `json:"round"`
	Findings   []AgentReviewFinding `json:"findings"`
	Items      []AgentReviewItem    `json:"items"`
	// Collaboration 只在 kind=collaboration 时有值（2026-09-22 第三轮 P0）。
	Collaboration *AgentCollaborationView `json:"collaboration,omitempty"`
}

type AgentReviewRound struct {
	RoundNo     int    `json:"round_no"`
	Status      string `json:"status"`
	StatusLabel string `json:"status_label,omitempty"`
	Score       *int   `json:"score,omitempty"`
	StartedAt   string `json:"started_at,omitempty"`
}

// AgentReviewFinding 是质量审查的一条问题项。
type AgentReviewFinding struct {
	FindingID     string `json:"finding_id"`
	Title         string `json:"title"`
	Severity      string `json:"severity,omitempty"`
	LocationLabel string `json:"location_label,omitempty"`
	Excerpt       string `json:"excerpt,omitempty"`
	Suggestion    string `json:"suggestion,omitempty"`
	// WriteMode 决定这条能不能用 apply_finding 处理：只有结构化补丁能应用，
	// 手工项只能标不适用。先给出来，好过让模型试一次再吃 409。
	WriteMode   string `json:"write_mode,omitempty"`
	Status      string `json:"status,omitempty"`
	StatusLabel string `json:"status_label,omitempty"`
	ResolvedAs  string `json:"resolved_as,omitempty"`
}

// AgentReviewItem 是信息审查的一条检查项（逐字段）。
type AgentReviewItem struct {
	Item    string `json:"item"`
	Label   string `json:"label,omitempty"`
	Passed  bool   `json:"passed"`
	Message string `json:"message,omitempty"`
}

// AgentReviewActRequest 是审查处理动作的入参。
// **没有 guard 四字段**——那正是本子需求要消掉的东西。
type AgentReviewActRequest struct {
	Action    string `json:"action"`
	FindingID string `json:"finding_id,omitempty"`
	Reason    string `json:"reason,omitempty"`
	// ConfirmHandle / Decisions 只用于「角色协同确认」的 confirm 与 retry。
	// 协同确认保留 guard 的理由写在 AgentCollaborationView.ConfirmHandle 上。
	ConfirmHandle string                           `json:"confirm_handle,omitempty"`
	Decisions     *AgentCollaborationDecisionPatch `json:"decisions,omitempty"`
}

// AgentReviewActResult 是动作结果。
// confirm_all / retry 是异步的，status 如实回 accepted 而不是 succeeded——
// 回 succeeded 会让模型把"提交成功"当成"审查已通过"然后直接往下走。
type AgentReviewActResult struct {
	WorkItemID string `json:"work_item_id"`
	// WorkItemNo 让 MCP 侧的写结果校验在"模型给的是 WI-123"时也能对上号
	// （不给编号就只能退回不校验，把成功写入判成 DELIVERY_STATUS_UNKNOWN）。
	WorkItemNo string `json:"work_item_no,omitempty"`
	Action     string `json:"action"`
	FindingID  string `json:"finding_id,omitempty"`
	Status     string `json:"status"`
	ResolvedAs string `json:"resolved_as,omitempty"`
}

// AgentReviewActArguments 是 review.act 的 arguments 载荷。
type AgentReviewActArguments struct {
	WorkItemID    string                           `json:"work_item_id,omitempty"`
	Action        string                           `json:"action"`
	FindingID     string                           `json:"finding_id,omitempty"`
	Reason        string                           `json:"reason,omitempty"`
	ConfirmHandle string                           `json:"confirm_handle,omitempty"`
	Decisions     *AgentCollaborationDecisionPatch `json:"decisions,omitempty"`
}

// AgentViewSearchRequest 列出当前用户可见的保存视图（REQ-3774 F）。
type AgentViewSearchRequest struct {
	Entity   string `json:"entity"`
	Keyword  string `json:"keyword"`
	Page     int    `json:"page"`
	PageSize int    `json:"page_size"`
}

type AgentViewSearchResponse struct {
	Items    []AgentViewSummary `json:"items"`
	Page     int                `json:"page"`
	PageSize int                `json:"page_size"`
	Total    int64              `json:"total"`
}

type AgentViewSummary struct {
	ViewID     string        `json:"view_id"`
	Name       string        `json:"name"`
	Entity     string        `json:"entity"`
	Visibility string        `json:"visibility,omitempty"`
	Owner      *AgentRefView `json:"owner,omitempty"`
	Pinned     bool          `json:"pinned,omitempty"`
}

// AgentViewRunRequest 跑一个保存视图。
// Effective 可选，仅提供页面当前使用的查询条件。
type AgentEffectiveView struct {
	Filter  json.RawMessage `json:"filter"`
	Sort    json.RawMessage `json:"sort"`
	GroupBy []string        `json:"group_by"`
}

type AgentViewRunRequest struct {
	Effective *AgentEffectiveView `json:"effective,omitempty"`
	Page      int                 `json:"page"`
	Limit     int                 `json:"limit"`
}

// AgentViewRunResult 是视图当前的结果快照。
// 分组视图在页面上是「分组 → 行」两层；这里摊平成行 + group_key，
// 与工作台看板同一条整形规则：UI 的渲染树不直接外泄给模型。
type AgentViewRunResult struct {
	View       AgentViewSummary `json:"view"`
	Columns    []string         `json:"columns"`
	GroupBy    []string         `json:"group_by,omitempty"`
	Rows       []map[string]any `json:"rows"`
	Page       int              `json:"page"`
	PageSize   int              `json:"page_size"`
	Total      int64            `json:"total"`
	NextCursor string           `json:"next_cursor,omitempty"`
}

// AgentTaskSearchRequest 查任务执行记录（REQ-3774 G-2）。
// work_item 与 task 二选一：按工作项列多行摘要，按 task 查单条明细。
type AgentTaskSearchRequest struct {
	WorkItem string `json:"work_item"`
	Task     string `json:"task"`
	Status   string `json:"status"`
	Page     int    `json:"page"`
	PageSize int    `json:"page_size"`
}

type AgentTaskSearchResponse struct {
	Items    []AgentTaskSummary `json:"items"`
	Page     int                `json:"page"`
	PageSize int                `json:"page_size"`
	Total    int64              `json:"total"`
}

// AgentTaskSummary 是一条任务执行记录。
//
// **prompt / input_payload / generated_material 一律不在这里**：
// 它们是任务的内部输入与产物正文，也是这张表里最大的三个字段。
// 产物正文走 codrive.artifact.get。
type AgentTaskSummary struct {
	TaskID      string        `json:"task_id"`
	TaskNo      string        `json:"task_no,omitempty"`
	TaskType    string        `json:"task_type,omitempty"`
	WorkItem    *AgentRefView `json:"work_item,omitempty"`
	Status      string        `json:"status"`
	StatusLabel string        `json:"status_label,omitempty"`
	// ResultSummary 是执行结果摘要，列表与单条都给。
	ResultSummary string `json:"result_summary,omitempty"`
	// ErrorMessage 只在按 task 查单条时返回——列表里给报错正文，
	// 一屏几十条失败任务就能把上下文吃光。
	ErrorMessage string `json:"error_message,omitempty"`
	StartedAt    string `json:"started_at,omitempty"`
	FinishedAt   string `json:"finished_at,omitempty"`
	CreatedAt    string `json:"created_at,omitempty"`
	UpdatedAt    string `json:"updated_at,omitempty"`
}

// AgentScheduleQueryRequest 统一三段排期查询（REQ-3774 G-2）。
//
// scope=my_nodes    我手上的节点日历（「我的」由服务端按登录用户定，没有 user 参数的位置）
// scope=requirement_nodes  某个需求下全部节点的排期，必须给 requirement
// scope=user_busy   某个人哪几天是满的，必须给 user
type AgentScheduleQueryRequest struct {
	ViewID      string          `json:"view_id,omitempty"`
	Filter      json.RawMessage `json:"filter,omitempty"`
	Page        int             `json:"page,omitempty"`
	Limit       int             `json:"limit,omitempty"`
	Scope       string          `json:"scope"`
	Requirement string          `json:"requirement,omitempty"`
	User        string          `json:"user,omitempty"`
	From        string          `json:"from,omitempty"`
	To          string          `json:"to,omitempty"`
}

type AgentScheduleQueryResponse struct {
	ViewID   string              `json:"view_id,omitempty"`
	People   any                 `json:"people,omitempty"`
	Total    *int                `json:"total,omitempty"`
	Page     int                 `json:"page,omitempty"`
	PageSize int                 `json:"page_size,omitempty"`
	Scope    string              `json:"scope"`
	Items    []AgentScheduleItem `json:"items"`
	// Dates 只在 scope=user_busy 时有值：那个问题回答的是"哪几天是满的"，
	// 本来就没有节点粒度，硬塞进 items 反而要造假数据。
	Dates []string `json:"dates"`
}

// AgentScheduleItem 是"谁、在什么时候、要做什么"的一行。
// 一个节点挂多个成员时摊成一人一行，而不是一节点一行加成员数组。
type AgentScheduleItem struct {
	Requirement  *AgentRefView     `json:"requirement,omitempty"`
	Node         *AgentNodeRefView `json:"node,omitempty"`
	Assignee     *AgentRefView     `json:"assignee,omitempty"`
	Status       string            `json:"status,omitempty"`
	StatusLabel  string            `json:"status_label,omitempty"`
	PlannedStart string            `json:"planned_start,omitempty"`
	PlannedEnd   string            `json:"planned_end,omitempty"`
	// 原时间戳保留；页面排期按东八区日历日展示，任务与各自负责人一一对应。
	PlannedStartDate string                  `json:"planned_start_date,omitempty"`
	PlannedEndDate   string                  `json:"planned_end_date,omitempty"`
	Tasks            []AgentNodeScheduleTask `json:"tasks,omitempty"`
}

// AgentRequirementExtended 是需求的"档案面"（REQ-3774 G-2 扩参）。
//
// 默认段回答"这条需求现在什么进展"；这一段回答"它是什么、归谁、跟谁有关"。
// 只在 include_sections 含 extended 时返回——**不传时返回体与本字段加入之前逐字节一致**。
type AgentRequirementExtended struct {
	CollaborationBusinessIDs  []string         `json:"collaboration_business_ids,omitempty"`
	InfoReviewSites           []string         `json:"info_review_sites,omitempty"`
	RegionalCollaborationTeam string           `json:"regional_collaboration_team,omitempty"`
	RegionalOperations        string           `json:"regional_operations,omitempty"`
	RegionalSource            string           `json:"regional_source,omitempty"`
	RegionalPublicity         string           `json:"regional_publicity,omitempty"`
	Business                  *AgentRefView    `json:"business,omitempty"`
	LeadBusiness              *AgentRefView    `json:"lead_business,omitempty"`
	ParentBusiness            *AgentRefView    `json:"parent_business,omitempty"`
	Project                   *AgentRefView    `json:"project,omitempty"`
	Iteration                 *AgentRefView    `json:"iteration,omitempty"`
	Template                  *AgentRefView    `json:"template,omitempty"`
	ParentRequirement         *AgentRefView    `json:"parent_requirement,omitempty"`
	RelatedRequirements       []AgentRefView   `json:"related_requirements"`
	Tags                      []AgentTagOption `json:"tags"`
	ActualProposer            string           `json:"actual_proposer,omitempty"`
	ProposedAt                string           `json:"proposed_at,omitempty"`
	ExpectedGoLive            string           `json:"expected_go_live,omitempty"`
	ReleasedDate              string           `json:"released_date,omitempty"`
	TerminatedAt              string           `json:"terminated_at,omitempty"`
	TerminateReason           string           `json:"terminate_reason,omitempty"`
	RequiresTranslation       bool             `json:"requires_translation"`
}
