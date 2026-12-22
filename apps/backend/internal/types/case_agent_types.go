package types

import "encoding/json"

// Agent 侧用例接口 DTO（技术方案 §8.3 载荷冻结）。

// AgentCaseStep 步骤（sid 可选：更新带 sid 精确定位，不带走复用规则）。
type AgentCaseStep struct {
	SID      string `json:"sid,optional"`
	Step     string `json:"step,optional"`
	Expected string `json:"expected,optional"`
}

// AgentCaseInput 单条用例载荷。
type AgentCaseInput struct {
	ExternalID   string            `json:"external_id,optional"`
	GroupPath    []string          `json:"group_path,optional"`
	// Title 解析层不强制（§19-13 宽容写入）：缺失由 lifecycle/incomplete 标注承接。
	Title        string            `json:"title,optional"`
	Precondition string            `json:"precondition,optional"`
	Steps        []AgentCaseStep   `json:"steps,optional"`
	Level        string            `json:"level,optional"`
	TestObject   string            `json:"test_object,optional"`
	TestType     string            `json:"test_type,optional"`
	CustomFields map[string]string `json:"custom_fields,optional"`
	Tags         []string          `json:"tags,optional"`
}

// AgentCaseSaveReq codrive.case_set.save 载荷。
type AgentCaseSaveReq struct {
	RequestID string `json:"request_id"`
	DryRun    bool   `json:"dry_run,optional"`
	// 更新路径：set_id 非空 → 变更提案（批次二 A）。
	SetID string `json:"set_id,optional"`
	// 新建路径集合级字段（§8.3）。
	CatalogType   string `json:"catalog_type,optional"` // 固定 REQUIREMENT
	BusinessID    string `json:"business_id,optional"`
	SpaceID       string `json:"space_id,optional"` // 缺省=caller space → 业务线首个空间
	RequirementID string `json:"requirement_id,optional"`
	ModuleID      string `json:"module_id,optional"`
	OwnerID       string `json:"owner_id,optional"` // 缺省=委托人
	SetName       string `json:"set_name,optional"`
	Cases         []AgentCaseInput `json:"cases"`
}

// AgentCaseSummaryGroup 摘要内分组树节点。
type AgentCaseSummaryGroup struct {
	Path []string `json:"path"`
	Case int      `json:"case_count"`
}

// AgentCaseSaveSummary 内联集合摘要（#96）。
type AgentCaseSaveSummary struct {
	Groups      []AgentCaseSummaryGroup `json:"groups"`
	CaseCount   int                     `json:"case_count"`
	DisplayNo   map[string]int64        `json:"display_no"`   // external_id/序号键 → display_no
	Incomplete  []string                `json:"incomplete"`   // lifecycle=DRAFT 的 external_id/标题
	PendingTags map[string][]string     `json:"pending_tags,omitempty"`
	Normalized  []string                `json:"normalized,omitempty"` // 落库前轻度归一说明
	MindmapURL  string                  `json:"mindmap_url"`
}

// AgentCaseSaveResp 保存响应。
type AgentCaseSaveResp struct {
	RequestID  string                `json:"request_id"`
	Status     string                `json:"status"` // DONE | PROPOSAL_PENDING | DRY_RUN_OK | DRY_RUN_REJECTED
	Set        *CaseSetItem          `json:"set,omitempty"`
	Summary    *AgentCaseSaveSummary `json:"summary,omitempty"`
	ProposalID string                `json:"proposal_id,omitempty"`
	// DryRun 校验报告：违规清单（字段校验/未知标签/规模）。
	Violations json.RawMessage `json:"violations,omitempty"`
}

// AgentCaseGetReq codrive.case_set.get。
type AgentCaseGetReq struct {
	ID      string `path:"id"`
	View    string `form:"view,optional"`    // published（默认）| working
	Version int64  `form:"version,optional"` // published 视图的集合版本（0=最新）
	Format  string `form:"format,optional"`  // json（批次一）；markdown 批次三
}

// AgentCaseWriteRequestResp 写请求查询。
type AgentCaseWriteRequestResp struct {
	RequestID string          `json:"request_id"`
	Status    string          `json:"status"`
	Target    json.RawMessage `json:"target,omitempty"`
	Result    json.RawMessage `json:"result,omitempty"`
	CreatedAt string          `json:"created_at"`
	UpdatedAt string          `json:"updated_at"`
}

// AgentCaseFieldRulesReq 能力发现。
type AgentCaseFieldRulesReq struct {
	BusinessID string `form:"business_id"`
}

// AgentCaseFieldRulesResp 字段与字典规则 + 业务线设置 + 模板指引（§19-14）。
type AgentCaseFieldRulesResp struct {
	BusinessID       string             `json:"business_id"`
	UnknownTagPolicy string             `json:"unknown_tag_policy"`
	Fields           []CaseFieldDefItem `json:"fields"`
	Tags             []CaseTagItem      `json:"tags"`
	// Template 逐字段填写指引（fill_guide 汇总，照 qc-infra caseTemplates 先例）。
	Template map[string]string `json:"template"`
	MaxCases int               `json:"max_cases_per_set"`
}

// ===== 提案（批次二 A） =====

type CaseProposalListResp struct {
	Proposals []CaseProposalHead `json:"proposals"`
}

type CaseProposalHead struct {
	ID             string `json:"id"`
	SetID          string `json:"set_id"`
	RequestID      string `json:"request_id"`
	Status         string `json:"status"`
	BaseSetVersion int64  `json:"base_set_version"`
	ItemCount      int    `json:"item_count"`
	PendingCount   int    `json:"pending_count"`
	CreatedAt      string `json:"created_at"`
	DecidedBy      string `json:"decided_by,omitempty"`
	DecidedAt      string `json:"decided_at,omitempty"`
}

type CaseProposalDetailResp struct {
	Head  CaseProposalHead   `json:"head"`
	Items []CaseProposalItem `json:"items"`
}

type CaseProposalItem struct {
	Idx             int             `json:"idx"`
	Op              string          `json:"op"`
	CaseID          string          `json:"case_id,omitempty"`
	ExternalID      string          `json:"external_id,omitempty"`
	Content         json.RawMessage `json:"content"`
	BaseCaseVersion int64           `json:"base_case_version,omitempty"`
	ItemState       string          `json:"item_state"`
}

type CaseProposalDecideReq struct {
	ID string `path:"id"`
	// ItemIdxs 空=全部 PENDING 条目。
	ItemIdxs []int  `json:"item_idxs,optional"`
	Reason   string `json:"reason,optional"`
}

type CaseProposalDecideResp struct {
	Status    string                   `json:"status"` // ACCEPTED | PARTIAL | REJECTED
	CommitSeq int64                    `json:"commit_seq,omitempty"`
	Merged    map[string]any           `json:"merged,omitempty"`
	Conflicts []CaseCommitConflictItem `json:"conflicts,omitempty"`
}
