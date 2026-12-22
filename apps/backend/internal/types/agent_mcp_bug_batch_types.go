package types

// AgentBugBatchCreateRow 是批量建 Bug 的单行入参。除 title/description/severity/bug_type 外，
// 其余可覆盖字段留空时回落到 AgentBugBatchCreateDefaults（T17 C1 字段三分法：批级公共字段一次收齐，
// AI 逐条推断的字段——等级/类型/所属端——per 行必填/可覆盖）。
type AgentBugBatchCreateRow struct {
	Title           string   `json:"title"`
	Description     string   `json:"description"`
	Severity        string   `json:"severity"`
	BugType         string   `json:"bug_type"`
	ClientTypes     []string `json:"client_types,omitempty"`
	DiscoveryMethod string   `json:"discovery_method,omitempty"`
	DiscoveryPhase  string   `json:"discovery_phase,omitempty"`
	Reproducible    string   `json:"reproducible,omitempty"`
}

// AgentBugBatchCreateDefaults 是整批公共字段：业务线/发现手段/发现阶段是本次导入的上下文属性，
// 一张确认卡问一次；ClientTypes 同理可整批共用，行内提供时覆盖。PrimaryBusinessID 不支持行级覆盖——
// 一批 Bug 只能属于一条业务线，这是产品口径（PRD评审 C1）。
type AgentBugBatchCreateDefaults struct {
	SpaceID string `json:"space_id,omitempty"`
	PrimaryBusinessID string `json:"primary_business_id"`
	// RequirementID（T50.2，修 BUG-1783）：整批统一关联需求，不支持行级覆盖——用户要"这批 Bug
	// 都关联同一条需求"这个诉求，此前批量工具没有对应字段，模型只能反复瞎猜参数名
	// （诱发 limen 侧 run 崩溃、前端收到 404）。留空表示不关联，行为与改动前一致。
	RequirementID   string   `json:"requirement_id,omitempty"`
	DiscoveryMethod string   `json:"discovery_method,omitempty"`
	DiscoveryPhase  string   `json:"discovery_phase,omitempty"`
	ClientTypes     []string `json:"client_types,omitempty"`
}

// AgentBugBatchCreateArguments 是批量建 Bug 的解码后入参。ImportBatchID 由调用方（agent-mcp 工具）
// 按内容哈希计算好传入，后端只做幂等查重，不负责生成（T17 D-a）。
type AgentBugBatchCreateArguments struct {
	ImportBatchID string                      `json:"import_batch_id"`
	BatchDefaults AgentBugBatchCreateDefaults `json:"batch_defaults"`
	Rows          []AgentBugBatchCreateRow    `json:"rows"`
}

type AgentBugBatchCreateRequest = AgentWriteRequest

// AgentBugBatchCreatedItem 是单条创建成功的 Bug 摘要，出现在 AgentActionResponse.Result.created 里。
type AgentBugBatchCreatedItem struct {
	ID    string `json:"id"`
	BugNo string `json:"bug_no"`
	Title string `json:"title"`
}

// AgentBugBatchRowProblem 是单行校验失败的详情：行号（1-based，对应 Rows 的位置）+ 字段 + 原因。
type AgentBugBatchRowProblem struct {
	Row    int    `json:"row"`
	Field  string `json:"field"`
	Reason string `json:"reason"`
}

// AgentBugBatchCreateResult 是批量创建成功后 AgentActionResponse.Result 的具体形状；同时也是
// 幂等重放时从审计上下文里原样取出并返回的内容（见 agent_mcp_bug_batch_logic.go 的幂等分支）。
type AgentBugBatchCreateResult struct {
	ImportBatchID string                     `json:"import_batch_id"`
	Total         int                        `json:"total"`
	Created       []AgentBugBatchCreatedItem `json:"created"`
}

// AgentBugBatchGetRequest 是按批次号召回整批 Bug 的入参（T21，方案 A：审计做数据源，零表结构变更）。
type AgentBugBatchGetRequest struct {
	ImportBatchID string `json:"import_batch_id"`
}

// AgentBugBatchSnapshotItem 是创建时快照里的一条记录（用于标记当前已查不到的 Bug，比如被软删）。
type AgentBugBatchSnapshotItem struct {
	ID    string `json:"id"`
	BugNo string `json:"bug_no"`
	Title string `json:"title"`
}

// AgentBugBatchGetResponse 是快照 + 当前实时状态的合并视图：Items 是当前仍存在的 Bug（含最新状态/
// 经办人等，复用 AgentBugListItem 与 bug_search 同构），MissingItems 是快照里有但现在查不到的。
type AgentBugBatchGetResponse struct {
	ImportBatchID string                      `json:"import_batch_id"`
	CreatedTotal  int                         `json:"created_total"`
	Items         []AgentBugListItem          `json:"items"`
	MissingItems  []AgentBugBatchSnapshotItem `json:"missing_items,omitempty"`
}
