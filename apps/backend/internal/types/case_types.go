package types

import (
	"encoding/json"

	"gateai_aicp/apps/backend/internal/pkg/casemerge"
)

// 用例管理平台 DTO（技术方案 §7）。内容载荷直接复用 casemerge.CaseData（含 json 标签）。

// ===== 模块树 =====

type CaseModuleListReq struct {
	SpaceID     string `form:"space_id"` // 必填（§4.0-6）
	BusinessID  string `form:"business_id,optional"`
	CatalogType string `form:"catalog_type,optional"` // REQUIREMENT（缺省）| BASELINE
}

type CaseModuleNode struct {
	ID       string `json:"id"`
	ParentID string `json:"parent_id,omitempty"`
	Name     string `json:"name"`
	IsSystem bool   `json:"is_system"`
	Version  int64  `json:"version"`
	Business string `json:"business_id"`
}

type CaseModuleListResp struct {
	Modules []CaseModuleNode `json:"modules"`
}

type CaseModuleCreateReq struct {
	SpaceID     string  `json:"space_id"`
	BusinessID  string  `json:"business_id"`
	CatalogType string  `json:"catalog_type,optional"`
	ParentID    *string `json:"parent_id,optional"`
	Name        string  `json:"name"`
}

type CaseModulePatchReq struct {
	ID          string `path:"id"`
	Name        string `json:"name"`
	BaseVersion int64  `json:"base_version"`
}

type CaseModuleMoveReq struct {
	ID          string  `path:"id"`
	NewParentID *string `json:"new_parent_id,optional"`
	BaseVersion int64   `json:"base_version"`
}

type CaseIDPath struct {
	ID string `path:"id"`
}

// ===== 用例集 =====

type CaseSetListReq struct {
	SpaceID       string `form:"space_id"` // 必填
	BusinessID    string `form:"business_id,optional"`
	CatalogType   string `form:"catalog_type,optional"`
	ModuleID      string `form:"module_id,optional"`
	RequirementID string `form:"requirement_id,optional"`
	Keyword       string `form:"keyword,optional"`
	Status        string `form:"status,optional"`
	Page          int    `form:"page,optional"`
	PageSize      int    `form:"page_size,optional"`
}

type CaseSetItem struct {
	ID            string `json:"id"`
	SpaceID       string `json:"space_id"`
	BusinessID    string `json:"business_id"`
	ModuleID      string `json:"module_id"`
	CatalogType   string `json:"catalog_type"`
	RequirementID string `json:"requirement_id,omitempty"`
	Name          string `json:"name"`
	// 展示字段（§9.2 列表列）：关联需求显示编号/标题、业务线显示名、负责人显示姓名，
	// 而非裸 UUID（TC_M01_023/025/M04_001）。
	RequirementNo          string `json:"requirement_no,omitempty"`
	RequirementTitle       string `json:"requirement_title,omitempty"`
	BusinessName           string `json:"business_name,omitempty"`
	OwnerID                string `json:"owner_id,omitempty"`
	OwnerName              string `json:"owner_name,omitempty"`
	Status                 string `json:"status"`
	EffectiveReviewStatus  string `json:"effective_review_status"`
	ActiveCaseCount        int    `json:"active_case_count"`
	TotalCaseCount         int    `json:"total_case_count"` // 含 DRAFT/DEPRECATED，与脑图节点数一致（TC_M01_026）
	ApprovedEffectiveCount int    `json:"approved_effective_count"`
	HeadVersion            int64  `json:"head_version"`
	CommitSeq              int64  `json:"commit_seq"`
	LastPublishedCommitSeq int64  `json:"last_published_commit_seq"`
	HasUnpublishedChanges  bool   `json:"has_unpublished_changes"`
	BlockingOp             string `json:"blocking_op,omitempty"`
	// md 真源集合（§21）：doc_key 推送标识；markdown_version 当前 md 版本（0 = 结构化集合）。
	DocKey          string `json:"doc_key,omitempty"`
	MarkdownFormat  string `json:"markdown_format,omitempty"`
	MarkdownVersion int64  `json:"markdown_version,omitempty"`
	Version         int64  `json:"version"`
	CreatedBy       string `json:"created_by,omitempty"`
	UpdatedAt       string `json:"updated_at"`
}

