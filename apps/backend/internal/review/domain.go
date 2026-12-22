package review

import "time"

const (
	InstancesCollection = "ai_review_instances"
	RoundsCollection    = "ai_review_rounds"
)

type WorkItemReviewMeta struct {
	ReviewType     string `json:"reviewType"`
	SystemManaged  bool   `json:"systemManaged"`
	DisplayInFlow  bool   `json:"displayInFlow"`
	FlowPosition   string `json:"flowPosition"`
	BlocksNextNode bool   `json:"blocksNextNode"`
}

type ReviewExtra struct {
	Review WorkItemReviewMeta `json:"review"`
}

type AIReviewInstance struct {
	ID                any            `bson:"_id,omitempty" json:"-"`
	InstanceID        string         `bson:"instanceId" json:"instanceId"`
	RequirementID     string         `bson:"requirementId" json:"requirementId"`
	WorkItemID        string         `bson:"workItemId" json:"workItemId"`
	RequirementNodeID string         `bson:"requirementNodeId" json:"requirementNodeId"`
	ReviewType        string         `bson:"reviewType" json:"reviewType"`
	Status            string         `bson:"status" json:"status"`
	CurrentRoundID    *string        `bson:"currentRoundId" json:"currentRoundId"`
	CurrentRoundNo    int            `bson:"currentRoundNo" json:"currentRoundNo"`
	CurrentTriggerAt  *time.Time     `bson:"currentTriggerAt,omitempty" json:"currentTriggerAt,omitempty"`
	CurrentValues     map[string]any `bson:"currentValues" json:"currentValues"`
	CreatedAt         time.Time      `bson:"createdAt" json:"createdAt"`
	UpdatedAt         time.Time      `bson:"updatedAt" json:"updatedAt"`
}

type ReviewTrigger struct {
	Type              string    `bson:"type" json:"type"`
	NodeID            string    `bson:"nodeId" json:"nodeId"`
	NodeCode          string    `bson:"nodeCode" json:"nodeCode"`
	NodeCompletedAt   time.Time `bson:"nodeCompletedAt" json:"nodeCompletedAt"`
	CompletionVersion string    `bson:"completionVersion" json:"completionVersion"`
	IdempotencyKey    string    `bson:"idempotencyKey" json:"idempotencyKey"`
}

type ReviewAttemptError struct {
	Code      string `bson:"code" json:"code"`
	Message   string `bson:"message" json:"message"`
	Retryable bool   `bson:"retryable" json:"retryable"`
}

type ReviewAttemptActor struct {
	Type   string  `bson:"type" json:"type"`
	UserID *string `bson:"userId" json:"userId"`
}

type ReviewAttempt struct {
	AttemptNo             int                 `bson:"attemptNo" json:"attemptNo"`
	Status                string              `bson:"status" json:"status"`
	ThreadID              string              `bson:"threadId,omitempty" json:"threadId,omitempty"`
	TraceID               string              `bson:"traceId" json:"traceId"`
	MessageID             string              `bson:"messageId" json:"messageId"`
	FormatRepairMessageID string              `bson:"formatRepairMessageId,omitempty" json:"formatRepairMessageId,omitempty"`
	RequestID             string              `bson:"requestId,omitempty" json:"requestId,omitempty"`
	ProviderRequestID     string              `bson:"providerRequestId,omitempty" json:"providerRequestId,omitempty"`
	QueuedAt              time.Time           `bson:"queuedAt" json:"queuedAt"`
	StartedAt             *time.Time          `bson:"startedAt" json:"startedAt"`
	ExpiresAt             time.Time           `bson:"expiresAt" json:"expiresAt"`
	CompletedAt           *time.Time          `bson:"completedAt" json:"completedAt"`
	RunCount              int                 `bson:"runCount" json:"runCount"`
	FormatRepairCount     int                 `bson:"formatRepairCount" json:"formatRepairCount"`
	TriggeredBy           ReviewAttemptActor  `bson:"triggeredBy" json:"triggeredBy"`
	Error                 *ReviewAttemptError `bson:"error" json:"error"`
}

type AISuggestion struct {
	Values  ConfirmValues     `bson:"values" json:"values"`
	Reasons map[string]string `bson:"reasons" json:"reasons"`
	Signals []string          `bson:"signals" json:"signals"`
}

