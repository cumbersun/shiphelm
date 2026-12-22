package review

import (
	"context"
	"time"
)

type CollaborationSourceSnapshot struct {
	ArtifactID        string `bson:"artifactId" json:"artifactId"`
	Checksum          string `bson:"checksum" json:"checksum"`
	ContentHash       string `bson:"contentHash" json:"contentHash"`
	CompletionVersion string `bson:"completionVersion" json:"completionVersion"`
	Format            string `bson:"format,omitempty" json:"format,omitempty"`
	Title             string `bson:"title,omitempty" json:"title,omitempty"`
	Body              string `bson:"-" json:"-"`
}

type CollaborationAttemptError struct {
	Code      string `bson:"code" json:"code"`
	Message   string `bson:"message" json:"message"`
	Retryable bool   `bson:"retryable" json:"retryable"`
}

type CollaborationAttempt struct {
	AttemptNo   int                        `bson:"attemptNo" json:"attemptNo"`
	CycleID     string                     `bson:"cycleId" json:"cycleId"`
	Status      string                     `bson:"status" json:"status"`
	MessageID   string                     `bson:"messageId" json:"messageId"`
	TraceID     string                     `bson:"traceId" json:"traceId"`
	ThreadID    string                     `bson:"threadId,omitempty" json:"threadId,omitempty"`
	StartedAt   time.Time                  `bson:"startedAt" json:"startedAt"`
	CompletedAt *time.Time                 `bson:"completedAt,omitempty" json:"completedAt,omitempty"`
	Error       *CollaborationAttemptError `bson:"error,omitempty" json:"error,omitempty"`
}

type CollaborationAssessmentUnit struct {
	UnitID                  string                      `bson:"unitId" json:"unitId"`
	RequirementID           string                      `bson:"requirementId" json:"requirementId"`
	SourceWorkItemID        string                      `bson:"sourceWorkItemId" json:"sourceWorkItemId"`
	ReviewWorkItemID        string                      `bson:"reviewWorkItemId" json:"reviewWorkItemId"`
	SourceCompletionVersion string                      `bson:"sourceCompletionVersion" json:"sourceCompletionVersion"`
	SourceArtifact          CollaborationSourceSnapshot `bson:"sourceArtifact" json:"sourceArtifact"`
	CycleID                 string                      `bson:"cycleId" json:"cycleId"`
	CurrentRoundID          string                      `bson:"currentRoundId" json:"currentRoundId"`
	CurrentRoundNo          int                         `bson:"currentRoundNo" json:"currentRoundNo"`
	CurrentAttemptNo        int                         `bson:"currentAttemptNo" json:"currentAttemptNo"`
	Status                  string                      `bson:"status" json:"status"`
	Attempts                []CollaborationAttempt      `bson:"attempts" json:"attempts"`
	Error                   *CollaborationAttemptError  `bson:"error,omitempty" json:"error,omitempty"`
	CanRetry                bool                        `bson:"-" json:"canRetry"`
	CreatedAt               time.Time                   `bson:"createdAt" json:"createdAt"`
	UpdatedAt               time.Time                   `bson:"updatedAt" json:"updatedAt"`
}

type CollaborationConfirmation struct {
	ConfirmedValues CollaborationDecisionValues `bson:"confirmedValues" json:"confirmedValues"`
	ConfirmedBy     map[string]string           `bson:"confirmedBy,omitempty" json:"confirmedBy,omitempty"`
	ConfirmedAt     *time.Time                  `bson:"confirmedAt,omitempty" json:"confirmedAt,omitempty"`
}

type CollaborationAIResult struct {
	SchemaVersion string                      `json:"schemaVersion" bson:"schemaVersion"`
	ReviewState   string                      `json:"reviewState" bson:"reviewState"`
	Meta          CollaborationResultMeta     `json:"meta" bson:"meta"`
	Source        CollaborationResultSource   `json:"source" bson:"source"`
	Criteria      CollaborationResultCriteria `json:"criteria" bson:"criteria"`
	Decisions     CollaborationAIDecisions    `json:"decisions" bson:"decisions"`
	Messages      []string                    `json:"messages" bson:"messages"`
}

