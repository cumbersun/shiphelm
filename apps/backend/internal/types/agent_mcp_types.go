package types

import "encoding/json"

// AgentRequirementContextResponse is the fixed, allowlisted requirement view exposed to Agent MCP.
type AgentRequirementContextResponse struct {
	Requirement   AgentRequirementSummary `json:"requirement"`
	Members       []AgentRoleMembers      `json:"members"`
	Phases        []AgentPhaseSummary     `json:"phases"`
	Nodes         []AgentNodeSummary      `json:"nodes"`
	WorkItems     []AgentWorkItemSummary  `json:"work_items"`
	Blockers      []AgentBlocker          `json:"blockers"`
	RecentChanges []AgentAuditSummary     `json:"recent_changes"`
	// Node 只在调用方传了 node 参数时出现（REQ-3774 G-1）。不传 node 的返回体
	// 与本字段加入之前逐字节一致——omitempty 保证它不会凭空多出一个 null。
	Node *AgentRequirementNodeDetail `json:"node,omitempty"`
	// Extended 只在 include_sections 含 extended 时出现（REQ-3774 G-2）。同上。
	Extended *AgentRequirementExtended `json:"extended,omitempty"`
	// Tags 是这条需求当前挂着的标签。**没有它，打标签就是个睁眼瞎的写能力**：
	// 模型改完无法确认自己改对了没有，用户问"这条需求有哪些标签"也答不上来，
	// 而 tag_changes 是增量语义，最需要的恰恰是"改之前是什么"。
	// 形状与 codrive.enum.list 的 tags 一致（code/name/kind），模型两边能直接对上名字。
	Tags []AgentRequirementTag `json:"tags"`
}

// AgentRequirementTag 是需求上挂着的一个标签。
// Kind 为 SYSTEM 表示平台自动打的——tag_changes 不碰未提及的标签，这类尤其不能误删。
type AgentRequirementTag struct {
	Name string `json:"name"`
	Code string `json:"code"`
	Kind string `json:"kind"`
}

type AgentRequirementSummary struct {
	ID            string `json:"id"`
	RequirementNo string `json:"requirement_no"`
	Title         string `json:"title"`
	Description   string `json:"description"`
	Summary       string `json:"summary"`
	Priority      string `json:"priority"`
	Status        string `json:"status"`
	// CurrentPhaseCode 是粗粒度的项目管理阶段（启动/研究/设计/开发/测试/上线），跟需求详情页
	// 流程条显示的节点名不是一套口径，字段名容易混淆——回答"当前进展"这类问题时不要用它，
	// 改用 CurrentNodeTitle（T87 修复：两套口径不一致导致 Abee 回答与页面对不上）。
	CurrentPhaseCode string `json:"current_phase_code"`
	// CurrentNodeTitle/CurrentNodeStatus 是需求详情页流程条当前高亮节点的标题与状态，
	// 由 resolveAgentCurrentFlowNode 计算，已把"需求信息审查""需求质量审查"两个虚拟审查
	// 节点按锚点插回真实节点序列，跟页面看到的完全一致，是回答"这条需求现在什么进展"的
	// 权威依据。
	CurrentNodeTitle  string `json:"current_node_title,omitempty"`
	CurrentNodeStatus string `json:"current_node_status,omitempty"`
	// CurrentNodeStatusLabel 是 CurrentNodeStatus 的中文标签，取值与需求详情页一致
	// （未启动/进行中/已完成/已跳过）。裸码让模型自己翻译会走样——2026-09-11 线上反馈
	// 里 pending 被说成"待办"，与页面用词对不上。
	CurrentNodeStatusLabel string `json:"current_node_status_label,omitempty"`
	// CurrentNode 把"流程走到哪"和"有没有真的开工"拆开（2026-09-11）。
	//
	// 平台口径：节点下有任务进行中或部分任务已完成，节点为进行中。
	// 所以 current_node_status=pending 的正确含义是"流程已流转到这一节点、
	// 但还没有任务启动或完成"，**不是**"这条需求没进展"。只给一个状态码时模型只能在
	// "正在开发"和"未启动"之间二选一，两种说法都会被挑错；给出任务执行情况与排期之后，
	// 它才能如实回答"到了哪一步、有没有开工、按计划该什么时候做"。
	CurrentNode *AgentCurrentNodeDetail `json:"current_node,omitempty"`
	// FlowNodes T102（Abee 回答"当前阶段"与页面显示不一致/错位）：与 CurrentNodeTitle 同源的
	// 完整流程节点序列（已把审查虚拟节点按锚点插回真实节点之间），列"流程明细"时必须用这个，
	// 不要退回去用 Phases[].Cards——那套数据从数据源头就不含审查虚拟节点，会导致"结论句说
	// 卡在审查节点、明细列表却完全没有它的位置、还把下一个真实节点标成当前阶段"这种自相矛盾。
	FlowNodes      []AgentFlowNodeSummary `json:"flow_nodes,omitempty"`
	Project        AgentObjectRef         `json:"project"`
	Space          AgentObjectRef         `json:"space"`
	Business       AgentObjectRef         `json:"business"`
	OwnerUserID    string                 `json:"owner_user_id,omitempty"`
	ExpectedGoLive string                 `json:"expected_go_live,omitempty"`
	Creator        AgentObjectRef         `json:"creator"`
	UpdatedAt      string                 `json:"updated_at"`
	Version        string                 `json:"version"`
}

type AgentObjectRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type AgentUserSummary struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Department string `json:"department,omitempty"`
}

type AgentRoleMembers struct {
	RoleID   string             `json:"role_id"`
	RoleKey  string             `json:"role_key"`
	RoleName string             `json:"role_name"`
	Users    []AgentUserSummary `json:"users"`
}

// AgentFlowNodeSummary 是需求详情页流程条的单个节点（真实节点或审查虚拟节点），
// 由 resolveAgentCurrentFlowNode 按锚点拼出的完整序列透出，供 Abee 列"流程明细"时
// 使用（T102）。IsReviewNode=true 表示这是"需求信息审查""需求质量审查"这类虚拟节点，
// 不对应 requirement_nodes 表里的真实一行。
type AgentFlowNodeSummary struct {
	Title       string `json:"title"`
	Status      string `json:"status"`
	StatusLabel string `json:"status_label,omitempty"`
	// IsCurrent 标出流程里第一个未完成的节点，即页面高亮的那一个。
	// 有了它，模型不必自己在序列里找"第一个非 done"。
	IsCurrent    bool `json:"is_current,omitempty"`
	IsReviewNode bool `json:"is_review_node,omitempty"`
}

// AgentCurrentNodeDetail 当前节点的执行面：这一节点下的任务处于什么状态、排期多少。
// 取当前真实节点下的任务执行与排期，不依赖调用方点选 work_items 分段。
type AgentCurrentNodeDetail struct {
	Title       string `json:"title"`
	Status      string `json:"status"`
	StatusLabel string `json:"status_label,omitempty"`
	// NodeID/NodeCode 只在当前节点是真实节点时有值；审查虚拟节点不对应 requirement_nodes 的行。
	NodeID       string `json:"node_id,omitempty"`
	NodeCode     string `json:"node_code,omitempty"`
	IsReviewNode bool   `json:"is_review_node,omitempty"`
	// StartedAt 节点自身的开始时间。为空 = 平台没有记录过这一节点的启动。
	StartedAt string `json:"started_at,omitempty"`
	// Execution 任务执行统计。TasksInProgress>0 即"确有任务在做"；
	// 全 0 且 TasksPending>0 即"流程到了但没人开工"。审查类任务不计入（它们属于审查流程）。
	Execution AgentNodeExecutionStat `json:"execution"`
	// PlannedStart/PlannedEnd 该节点下任务排期的最早开始与最晚结束，用于回答
	// "按计划什么时候做"以及与期望上线日对比。
	PlannedStart string `json:"planned_start,omitempty"`
	PlannedEnd   string `json:"planned_end,omitempty"`
	// Tasks 保留任务与负责人、各自排期的对应关系；节点范围不能代替个人任务排期。
	Tasks []AgentNodeScheduleTask `json:"tasks,omitempty"`
}

