package types

// 「角色协同确认」（第三种审查类工作项）的 Agent 侧形状。
//
// 2026-09-22 MCP 周审查第三轮 P0：人在工作项页上能看到 AI 预测的六项角色结论、
// 逐项调整后确认；Agent 侧既读不到也确认不了，`codrive.review.get` 碰到它只能
// 如实回一句"本版没有 Agent 侧读写"。这组类型把那条路补上。

// AgentCollaborationDecision 是一项单选角色结论。
type AgentCollaborationDecision struct {
	Value string `json:"value"`
	// TagCode 是这个取值会落到需求上的标签码，没有对应标签时为空。
	TagCode string `json:"tag_code,omitempty"`
	Reason  string `json:"reason,omitempty"`
}

// AgentCollaborationTSDecision 是 TS 通知形式，多选。
type AgentCollaborationTSDecision struct {
	Values   []string `json:"values"`
	TagCodes []string `json:"tag_codes,omitempty"`
	Reason   string   `json:"reason,omitempty"`
}

// AgentCollaborationDecisions 是六项角色结论，字段与页面上的分项一一对应。
type AgentCollaborationDecisions struct {
	Promotion             AgentCollaborationDecision   `json:"promotion"`
	TsNotificationForms   AgentCollaborationTSDecision `json:"ts_notification_forms"`
	SeoAcceptance         AgentCollaborationDecision   `json:"seo_acceptance"`
	RiskAcceptance        AgentCollaborationDecision   `json:"risk_acceptance"`
	SecurityAcceptance    AgentCollaborationDecision   `json:"security_acceptance"`
	GatepayContractChange AgentCollaborationDecision   `json:"gatepay_contract_change"`
}

// AgentCollaborationDecisionPatch 是确认时对 AI 预测的**改动**，不是全量重填。
//
// 页面的实际交互是"AI 预填六项，人改其中几项再确认"。要求模型把六项原样抄一遍，
// 抄漏一项就是 400，抄错一项就是写坏数据——指针字段，只传要改的那几项，
// 其余沿用 review.get 里读到的 ai_prediction。
type AgentCollaborationDecisionPatch struct {
	Promotion             *string   `json:"promotion,omitempty"`
	TsNotificationForms   *[]string `json:"ts_notification_forms,omitempty"`
	SeoAcceptance         *string   `json:"seo_acceptance,omitempty"`
	RiskAcceptance        *string   `json:"risk_acceptance,omitempty"`
	SecurityAcceptance    *string   `json:"security_acceptance,omitempty"`
	GatepayContractChange *string   `json:"gatepay_contract_change,omitempty"`
}

// AgentCollaborationView 是 kind=collaboration 时 review.get 多带的那一块。
type AgentCollaborationView struct {
	RequirementID string `json:"requirement_id"`
	// Status 是协同确认单元的状态：waiting_quality_review / waiting_ai /
	// pending_confirmation / confirmed / failed / invalidated。
	Status string `json:"status"`
	// QualityStatus 是前置 PRD 质量审查的状态。不给它，模型只会反复撞
	// COLLABORATION_QUALITY_NOT_PASSED 而不知道该先去做质量审查。
	QualityStatus string `json:"quality_status,omitempty"`
	// AIPrediction 是 AI 给出的六项预测；Confirmed 是已确认的值（没确认过为 nil）。
	AIPrediction *AgentCollaborationDecisions `json:"ai_prediction,omitempty"`
	Confirmed    *AgentCollaborationDecisions `json:"confirmed,omitempty"`
	ConfirmedBy  string                       `json:"confirmed_by,omitempty"`
	ConfirmedAt  string                       `json:"confirmed_at,omitempty"`
	// NeedsDecision 列出 AI 给不出结论（pending 或空）、**必须**由调用方显式给值的字段。
	// 确认接口不接受 pending：不先告诉模型哪几项要自己定，它就会照抄 ai_prediction
	// 然后吃一个 COLLABORATION_DECISIONS_INVALID，再盲目重试。
	NeedsDecision []string `json:"needs_decision,omitempty"`
	// FailureMessage 是 AI 生成失败时的原因，配合 can_retry 用。
	FailureMessage string `json:"failure_message,omitempty"`
	CanConfirm     bool   `json:"can_confirm"`
	CanEdit        bool   `json:"can_edit"`
	CanRetry       bool   `json:"can_retry"`
	// ConfirmHandle 把 cycle / round / 来源产物 id 与两个校验和打成**一个不透明串**。
	//
	// 人工确认接口要这五个值。质量审查那条路选的是"服务端现算"，因为它的动作是
	// "处理第 N 条 finding"，finding_id 本身就会随轮次失效。协同确认不一样：
	// 动作是"确认这六个结论"，而结论是模型读着某一版 PRD 得出的。服务端现算 guard，
	// 等于 PRD 在读与写之间被人改过也照样确认——正是这道 guard 要拦的事。
	// 所以这里保留 guard，但收成一个句柄：读的时候拿到，写的时候原样回传，
	// 对不上就明确告诉它"过期了，重新 review.get"。
	ConfirmHandle string `json:"confirm_handle,omitempty"`
}