type CollaborationResultMeta struct {
	RequirementID string `json:"requirementId" bson:"requirementId"`
	WorkItemID    string `json:"workItemId" bson:"workItemId"`
	UnitID        string `json:"unitId" bson:"unitId"`
	CycleID       string `json:"cycleId" bson:"cycleId"`
	AttemptNo     int    `json:"attemptNo" bson:"attemptNo"`
	Environment   string `json:"environment" bson:"environment"`
}

type CollaborationResultSource struct {
	ArtifactID        string `json:"artifactId" bson:"artifactId"`
	ArtifactChecksum  string `json:"artifactChecksum" bson:"artifactChecksum"`
	ContentHash       string `json:"contentHash" bson:"contentHash"`
	CompletionVersion string `json:"completionVersion" bson:"completionVersion"`
}

type CollaborationResultCriteria struct {
	Skill     string `json:"skill" bson:"skill"`
	Reference string `json:"reference" bson:"reference"`
	Version   string `json:"version" bson:"version"`
}

type CollaborationAssessmentRound struct {
	RoundID          string                      `bson:"roundId" json:"roundId"`
	Origin           string                      `bson:"origin,omitempty" json:"origin,omitempty"`
	UnitID           string                      `bson:"unitId" json:"unitId"`
	CycleID          string                      `bson:"cycleId" json:"cycleId"`
	RoundNo          int                         `bson:"roundNo" json:"roundNo"`
	SchemaVersion    string                      `bson:"schemaVersion" json:"schemaVersion"`
	AttemptMessageID string                      `bson:"attemptMessageId,omitempty" json:"attemptMessageId"`
	ThreadID         string                      `bson:"threadId" json:"threadId"`
	Source           CollaborationSourceSnapshot `bson:"source" json:"source"`
	AIResult         CollaborationAIResult       `bson:"aiResult" json:"aiResult"`
	Confirmation     *CollaborationConfirmation  `bson:"confirmation,omitempty" json:"confirmation,omitempty"`
	CreatedAt        time.Time                   `bson:"createdAt" json:"createdAt"`
	UpdatedAt        time.Time                   `bson:"updatedAt" json:"updatedAt"`
}

type CollaborationExecutionInput struct {
	RequirementID string
	WorkItemID    string
	UnitID        string
	CycleID       string
	AttemptNo     int
	Environment   string
	Snapshot      CollaborationSourceSnapshot
	TraceID       string
	MessageID     string
}

type CollaborationLimenExecution struct {
	Result            CollaborationAIResult
	ThreadID          string
	FormatRepairCount int
	RunCount          int
}

type CollaborationJobInput struct {
	JobID            string
	RequirementID    string
	SourceWorkItemID string
	ReviewWorkItemID string
	Snapshot         CollaborationSourceSnapshot
	AttemptMessageID string
	TraceID          string
}

type CollaborationCurrentView struct {
	QualityPassed bool
	Snapshot      CollaborationSourceSnapshot
}

type CollaborationAssessmentStore interface {
	EnsureUnit(ctx context.Context, unit CollaborationAssessmentUnit) (*CollaborationAssessmentUnit, error)
	StartCycle(ctx context.Context, unitID, completionVersion string, snapshot CollaborationSourceSnapshot) (*CollaborationAssessmentUnit, error)
	GetUnit(ctx context.Context, unitID string) (*CollaborationAssessmentUnit, error)
	GetRoundByAttemptMessageID(ctx context.Context, messageID string) (*CollaborationAssessmentRound, error)
	AppendAttempt(ctx context.Context, unitID, cycleID string, attempt CollaborationAttempt) error
	CompleteAttempt(ctx context.Context, unitID, cycleID, messageID, threadID string, result *CollaborationAIResult, failure *CollaborationAttemptError) (*CollaborationAssessmentUnit, error)
}

type CollaborationAssessmentDeps struct {
	Current  func(ctx context.Context, sourceWorkItemID string) (CollaborationCurrentView, error)
	Store    CollaborationAssessmentStore
	Generate func(ctx context.Context, input CollaborationExecutionInput) (*CollaborationLimenExecution, error)
}
