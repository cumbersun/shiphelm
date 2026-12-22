package workbench

// ---- 请求 ----

// FilterCondition 单条筛选条件。
// 三级级联：SpaceId（空间）+ WorkItemType（任务）+ Field（状态/经办人/任务名称/到期日/Bug 字段）。
// op 支持 in/nin/eq/neq；dueDate 额外支持 gte/lte；历史保存视图中的 priority 条件仍由后端兼容处理。
type FilterCondition struct {
	SpaceId      string   `json:"spaceId" bson:"spaceId"`
	WorkItemType string   `json:"workItemType" bson:"workItemType"`
	Field        string   `json:"field" bson:"field"`   // priority | status | workbenchGroupStatus | assignee | discoverer | taskName | dueDate | bugTitle | bugStatus | severity(P0-P4) | bugType | clientType | primaryBusiness | discoveryMethod | discoveryPhase | relatedRequirement
	Op           string   `json:"op" bson:"op"`         // in | nin | eq | neq | gte | lte
	Values       []string `json:"values" bson:"values"` // enum values, user ids, requirement ids, text, or YYYY-MM-DD
}

// ConditionLogic 多条 conditions 之间的连接方式。
type ConditionLogic string

const (
	ConditionLogicAnd ConditionLogic = "and"
	ConditionLogicOr  ConditionLogic = "or"
)

// DueFilter 到期日筛选（planned_end_at）。
type DueFilter struct {
	Op   string `json:"op"`   // before | after | eq
	Date string `json:"date"` // YYYY-MM-DD
}

// SortSpec 排序。
type SortSpec struct {
	Field string `json:"field"` // dueDate | taskTitle | assignee | status
	Order string `json:"order"` // asc | desc
}

// QueryRequest 列表查询（筛选/排序/分页全后端）。
type QueryRequest struct {
	Conditions           []FilterCondition `json:"conditions"`
	ConditionLogic       string            `json:"conditionLogic"`
	FilterConditions     []FilterCondition `json:"filterConditions"`
	FilterConditionLogic string            `json:"filterConditionLogic"`
	TaskName             string            `json:"taskName"`
	Due                  *DueFilter        `json:"due"`
	ShowTerminated       bool              `json:"showTerminated"` // 前端保留，后端本期忽略
	Sort                 *SortSpec         `json:"sort"`
	Page                 int               `json:"page"`
	PageSize             int               `json:"pageSize"`
}

// CountGroup 一个分组的计数请求（用其基线条件）。
type CountGroup struct {
	Key            string            `json:"key"`
	Conditions     []FilterCondition `json:"conditions"`
	ConditionLogic string            `json:"conditionLogic"`
	TaskName       string            `json:"taskName"`
	Due            *DueFilter        `json:"due"`
}

// CountRequest 批量计数请求。
type CountRequest struct {
	Groups []CountGroup `json:"groups"`
}

// CountResponse 批量计数响应。
type CountResponse struct {
	Counts map[string]int64 `json:"counts"`
}

// ---- 响应 ----

// AssigneeDTO 经办人。
type AssigneeDTO struct {
	Id   string `json:"id"`
	Name string `json:"name"`
}

// RequirementDTO 所属需求（标题与优先级取自需求；空间仅来自工作项自身的项目上下文）。
type RequirementDTO struct {
	Id         string `json:"id"`
	Title      string `json:"title"`
	Priority   string `json:"priority"`
	Summary    string `json:"summary"`
	BusinessId string `json:"businessId,omitempty"`
	SpaceId    string `json:"spaceId,omitempty"`
	SpaceName  string `json:"spaceName,omitempty"`
}

// NodeDTO 当前节点。
type NodeDTO struct {
	Id     string `json:"id"`
	CardId string `json:"cardId,omitempty"`
	Title  string `json:"title"`
}

// DocDTO 任务生成文档，与 task-management.documents 保持同一字段形态。
type DocDTO struct {
	Id            string `json:"id,omitempty"`
	DocumentId    string `json:"documentId,omitempty"`
	ArtifactId    string `json:"artifactId,omitempty"`
	TaskId        string `json:"taskId,omitempty"`
	Name          string `json:"name"`
	FileName      string `json:"fileName,omitempty"`
	Format        string `json:"format,omitempty"`
	MimeType      string `json:"mimeType,omitempty"`
	PreviewSource string `json:"previewSource,omitempty"`
	UpdatedBy     string `json:"updatedBy,omitempty"`
	UpdatedByName string `json:"updatedByName,omitempty"`
	CreatedAt     int64  `json:"createdAt,omitempty"`
	UpdatedAt     int64  `json:"updatedAt,omitempty"`
}

// BugDTO Bug 工作项摘要，仅 workItemType=bug 时返回。
type BugDTO struct {
	Id                string `json:"id"`
	BugNo             string `json:"bugNo,omitempty"`
	Title             string `json:"title"`
	Status            string `json:"status"`
	Severity          string `json:"severity,omitempty"`
	BugType           string `json:"bugType,omitempty"`
	ClientType        string `json:"clientType,omitempty"`
	PrimaryBusinessId string `json:"primaryBusinessId,omitempty"`
	DiscoveryMethod   string `json:"discoveryMethod,omitempty"`
	DiscoveryPhase    string `json:"discoveryPhase,omitempty"`
	UpdatedAt         string `json:"updatedAt,omitempty"`
}

// WorkItemItem 工作台列表项。前端显示标题 = requirement.title + " · " + taskTitle。
type WorkItemItem struct {
	Id             string         `json:"id"`
	TaskTitle      string         `json:"taskTitle"`
	WorkItemType   string         `json:"workItemType"`
	Status         string         `json:"status"`
	Assignee       *AssigneeDTO   `json:"assignee"`
	PlannedStartAt string         `json:"plannedStartAt,omitempty"`
	PlannedEndAt   string         `json:"plannedEndAt,omitempty"`
	EstimateDays   string         `json:"estimateDays,omitempty"`
	CompletedAt    string         `json:"completedAt,omitempty"`
	Requirement    RequirementDTO `json:"requirement"`
	Node           NodeDTO        `json:"node"`
	Bug            *BugDTO        `json:"bug,omitempty"`
	Docs           []DocDTO       `json:"docs"`
}

// ListResponse 列表响应（含分页）。
type ListResponse struct {
	List     []WorkItemItem `json:"list"`
	Total    int64          `json:"total"`
	Page     int            `json:"page"`
	PageSize int            `json:"pageSize"`
}
