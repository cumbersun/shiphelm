package review

import "time"

// ReviewNamedValue is the stable id/name representation exposed by review APIs.
type ReviewNamedValue struct {
	ID   string `bson:"id" json:"id"`
	Name string `bson:"name" json:"name"`
}

// ReviewSnapshotEditableFields contains every requirement field that can be
// submitted by the information-review confirmation API.
type ReviewSnapshotEditableFields struct {
	Sites                    []string `bson:"sites" json:"sites"`
	Title                    string   `bson:"title" json:"title"`
	Description              string   `bson:"description" json:"description"`
	Priority                 string   `bson:"priority" json:"priority"`
	Complexity               string   `bson:"complexity" json:"complexity"`
	RequirementType          string   `bson:"requirementType" json:"requirementType"`
	ClientTypes              []string `bson:"clientTypes" json:"clientTypes"`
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

// ReviewSnapshotContextFields contains display values used to render the
// information-review form without forcing the frontend to resolve ids again.
type ReviewSnapshotContextFields struct {
	Project             *ReviewNamedValue  `bson:"project" json:"project"`
	Iteration           *ReviewNamedValue  `bson:"iteration" json:"iteration"`
	InitiatingBusiness  *ReviewNamedValue  `bson:"initiatingBusiness" json:"initiatingBusiness"`
	LeadBusiness        *ReviewNamedValue  `bson:"leadBusiness" json:"leadBusiness"`
	Proposer            *ReviewNamedValue  `bson:"proposer" json:"proposer"`
	Owner               *ReviewNamedValue  `bson:"owner" json:"owner"`
	BusinessLines       []ReviewNamedValue `bson:"businessLines" json:"businessLines"`
	Followers           []ReviewNamedValue `bson:"followers" json:"followers"`
	Versions            []ReviewNamedValue `bson:"versions" json:"versions"`
	RelatedRequirements []ReviewNamedValue `bson:"relatedRequirements" json:"relatedRequirements"`
	FeedbackTickets     []ReviewNamedValue `bson:"feedbackTickets" json:"feedbackTickets"`
	TestCaseSets        []ReviewNamedValue `bson:"testCaseSets" json:"testCaseSets"`
	TestPlans           []ReviewNamedValue `bson:"testPlans" json:"testPlans"`
}

// ReviewSourceSnapshot is persisted in Mongo and returned by review APIs. Its
// BSON shape is compatible with the historical map-based documents.
type ReviewSourceSnapshot struct {
	EditableFields ReviewSnapshotEditableFields `bson:"editableFields" json:"editableFields"`
	ContextFields  ReviewSnapshotContextFields  `bson:"contextFields" json:"contextFields"`
	CapturedAt     time.Time                    `bson:"capturedAt" json:"capturedAt"`
}

type RetryReviewRequest struct {
	RoundID string `json:"roundId"`
}

type ConfirmReviewRequest struct {
	ExpectedInfoFields *RequirementInfoFields `json:"expectedInfoFields,omitempty"`

	ExpectedContent *RequirementInfoContent `json:"expectedContent,omitempty"`
	ExpectedSites   *[]string               `json:"expectedSites,omitempty"`
	RoundID         string                  `json:"roundId"`
	Values          RequirementInfoValues   `json:"values"`
}

type ApplyQualityIssueRequest struct {
	QualityMutationGuard
	Changes []QualityPatchChange `json:"changes"`
}

type NotApplicableQualityIssueRequest struct {
	QualityMutationGuard
	Reason string `json:"reason"`
}

type SaveManualQualityIssueRequest struct {
	QualityMutationGuard
	Content           string                         `json:"content"`
	LocationOverrides []QualityLocationOverrideInput `json:"locationOverrides"`
}

type ConfirmQualityFailureRequest struct {
	CycleID string `json:"cycleId"`
	RoundID string `json:"roundId"`
}

type ReviewErrorData struct {
	Code      string `json:"code"`
	Retryable bool   `json:"retryable"`
}

type ReviewPermissions struct {
	CanRetry   bool `json:"canRetry"`
	CanConfirm bool `json:"canConfirm"`
}

type QualityReviewPermissions struct {
	CanReselect               bool `json:"canReselect"`
	CanApplyStructured        bool `json:"canApplyStructured"`
	CanEditManual             bool `json:"canEditManual"`
	CanMarkNotApplicable      bool `json:"canMarkNotApplicable"`
	CanConfirmAll             bool `json:"canConfirmAll"`
	CanRetry                  bool `json:"canRetry"`
	CanConfirmFailure         bool `json:"canConfirmFailure"`
	CanConfirmExternalEdit    bool `json:"canConfirmExternalEdit"`
	CanStartArtifactSelection bool `json:"canStartArtifactSelection"`
	LarkWriteAuthorized       bool `json:"larkWriteAuthorized"`
}

// QualityLarkContext is exposed so the frontend can locate/open/write Lark PRDs.
type QualityLarkContext struct {
	ObjType        string `json:"objType"`
	SourceURL      string `json:"sourceUrl"`
	DocumentID     string `json:"documentId"`
	LocateURL      string `json:"locateUrl,omitempty"`
	Embeddable     bool   `json:"embeddable"`
	WriteSupported bool   `json:"writeSupported"`
}

type QualityLarkOAuthStartRequest struct {
	ReturnPath string `json:"returnPath,optional"`
}

type QualityLarkOAuthStartResponse struct {
	AuthorizeURL string `json:"authorizeUrl"`
	State        string `json:"state"`
}

type QualityLarkAuthStatusResponse struct {
	Configured bool       `json:"configured"`
	Authorized bool       `json:"authorized"`
	ObjType    string     `json:"objType"`
	DocumentID string     `json:"documentId"`
	SourceURL  string     `json:"sourceUrl"`
	ExpiresAt  *time.Time `json:"expiresAt"`
}

type ReviewSuggestionReasons struct {
	Title           string `json:"title"`
	Description     string `json:"description"`
	Priority        string `json:"priority"`
	Complexity      string `json:"complexity"`
	RequirementType string `json:"requirementType"`
	ClientTypes     string `json:"clientTypes"`
}

type AISuggestionResponse struct {
	Values  ConfirmValues           `json:"values"`
	Reasons ReviewSuggestionReasons `json:"reasons"`
	Signals []string                `json:"signals"`
}

type ReviewActorResponse struct {
	UserID   string `json:"userId"`
	UserName string `json:"userName"`
}

type ReviewScalarFieldChangeResponse struct {
	SourceValue           string `json:"sourceValue"`
	AISuggestedValue      string `json:"aiSuggestedValue"`
	ConfirmedValue        string `json:"confirmedValue"`
	ChangedFromSource     bool   `json:"changedFromSource"`
	ChangedFromSuggestion bool   `json:"changedFromSuggestion"`
}

type ReviewStringListFieldChangeResponse struct {
	SourceValue           []string `json:"sourceValue"`
	AISuggestedValue      []string `json:"aiSuggestedValue"`
	ConfirmedValue        []string `json:"confirmedValue"`
	ChangedFromSource     bool     `json:"changedFromSource"`
	ChangedFromSuggestion bool     `json:"changedFromSuggestion"`
}

type ReviewFieldChangesResponse struct {
	Title           ReviewScalarFieldChangeResponse     `json:"title"`
	Description     ReviewScalarFieldChangeResponse     `json:"description"`
	Priority        ReviewScalarFieldChangeResponse     `json:"priority"`
	Complexity      ReviewScalarFieldChangeResponse     `json:"complexity"`
	RequirementType ReviewScalarFieldChangeResponse     `json:"requirementType"`
	ClientTypes     ReviewStringListFieldChangeResponse `json:"clientTypes"`
}

type ReviewConfirmationResponse struct {
	ConfirmedValues RequirementInfoValues      `json:"confirmedValues"`
	FieldChanges    ReviewFieldChangesResponse `json:"fieldChanges"`
	ConfirmedBy     ReviewActorResponse        `json:"confirmedBy"`
	ConfirmedAt     time.Time                  `json:"confirmedAt"`
}

type ReviewRoundResponse struct {
	RoundID          string                      `json:"roundId"`
	InstanceID       string                      `json:"instanceId"`
	RequirementID    string                      `json:"requirementId"`
	WorkItemID       string                      `json:"workItemId"`
	RoundNo          int                         `json:"roundNo"`
	ReviewType       string                      `json:"reviewType"`
	Status           string                      `json:"status"`
	ManualFallback   bool                        `json:"manualFallback"`
	ManualReview     bool                        `json:"manualReview"`
	Trigger          ReviewTrigger               `json:"trigger"`
	SourceSnapshot   ReviewSourceSnapshot        `json:"sourceSnapshot"`
	Attempts         []ReviewAttempt             `json:"attempts"`
	CurrentAttemptNo int                         `json:"currentAttemptNo"`
	AISuggestion     *AISuggestionResponse       `json:"aiSuggestion"`
	Confirmation     *ReviewConfirmationResponse `json:"confirmation"`
	CreatedAt        time.Time                   `json:"createdAt"`
	UpdatedAt        time.Time                   `json:"updatedAt"`
}

type CurrentReviewResponse struct {
	LatestInfoFields *RequirementInfoFields `json:"latestInfoFields,omitempty"`

	LatestSites    []string                    `json:"latestSites"`
	LatestContent  *RequirementInfoContent     `json:"latestContent,omitempty"`
	WorkItemID     string                      `json:"workItemId"`
	ReviewType     string                      `json:"reviewType"`
	TaskStatus     string                      `json:"taskStatus"`
	ReviewStatus   string                      `json:"reviewStatus"`
	AIStatus       string                      `json:"aiStatus"`
	CurrentRound   *ReviewRoundResponse        `json:"currentRound"`
	SourceSnapshot *ReviewSourceSnapshot       `json:"sourceSnapshot"`
	AISuggestion   *AISuggestionResponse       `json:"aiSuggestion"`
	Confirmation   *ReviewConfirmationResponse `json:"confirmation"`
	Error          *ReviewAttemptError         `json:"error"`
	Permissions    ReviewPermissions           `json:"permissions"`
}

type ReviewRoundSummaryResponse struct {
	RoundID          string               `json:"roundId"`
	RoundNo          int                  `json:"roundNo"`
	Status           string               `json:"status"`
	Trigger          ReviewTrigger        `json:"trigger"`
	CurrentAttemptNo int                  `json:"currentAttemptNo"`
	AIStatus         string               `json:"aiStatus"`
	Error            *ReviewAttemptError  `json:"error"`
	ConfirmedBy      *ReviewActorResponse `json:"confirmedBy"`
	ConfirmedAt      *time.Time           `json:"confirmedAt"`
	CreatedAt        time.Time            `json:"createdAt"`
	UpdatedAt        time.Time            `json:"updatedAt"`
}

type ReviewRoundListResponse struct {
	Items  []ReviewRoundSummaryResponse `json:"items"`
	Total  int64                        `json:"total"`
	Offset int                          `json:"offset"`
	Limit  int                          `json:"limit"`
}

type QualityReviewSourceResponse struct {
	WorkItemID        string `json:"workItemId"`
	Title             string `json:"title"`
	AssigneeUserID    string `json:"assigneeUserId"`
	Status            string `json:"status"`
	CompletionVersion string `json:"completionVersion"`
}

type QualityReviewCandidateResponse struct {
	ArtifactID string `json:"artifactId"`
	Title      string `json:"title"`
	FileName   string `json:"fileName"`
	Kind       string `json:"kind"`
	Format     string `json:"format"`
	Category   string `json:"category"`
}

type StartQualityReviewRequest struct {
	ArtifactID string `json:"artifactId"`
}

type QualityReviewViewResponse struct {
	WorkItemID               string                           `json:"workItemId"`
	ReviewType               string                           `json:"reviewType"`
	TaskStatus               string                           `json:"taskStatus"`
	SourceWorkItem           QualityReviewSourceResponse      `json:"sourceWorkItem"`
	UnitID                   string                           `json:"unitId"`
	Status                   string                           `json:"status"`
	AutoPassReason           string                           `json:"autoPassReason"`
	CycleID                  string                           `json:"cycleId"`
	CycleNo                  int                              `json:"cycleNo"`
	CurrentRoundID           string                           `json:"currentRoundId"`
	CurrentRoundNo           int                              `json:"currentRoundNo"`
	CurrentAttemptStartedAt  *time.Time                       `json:"currentAttemptStartedAt"`
	SourceArtifact           *QualityArtifactRef              `json:"sourceArtifact"`
	WorkingArtifact          *QualityArtifactRef              `json:"workingArtifact"`
	AvailableArtifacts       []QualityArtifactRef             `json:"availableArtifacts"`
	WorkingLocationOverrides []QualityWorkingLocationOverride `json:"workingLocationOverrides"`
	Review                   *QualityAIResult                 `json:"review"`
	Resolutions              []QualityResolution              `json:"resolutions"`
	RoundSummaries           []QualityRoundSummary            `json:"roundSummaries"`
	CollaborationWorkItemID  string                           `json:"collaborationWorkItemId"`
	NeedsArtifactSelection   bool                             `json:"needsArtifactSelection"`
	Candidates               []QualityReviewCandidateResponse `json:"candidates"`
	Error                    *QualityReviewError              `json:"error"`
	ManualPass               bool                             `json:"manualPass"`
	ManualPassReason         string                           `json:"manualPassReason"`
	ManualPassedBy           *QualityManualPassActor          `json:"manualPassedBy"`
	ManualPassedAt           *time.Time                       `json:"manualPassedAt"`
	Lark                     *QualityLarkContext              `json:"lark"`
	Permissions              QualityReviewPermissions         `json:"permissions"`
	CreatedAt                time.Time                        `json:"createdAt"`
	UpdatedAt                time.Time                        `json:"updatedAt"`
}
