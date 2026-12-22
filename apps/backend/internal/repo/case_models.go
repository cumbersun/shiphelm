package repo

import (
	"encoding/json"
	"time"

	"github.com/lib/pq"
)

// 用例管理域行模型（技术方案 §6；DDL 见 sql/migrations/20261021_case_management_foundation.sql）。
// 从属对象不冗余 space_id，一律经 set 推导（§4.0-6）。

// CaseModuleRow 模块树（按 空间×业务线×目录类型 建树）。
type CaseModuleRow struct {
	ID          string     `gorm:"column:id;primaryKey;default:gen_random_uuid()"`
	SpaceID     string     `gorm:"column:space_id"`
	BusinessID  string     `gorm:"column:business_id"`
	CatalogType string     `gorm:"column:catalog_type"`
	ParentID    *string    `gorm:"column:parent_id"`
	Name        string     `gorm:"column:name"`
	SortKey     string     `gorm:"column:sort_key"`
	IsSystem    bool       `gorm:"column:is_system"`
	Version     int64      `gorm:"column:version"`
	CreatedBy   *string    `gorm:"column:created_by"`
	UpdatedBy   *string    `gorm:"column:updated_by"`
	CreatedAt   time.Time  `gorm:"column:created_at"`
	UpdatedAt   time.Time  `gorm:"column:updated_at"`
	DeletedAt   *time.Time `gorm:"column:deleted_at"`
}

func (CaseModuleRow) TableName() string { return "case_modules" }

// CaseSetRow 用例集。
type CaseSetRow struct {
	ID                     string     `gorm:"column:id;primaryKey;default:gen_random_uuid()"`
	SpaceID                string     `gorm:"column:space_id"`
	BusinessID             string     `gorm:"column:business_id"`
	ModuleID               string     `gorm:"column:module_id"`
	CatalogType            string     `gorm:"column:catalog_type"`
	RequirementID          *string    `gorm:"column:requirement_id"`
	Name                   string     `gorm:"column:name"`
	OwnerID                *string    `gorm:"column:owner_id"`
	Status                 string     `gorm:"column:status"`
	EffectiveReviewStatus  string     `gorm:"column:effective_review_status"`
	ApprovedEffectiveCount int        `gorm:"column:approved_effective_count"`
	ActiveCaseCount        int        `gorm:"column:active_case_count"`
	BlockingOp             *string    `gorm:"column:blocking_op"`
	BlockingSince          *time.Time `gorm:"column:blocking_since"`
	BlockingTaskID         *string    `gorm:"column:blocking_task_id"`
	HeadVersion            int64      `gorm:"column:head_version"`
	CommitSeq              int64      `gorm:"column:commit_seq"`
	LastPublishedCommitSeq int64      `gorm:"column:last_published_commit_seq"`
	NextDisplayNo          int64      `gorm:"column:next_display_no"`
	Version                int64      `gorm:"column:version"`
	// md 真源集合（§21）：doc_key 为推送脚本的稳定标识；markdown_version 为当前 md 版本号（0 = 结构化集合）。
	DocKey          *string    `gorm:"column:doc_key"`
	MarkdownFormat  *string    `gorm:"column:markdown_format"`
	MarkdownVersion int64      `gorm:"column:markdown_version"`
	CreatedBy       *string    `gorm:"column:created_by"`
	UpdatedBy       *string    `gorm:"column:updated_by"`
	CreatedAt       time.Time  `gorm:"column:created_at"`
	UpdatedAt       time.Time  `gorm:"column:updated_at"`
	DeletedAt       *time.Time `gorm:"column:deleted_at"`
}

func (CaseSetRow) TableName() string { return "case_sets" }

// CaseGroupRow 图内场景分组（独立于外层模块树）。
type CaseGroupRow struct {
	ID          string     `gorm:"column:id;primaryKey;default:gen_random_uuid()"`
	SetID       string     `gorm:"column:set_id"`
	ParentID    *string    `gorm:"column:parent_id"`
	Name        string     `gorm:"column:name"`
	Description string     `gorm:"column:description"`
	SortKey     string     `gorm:"column:sort_key"`
	CreatedBy   *string    `gorm:"column:created_by"`
	UpdatedBy   *string    `gorm:"column:updated_by"`
	CreatedAt   time.Time  `gorm:"column:created_at"`
	UpdatedAt   time.Time  `gorm:"column:updated_at"`
	DeletedAt   *time.Time `gorm:"column:deleted_at"`
}