type CaseSetListResp struct {
	Items           []CaseSetItem `json:"items"`
	Total           int64         `json:"total"`
	RestrictedCount int64         `json:"restricted_count,omitempty"` // requirement_id 查询时无权集合数
}

type CaseSetCreateReq struct {
	SpaceID       string `json:"space_id"`
	BusinessID    string `json:"business_id"`
	CatalogType   string `json:"catalog_type,optional"` // 缺省 REQUIREMENT
	ModuleID      string `json:"module_id,optional"`    // 缺省归入「未分类」
	RequirementID string `json:"requirement_id,optional"`
	Name          string `json:"name"`
	OwnerID       string `json:"owner_id,optional"`
}

type CaseSetPatchReq struct {
	ID          string  `path:"id"`
	Name        *string `json:"name,optional"`
	OwnerID     *string `json:"owner_id,optional"`
	BaseVersion int64   `json:"base_version"`
}

type CaseSetMoveReq struct {
	ID             string `path:"id"`
	TargetModuleID string `json:"target_module_id"`
	BaseVersion    int64  `json:"base_version"`
}

type CaseSetLinkRequirementReq struct {
	ID            string `path:"id"`
	RequirementID string `json:"requirement_id"` // 空串=解除关联
	BaseVersion   int64  `json:"base_version"`
}

type CaseSetUnblockReq struct {
	ID     string `path:"id"`
	Reason string `json:"reason,optional"`
}

// ===== 图与变更 =====

type CaseGraphReq struct {
	ID      string `path:"id"`
	GroupID string `form:"group,optional"`
	Version int64  `form:"version,optional"` // >0 读指定已发布版本快照
	Cursor  string `form:"cursor,optional"`  // 批次一规模上限 1000，暂不分页
}

type CaseGraphGroup struct {
	ID       string `json:"id"`
	ParentID string `json:"parent_id,omitempty"`
	Name     string `json:"name"`
	Desc     string `json:"description,omitempty"`
	SortKey  string `json:"sort_key"`
}

type CaseGraphCase struct {
	ID                   string             `json:"id"`
	GroupID              string             `json:"group_id,omitempty"`
	DisplayNo            int64              `json:"display_no"`
	Data                 casemerge.CaseData `json:"data"`
	Lifecycle            string             `json:"lifecycle"`
	ReviewState          string             `json:"review_state"`
	EffectiveReviewState string             `json:"effective_review_state"`
	Version              int64              `json:"case_version"`
	ContentHash          string             `json:"content_hash"`
	HashVersion          int                `json:"hash_version"`
	SortKey              string             `json:"sort_key"`
	ExternalSource       string             `json:"external_source,omitempty"`
	ExternalID           string             `json:"external_id,omitempty"`
	// Raw 用例原文块：仅 md 真源集合的图谱（view=markdown，§21）填充，结构化集合为空。
	Raw string `json:"raw,omitempty"`
	// UpdatedAt / UpdatedVersion：md 集合里该用例最近一次内容变化（标题或正文）所在版本及其时间，
	// 按版本链逐版 diff 得出（新出现也算变化），供脑图「日期」筛选；结构化集合为空。
	UpdatedAt      string `json:"updated_at,omitempty"`
	UpdatedVersion int64  `json:"updated_version,omitempty"`
}

type CaseGraphResp struct {
	Set       CaseSetItem      `json:"set"`
	View      string           `json:"view"`    // working | published | markdown
	Version   int64            `json:"version"` // published 视图的集合版本；markdown 视图的 md 版本
	Groups    []CaseGraphGroup `json:"groups"`
	Cases     []CaseGraphCase  `json:"cases"`
	NextCur   string           `json:"next_cursor,omitempty"`
	Truncated bool             `json:"truncated,omitempty"`
}

