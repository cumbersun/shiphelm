package types

import (
	"encoding/json"
	"time"
)

// FeedbackSubmission is an immutable formal submission, not a draft or audit log.
type FeedbackSubmission struct {
	ID               string          `json:"id"`
	ModuleKey        string          `json:"moduleKey"`
	Action           string          `json:"action"`
	SubmittedBy      string          `json:"submittedBy"`
	SubmittedAt      time.Time       `json:"submittedAt"`
	SubmittedVersion int64           `json:"submittedVersion"`
	DisplayVersion   int64           `json:"displayVersion,omitempty"`
	CycleNo          int             `json:"cycleNo"`
	NodeAttempt      int             `json:"nodeAttempt"`
	Snapshot         json.RawMessage `json:"snapshot"`
	Valid            bool            `json:"valid"`
}

type FeedbackHistoryResponse struct {
	Items      []FeedbackSubmission `json:"items"`
	NextCursor string               `json:"nextCursor"`
}

type FeedbackUserInfo struct {
	UID             *string `json:"uid,omitempty"`
	TimeZone        *string `json:"timeZone,omitempty"`
	OccurredAt      *string `json:"occurredAt,omitempty"`
	UserVersion     *string `json:"userVersion,omitempty"`
	Market          *string `json:"market,omitempty"`
	WalletAddress   *string `json:"walletAddress,omitempty"`
	TransactionHash *string `json:"transactionHash,omitempty"`
	ContractAddress *string `json:"contractAddress,omitempty"`
	Chain           *string `json:"chain,omitempty"`
}
type FeedbackAttributes struct {
	Site                     FeedbackSites `json:"site"`
	BusinessModule           string        `json:"businessModule"`
	BusinessModuleID         string        `json:"businessModuleId,omitempty"`
	CollaborationBusinessIDs []string      `json:"collaborationBusinessIds"`
	ClientTypes              []string      `json:"clientTypes"`
	TagIDs                   []string      `json:"tagIds"`
}
type FeedbackSuggestionEvaluation struct {
	Conclusion     *string `json:"conclusion,omitempty"`
	SuggestionType *string `json:"suggestionType,omitempty"`
	Priority       *string `json:"priority,omitempty"`
	Complexity     *string `json:"complexity,omitempty"`
	Reply          *string `json:"reply,omitempty"`
}
type FeedbackIssueEvaluation struct {
	EngineeringConclusion *string `json:"engineeringConclusion,omitempty"`
	IssueType             *string `json:"issueType,omitempty"`
	Comment               *string `json:"comment,omitempty"`
	QCConclusion          *string `json:"qcConclusion,omitempty"`
}
type FeedbackIssueProcessing struct {
	HasFinancialLoss    *bool   `json:"hasFinancialLoss,omitempty"`
	FinancialLossAmount *string `json:"financialLossAmount,omitempty"`
	NeedsRetrospective  *bool   `json:"needsRetrospective,omitempty"`
	RetrospectiveURL    *string `json:"retrospectiveUrl,omitempty"`
	RootCause           *string `json:"rootCause,omitempty"`
}

// Distinct types keep the two confirmation contracts independently extensible.
type FeedbackSuspension struct {
	NextFollowUpAt string   `json:"nextFollowUpAt"`
	HandlerIDs     []string `json:"handlerIds"`
}