func (CaseGroupRow) TableName() string { return "case_groups" }

// CaseRow 用例（工作副本行）。
type CaseRow struct {
	ID                   string          `gorm:"column:id;primaryKey;default:gen_random_uuid()"`
	SetID                string          `gorm:"column:set_id"`
	GroupID              *string         `gorm:"column:group_id"`
	DisplayNo            int64           `gorm:"column:display_no"`
	Title                string          `gorm:"column:title"`
	Precondition         string          `gorm:"column:precondition"`
	Steps                json.RawMessage `gorm:"column:steps"`
	Level                string          `gorm:"column:level"`
	TestObject           string          `gorm:"column:test_object"`
	TestType             string          `gorm:"column:test_type"`
	Lifecycle            string          `gorm:"column:lifecycle"`
	ReviewState          string          `gorm:"column:review_state"`
	EffectiveReviewState string          `gorm:"column:effective_review_state"`
	ApprovedCaseVersion  *int64          `gorm:"column:approved_case_version"`
	ApprovedContentHash  string          `gorm:"column:approved_content_hash"`
	ApprovedHashVersion  *int            `gorm:"column:approved_hash_version"`
	ContentHash          string          `gorm:"column:content_hash"`
	HashVersion          int             `gorm:"column:hash_version"`
	CustomFields         json.RawMessage `gorm:"column:custom_fields"`
	ExternalSource       string          `gorm:"column:external_source"`
	ExternalID           string          `gorm:"column:external_id"`
	SortKey              string          `gorm:"column:sort_key"`
	Version              int64           `gorm:"column:version"`
	CreatedBy            *string         `gorm:"column:created_by"`
	UpdatedBy            *string         `gorm:"column:updated_by"`
	CreatedAt            time.Time       `gorm:"column:created_at"`
	UpdatedAt            time.Time       `gorm:"column:updated_at"`
	DeletedAt            *time.Time      `gorm:"column:deleted_at"`
	DeleteReason         string          `gorm:"column:delete_reason"`
}

func (CaseRow) TableName() string { return "cases" }

// CaseVersionRow 行级版本记录（与 cases.version 1:1 不变式）。
type CaseVersionRow struct {
	ID           string          `gorm:"column:id;primaryKey;default:gen_random_uuid()"`
	CaseID       string          `gorm:"column:case_id"`
	Version      int64           `gorm:"column:version"`
	Content      json.RawMessage `gorm:"column:content"`
	Source       string          `gorm:"column:source"`
	ChangeReason string          `gorm:"column:change_reason"`
	CommitRef    string          `gorm:"column:commit_ref"`
	MergeDetail  json.RawMessage `gorm:"column:merge_detail"`
	CreatedBy    *string         `gorm:"column:created_by"`
	CreatedAt    time.Time       `gorm:"column:created_at"`
}

func (CaseVersionRow) TableName() string { return "case_versions" }

// CaseCommitRow 提交游标头。
type CaseCommitRow struct {
	ID           string    `gorm:"column:id;primaryKey;default:gen_random_uuid()"`
	SetID        string    `gorm:"column:set_id"`
	CommitSeq    int64     `gorm:"column:commit_seq"`
	Source       string    `gorm:"column:source"`
	Actor        *string   `gorm:"column:actor"`
	TouchedCount int       `gorm:"column:touched_count"`
	CreatedAt    time.Time `gorm:"column:created_at"`
}

func (CaseCommitRow) TableName() string { return "case_commits" }

// CaseCommitCaseRow 提交触及用例子表。
type CaseCommitCaseRow struct {
	SetID     string `gorm:"column:set_id;primaryKey"`
	CommitSeq int64  `gorm:"column:commit_seq;primaryKey"`
	CaseID    string `gorm:"column:case_id;primaryKey"`
}