type CaseChangesReq struct {
	ID             string `path:"id"`
	SinceCommitSeq int64  `form:"since_commit_seq"`
	Limit          int    `form:"limit,optional"`
}

type CaseChangeCommit struct {
	CommitSeq    int64    `json:"commit_seq"`
	Source       string   `json:"source"`
	Actor        string   `json:"actor,omitempty"`
	TouchedCount int      `json:"touched_count"`
	CaseIDs      []string `json:"case_ids"`
	CreatedAt    string   `json:"created_at"`
}

type CaseChangesResp struct {
	Commits    []CaseChangeCommit `json:"commits"`
	HeadSeq    int64              `json:"head_commit_seq"`
	HasMore    bool               `json:"has_more"`
	FullReload bool               `json:"full_reload"` // since 过旧（被清理）时置位
}

// ===== 草稿与提交 =====

// CaseDraftOp 草稿内单条待提交操作（key=case_id 或新建临时 id）。
// 注意：本结构出现在请求体（PUT draft / merge），go-zero 解析把无 optional 的字段视为必填，
// 所以这里一律 `optional,omitempty`（optional 给 go-zero，omitempty 给响应序列化）。
type CaseDraftOp struct {
	Op             string             `json:"op"` // CREATE | UPDATE | DELETE
	BaseVersion    int64              `json:"base_version,optional,omitempty"`
	GroupID        *string            `json:"group_id,optional,omitempty"`
	Data           casemerge.CaseData `json:"data"`
	DeleteReason   string             `json:"delete_reason,optional,omitempty"`
	ExternalSource string             `json:"external_source,optional,omitempty"`
	ExternalID     string             `json:"external_id,optional,omitempty"`
}

type CaseDraftNewGroup struct {
	TempID   string  `json:"temp_id"`
	Name     string  `json:"name"`
	ParentID *string `json:"parent_id,optional,omitempty"` // 可为既有分组 id 或其他 temp_id
}

type CaseDraftPatch struct {
	Ops       map[string]CaseDraftOp `json:"ops,optional"`
	NewGroups []CaseDraftNewGroup    `json:"new_groups,optional,omitempty"`
}

type CaseDraftGetResp struct {
	Patch                CaseDraftPatch `json:"patch"`
	DraftRev             int64          `json:"draft_rev"`
	StructureBaseVersion int64          `json:"structure_base_version"`
	UpdatedAt            string         `json:"updated_at,omitempty"`
}

type CaseDraftPutReq struct {
	ID                   string         `path:"id"`
	Patch                CaseDraftPatch `json:"patch"`
	StructureBaseVersion int64          `json:"structure_base_version,optional"`
}

type CaseDraftMergeReq struct {
	ID    string         `path:"id"`
	Patch CaseDraftPatch `json:"patch"` // 待并入的另一会话 patch
}

type CaseDraftMergeConflict struct {
	Key       string          `json:"key"` // case_id / temp_id
	Conflicts json.RawMessage `json:"conflicts"`
}

type CaseDraftMergeResp struct {
	Patch     CaseDraftPatch           `json:"patch"`
	DraftRev  int64                    `json:"draft_rev"`
	Conflicts []CaseDraftMergeConflict `json:"conflicts,omitempty"`
}

type CaseDraftCommitReq struct {
	ID      string   `path:"id"`
	CaseIDs []string `json:"case_ids,optional"` // 空=全部；选择子集按依赖闭包扩展
	Reason  string   `json:"reason,optional"`
}

type CaseCommitConflictItem struct {
	CaseID     string          `json:"case_id"`
	Kind       string          `json:"kind"` // MERGE | FIELD_VALIDATION | NOT_FOUND | EXTERNAL_ID | TAG_UNKNOWN
	Merge      json.RawMessage `json:"merge,omitempty"`
	Violations json.RawMessage `json:"violations,omitempty"`
	Tags       []string        `json:"tags,omitempty"` // TAG_UNKNOWN 的未知标签清单
}

