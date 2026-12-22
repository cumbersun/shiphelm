package types

import (
	"encoding/json"
	"time"
)

// TimeFormatISO 时间字符串格式（ISO 8601 简化）
const TimeFormatISO = "2006-01-02T15:04:05Z"

// TimeFormatDate 纯日期格式
const TimeFormatDate = "2006-01-02"

// FormatTime 将 time.Time 格式化为 ISO 8601 字符串，零值返回空字符串
func FormatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(TimeFormatISO)
}

// FormatTimePtr 将 time.Time 格式化为 ISO 8601 字符串指针，零值返回 nil
func FormatTimePtr(t time.Time) *string {
	if t.IsZero() {
		return nil
	}
	s := t.UTC().Format(TimeFormatISO)
	return &s
}

// ParseTimeISO 解析时间字符串，支持 ISO 8601、RFC3339、纯日期格式，空字符串返回零值
func ParseTimeISO(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	// 依次尝试：完整时间 → RFC3339 → 纯日期
	if t, err := time.Parse(TimeFormatISO, s); err == nil {
		return t, nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	return time.Parse(TimeFormatDate, s)
}

// CreateWorkItemRequest 创建工作项请求
type CreateWorkItemRequest struct {
	ReviewResult      NullableString `json:"review_result"`
	RequirementId     string         `json:"requirement_id"`
	RequirementNodeId string         `json:"requirement_node_id"`
	WorkItemType      string         `json:"work_item_type"`
	Title             string         `json:"title"`
	Description       string         `json:"description,omitempty"`
	AssigneeUserId    string         `json:"assignee_user_id"`
	Status            string         `json:"status"`
	PlannedStartAt    string         `json:"planned_start_at,omitempty"`
	PlannedEndAt      string         `json:"planned_end_at,omitempty"`
	EstimateDays      *float64       `json:"estimate_days,omitempty"`
	ReleaseTag        NullableString `json:"release_tag"`
}

// NullableString JSON 可空字符串：区分「未传该字段」「显式 null」「有值」
// - 未传该字段 → NullableString{Set: false}
// - 显式 null  → NullableString{Set: true, Null: true}
// - 有值      → NullableString{Set: true, Null: false, Value: "xxx"}
type NullableString struct {
	Set   bool
	Null  bool
	Value string
}

func (ns *NullableString) UnmarshalJSON(data []byte) error {
	ns.Set = true
	if string(data) == "null" {
		ns.Null = true
		return nil
	}
	ns.Null = false
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	ns.Value = s
	return nil
}

// NullableInt64 JSON 可空 int64：区分「未传该字段」「显式 null」「有值」
type NullableInt64 struct {
	Set   bool
	Null  bool
	Value int64
}

func (ni *NullableInt64) UnmarshalJSON(data []byte) error {
	ni.Set = true
	if string(data) == "null" {
		ni.Null = true
		return nil
	}
	ni.Null = false
	var v int64
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	ni.Value = v
	return nil
}

// NullableFloat64 JSON 可空浮点数：区分「未传该字段」「显式 null」「有值」
type NullableFloat64 struct {
	Set   bool
	Null  bool
	Value float64
}

func (nf *NullableFloat64) UnmarshalJSON(data []byte) error {
	nf.Set = true
	if string(data) == "null" {
		nf.Null = true
		nf.Value = 0
		return nil
	}
	nf.Null = false
	return json.Unmarshal(data, &nf.Value)
}

// PatchWorkItemRequest 更新工作项请求
type PatchWorkItemRequest struct {
	ReviewResult               NullableString  `json:"review_result"`
	Title                      *string         `json:"title,omitempty"`
	Description                *string         `json:"description,omitempty"`
	Status                     *string         `json:"status,omitempty"`
	AssigneeUserId             *string         `json:"assignee_user_id,omitempty"`
	PlannedStartAt             NullableString  `json:"planned_start_at"`
	PlannedEndAt               NullableString  `json:"planned_end_at"`
	EstimateDays               NullableFloat64 `json:"estimate_days"`
	ReleaseTag                 NullableString  `json:"release_tag"`
	SecurityAcceptanceRequired *bool           `json:"security_acceptance_required,omitempty"`
	SecurityAcceptanceInfo     *string         `json:"security_acceptance_info,omitempty"`
	ExpectedUpdatedAt          *string         `json:"expected_updated_at,omitempty"`
	QualityReviewArtifactId    *string         `json:"quality_review_artifact_id,omitempty"`
}

// ListWorkItemsRequest 列表查询请求
type ListWorkItemsRequest struct {
	RequirementId     string `form:"requirement_id,optional"`
	RequirementNodeId string `form:"requirement_node_id,optional"`
	BugId             string `form:"bug_id,optional"`
	WorkItemType      string `form:"work_item_type,optional"`
	AssigneeUserId    string `form:"assignee_user_id,optional"`
	Status            string `form:"status,optional"`
	Title             string `form:"title,optional"`
	Mine              bool   `form:"mine,optional"`
	Offset            int    `form:"offset,optional"`
	Limit             int    `form:"limit,optional"`
	SortBy            string `form:"sort_by,optional"`
	SortOrder         string `form:"sort_order,optional"`
}

// WorkItemResponse 工作项详情响应
type WorkItemResponse struct {
	TaskKind          *string                `json:"taskKind"`
	TaskSubType       *string                `json:"taskSubType"`
	ReviewResult      *string                `json:"reviewResult"`
	SourceTaskRuleKey *string                `json:"sourceTaskRuleKey"`
	Id                string                 `json:"id"`
	RequirementId     string                 `json:"requirementId"`
	RequirementNodeId string                 `json:"requirementNodeId"`
	NodeTitle         string                 `json:"nodeTitle"`
	NodeCode          string                 `json:"nodeCode"`
	SourceWorkItemId  string                 `json:"sourceWorkItemId"`
	WorkItemType      string                 `json:"workItemType"`
	Title             string                 `json:"title"`
	Description       string                 `json:"description"`
	Priority          string                 `json:"priority,omitempty"`
	AssigneeUserId    string                 `json:"assigneeUserId"`
	AssigneeName      string                 `json:"assigneeName"`
	AssigneeAvatarURL string                 `json:"assigneeAvatarUrl,omitempty"`
	RoleKey           string                 `json:"roleKey"`
	Status            string                 `json:"status"`
	ReleaseTag        *string                `json:"releaseTag"`
	Readiness         string                 `json:"readiness"`
	BlockedBy         []BlockedByNode        `json:"blockedBy,omitempty"`
	PlannedStartAt    *string                `json:"plannedStartAt"`
	PlannedEndAt      *string                `json:"plannedEndAt"`
	EstimateDays      *float64               `json:"estimateDays"`
	StartedAt         *string                `json:"startedAt"`
	CompletedAt       *string                `json:"completedAt"`
	FinalArtifacts    []FinalArtifactSummary `json:"finalArtifacts"`
	Review            *WorkItemReviewView    `json:"review,omitempty"`
	CreatedAt         string                 `json:"createdAt"`
	UpdatedAt         string                 `json:"updatedAt"`
}

// WorkItemListItem 工作项列表项
type WorkItemListItem struct {
	TaskKind          *string                `json:"taskKind"`
	TaskSubType       *string                `json:"taskSubType"`
	ReviewResult      *string                `json:"reviewResult"`
	SourceTaskRuleKey *string                `json:"sourceTaskRuleKey"`
	Id                string                 `json:"id"`
	RequirementId     string                 `json:"requirementId"`
	RequirementTitle  string                 `json:"requirementTitle"`
	RequirementNodeId string                 `json:"requirementNodeId"`
	SourceWorkItemId  string                 `json:"sourceWorkItemId"`
	NodeTitle         string                 `json:"nodeTitle"`
	NodeCode          string                 `json:"nodeCode"`
	WorkItemType      string                 `json:"workItemType"`
	Title             string                 `json:"title"`
	Description       string                 `json:"description"`
	Priority          string                 `json:"priority,omitempty"`
	AssigneeUserId    string                 `json:"assigneeUserId"`
	AssigneeName      string                 `json:"assigneeName"`
	AssigneeAvatarURL string                 `json:"assigneeAvatarUrl,omitempty"`
	RoleKey           string                 `json:"roleKey"`
	Status            string                 `json:"status"`
	ReleaseTag        *string                `json:"releaseTag"`
	Readiness         string                 `json:"readiness"`
	BlockedBy         []BlockedByNode        `json:"blockedBy,omitempty"`
	PlannedStartAt    *string                `json:"plannedStartAt"`
	PlannedEndAt      *string                `json:"plannedEndAt"`
	EstimateDays      *float64               `json:"estimateDays"`
	StartedAt         *string                `json:"startedAt"`
	CompletedAt       *string                `json:"completedAt"`
	FinalArtifacts    []FinalArtifactSummary `json:"finalArtifacts"`
	Review            *WorkItemReviewView    `json:"review,omitempty"`
	CreatedAt         string                 `json:"createdAt"`

	DevelopmentFollowup bool `json:"developmentFollowup,omitempty"`
}

// WorkItemReviewView exposes immutable metadata for a system-managed review task.
// AI execution state is queried through the dedicated review-work-item API.
type WorkItemReviewView struct {
	ReviewType     string `json:"reviewType"`
	SystemManaged  bool   `json:"systemManaged"`
	DisplayInFlow  bool   `json:"displayInFlow"`
	FlowPosition   string `json:"flowPosition"`
	BlocksNextNode bool   `json:"blocksNextNode"`
}

// FinalArtifactSummary 终稿产物摘要
type FinalArtifactSummary struct {
	Id        string                `json:"id"`
	FileName  string                `json:"fileName"`
	Title     string                `json:"title,omitempty"`
	Format    string                `json:"format"`
	MimeType  string                `json:"mimeType"`
	SizeBytes int64                 `json:"sizeBytes"`
	Producer  *LifecycleUserSummary `json:"producer,omitempty"`
	CreatedAt string                `json:"createdAt,omitempty"`
	UpdatedAt string                `json:"updatedAt,omitempty"`
	// SourceURL 仅 LINK 产物有值，供前端直接跳转。
	SourceURL string `json:"source_url,omitempty"`
}

// ListWorkItemsResponse 列表响应
type ListWorkItemsResponse struct {
	Items  []*WorkItemListItem `json:"items"`
	Total  int64               `json:"total"`
	Offset int                 `json:"offset"`
	Limit  int                 `json:"limit"`
}

// BlockedByNode 阻塞节点
type BlockedByNode struct {
	NodeId   string `json:"nodeId"`
	NodeName string `json:"nodeName"`
	Status   string `json:"status"`
}

// RoleNodeMapping 角色-节点映射
type RoleNodeMapping struct {
	RoleId   string        `json:"roleId"`
	RoleKey  string        `json:"roleKey"`
	RoleName string        `json:"roleName"`
	Nodes    []NodeSummary `json:"nodes"`
}

// NodeSummary 节点摘要
type NodeSummary struct {
	NodeId     string `json:"nodeId"`
	NodeCode   string `json:"nodeCode"`
	Title      string `json:"title"`
	PhaseCode  string `json:"phaseCode"`
	PhaseOrder int64  `json:"phaseOrder"`
	Status     string `json:"status"`
	SortOrder  int64  `json:"sortOrder"`
	CanSkip    bool   `json:"canSkip"`
}

// WorkItemSkillsResponse 工作项关联技能列表
type WorkItemSkillsResponse struct {
	Skills  []WorkItemSkillSummary `json:"skills"`
	Total   int                    `json:"total"`
	Offset  int                    `json:"offset"`
	Limit   int                    `json:"limit"`
	HasMore bool                   `json:"hasMore"`
}

type WorkItemSkillQuery struct {
	Q          string
	Offset     int
	Limit      int
	ExcludeIDs []string
}

// WorkItemSkillSummary 工作项技能摘要
type WorkItemSkillSummary struct {
	ID              string `json:"id"`
	SkillKey        string `json:"skillKey,omitempty"`
	Name            string `json:"name"`
	DisplayName     string `json:"displayName,omitempty"`
	Description     string `json:"description,omitempty"`
	Category        string `json:"category,omitempty"`
	Visibility      string `json:"visibility"`
	FavoriteCount   int64  `json:"favoriteCount"`
	IsFavorited     bool   `json:"isFavorited"`
	CallCount       int64  `json:"callCount"`
	NodeUseCount    int64  `json:"nodeUseCount"`
	RecommendReason string `json:"recommendReason"`
}

// WorkItemContextResponse 工作项上下文响应
type WorkItemContextResponse struct {
	WorkItem  *WorkItemResponse         `json:"workItem"`
	Artifacts []WorkItemArtifactSummary `json:"artifacts"`
	Tasks     []WorkItemTaskSummary     `json:"tasks"`
}

// WorkItemArtifactSummary 工作项关联物料摘要
type WorkItemArtifactSummary struct {
	Id           string `json:"id"`
	FileName     string `json:"fileName"`
	Title        string `json:"title,omitempty"`
	Format       string `json:"format"`
	MimeType     string `json:"mimeType"`
	ArtifactType string `json:"artifactType,omitempty"`
	SizeBytes    int64  `json:"sizeBytes,omitempty"`
}

// WorkItemTaskSummary 工作项关联任务摘要
type WorkItemTaskSummary struct {
	Id        string `json:"id"`
	TaskNo    string `json:"taskNo"`
	TaskType  string `json:"taskType"`
	Status    string `json:"status"`
	SkillId   string `json:"skillId,omitempty"`
	CreatedAt string `json:"createdAt"`
}

// MigrationRequest 迁移请求
type MigrationRequest struct {
	DryRun         bool     `json:"dry_run"`
	RequirementIds []string `json:"requirement_ids,omitempty"`
}

// MigrationResponse 迁移响应
type MigrationResponse struct {
	DryRun           bool     `json:"dryRun"`
	TotalNodes       int      `json:"totalNodes"`
	CreatedWorkItems int      `json:"createdWorkItems"`
	SkippedWorkItems int      `json:"skippedWorkItems"`
	LinkedTasks      int      `json:"linkedTasks"`
	LinkedArtifacts  int      `json:"linkedArtifacts"`
	Errors           []string `json:"errors,omitempty"`
	Duration         string   `json:"duration"`
}

// MigrationStatusResponse 迁移状态查询响应
type MigrationStatusResponse struct {
	TotalNodes              int     `json:"totalNodes"`
	TotalWorkItems          int     `json:"totalWorkItems"`
	TasksLinked             int     `json:"tasksLinked"`
	TasksUnlinked           int     `json:"tasksUnlinked"`
	TaskCoveragePercent     float64 `json:"taskCoveragePercent"`
	ArtifactsLinked         int     `json:"artifactsLinked"`
	ArtifactsUnlinked       int     `json:"artifactsUnlinked"`
	ArtifactCoveragePercent float64 `json:"artifactCoveragePercent"`
}