func (CaseCommitCaseRow) TableName() string { return "case_commit_cases" }

// CaseSetVersionRow 集合发布快照。
type CaseSetVersionRow struct {
	ID        string          `gorm:"column:id;primaryKey;default:gen_random_uuid()"`
	SetID     string          `gorm:"column:set_id"`
	Version   int64           `gorm:"column:version"`
	Snapshot  json.RawMessage `gorm:"column:snapshot"`
	CreatedBy *string         `gorm:"column:created_by"`
	CreatedAt time.Time       `gorm:"column:created_at"`
}

func (CaseSetVersionRow) TableName() string { return "case_set_versions" }

// CaseStructureLogRow 结构变更日志（STRUCTURE 子类型明细）。
type CaseStructureLogRow struct {
	ID        string          `gorm:"column:id;primaryKey;default:gen_random_uuid()"`
	SetID     string          `gorm:"column:set_id"`
	CommitSeq int64           `gorm:"column:commit_seq"`
	Ops       json.RawMessage `gorm:"column:ops"`
	Actor     *string         `gorm:"column:actor"`
	CreatedAt time.Time       `gorm:"column:created_at"`
}

func (CaseStructureLogRow) TableName() string { return "case_set_structure_log" }

// CaseDraftRow 个人草稿。
type CaseDraftRow struct {
	ID                   string          `gorm:"column:id;primaryKey;default:gen_random_uuid()"`
	SetID                string          `gorm:"column:set_id"`
	UserID               string          `gorm:"column:user_id"`
	Patch                json.RawMessage `gorm:"column:patch"`
	DraftBase            json.RawMessage `gorm:"column:draft_base"`
	DraftRev             int64           `gorm:"column:draft_rev"`
	StructureBaseVersion int64           `gorm:"column:structure_base_version"`
	UpdatedAt            time.Time       `gorm:"column:updated_at"`
	CreatedAt            time.Time       `gorm:"column:created_at"`
}

func (CaseDraftRow) TableName() string { return "case_drafts" }

// CaseProposalRow 变更提案头。
type CaseProposalRow struct {
	ID             string          `gorm:"column:id;primaryKey;default:gen_random_uuid()"`
	SetID          string          `gorm:"column:set_id"`
	RequestID      string          `gorm:"column:request_id"`
	Proposer       json.RawMessage `gorm:"column:proposer"`
	BaseSetVersion int64           `gorm:"column:base_set_version"`
	Status         string          `gorm:"column:status"`
	DecidedBy      *string         `gorm:"column:decided_by"`
	DecidedAt      *time.Time      `gorm:"column:decided_at"`
	Decision       json.RawMessage `gorm:"column:decision"`
	CreatedAt      time.Time       `gorm:"column:created_at"`
	UpdatedAt      time.Time       `gorm:"column:updated_at"`
}

func (CaseProposalRow) TableName() string { return "case_change_proposals" }

// CaseProposalItemRow 提案条目。
type CaseProposalItemRow struct {
	ID              string          `gorm:"column:id;primaryKey;default:gen_random_uuid()"`
	ProposalID      string          `gorm:"column:proposal_id"`
	Idx             int             `gorm:"column:idx"`
	Op              string          `gorm:"column:op"`
	CaseID          *string         `gorm:"column:case_id"`
	ExternalID      string          `gorm:"column:external_id"`
	Content         json.RawMessage `gorm:"column:content"`
	BaseCaseVersion *int64          `gorm:"column:base_case_version"`
	ItemState       string          `gorm:"column:item_state"`
}

func (CaseProposalItemRow) TableName() string { return "case_proposal_items" }

// CaseReviewRow 评审任务。
type CaseReviewRow struct {
	ID                string          `gorm:"column:id;primaryKey;default:gen_random_uuid()"`
	SetID             string          `gorm:"column:set_id"`
	Scope             json.RawMessage `gorm:"column:scope"`
	OwnerID           string          `gorm:"column:owner_id"`
	DueAt             *time.Time      `gorm:"column:due_at"`
	PassRule          string          `gorm:"column:pass_rule"`
	Status            string          `gorm:"column:status"`
	Summary           json.RawMessage `gorm:"column:summary"`
	RemindedAt        *time.Time      `gorm:"column:reminded_at"`
	OverdueRemindedAt *time.Time      `gorm:"column:overdue_reminded_at"`
	CreatedBy         *string         `gorm:"column:created_by"`
	CreatedAt         time.Time       `gorm:"column:created_at"`
	UpdatedAt         time.Time       `gorm:"column:updated_at"`
}