type CaseDraftCommitResp struct {
	CommitSeq int64                    `json:"commit_seq"`
	Created   []string                 `json:"created"`
	Updated   []string                 `json:"updated"`
	Deleted   []string                 `json:"deleted"`
	Merged    map[string]any           `json:"merged,omitempty"`
	DisplayNo map[string]int64         `json:"display_no,omitempty"`
	NewIDs    map[string]string        `json:"new_ids,omitempty"`
	Conflicts []CaseCommitConflictItem `json:"conflicts,omitempty"` // 非空=整体未落库（FR09.6）
	DraftRev  int64                    `json:"draft_rev"`
}

type CasePublishReq struct {
	ID           string `path:"id"`
	IncludeDraft bool   `json:"include_draft,optional"` // 缺省 false（§5.1 DRAFT 边界）
}

type CasePublishResp struct {
	Version int64 `json:"version"`
}

type CaseSetVersionsResp struct {
	Versions []CaseSetVersionItem `json:"versions"`
}

type CaseSetVersionItem struct {
	Version   int64  `json:"version"`
	CreatedBy string `json:"created_by,omitempty"`
	CreatedAt string `json:"created_at"`
	// md 真源集合的版本附带（§21）：来源（import/edit/rollback）、解析到的用例数、操作人、原文 sha256。
	Source        string `json:"source,omitempty"`
	CaseCount     int    `json:"case_count,omitempty"`
	Operator      string `json:"operator,omitempty"`
	ContentSHA256 string `json:"content_sha256,omitempty"`
}

// ===== 用例 =====

type CaseBatchGetReq struct {
	IDs string `form:"ids"` // 逗号分隔，≤200
}

type CaseBatchGetResp struct {
	Cases       []CaseGraphCase `json:"cases"`
	RejectedIDs []string        `json:"rejected_ids"` // 无权/非试点/不存在不区分
}

type CaseVersionsResp struct {
	Versions []CaseVersionItem `json:"versions"`
}

type CaseVersionItem struct {
	Version      int64           `json:"version"`
	Source       string          `json:"source"`
	ChangeReason string          `json:"change_reason,omitempty"`
	CommitRef    string          `json:"commit_ref,omitempty"`
	MergeDetail  json.RawMessage `json:"merge_detail,omitempty"`
	Content      json.RawMessage `json:"content"`
	CreatedBy    string          `json:"created_by,omitempty"`
	CreatedAt    string          `json:"created_at"`
}

type CaseRollbackReq struct {
	ID        string `path:"id"`
	ToVersion int64  `json:"to_version"`
	Reason    string `json:"reason,optional"`
}

type CaseDeprecateReq struct {
	ID     string `path:"id"`
	Reason string `json:"reason,optional"`
}

// ===== 回收站 =====

type CaseRecycleReq struct {
	Type    string `form:"type,optional"` // set | case；缺省 set
	SpaceID string `form:"space_id,optional"`
}

type CaseRecycleItem struct {
	ID         string `json:"id"`
	Type       string `json:"type"`
	Name       string `json:"name"`
	SetID      string `json:"set_id,omitempty"`
	BusinessID string `json:"business_id"`
	DeletedAt  string `json:"deleted_at"`
	DeletedBy  string `json:"deleted_by,omitempty"`
}

type CaseRecycleResp struct {
	Items []CaseRecycleItem `json:"items"`
}

// ===== 转化 =====

type CaseConvertTarget struct {
	Mode           string `json:"mode"` // COPY | MIGRATE
	BusinessID     string `json:"business_id,optional"`
	SpaceID        string `json:"space_id,optional"`
	TargetModuleID string `json:"target_module_id,optional"` // MIGRATE 必填
	CatalogType    string `json:"catalog_type,optional"`     // COPY 新建集合用
	SetName        string `json:"set_name,optional"`
}

type CaseConvertPreviewReq struct {
	SourceSetID string            `json:"source_set_id"`
	Target      CaseConvertTarget `json:"target"`
	CaseIDs     []string          `json:"case_ids,optional"` // 空=全部
}

type CaseConvertMappingEntry struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"`   // tag | custom_field
	Status string `json:"status"` // OK | MISSING | TYPE_MISMATCH
}

