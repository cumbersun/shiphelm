package types

type MissionBusinessInput struct {
	BusinessID   string `json:"businessId"`
	BusinessType string `json:"businessType"`
}

type MissionMemberInput struct {
	UserID     string `json:"userId"`
	MemberType string `json:"memberType"`
}

type CreateMissionRequest struct {
	SpaceID        string                 `json:"spaceId"`
	Title          string                 `json:"title"`
	Description    string                 `json:"description"`
	Priority       string                 `json:"priority"`
	Status         string                 `json:"status"`
	IterationID    string                 `json:"iterationId"`
	EstimateDays   *float64               `json:"estimateDays"`
	PlannedStartAt string                 `json:"plannedStartAt"`
	PlannedEndAt   string                 `json:"plannedEndAt"`
	Businesses     []MissionBusinessInput `json:"businesses"`
	Members        []MissionMemberInput   `json:"members"`
}

type PatchMissionRequest struct {
	ClearEstimate        bool   `json:"-"`
	AcceptanceAction     string `json:"acceptanceAction,optional"`
	ActionReason         string `json:"actionReason,optional"`
	ConfirmMissingResult bool   `json:"confirmMissingResult,optional"`
	// Deprecated: optional compatibility input; task version is no longer checked.
	ExpectedMissionVersion *int64                  `json:"expectedMissionVersion,optional"`
	ExpectedResultVersion  *int64                  `json:"expectedResultVersion,optional"`
	IdempotencyKey         string                  `json:"idempotencyKey,optional"`
	NewReviewerID          string                  `json:"newReviewerId,optional"`
	Title                  *string                 `json:"title"`
	Description            *string                 `json:"description"`
	Priority               *string                 `json:"priority"`
	Status                 *string                 `json:"status"`
	IterationID            *string                 `json:"iterationId"`
	EstimateDays           *float64                `json:"estimateDays"`
	PlannedStartAt         NullableString          `json:"plannedStartAt"`
	PlannedEndAt           NullableString          `json:"plannedEndAt"`
	Businesses             *[]MissionBusinessInput `json:"businesses"`
	Members                *[]MissionMemberInput   `json:"members"`
}

// CreateMissionTaskRequest 给临时任务创建本地执行任务。
// 不接收 workItemId，也不接收 task_id；归属只写 task_owner_bindings。
type CreateMissionTaskRequest struct {
	SkillIDs       []string `json:"skillIds,optional"`
	AgentIDs       []string `json:"agentIds,optional"`
	Prompt         string   `json:"prompt,optional"`
	TriggerSource  string   `json:"triggerSource,optional"`
	LaunchPlatform string   `json:"launchPlatform,optional"`
}

type MissionListQuery struct {
	TaskType         string `form:"taskType,optional"`
	AcceptanceResult string `form:"acceptanceResult,optional"`
	SpaceID          string `form:"spaceId"`
	Page             int    `form:"page,optional"`
	PageSize         int    `form:"pageSize,optional"`
	Keyword          string `form:"keyword,optional"`
	Priority         string `form:"priority,optional"`
	Status           string `form:"status,optional"`
	IterationID      string `form:"iterationId,optional"`
	AssigneeUserID   string `form:"assigneeUserId,optional"`
	BusinessID       string `form:"businessId,optional"`
}

type MissionBusinessData struct {
	BusinessID   string `json:"businessId"`
	BusinessType string `json:"businessType"`
}

type MissionData struct {
	AcceptanceResult *string                    `json:"acceptanceResult"`
	TaskType         string                     `json:"taskType"`
	Acceptance       *MissionAcceptanceData     `json:"acceptance,omitempty"`
	ID               string                     `json:"id"`
	SpaceID          string                     `json:"spaceId"`
	MissionNo        string                     `json:"missionNo"`
	Title            string                     `json:"title"`
	Description      string                     `json:"description"`
	Priority         string                     `json:"priority"`
	Status           string                     `json:"status"`
	IterationID      string                     `json:"iterationId"`
	AssigneeUserID   string                     `json:"assigneeUserId"`
	EstimateDays     *float64                   `json:"estimateDays"`
	PlannedStartAt   *string                    `json:"plannedStartAt"`
	PlannedEndAt     *string                    `json:"plannedEndAt"`
	StartedAt        *string                    `json:"startedAt"`
	CompletedAt      *string                    `json:"completedAt"`
	Businesses       []MissionBusinessData      `json:"businesses"`
	Members          []LifecycleProjectRoleUser `json:"members"`
	CreatedBy        string                     `json:"createdBy"`
	Creator          LifecycleProjectRoleUser   `json:"creator"`
	UpdatedBy        string                     `json:"updatedBy"`
	CreatedAt        string                     `json:"createdAt"`
	UpdatedAt        string                     `json:"updatedAt"`
}

type MissionListData struct {
	List     []MissionData `json:"list"`
	Page     int           `json:"page"`
	PageSize int           `json:"pageSize"`
	Total    int64         `json:"total"`
	HasMore  bool          `json:"hasMore"`
}