func (CaseReviewRow) TableName() string { return "case_reviews" }

// CaseReviewScopeItemRow 评审范围锚定（可索引子表）。
type CaseReviewScopeItemRow struct {
	ReviewID            string `gorm:"column:review_id;primaryKey"`
	CaseID              string `gorm:"column:case_id;primaryKey"`
	AnchoredCaseVersion int64  `gorm:"column:anchored_case_version"`
	AnchoredContentHash string `gorm:"column:anchored_content_hash"`
	AnchoredHashVersion int    `gorm:"column:anchored_hash_version"`
	DeprecatedFlag      bool   `gorm:"column:deprecated_flag"`
}

func (CaseReviewScopeItemRow) TableName() string { return "case_review_scope_items" }

// CaseReviewParticipantRow 评审参与人。
type CaseReviewParticipantRow struct {
	ID           string         `gorm:"column:id;primaryKey;default:gen_random_uuid()"`
	ReviewID     string         `gorm:"column:review_id"`
	UserID       string         `gorm:"column:user_id"`
	Required     bool           `gorm:"column:required"`
	Progress     string         `gorm:"column:progress"`
	ScopeCaseIDs pq.StringArray `gorm:"column:scope_case_ids;type:uuid[]"`
	WaiveReason  string         `gorm:"column:waive_reason"`
}

func (CaseReviewParticipantRow) TableName() string { return "case_review_participants" }

// CaseReviewMarkRow 评审标记（锚定内容哈希）。
type CaseReviewMarkRow struct {
	ID                       string    `gorm:"column:id;primaryKey;default:gen_random_uuid()"`
	ReviewID                 string    `gorm:"column:review_id"`
	CaseID                   string    `gorm:"column:case_id"`
	CaseVersion              int64     `gorm:"column:case_version"`
	AnchoredContentHash      string    `gorm:"column:anchored_content_hash"`
	AnchoredHashVersion      int       `gorm:"column:anchored_hash_version"`
	ReviewerID               string    `gorm:"column:reviewer_id"`
	Mark                     string    `gorm:"column:mark"`
	IssueType                string    `gorm:"column:issue_type"`
	AssigneeID               *string   `gorm:"column:assignee_id"`
	Blocking                 bool      `gorm:"column:blocking"`
	ResolvedState            string    `gorm:"column:resolved_state"`
	Invalidated              bool      `gorm:"column:invalidated"`
	InvalidatedByCaseVersion *int64    `gorm:"column:invalidated_by_case_version"`
	CreatedAt                time.Time `gorm:"column:created_at"`
	UpdatedAt                time.Time `gorm:"column:updated_at"`
}

func (CaseReviewMarkRow) TableName() string { return "case_review_marks" }

// CaseReviewCommentRow 评审评论（锚定步骤 sid）。
type CaseReviewCommentRow struct {
	ID          string          `gorm:"column:id;primaryKey;default:gen_random_uuid()"`
	ReviewID    string          `gorm:"column:review_id"`
	CaseID      string          `gorm:"column:case_id"`
	Anchor      json.RawMessage `gorm:"column:anchor"`
	ParentID    *string         `gorm:"column:parent_id"`
	Content     string          `gorm:"column:content"`
	Mentions    json.RawMessage `gorm:"column:mentions"`
	Attachments json.RawMessage `gorm:"column:attachments"`
	Resolved    bool            `gorm:"column:resolved"`
	CreatedBy   *string         `gorm:"column:created_by"`
	CreatedAt   time.Time       `gorm:"column:created_at"`
	DeletedAt   *time.Time      `gorm:"column:deleted_at"`
}

func (CaseReviewCommentRow) TableName() string { return "case_review_comments" }