type FeedbackSuggestionConfirmation struct {
	Completed *bool   `json:"completed,omitempty"`
	Passed    *bool   `json:"passed,omitempty"`
	Comment   *string `json:"comment,omitempty"`
}
type FeedbackIssueConfirmation struct {
	Completed *bool   `json:"completed,omitempty"`
	Passed    *bool   `json:"passed,omitempty"`
	Comment   *string `json:"comment,omitempty"`
}
type FeedbackSuggestionReview struct {
	TimelinessDescription     *string `json:"timelinessDescription,omitempty"`
	AccuracyDescription       *string `json:"accuracyDescription,omitempty"`
	ResolutionRateDescription *string `json:"resolutionRateDescription,omitempty"`
	Timeliness                *string `json:"timeliness,omitempty"`
	Accuracy                  *string `json:"accuracy,omitempty"`
	ResolutionRate            *string `json:"resolutionRate,omitempty"`
}
type FeedbackQualityDimension struct {
	Result             *string `json:"result,omitempty"`
	ProblemDescription *string `json:"problemDescription,omitempty"`
}
type FeedbackIssueReview struct {
	Timeliness        *FeedbackQualityDimension `json:"timeliness,omitempty"`
	Analysis          *FeedbackQualityDimension `json:"analysis,omitempty"`
	Accuracy          *FeedbackQualityDimension `json:"accuracy,omitempty"`
	Reasonableness    *FeedbackQualityDimension `json:"reasonableness,omitempty"`
	ProductSuggestion *string                   `json:"productSuggestion,omitempty"`
}
type FeedbackSuggestionNodeData struct {
	Suspension           *FeedbackSuspension             `json:"suspension,omitempty"`
	SuggestionEvaluation *FeedbackSuggestionEvaluation   `json:"suggestionEvaluation,omitempty"`
	Confirmation         *FeedbackSuggestionConfirmation `json:"confirmation,omitempty"`
	Review               *FeedbackSuggestionReview       `json:"review,omitempty"`
}
type FeedbackIssueNodeData struct {
	Suspension      *FeedbackSuspension        `json:"suspension,omitempty"`
	IssueEvaluation *FeedbackIssueEvaluation   `json:"issueEvaluation,omitempty"`
	IssueProcessing *FeedbackIssueProcessing   `json:"issueProcessing,omitempty"`
	Confirmation    *FeedbackIssueConfirmation `json:"confirmation,omitempty"`
	Review          *FeedbackIssueReview       `json:"review,omitempty"`
}
type FeedbackSnapshot[T any] struct {
	Data          T                     `json:"data"`
	AttachmentIDs []string              `json:"attachmentIds"`
	LinkIDs       []string              `json:"linkIds,omitempty"`
	Links         []FeedbackLink        `json:"links,omitempty"`
	Participants  []FeedbackParticipant `json:"participants,omitempty"`
	Handlers      []FeedbackParticipant `json:"handlers,omitempty"`
}

