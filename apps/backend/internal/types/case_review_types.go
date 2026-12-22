package types

import "encoding/json"

// 评审 DTO（技术方案 §5.4/§7）。

type CaseReviewCreateReq struct {
	SetID string `json:"set_id"`
	// 范围：case_ids 空=全部（默认排除 DRAFT 与 DEPRECATED，可显式包含）。
	CaseIDs           []string `json:"case_ids,optional"`
	IncludeDraft      bool     `json:"include_draft,optional"`
	IncludeDeprecated bool     `json:"include_deprecated,optional"`
	OwnerID           string   `json:"owner_id,optional"`   // 缺省=发起人
	DueAt             string   `json:"due_at,optional"`     // RFC3339
	PassRule          string   `json:"pass_rule,optional"`  // OWNER_DECIDE（缺省）| REQUIRED_ALL
	Description       string   `json:"description,optional"`
	Participants      []CaseReviewParticipantInput `json:"participants,optional"`
}

type CaseReviewParticipantInput struct {
	UserID       string   `json:"user_id"`
	Required     bool     `json:"required,optional"`
	ScopeCaseIDs []string `json:"scope_case_ids,optional"` // 负责范围（物化快照）
}

type CaseReviewHead struct {
	ID        string `json:"id"`
	SetID     string `json:"set_id"`
	OwnerID   string `json:"owner_id"`
	PassRule  string `json:"pass_rule"`
	Status      string `json:"status"` // OPEN | CLOSED | WITHDRAWN
	Description string `json:"description,omitempty"`
	DueAt       string `json:"due_at,omitempty"`
	CreatedBy string `json:"created_by,omitempty"`
	CreatedAt string `json:"created_at"`
	// 统计
	ScopeCount       int `json:"scope_count"`
	PassCount        int `json:"pass_count"`     // 未失效 PASS 的用例数
	NeedFixCount     int `json:"need_fix_count"` // 未解决 NEED_FIX 的用例数
	QuestionCount    int `json:"question_count"` // 未解决、未失效的 QUESTION（疑问）用例数
	InvalidatedCount int `json:"invalidated_count"`
}

type CaseReviewDetailResp struct {
	Head         CaseReviewHead              `json:"head"`
	Participants []CaseReviewParticipantItem `json:"participants"`
	ScopeItems   []CaseReviewScopeItem       `json:"scope_items"`
}

type CaseReviewParticipantItem struct {
	UserID       string   `json:"user_id"`
	Required     bool     `json:"required"`
	Progress     string   `json:"progress"` // PENDING | IN_PROGRESS | DONE | WAIVED
	ScopeCaseIDs []string `json:"scope_case_ids,omitempty"`
	WaiveReason  string   `json:"waive_reason,omitempty"`
}

type CaseReviewScopeItem struct {
	CaseID              string `json:"case_id"`
	AnchoredCaseVersion int64  `json:"anchored_case_version"`
	AnchoredContentHash string `json:"anchored_content_hash"`
	DeprecatedFlag      bool   `json:"deprecated_flag"`
	// 现场派生
	CurrentHashMatches bool   `json:"current_hash_matches"`
	MarkState          string `json:"mark_state"` // NONE | PASS | NEED_FIX | QUESTION
	Blocking           bool   `json:"blocking"`   // 存在未解决的阻断标记（TC_M07_009）
}

type CaseReviewCommentReq struct {
	ID       string          `path:"id"`
	CaseID   string          `json:"case_id"`
	Content  string          `json:"content"`
	Anchor   json.RawMessage `json:"anchor,optional"`
	ParentID string          `json:"parent_id,optional"`
}

type CaseReviewMarkReq struct {
	ID         string `path:"id"`
	CaseID     string `json:"case_id"`
	Mark       string `json:"mark"` // PASS | NEED_FIX | QUESTION
	IssueType  string `json:"issue_type,optional"`
	AssigneeID string `json:"assignee_id,optional"`
	Blocking   bool   `json:"blocking,optional"`
}

type CaseReviewCloseReq struct {
	ID string `path:"id"`
	// Decisions 收尾裁决清单：case_id → PASS | KEEP（无 PASS 条目逐项裁决；DRAFT/废弃强制 KEEP）。
	Decisions map[string]string `json:"decisions,optional"`
	Summary   string            `json:"summary,optional"`
}

type CaseReviewCloseResp struct {
	Status        string   `json:"status"`
	ApprovedCases []string `json:"approved_cases"`
	KeptCases     []string `json:"kept_cases"`
	ExcludedCases []string `json:"excluded_cases"` // DRAFT/废弃：不落锚点单列
}

type CaseReviewParticipantsPatchReq struct {
	ID     string                       `path:"id"`
	Add    []CaseReviewParticipantInput `json:"add,optional"`
	Remove []string                     `json:"remove,optional"`
	Waive  []CaseReviewWaiveInput       `json:"waive,optional"`
}

type CaseReviewWaiveInput struct {
	UserID string `json:"user_id"`
	Reason string `json:"reason"`
}

type CaseReviewDonePath struct {
	ID     string `path:"id"`
	UserID string `path:"userId"`
}

type CaseReviewSummaryResp struct {
	Head      CaseReviewHead `json:"head"`
	ByMark    map[string]int `json:"by_mark"`
	OutOfScopeNew int        `json:"out_of_scope_new"` // 范围外新增（差异面板单列）
}

type CaseReviewCommentListReq struct {
	ID     string `path:"id"`
	CaseID string `form:"case_id,optional"` // 指定用例；空=全评审评论
}

type CaseReviewCommentItem struct {
	ID        string          `json:"id"`
	CaseID    string          `json:"case_id"`
	Content   string          `json:"content"`
	Anchor    json.RawMessage `json:"anchor,omitempty"`
	ParentID  string          `json:"parent_id,omitempty"`
	Resolved  bool            `json:"resolved"`
	CreatedBy string          `json:"created_by,omitempty"`
	CreatedByName string      `json:"created_by_name,omitempty"`
	CreatedAt string          `json:"created_at"`
}

type CaseReviewCommentListResp struct {
	Comments []CaseReviewCommentItem `json:"comments"`
}