// CaseImportBatchRow 导入批次（解析由后台任务推进）。
type CaseImportBatchRow struct {
	ID           string          `gorm:"column:id;primaryKey;default:gen_random_uuid()"`
	SetID        *string         `gorm:"column:set_id"`
	Source       string          `gorm:"column:source"`
	SourceRef    string          `gorm:"column:source_ref"`
	RawObjectKey string          `gorm:"column:raw_object_key"`
	Target       json.RawMessage `gorm:"column:target"`
	Mode         string          `gorm:"column:mode"`
	Status       string          `gorm:"column:status"`
	Stats        json.RawMessage `gorm:"column:stats"`
	ItemsPreview json.RawMessage `gorm:"column:items_preview"`
	LockedBy     string          `gorm:"column:locked_by"`
	RunAfter     time.Time       `gorm:"column:run_after;default:now()"`
	CreatedBy    *string         `gorm:"column:created_by"`
	CreatedAt    time.Time       `gorm:"column:created_at"`
	UpdatedAt    time.Time       `gorm:"column:updated_at"`
}

func (CaseImportBatchRow) TableName() string { return "case_import_batches" }

// CaseImportItemRow 导入逐条结果。
type CaseImportItemRow struct {
	ID              string          `gorm:"column:id;primaryKey;default:gen_random_uuid()"`
	BatchID         string          `gorm:"column:batch_id"`
	Idx             int             `gorm:"column:idx"`
	ExternalID      string          `gorm:"column:external_id"`
	Parsed          json.RawMessage `gorm:"column:parsed"`
	BaseCaseVersion *int64          `gorm:"column:base_case_version"`
	Result          string          `gorm:"column:result"`
	Warnings        json.RawMessage `gorm:"column:warnings"`
	CaseID          *string         `gorm:"column:case_id"`
}

func (CaseImportItemRow) TableName() string { return "case_import_items" }

// CaseMcpRequestRow MCP 写入请求（request_id 幂等）。
type CaseMcpRequestRow struct {
	ID          string          `gorm:"column:id;primaryKey;default:gen_random_uuid()"`
	RequestID   string          `gorm:"column:request_id"`
	Caller      json.RawMessage `gorm:"column:caller"`
	Target      json.RawMessage `gorm:"column:target"`
	BaseVersion *int64          `gorm:"column:base_version"`
	Status      string          `gorm:"column:status"`
	Result      json.RawMessage `gorm:"column:result"`
	CreatedAt   time.Time       `gorm:"column:created_at"`
	UpdatedAt   time.Time       `gorm:"column:updated_at"`
}

func (CaseMcpRequestRow) TableName() string { return "case_mcp_requests" }

// CaseTagRow 标签字典（含待审态）。
type CaseTagRow struct {
	ID         string     `gorm:"column:id;primaryKey;default:gen_random_uuid()"`
	BusinessID string     `gorm:"column:business_id"`
	Name       string     `gorm:"column:name"`
	Status     string     `gorm:"column:status"`
	MergedInto *string    `gorm:"column:merged_into"`
	Version    int64      `gorm:"column:version"`
	CreatedBy  *string    `gorm:"column:created_by"`
	UpdatedBy  *string    `gorm:"column:updated_by"`
	CreatedAt  time.Time  `gorm:"column:created_at"`
	UpdatedAt  time.Time  `gorm:"column:updated_at"`
	DeletedAt  *time.Time `gorm:"column:deleted_at"`
}

func (CaseTagRow) TableName() string { return "case_tags" }

// CaseFieldDefRow 自定义字段定义。
type CaseFieldDefRow struct {
	ID           string          `gorm:"column:id;primaryKey;default:gen_random_uuid()"`
	BusinessID   string          `gorm:"column:business_id"`
	FieldKey     string          `gorm:"column:field_key"`
	FieldType    string          `gorm:"column:field_type"`
	Required     bool            `gorm:"column:required"`
	Options      json.RawMessage `gorm:"column:options"`
	DefaultValue string          `gorm:"column:default_value"`
	Disabled     bool            `gorm:"column:disabled"`
	FillGuide    string          `gorm:"column:fill_guide"`
	Version      int64           `gorm:"column:version"`
	CreatedBy    *string         `gorm:"column:created_by"`
	UpdatedBy    *string         `gorm:"column:updated_by"`
	CreatedAt    time.Time       `gorm:"column:created_at"`
	UpdatedAt    time.Time       `gorm:"column:updated_at"`
	DeletedAt    *time.Time      `gorm:"column:deleted_at"`
}

