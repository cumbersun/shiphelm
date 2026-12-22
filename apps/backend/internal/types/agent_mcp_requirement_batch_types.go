package types

// AgentRequirementBatchCreateRow 是批量建需求的单行入参。只有 title 必填；priority/description
// 留空时回落 AgentRequirementBatchCreateDefaults 或行内自身兜底（T22 简版拍板：批级公共字段一次
// 收齐，描述缺失用标题兜底，不阻断创建）。
// T31（PD 拍板）：PD 恒等于发起人本人，由服务端在写入处强制取 actorID，材料里识别到的人名一律
// 忽略、不落任何字段。
//
// ActualProposer / PDUserIDs / OwnerUserID **仅为接收旧版 agent-mcp 的请求体而保留，服务端一律
// 不读**：decodeAgentArguments 开了 DisallowUnknownFields，直接删字段会让"backend 先于 agent-mcp
// 部署"这个窗口内的旧版调用整批失败；留着空接字段则新旧两侧都能正常跑，且因为无人读取，
// "参数残留也不生效"同样成立。等 agent-mcp 全量升级后可以再摘掉。
type AgentRequirementBatchCreateRow struct {
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Priority    string `json:"priority,omitempty"`

	// Deprecated（T31 / T69.2）：服务端忽略，不要在任何逻辑里读这三个字段——PD/PMO 恒为发起人。
	ActualProposer string   `json:"actual_proposer,omitempty"`
	PDUserIDs      []string `json:"pd_user_ids,omitempty"`
	OwnerUserID    string   `json:"owner_user_id,omitempty"`
}

// AgentRequirementBatchCreateDefaults 是整批公共字段：所属项目、模板、主导业务线是本次批量导入
// 的上下文属性（这一批需求是哪来的），一张确认卡问一次，不支持行级覆盖——同批需求必须同项目同
// 模板（T22 PRD 评审 C1'）。Priority 可整批共用，行内提供时覆盖，两者都空则缺省 P2（与
// codrive.requirement.save 单条创建同一口径，2026-08-14 拍板）。
type AgentRequirementBatchCreateDefaults struct {
	// SpaceID T37：占位归属按空间解析，所以留空项目/业务线时需要知道是哪个空间。
	// 模型从会话上下文信封的 space.id 取；没给时后端回落到用户唯一的授权空间。
	SpaceID    string `json:"space_id"`
	ProjectID  string `json:"project_id"`
	TemplateID string `json:"template_id"`
	BusinessID string `json:"business_id"`
	Priority   string `json:"priority,omitempty"`
}

// AgentRequirementBatchCreateArguments 是批量建需求的解码后入参。ImportBatchID 由调用方
// （agent-mcp 工具）传入，后端只做幂等查重，不负责生成（与 T17 Bug 批量同一约定）。
type AgentRequirementBatchCreateArguments struct {
	ImportBatchID string                              `json:"import_batch_id"`
	BatchDefaults AgentRequirementBatchCreateDefaults `json:"batch_defaults"`
	Rows          []AgentRequirementBatchCreateRow    `json:"rows"`
}

type AgentRequirementBatchCreateRequest = AgentWriteRequest

// AgentRequirementBatchCreatedItem 是单条创建成功的需求摘要，出现在 AgentActionResponse.Result.created 里。
type AgentRequirementBatchCreatedItem struct {
	ID            string `json:"id"`
	RequirementNo string `json:"requirement_no"`
	Title         string `json:"title"`
}

// AgentRequirementBatchRowProblem 是单行校验失败的详情：行号（1-based）+ 字段 + 原因。
type AgentRequirementBatchRowProblem struct {
	Row    int    `json:"row"`
	Field  string `json:"field"`
	Reason string `json:"reason"`
}

// AgentRequirementBatchCreateResult 是批量创建成功后 AgentActionResponse.Result 的具体形状；
// 同时也是幂等重放时从审计上下文里原样取出并返回的内容。
type AgentRequirementBatchCreateResult struct {
	ImportBatchID string                             `json:"import_batch_id"`
	Total         int                                `json:"total"`
	Created       []AgentRequirementBatchCreatedItem `json:"created"`
}

// AgentRequirementBatchGetRequest 是按批次号召回整批需求的入参（T28）。
// ImportBatchID 接受完整 UUID，也接受界面上被截断显示的 ≥8 位前缀。
type AgentRequirementBatchGetRequest struct {
	ImportBatchID string `json:"import_batch_id"`
}

// AgentRequirementBatchSnapshotItem 是创建时快照里的一条记录，用于标记当前已查不到的需求（比如被删）。
type AgentRequirementBatchSnapshotItem struct {
	ID            string `json:"id"`
	RequirementNo string `json:"requirement_no"`
	Title         string `json:"title"`
}

// AgentRequirementBatchItem 是召回时每条需求的当前实时状态。
// 只取批次核对真正用得上的字段，直接来自需求行本身，不做额外的成员/阶段名预加载——
// 这个接口的用途是"这批建了什么、现在到哪了"，不是需求详情。
type AgentRequirementBatchItem struct {
	ID               string `json:"id"`
	RequirementNo    string `json:"requirement_no"`
	Title            string `json:"title"`
	Status           string `json:"status"`
	Priority         string `json:"priority"`
	CurrentPhaseCode string `json:"current_phase_code"`
	UpdatedAt        string `json:"updated_at"`
}

// AgentRequirementBatchGetResponse 是创建时快照与当前实时状态的合并视图（镜像 Bug 侧 T21 的形状）。
type AgentRequirementBatchGetResponse struct {
	ImportBatchID string                              `json:"import_batch_id"`
	CreatedTotal  int                                 `json:"created_total"`
	Items         []AgentRequirementBatchItem         `json:"items"`
	MissingItems  []AgentRequirementBatchSnapshotItem `json:"missing_items,omitempty"`
}