type CaseConvertPreviewResp struct {
	CaseCount     int                       `json:"case_count"`
	GroupCount    int                       `json:"group_count"`
	Mappings      []CaseConvertMappingEntry `json:"mappings"`
	RequiresAdmin bool                      `json:"requires_admin"` // 跨业务线：双侧授权
}

type CaseConvertCommitReq struct {
	SourceSetID string            `json:"source_set_id"`
	Target      CaseConvertTarget `json:"target"`
	CaseIDs     []string          `json:"case_ids,optional"`
	// MappingDecisions 缺失字典的处理：name → NEW（目标新建）| DROP（丢弃）；类型不符仅 DROP。
	MappingDecisions map[string]string `json:"mapping_decisions,optional"`
}

type CaseConvertCommitResp struct {
	TargetSetID string   `json:"target_set_id"`
	Created     int      `json:"created"`
	Dropped     []string `json:"dropped_values,omitempty"`
}

// ===== 导入 =====

type CaseImportCreateReq struct {
	Source    string `json:"source"`              // MARKDOWN | MEEGLE | QCINFRA
	Content   string `json:"content,optional"`    // MARKDOWN 正文（≤20MB）
	SourceRef string `json:"source_ref,optional"` // MEEGLE set_id/链接 或 QCINFRA 永久链接
	// 目标：二选一
	SetID  string            `json:"set_id,optional"`
	NewSet *CaseSetCreateReq `json:"new_set,optional"`
}

type CaseImportStatusResp struct {
	ID        string          `json:"id"`
	Status    string          `json:"status"`
	Source    string          `json:"source"`
	SetID     string          `json:"set_id,omitempty"`
	Stats     json.RawMessage `json:"stats,omitempty"`
	CreatedAt string          `json:"created_at"`
	UpdatedAt string          `json:"updated_at"`
}

type CaseImportPreviewResp struct {
	ID     string                  `json:"id"`
	Status string                  `json:"status"`
	Stats  json.RawMessage         `json:"stats,omitempty"`
	Items  []CaseImportPreviewItem `json:"items"`
}

type CaseImportPreviewItem struct {
	Idx        int                `json:"idx"`
	ExternalID string             `json:"external_id,omitempty"`
	GroupPath  []string           `json:"group_path,omitempty"`
	Data       casemerge.CaseData `json:"data"`
	Result     string             `json:"result"` // CREATED | UPDATED | PENDING_FIX | CONFLICT | FAILED
	Warnings   []string           `json:"warnings,omitempty"`
}

type CaseImportConfirmResp struct {
	ID         string `json:"id"`
	Status     string `json:"status"`
	Created    int    `json:"created"`
	Conflicts  int    `json:"conflicts"`
	PendingFix int    `json:"pending_fix"`
}

// ===== 配置 =====

type CaseTagListReq struct {
	BusinessID string `form:"business_id"`
	Status     string `form:"status,optional"`
}

type CaseTagItem struct {
	ID         string `json:"id"`
	BusinessID string `json:"business_id"`
	Name       string `json:"name"`
	Status     string `json:"status"` // ACTIVE | PENDING | DISABLED
	MergedInto string `json:"merged_into,omitempty"`
	Version    int64  `json:"version"`
}

type CaseTagListResp struct {
	Tags []CaseTagItem `json:"tags"`
}

type CaseTagCreateReq struct {
	BusinessID string `json:"business_id"`
	Name       string `json:"name"`
}

type CaseTagPatchReq struct {
	ID          string `path:"id"`
	Name        string `json:"name"`
	BaseVersion int64  `json:"base_version"`
}

type CaseTagMergeReq struct {
	ID       string `path:"id"`
	TargetID string `json:"target_id"`
}

type CaseTagApproveReq struct {
	ID       string `path:"id"`
	Action   string `json:"action"`             // APPROVE | MERGE | REJECT
	TargetID string `json:"target_id,optional"` // MERGE 时必填
}

type CaseFieldDefListReq struct {
	BusinessID string `form:"business_id"`
}