type AgentNodeScheduleTask struct {
	ID             string `json:"id"`
	Title          string `json:"title"`
	Status         string `json:"status"`
	AssigneeUserID string `json:"assignee_user_id"`
	AssigneeName   string `json:"assignee_name"`
	PlannedStart   string `json:"planned_start"`
	PlannedEnd     string `json:"planned_end"`
}

// AgentNodeExecutionStat 一个节点下的任务执行计数。
type AgentNodeExecutionStat struct {
	TasksTotal      int `json:"tasks_total"`
	TasksPending    int `json:"tasks_pending"`
	TasksInProgress int `json:"tasks_in_progress"`
	TasksCompleted  int `json:"tasks_completed"`
}

type AgentPhaseSummary struct {
	ID              string             `json:"id"`
	Code            string             `json:"code"`
	Name            string             `json:"name"`
	Status          string             `json:"status"`
	ProgressPercent float64            `json:"progress_percent"`
	Cards           []AgentCardSummary `json:"cards"`
}

type AgentCardSummary struct {
	ID     string `json:"id"`
	Code   string `json:"code"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

type AgentRequirementPatch struct {
	CollaborationBusinessIDs  *[]string                       `json:"collaboration_business_ids,omitempty"`
	InfoReviewSites           *[]string                       `json:"info_review_sites,omitempty"`
	RegionalCollaborationTeam *string                         `json:"regional_collaboration_team,omitempty"`
	RegionalOperations        *string                         `json:"regional_operations,omitempty"`
	RegionalSource            *string                         `json:"regional_source,omitempty"`
	RegionalPublicity         *string                         `json:"regional_publicity,omitempty"`
	RelatedRequirementIDs     *[]string                       `json:"related_requirement_ids,omitempty"`
	Title                     *string                         `json:"title,omitempty"`
	Description               *string                         `json:"description,omitempty"`
	Summary                   *string                         `json:"summary,omitempty"`
	Priority                  *string                         `json:"priority,omitempty"`
	OwnerUserID               *string                         `json:"owner_user_id,omitempty"`
	ExpectedGoLive            *string                         `json:"expected_go_live,omitempty"`
	MemberChanges             *[]AgentRequirementMemberChange `json:"member_changes,omitempty"`
	TagChanges                *[]AgentRequirementTagChange    `json:"tag_changes,omitempty"`
	Status                    *string                         `json:"status,omitempty"`
}

// AgentRequirementTagChange 是需求标签的**增量**调整，与 MemberChanges 同形。
//
// 为什么是增量而不是整体替换：人工接口 PUT /api/requirements/:id/tags 传的是完整
// names 列表、直接 Replace。需求上除了人打的标签，还有系统按协作规则自动打的标签
// （见 requirement_tag_logic.go 的 preserveConfirmedCollaborationTags）。Agent 拿不到
// 也不该关心这些自动标签，若照人工接口做成"整体替换"，模型只要没把自动标签一起回传
// 就会把它们删掉——这正是 node.assign 那个"整体替换顶掉原有成员"的坑。
// 所以这里只表达"加哪些、去哪些"，由服务端读当前集合后合并。
type AgentRequirementTagChange struct {
	// Operation：add | remove
	Operation string `json:"operation"`
	// Name 是标签名（人工接口也按名字走，不是 id）。取值用 codrive.enum.list
	// 传 keys:["tags"] + space_id 查当前空间可用的标签。
	Name string `json:"name"`
}

// AgentTagChange 是 AgentRequirementTagChange 的对象无关别名。
//
// 标签这件事在需求 / Bug / 项目上是同一个语义（同一张 tags 表、同一套按名字解析、
// 同样的整体替换语义），**不该有三份结构体**。用类型别名而不是新类型：JSON 形状
// 完全一致，需求侧已有的解码、测试、契约一行都不用改。
type AgentTagChange = AgentRequirementTagChange

type AgentRequirementMemberChange struct {
	Operation      string   `json:"operation"`
	RoleKey        string   `json:"role_key"`
	MemberType     string   `json:"member_type,omitempty"`
	UserIDs        []string `json:"user_ids,omitempty"`
	UseCurrentUser bool     `json:"use_current_user,omitempty"`
}

type AgentMCPContext struct {
	// Client-declared authorization for this call only; never changes backend permissions.
	ConfirmationMode  string `json:"confirmation_mode,omitempty"`
	AuthorizationNote string `json:"authorization_note,omitempty"`
	ActionID          string `json:"action_id,omitempty"`
	SourceApp         string `json:"source_app"`
	MCPClientID       string `json:"mcp_client_id,omitempty"`
	RunID             string `json:"run_id,omitempty"`
	RequestID         string `json:"request_id"`
	// TurnID REQ-5209 / 2.4：本轮 Lark 对话的锚点，由 agent-mcp 从 limen「调用上下文」
	// 注入的 X-Codrive-Turn-Id 读入。它会落进 audit_logs.context，Lark worker 在回复
	// 收尾时按它回捞本轮写了哪些对象，把链接拼进回复——而不是让模型自己拼 URL。
	// 通用 MCP 客户端不经过 limen，没有这个值；缺省时回捞降级为不附链接。
	TurnID  string `json:"turn_id,omitempty"`
	MCPTool string `json:"mcp_tool,omitempty"`
	// IdempotencyKey T57（P0-2）：单条写工具的内容哈希幂等键，agent-mcp 侧计算，可选（omitempty
	// 保证老客户端/未更新的调用方不受影响）。批量工具走各自的 import_batch_id，不用这个字段。
	IdempotencyKey string `json:"idempotency_key,omitempty"`
	// BatchToken F28：本次单条写调用隶属于哪张批次授权票。
	//
	// F25 把批量建单改成 subagent **逐条调单条工具**之后，每条都走
	// BugLogic.Create(..., suppressNotification=false)，于是"整批一条飞书汇总"退化成
	// "建 N 条发 N 条"，QC 2026-09-01 实测报回归（20 条就是 20 条通知，会炸群）。
	// 批次票本来就以 confirm_token 的形式随每条调用带过来，agent-mcp 核销时顺手把它
	// 透传到这里，后端据此抑制逐条通知——**零模型输入改动**。
	BatchToken string `json:"batch_token,omitempty"`
	// BatchFinal F28：本次是该批次票的最后一次核销（agent-mcp 核销后 remaining 归零）。
	// 后端在这一条上按 BatchToken 回查审计、发出整批唯一的那条汇总通知。
	BatchFinal bool `json:"batch_final,omitempty"`
}

type AgentWriteRequest struct {
	Arguments  json.RawMessage `json:"arguments"`
	MCPContext AgentMCPContext `json:"mcp_context"`
}

type AgentRequirementUpdateRequest = AgentWriteRequest

type AgentActionError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Details any    `json:"details"`
}

type AgentChangeRecord struct {
	Field  string `json:"field"`
	Before any    `json:"before"`
	After  any    `json:"after"`
}

type AgentActionResponse struct {
	OK            bool                `json:"ok"`
	Status        string              `json:"status"`
	ActionID      string              `json:"action_id"`
	Result        any                 `json:"result"`
	ResultRef     string              `json:"result_ref"`
	Error         *AgentActionError   `json:"error"`
	ChangeRecords []AgentChangeRecord `json:"change_records"`
}