type ConfirmValues struct {
	Title           string   `bson:"title" json:"title"`
	Description     string   `bson:"description" json:"description"`
	Priority        string   `bson:"priority" json:"priority"`
	Complexity      string   `bson:"complexity" json:"complexity"`
	RequirementType string   `bson:"requirementType" json:"requirementType"`
	ClientTypes     []string `bson:"clientTypes" json:"clientTypes"`
}

// RequirementInfoValues is the complete editable form submitted when the
// information review is confirmed. The first six fields are AI-reviewed; the
// remaining fields are user-managed requirement data.
type RequirementInfoValues struct {
	Title           string   `bson:"title" json:"title"`
	Description     string   `bson:"description" json:"description"`
	Priority        string   `bson:"priority" json:"priority"`
	Complexity      string   `bson:"complexity" json:"complexity"`
	RequirementType string   `bson:"requirementType" json:"requirementType"`
	ClientTypes     []string `bson:"clientTypes" json:"clientTypes"`

	Sites                    []string `bson:"sites" json:"sites"`
	ProjectID                string   `bson:"projectId" json:"projectId"`
	IterationID              string   `bson:"iterationId" json:"iterationId"`
	InitiatingBusinessID     string   `bson:"initiatingBusinessId" json:"initiatingBusinessId"`
	LeadBusinessID           string   `bson:"leadBusinessId" json:"leadBusinessId"`
	CollaborationBusinessIDs []string `bson:"collaborationBusinessIds" json:"collaborationBusinessIds"`
	ActualProposer           string   `bson:"actualProposer" json:"actualProposer"`
	FollowerUserIDs          []string `bson:"followerUserIds" json:"followerUserIds"`
	RelatedVersionsText      string   `bson:"relatedVersionsText" json:"relatedVersionsText"`
	FeedbackTicketsText      string   `bson:"feedbackTicketsText" json:"feedbackTicketsText"`
	InternalRequirementsText string   `bson:"internalRelatedRequirementsText" json:"internalRelatedRequirementsText"`
	ExternalRequirementsText string   `bson:"externalRelatedRequirementsText" json:"externalRelatedRequirementsText"`
	TestCaseSetsText         string   `bson:"testCaseSetsText" json:"testCaseSetsText"`
	TestPlansText            string   `bson:"testPlansText" json:"testPlansText"`
}

func (v RequirementInfoValues) AIValues() ConfirmValues {
	return ConfirmValues{
		Title: v.Title, Description: v.Description, Priority: v.Priority,
		Complexity: v.Complexity, RequirementType: v.RequirementType, ClientTypes: v.ClientTypes,
	}
}

type FieldChange struct {
	Field                 string `bson:"field" json:"field"`
	SourceValue           any    `bson:"sourceValue" json:"sourceValue"`
	AISuggestedValue      any    `bson:"aiSuggestedValue" json:"aiSuggestedValue"`
	ConfirmedValue        any    `bson:"confirmedValue" json:"confirmedValue"`
	ChangedFromSource     bool   `bson:"changedFromSource" json:"changedFromSource"`
	ChangedFromSuggestion bool   `bson:"changedFromSuggestion" json:"changedFromSuggestion"`
}

type RequirementInfoContent struct {
	Title       string `bson:"title" json:"title"`
	Description string `bson:"description" json:"description"`
}

type ReviewConfirmation struct {
	ExpectedInfoFields *RequirementInfoFields `bson:"expectedInfoFields,omitempty" json:"-"`

	ExpectedContent *RequirementInfoContent `bson:"expectedContent,omitempty" json:"-"`
	ExpectedSites   *[]string               `bson:"expectedSites,omitempty" json:"-"`
	ConfirmedValues RequirementInfoValues   `bson:"confirmedValues" json:"confirmedValues"`
	FieldChanges    []FieldChange           `bson:"fieldChanges" json:"fieldChanges"`
	ConfirmedBy     map[string]string       `bson:"confirmedBy" json:"confirmedBy"`
	ConfirmedAt     time.Time               `bson:"confirmedAt" json:"confirmedAt"`
}