type CaseFieldDefItem struct {
	ID           string   `json:"id"`
	BusinessID   string   `json:"business_id"`
	FieldKey     string   `json:"field_key"`
	FieldType    string   `json:"field_type"`
	Required     bool     `json:"required"`
	Options      []string `json:"options"`
	DefaultValue string   `json:"default_value,omitempty"`
	Disabled     bool     `json:"disabled"`
	FillGuide    string   `json:"fill_guide,omitempty"`
	Version      int64    `json:"version"`
}

type CaseFieldDefListResp struct {
	Fields []CaseFieldDefItem `json:"fields"`
}

type CaseFieldDefCreateReq struct {
	BusinessID   string   `json:"business_id"`
	FieldKey     string   `json:"field_key"`
	FieldType    string   `json:"field_type"`
	Required     bool     `json:"required,optional"`
	Options      []string `json:"options,optional"`
	DefaultValue string   `json:"default_value,optional"`
	FillGuide    string   `json:"fill_guide,optional"`
}

type CaseFieldDefPatchReq struct {
	ID       string `path:"id"`
	Required *bool  `json:"required,optional"`
	// go-zero 解析 *[]string 会对每个元素按 slice 处理而报 type mismatch（TC PATCH field-defs）；
	// 改用非指针 slice：nil/空=不更新 options（枚举字段不允许清空，语义无损）。
	Options      []string `json:"options,optional"`
	DefaultValue *string  `json:"default_value,optional"`
	Disabled     *bool    `json:"disabled,optional"`
	FillGuide    *string  `json:"fill_guide,optional"`
	BaseVersion  int64    `json:"base_version"`
}

type CaseBusinessSettingsResp struct {
	BusinessID       string `json:"business_id"`
	UnknownTagPolicy string `json:"unknown_tag_policy"`
}

type CaseBusinessSettingsPutReq struct {
	BusinessID       string `path:"businessId"`
	UnknownTagPolicy string `json:"unknown_tag_policy"` // AUTO_CREATE | REJECT | PENDING_REVIEW
}

type CaseMoveReq struct {
	ID          string  `path:"id"`
	GroupID     *string `json:"group_id,optional"` // nil=保持；指向分组 id；空串=移到根
	AfterID     *string `json:"after_id,optional"` // 前驱用例 id；nil/空=目标分组首位
	BaseVersion int64   `json:"base_version"`
}

// CaseGroupPatchReq 既有分组改名（2026-11-25 决议：立即生效的结构操作，不进草稿）。
type CaseGroupPatchReq struct {
	ID   string `path:"id"`
	Name string `json:"name"`
}

// CaseGroupDeleteReq 既有分组删除（§5.3 结构规则）：mode=LIFT（缺省）直属子分组与用例移到上一级，只删这一层；
// RECYCLE 连同全部子分组删除，子树内用例进回收站。
type CaseGroupDeleteReq struct {
	ID   string `path:"id"`
	Mode string `form:"mode,optional"`
}

type CaseGroupDeleteResp struct {
	Mode            string   `json:"mode"`
	DeletedGroupIDs []string `json:"deleted_group_ids"`
	MovedGroupIDs   []string `json:"moved_group_ids"`
	MovedCaseIDs    []string `json:"moved_case_ids"`
	DeletedCaseIDs  []string `json:"deleted_case_ids"`
}

// ===== md 真源集合（§21） =====

