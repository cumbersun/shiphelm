package types

// AgentBugAttachment 是 Bug 附件的 Agent 侧受控投影。
// 只给出标识与可读文件名，不直接下发存储 URL——签名地址走 codrive.artifact.get 那条既有通道。
type AgentBugAttachment struct {
	ID        string `json:"id"`
	FileName  string `json:"file_name"`
	CreatedAt string `json:"created_at,omitempty"`
}

// AgentBugDetail 是单条 Bug 的完整读取投影。
//
// 存在的理由：codrive.bug.search 的 AgentBugListItem 只有标题与状态类字段，
// 描述正文、复现步骤、期望/实际结果、附件一律不含，而 codrive.context.read
// 又明确不接受对象 ID，对象直读工具也已于 2026-08-25 退出目录——
// 于是 Agent 此前没有任何路径能读到一个 Bug 的正文。对标 Linear get_issue。
type AgentBugDetail struct {
	AgentBugListItem
	Description     string               `json:"description"`
	ExpectedResult  string               `json:"expected_result,omitempty"`
	ActualResult    string               `json:"actual_result,omitempty"`
	Reproducible    string               `json:"reproducible,omitempty"`
	DiscoveryMethod string               `json:"discovery_method,omitempty"`
	DiscoveryPhase  string               `json:"discovery_phase,omitempty"`
	ClientType      []string             `json:"client_type"`
	DiscovererName  string               `json:"discoverer_name,omitempty"`
	CreatedByName   string               `json:"created_by_name,omitempty"`
	IterationID     string               `json:"iteration_id,omitempty"`
	Note            string               `json:"note,omitempty"`
	ResolvedAt      string               `json:"resolved_at,omitempty"`
	ClosedAt        string               `json:"closed_at,omitempty"`
	Attachments     []AgentBugAttachment `json:"attachments"`
	// ResolutionReason 是解决结果的 resolveResult 枚举键。缺陷根因沿用顶层 Note。
	ResolutionReason string `json:"resolution_reason,omitempty"`
	// Tags 是这条 Bug 当前挂着的标签，与需求侧 context.tags 同形（name/code/kind）。
	// 读写要对得上：写侧 bug.save 的 tag_changes 改完之后，用户会从这里回读确认。
	Tags []AgentRequirementTag `json:"tags"`
}