type FeedbackNodeResult[T any] struct {
	SubmissionID  string    `json:"submissionId"`
	SubmittedBy   string    `json:"submittedBy"`
	SubmittedAt   time.Time `json:"submittedAt"`
	Data          T         `json:"data"`
	AttachmentIDs []string  `json:"attachmentIds"`
}
type FeedbackSuggestionNodeResults struct {
	SuggestionEvaluation *FeedbackNodeResult[FeedbackSuggestionEvaluation]   `json:"suggestionEvaluation,omitempty"`
	Confirmation         *FeedbackNodeResult[FeedbackSuggestionConfirmation] `json:"confirmation,omitempty"`
	Review               *FeedbackNodeResult[FeedbackSuggestionReview]       `json:"review,omitempty"`
}
type FeedbackIssueNodeResults struct {
	IssueEvaluation *FeedbackNodeResult[FeedbackIssueEvaluation]   `json:"issueEvaluation,omitempty"`
	IssueProcessing *FeedbackNodeResult[FeedbackIssueProcessing]   `json:"issueProcessing,omitempty"`
	Confirmation    *FeedbackNodeResult[FeedbackIssueConfirmation] `json:"confirmation,omitempty"`
	Review          *FeedbackNodeResult[FeedbackIssueReview]       `json:"review,omitempty"`
}
type FeedbackResultValidity struct {
	SubmissionID     string `json:"submissionId"`
	SubmittedVersion int64  `json:"submittedVersion"`
	CycleNo          int    `json:"cycleNo"`
	NodeAttempt      int    `json:"nodeAttempt"`
	Valid            bool   `json:"valid"`
}
type FeedbackParticipant struct {
	ID        string `json:"id"`
	RoleCode  string `json:"roleCode"`
	UserID    string `json:"userId"`
	Name      string `json:"name,omitempty"`
	AvatarURL string `json:"avatarUrl,omitempty"`
}
type FeedbackCollaborationGroup struct {
	ChatID  string `json:"chatId"`
	Name    string `json:"name"`
	ChatURL string `json:"chatUrl"`
}
type FeedbackLink struct {
	ID         string `json:"id"`
	TargetType string `json:"targetType"`
	TargetID   string `json:"targetId"`
	Source     string `json:"source"`
	CanOpen    bool   `json:"canOpen"`
	Number     string `json:"number,omitempty"`
	Title      string `json:"title,omitempty"`
	Status     string `json:"status,omitempty"`
}
type FeedbackAttachment struct {
	ID              string    `json:"id"`
	StorageObjectID string    `json:"storageObjectId"`
	ModuleKey       string    `json:"moduleKey"`
	FileName        string    `json:"fileName"`
	SizeBytes       *int64    `json:"sizeBytes"`
	ContentType     *string   `json:"contentType"`
	CreatedAt       time.Time `json:"createdAt"`
}
type FeedbackFieldRule struct {
	Visible  bool `json:"visible"`
	ReadOnly bool `json:"readOnly"`
	Required bool `json:"required"`
}
type FeedbackAllowedAction struct {
	AllowedFieldValues map[string][]string `json:"allowedFieldValues,omitempty"`
	Code               string              `json:"code"`
	RequiredFields     []string            `json:"requiredFields"`
}
type FeedbackBlockedReason struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}
type FeedbackProgressionState struct {
	Status               string `json:"status"`
	ProcessingGeneration int64  `json:"processingGeneration"`
	RetryCount           int    `json:"retryCount"`
	LastError            string `json:"lastError,omitempty"`
	RequestID            string `json:"requestId,omitempty"`
}
type FeedbackDetailBase struct {
	IsTerminated        bool                         `json:"isTerminated"`
	TerminatedAt        *time.Time                   `json:"terminatedAt"`
	HandlingDurationMS  int64                        `json:"handlingDurationMs"`
	HandlingMeasuredAt  time.Time                    `json:"handlingMeasuredAt"`
	HandlingRunning     bool                         `json:"handlingRunning"`
	FeedbackSource      *string                      `json:"feedbackSource"`
	CollaborationGroups []FeedbackCollaborationGroup `json:"collaborationGroups"`
	Progression         *FeedbackProgressionState    `json:"progression,omitempty"`
	Suspension          *FeedbackSuspension          `json:"suspension,omitempty"`
	ID                  string                       `json:"id"`
	FeedbackNo          string                       `json:"feedbackNo"`
	SpaceID             string                       `json:"spaceId"`
	FeedbackType        string                       `json:"feedbackType"`
	Title               string                       `json:"title"`
	Description         string                       `json:"description"`
	BusinessID          *string                      `json:"businessId"`
	Attributes          FeedbackAttributes           `json:"attributes"`
	UserInfo            FeedbackUserInfo             `json:"userInfo"`
	Stage               string                       `json:"stage"`
	CurrentStep         string                       `json:"currentStep"`
	IsSuspended         bool                         `json:"isSuspended"`
	SuspendReason       *string                      `json:"suspendReason"`
	Resolution          *string                      `json:"resolution"`
	Version             int64                        `json:"version"`
	CycleNo             int                          `json:"cycleNo"`
	NodeAttempt         int                          `json:"nodeAttempt"`
	CreatedBy           string                       `json:"createdBy"`
	UpdatedBy           string                       `json:"updatedBy"`
	CreatedAt           time.Time                    `json:"createdAt"`
	UpdatedAt           time.Time                    `json:"updatedAt"`
	ClosedAt            *time.Time                   `json:"closedAt"`
	Participants        []FeedbackParticipant        `json:"participants"`
	CurrentAssignees    []FeedbackParticipant        `json:"currentAssignees"`
	Links               []FeedbackLink               `json:"links"`
	Attachments         []FeedbackAttachment         `json:"attachments"`
	AllowedActions      []FeedbackAllowedAction      `json:"allowedActions"`
	FieldRules          map[string]FeedbackFieldRule `json:"fieldRules"`
	BlockedReasons      []FeedbackBlockedReason      `json:"blockedReasons"`
	Permissions         FeedbackDetailPermissions    `json:"permissions"`
}
type FeedbackDetailPermissions struct {
	Delete             bool `json:"delete"`
	EditBasics         bool `json:"editBasics"`
	ManageParticipants bool `json:"manageParticipants"`
}
type FeedbackSuggestionDetail struct {
	FeedbackDetailBase
	NodeData           FeedbackSuggestionNodeData        `json:"nodeData"`
	NodeResults        FeedbackSuggestionNodeResults     `json:"nodeResults"`
	NodeResultValidity map[string]FeedbackResultValidity `json:"nodeResultValidity"`
}
type FeedbackIssueDetail struct {
	FeedbackDetailBase
	NodeData           FeedbackIssueNodeData             `json:"nodeData"`
	NodeResults        FeedbackIssueNodeResults          `json:"nodeResults"`
	NodeResultValidity map[string]FeedbackResultValidity `json:"nodeResultValidity"`
}