func (CaseFieldDefRow) TableName() string { return "case_field_defs" }

// CaseBusinessSettingRow 业务线级策略（未知标签策略等）。
type CaseBusinessSettingRow struct {
	BusinessID       string    `gorm:"column:business_id;primaryKey"`
	UnknownTagPolicy string    `gorm:"column:unknown_tag_policy"`
	UpdatedBy        *string   `gorm:"column:updated_by"`
	UpdatedAt        time.Time `gorm:"column:updated_at"`
}

func (CaseBusinessSettingRow) TableName() string { return "case_business_settings" }

// CaseExportTaskRow 异步导出任务。
type CaseExportTaskRow struct {
	ID         string          `gorm:"column:id;primaryKey;default:gen_random_uuid()"`
	SetID      string          `gorm:"column:set_id"`
	SetVersion *int64          `gorm:"column:set_version"`
	Scope      string          `gorm:"column:scope"`
	Format     string          `gorm:"column:format"`
	RangeSpec  json.RawMessage `gorm:"column:range_spec"`
	Status     string          `gorm:"column:status"`
	ObjectKey  string          `gorm:"column:object_key"`
	Error      string          `gorm:"column:error"`
	LockedBy   string          `gorm:"column:locked_by"`
	RunAfter   time.Time       `gorm:"column:run_after;default:now()"`
	CreatedBy  *string         `gorm:"column:created_by"`
	CreatedAt  time.Time       `gorm:"column:created_at"`
	UpdatedAt  time.Time       `gorm:"column:updated_at"`
}

func (CaseExportTaskRow) TableName() string { return "case_export_tasks" }

// ===== 用例文档（md 真源，技术方案 §21） =====

// CaseSetMarkdownVersionRow md 真源集合的版本（append-only，§21）：content 列即 md 真源，
// storage_object_id 指向可选对象存储镜像登记；operator 为推送脚本带来的操作人显示名。
type CaseSetMarkdownVersionRow struct {
	ID              string          `gorm:"column:id;primaryKey;default:gen_random_uuid()"`
	SetID           string          `gorm:"column:set_id"`
	Version         int64           `gorm:"column:version"`
	Content         string          `gorm:"column:content"`
	ContentSHA256   string          `gorm:"column:content_sha256"`
	CaseCount       int             `gorm:"column:case_count"`
	Source          string          `gorm:"column:source"`
	StorageObjectID *string         `gorm:"column:storage_object_id"`
	Operator        string          `gorm:"column:operator"`
	OpsJSON         json.RawMessage `gorm:"column:ops_json"` // 本次结构化操作（edit）或回滚来源（rollback），审计/回放用
	CreatedBy       *string         `gorm:"column:created_by"`
	CreatedAt       time.Time       `gorm:"column:created_at"`
}

func (CaseSetMarkdownVersionRow) TableName() string { return "case_set_markdown_versions" }

// CaseSetMarkdownDraftRow md 集合脑图编辑草稿（按人一份，§21.5）：未保存的 ops 队列与临时节点类型登记，不进版本链。
type CaseSetMarkdownDraftRow struct {
	ID          string          `gorm:"column:id;primaryKey;default:gen_random_uuid()"`
	SetID       string          `gorm:"column:set_id"`
	UserID      string          `gorm:"column:user_id"`
	BaseVersion int64           `gorm:"column:base_version"`
	Ops         json.RawMessage `gorm:"column:ops"`
	TempKinds   json.RawMessage `gorm:"column:temp_kinds"`
	CreatedAt   time.Time       `gorm:"column:created_at"`
	UpdatedAt   time.Time       `gorm:"column:updated_at"`
}

func (CaseSetMarkdownDraftRow) TableName() string { return "case_set_markdown_drafts" }