// CaseMarkdownImportReq 推送/导入 md：字段名对齐 qc-infra import 契约
// （md/requirement_name/workflow/case_format/doc_key/operator；req_uid、dialect_meta 等多余字段忽略）。
// 同 doc_key 再推即追加版本；首推必须能定出业务线（business_id）。
type CaseMarkdownImportReq struct {
	MD              string `json:"md,optional"`
	SourceRef       string `json:"source_ref,optional"`       // 代替 md：qc-infra 永久链接 / download-markdown 地址
	RequirementName string `json:"requirement_name,optional"` // 集合名；空取一级标题
	Workflow        string `json:"workflow,optional"`         // ui | api（仅参与 doc_key 生成与回显）
	CaseFormat      string `json:"case_format,optional"`      // case_design | aacw | seven_level | plain；空自动识别，认不出按 plain（纯文档）
	DocKey          string `json:"doc_key,optional"`
	Operator        string `json:"operator,optional"`       // 显示名；空取当前用户
	SpaceID         string `json:"space_id,optional"`       // 首推：空取 caller space → 业务线首个空间
	BusinessID      string `json:"business_id,optional"`    // 首推必填
	ModuleID        string `json:"module_id,optional"`      // 首推：空归「未分类」
	RequirementID   string `json:"requirement_id,optional"` // 首推可选：Codrive 需求 uuid
	BaseVersion     int64  `json:"base_version,optional"`   // >0 时须等于当前 markdown_version
	// StructuredFallback 列表页「导入」弹窗带 true：内容是 md 集合存不了、导入向导认得的用例格式（ai-test-kit 新版、Multica 等）时，
	// 改建一个普通用例集并在后台走导入向导的解析与确认，不再存成纯文档或报无法识别。脚本推送不带，行为不变。
	StructuredFallback bool `json:"structured_fallback,optional"`
}

type CaseMarkdownImportResp struct {
	ID         string `json:"id"` // 集合 id
	DocKey     string `json:"doc_key"`
	URL        string `json:"url"` // 集合脑图页：/test-cases/sets/{docKey}
	Workflow   string `json:"workflow"`
	CaseFormat string `json:"case_format"`
	DocVersion int64  `json:"doc_version"`
	CaseCount  int    `json:"case_count"`
	CaseSHA256 string `json:"case_sha256"`
	// Structured 为 true 表示这次没有建 md 集合，而是建了普通用例集（doc_key / doc_version 为空）：
	// 用例在后台导入，ImportID 是导入批次，轮询 GET /api/case-imports/{id} 到 DONE / FAILED。
	Structured bool   `json:"structured,omitempty"`
	ImportID   string `json:"import_id,omitempty"`
	// Agent（MCP）通道的普通用例集导入在同一次调用里做完：ImportStatus 为批次终态（DONE / AWAITING_RESOLUTION），
	// CaseCount 是实际导入的条数，PendingFix 是其中待补全的条数。页面通道在后台导入，这两个字段为空。
	ImportStatus string `json:"import_status,omitempty"`
	PendingFix   int    `json:"pending_fix,omitempty"`
}

// CaseMarkdownDownloadReq 路径段为集合 uuid 或 doc_key。
type CaseMarkdownDownloadReq struct {
	ID      string `path:"id"`
	Version int64  `form:"version,optional"` // 0 = 最新
}

// CaseMarkdownOp 脑图上的一条结构化操作（§21.5，字段语义见 caseimport.Op）：
// 分组/用例用图谱 id（g1-2 / g1-c3）或本批 add_* 的 temp_id 指认。
type CaseMarkdownOp struct {
	Op       string `json:"op"`
	GroupID  string `json:"group_id,optional"`
	ParentID string `json:"parent_id,optional"`
	AfterID  string `json:"after_id,optional"`
	CaseID   string `json:"case_id,optional"`
	TempID   string `json:"temp_id,optional"`
	Name     string `json:"name,optional"`
	Title    string `json:"title,optional"`
	Raw      string `json:"raw,optional"`
}

// CaseMarkdownOpsReq 一次保存：base_version 必须等于集合当前 markdown_version（乐观锁），整批落为一个新版本。
type CaseMarkdownOpsReq struct {
	ID          string           `path:"id"`
	BaseVersion int64            `json:"base_version"`
	Ops         []CaseMarkdownOp `json:"ops"`
}

type CaseMarkdownOpsResp struct {
	MarkdownVersion int64             `json:"markdown_version"`
	CaseCount       int               `json:"case_count"`
	Added           map[string]string `json:"added"`   // temp_id → 新用例编号
	Renamed         map[string]string `json:"renamed"` // 旧编号 → 新编号（跨顶层模块移动按模块码改号）
	Deleted         []string          `json:"deleted"`
	Updated         []string          `json:"updated"`
}