type AIReviewRound struct {
	// Durable evidence that a detached pending_confirm round was prepared by
	// recovery. Retained after publication to make interrupted writes retryable.
	InformationRecoveryPrepared bool   `bson:"informationRecoveryPrepared,omitempty" json:"-"`
	RecoveredFromRoundID        string `bson:"recoveredFromRoundId,omitempty" json:"-"`

	ID               any                  `bson:"_id,omitempty" json:"-"`
	RoundID          string               `bson:"roundId" json:"roundId"`
	InstanceID       string               `bson:"instanceId" json:"instanceId"`
	RequirementID    string               `bson:"requirementId" json:"requirementId"`
	WorkItemID       string               `bson:"workItemId" json:"workItemId"`
	RoundNo          int                  `bson:"roundNo" json:"roundNo"`
	ReviewType       string               `bson:"reviewType" json:"reviewType"`
	Status           string               `bson:"status" json:"status"`
	ManualFallback   bool                 `bson:"manualFallback" json:"manualFallback"`
	ManualReview     bool                 `bson:"manualReview,omitempty" json:"manualReview"` // Fixed at creation; absent on historical AI rounds.
	Trigger          ReviewTrigger        `bson:"trigger" json:"trigger"`
	SourceSnapshot   ReviewSourceSnapshot `bson:"sourceSnapshot" json:"sourceSnapshot"`
	Attempts         []ReviewAttempt      `bson:"attempts" json:"attempts"`
	CurrentAttemptNo int                  `bson:"currentAttemptNo" json:"currentAttemptNo"`
	AISuggestion     *AISuggestion        `bson:"aiSuggestion,omitempty" json:"aiSuggestion"`
	Confirmation     *ReviewConfirmation  `bson:"confirmation,omitempty" json:"confirmation"`
	ConfirmRequest   *ReviewConfirmation  `bson:"confirmRequest,omitempty" json:"-"`
	CreatedAt        time.Time            `bson:"createdAt" json:"createdAt"`
	UpdatedAt        time.Time            `bson:"updatedAt" json:"updatedAt"`
}

type TriggerInput struct {
	// SkipAutomaticAI is set only by the automatic node-completion trigger.
	SkipAutomaticAI   bool
	RequirementID     string
	WorkItemID        string
	RequirementNodeID string
	NodeCode          string
	CompletedAt       time.Time
	CompletionVersion string
	ActorUserID       string
}

type CurrentReview struct {
	LatestInfoFields *RequirementInfoFields `json:"latestInfoFields,omitempty"`

	LatestSites    []string                `json:"latestSites"`
	LatestContent  *RequirementInfoContent `json:"latestContent,omitempty"`
	WorkItemID     string                  `json:"workItemId"`
	ReviewType     string                  `json:"reviewType"`
	TaskStatus     string                  `json:"taskStatus"`
	ReviewStatus   string                  `json:"reviewStatus"`
	AIStatus       string                  `json:"aiStatus"`
	CurrentRound   *AIReviewRound          `json:"currentRound"`
	SourceSnapshot ReviewSourceSnapshot    `json:"sourceSnapshot"`
	AISuggestion   *AISuggestion           `json:"aiSuggestion"`
	Confirmation   *ReviewConfirmation     `json:"confirmation"`
	Error          *ReviewAttemptError     `json:"error,omitempty"`
	Permissions    map[string]bool         `json:"permissions"`
}

type RoundList struct {
	Items  []ReviewRoundSummary `json:"items"`
	Total  int64                `json:"total"`
	Offset int                  `json:"offset"`
	Limit  int                  `json:"limit"`
}

type ReviewRoundSummary struct {
	RoundID          string              `json:"roundId"`
	RoundNo          int                 `json:"roundNo"`
	Status           string              `json:"status"`
	Trigger          ReviewTrigger       `json:"trigger"`
	CurrentAttemptNo int                 `json:"currentAttemptNo"`
	AIStatus         string              `json:"aiStatus"`
	Error            *ReviewAttemptError `json:"error,omitempty"`
	ConfirmedBy      map[string]string   `json:"confirmedBy,omitempty"`
	ConfirmedAt      *time.Time          `json:"confirmedAt,omitempty"`
	CreatedAt        time.Time           `json:"createdAt"`
	UpdatedAt        time.Time           `json:"updatedAt"`
}