// CaseMarkdownContentReq 读某版本 md 全文（全文编辑的初值）。
type CaseMarkdownContentReq struct {
	ID      string `path:"id"`
	Version int64  `form:"version,optional"` // 0 = 最新
}

type CaseMarkdownContentResp struct {
	MarkdownVersion int64  `json:"markdown_version"` // 集合当前版本
	Version         int64  `json:"version"`          // 本次返回的版本
	Content         string `json:"content"`
	CaseCount       int    `json:"case_count"`
}

// CaseMarkdownReplaceReq 全文替换：整篇 md 落为一个新版本（source=edit），base_version 乐观锁。
type CaseMarkdownReplaceReq struct {
	ID          string `path:"id"`
	BaseVersion int64  `json:"base_version"`
	Content     string `json:"content"`
}

type CaseMarkdownReplaceResp struct {
	MarkdownVersion int64 `json:"markdown_version"`
	CaseCount       int   `json:"case_count"`
}

// CaseMarkdownTempKind 本批新建、id 不带前缀（mind-elixir 自生成）的节点类型登记。
type CaseMarkdownTempKind struct {
	ID   string `json:"id"`
	Kind string `json:"kind"` // case | group
}

// CaseMarkdownDraftPutReq 保存草稿（前端防抖）：ops 为空即删草稿；base_version 须等于当前 markdown_version。
type CaseMarkdownDraftPutReq struct {
	ID          string                 `path:"id"`
	BaseVersion int64                  `json:"base_version"`
	Ops         []CaseMarkdownOp       `json:"ops,optional"`
	TempKinds   []CaseMarkdownTempKind `json:"temp_kinds,optional"`
}

type CaseMarkdownDraftResp struct {
	Exists      bool                   `json:"exists"`
	BaseVersion int64                  `json:"base_version,omitempty"`
	Ops         []CaseMarkdownOp       `json:"ops"`
	TempKinds   []CaseMarkdownTempKind `json:"temp_kinds"`
	UpdatedAt   string                 `json:"updated_at,omitempty"`
}

// CaseMarkdownRollbackReq 回滚到指定版本：追加一个内容等于该版本的新版本（版本链只追加）。
type CaseMarkdownRollbackReq struct {
	ID        string `path:"id"`
	ToVersion int64  `json:"to_version"`
}

type CaseMarkdownRollbackResp struct {
	MarkdownVersion int64 `json:"markdown_version"`
	CaseCount       int   `json:"case_count"`
}

// CaseMarkdownReviewReq md 集合评审结论（2026-11-25 决议）：能看到集合就能给；base_version 须等于当前 markdown_version，
// 结论对应一个已保存的版本。
type CaseMarkdownReviewReq struct {
	ID          string `path:"id"`
	BaseVersion int64  `json:"base_version"`
	Decision    string `json:"decision"` // APPROVED | NEED_FIX
	Note        string `json:"note,optional"`
}

// CaseMarkdownReviewItem 一次评审结论：谁、对哪个 md 版本、给了什么结论。
type CaseMarkdownReviewItem struct {
	ID              string `json:"id"`
	Decision        string `json:"decision"`
	MarkdownVersion int64  `json:"markdown_version"`
	Note            string `json:"note,omitempty"`
	CreatedBy       string `json:"created_by"`
	CreatedByName   string `json:"created_by_name,omitempty"`
	CreatedAt       string `json:"created_at"`
}

type CaseMarkdownReviewResp struct {
	EffectiveReviewStatus string                 `json:"effective_review_status"`
	Review                CaseMarkdownReviewItem `json:"review"`
	// MarkedCount 「评审通过」时被写上「通过」的未标用例数；大于 0 时正文落成了新版本，Review.MarkdownVersion 即该版本。
	MarkedCount int `json:"marked_count"`
}

type CaseMarkdownReviewListResp struct {
	Items []CaseMarkdownReviewItem `json:"items"`
}
