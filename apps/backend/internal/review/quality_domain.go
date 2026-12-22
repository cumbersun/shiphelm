package review

import (
	"encoding/json"
	"time"
)

const (
	QualityUnitsCollection  = "ai_quality_review_units"
	QualityRoundsCollection = "ai_quality_review_rounds"

	QualityWaitingSource  = "waiting_source"
	QualityWaitingAI      = "waiting_ai"
	QualityPendingActions = "pending_actions"
	QualityPassed         = "passed"
	QualityFailed         = "failed"
	QualityInvalidated    = "invalidated"
	QualityDeleted        = "deleted"

	QualityFindingPending                = "pending"
	QualityFindingConfirmed              = "confirmed"
	QualityFindingNotApplicable          = "not_applicable"
	QualityFindingWithdrawnFalsePositive = "withdrawn_false_positive"

	QualityResolutionApplied       = "applied"
	QualityResolutionNotApplicable = "not_applicable"
	QualityWritebackPrepared       = "prepared"
	QualityWritebackArtifactSaved  = "artifact_saved"

	QualityWriteManual     = "manual_decision"
	QualityWriteStructured = "structured_patch"
	QualityWriteNone       = "no_write"

	QualityPatchReplace      = "replace"
	QualityPatchInsertBefore = "insert_before"
	QualityPatchInsertAfter  = "insert_after"
	QualityPatchDelete       = "delete"

	// SourceType values align with prd-quality-review Schema v1.2.
	QualitySourceMarkdown     = "markdown"
	QualitySourceLark         = "lark"
	QualitySourceRichTextHTML = "rich_text_html"
	QualitySourcePlainText    = "plain_text"
	QualitySourceUnknown      = "unknown"

	// ObjType is required context when SourceType=lark (PrdQualityReview-Lark).
	QualityLarkObjDocx    = "docx"
	QualityLarkObjWiki    = "wiki"
	QualityLarkObjSheet   = "sheet"
	QualityLarkObjBitable = "bitable"
	QualityLarkObjMinutes = "minutes"

	QualityContentMarkdown          = "markdown"
	QualityContentRichTextHTML      = "rich_text_html"
	QualityContentPlainText         = "plain_text"
	QualityContentLarkDocxBlocks    = "lark_docx_blocks"
	QualityContentLarkSheetValues   = "lark_sheet_values"
	QualityContentLarkBitableRecord = "lark_bitable_record"

	QualityDocumentRolePrimary   = "primary"
	QualityDocumentRoleReference = "reference"

	QualityPassScore        = 90
	QualityMaxDocumentBytes = 32 << 20
	QualityMaxPromptChars   = 800_000
	QualitySchemaVersion    = "1.2"
	QualitySkillVersion     = "3.11"
	QualityStandardVersion  = "3.11"

	QualityManualPassReasonReviewFailed = "QUALITY_REVIEW_FAILED_CONFIRMED"
)

type QualityArtifactRef struct {
	ArtifactID      string `bson:"artifactId" json:"artifactId"`
	StorageObjectID string `bson:"storageObjectId,omitempty" json:"storageObjectId,omitempty"`
	ObjectKey       string `bson:"objectKey,omitempty" json:"-"`
	Bucket          string `bson:"bucket,omitempty" json:"-"`
	Checksum        string `bson:"checksum" json:"checksum"`
	ContentHash     string `bson:"contentHash,omitempty" json:"contentHash,omitempty"`
	Format          string `bson:"format" json:"format"`
	MimeType        string `bson:"mimeType,omitempty" json:"mimeType,omitempty"`
	FileName        string `bson:"fileName" json:"fileName"`
	SizeBytes       int64  `bson:"sizeBytes,omitempty" json:"sizeBytes,omitempty"`
}

type QualityReviewMeta struct {
	TaskID          string  `bson:"taskId" json:"taskId"`
	RoundNo         int     `bson:"roundNo" json:"roundNo"`
	ReviewedAt      string  `bson:"reviewedAt" json:"reviewedAt"`
	SkillVersion    string  `bson:"skillVersion" json:"skillVersion"`
	StandardVersion string  `bson:"standardVersion" json:"standardVersion"`
	Environment     string  `bson:"environment" json:"environment"`
	Owner           *string `bson:"owner" json:"owner"`
}

type QualityReviewSourceMeta struct {
	SourceID   string `bson:"sourceId" json:"sourceId"`
	Title      string `bson:"title" json:"title"`
	SourceType string `bson:"sourceType" json:"sourceType"`
	// ObjType is the Lark cloud-object type when SourceType=lark
	// (docx / sheet / bitable / minutes). Null for non-lark sources.
	ObjType       *string `bson:"objType" json:"objType"`
	SourceURL     *string `bson:"sourceUrl" json:"sourceUrl"`
	SourceVersion *string `bson:"sourceVersion" json:"sourceVersion"`
	SnapshotID    *string `bson:"snapshotId" json:"snapshotId"`
	ContentHash   *string `bson:"contentHash" json:"contentHash"`
}

// QualityDocumentRef identifies which Lark/cloud document a finding or
// location refers to. Only primary docs may carry structured_patch.
type QualityDocumentRef struct {
	DocumentID string `bson:"documentId" json:"documentId"`
	Title      string `bson:"title" json:"title"`
	SourceURL  string `bson:"sourceUrl" json:"sourceUrl"`
	ObjType    string `bson:"objType" json:"objType"`
	Role       string `bson:"role" json:"role"`
}

type QualityClassification struct {
	DocumentShape    string   `bson:"documentShape" json:"documentShape"`
	Complexity       *string  `bson:"complexity" json:"complexity"`
	RequirementTypes []string `bson:"requirementTypes" json:"requirementTypes"`
	ScopeSummary     *string  `bson:"scopeSummary" json:"scopeSummary"`
}

type QualityPerspectives struct {
	PD         float64  `bson:"PD" json:"PD"`
	RD         float64  `bson:"RD" json:"RD"`
	QC         float64  `bson:"QC" json:"QC"`
	Compliance *float64 `bson:"COMPLIANCE" json:"COMPLIANCE"`
}

type QualityFindingCounts struct {
	Confirmed              int `bson:"confirmed" json:"confirmed"`
	NotApplicable          int `bson:"notApplicable" json:"notApplicable"`
	Pending                int `bson:"pending" json:"pending"`
	WithdrawnFalsePositive int `bson:"withdrawnFalsePositive" json:"withdrawnFalsePositive"`
	Total                  int `bson:"total" json:"total"`
}

type QualityScore struct {
	Total          float64              `bson:"total" json:"total"`
	Percentage     int                  `bson:"percentage" json:"percentage"`
	PassThreshold  int                  `bson:"passThreshold" json:"passThreshold"`
	Perspectives   QualityPerspectives  `bson:"perspectives" json:"perspectives"`
	Conclusion     string               `bson:"conclusion" json:"conclusion"`
	Reviewable     bool                 `bson:"reviewable" json:"reviewable"`
	Counts         QualityFindingCounts `bson:"counts" json:"counts"`
	FailureReasons []string             `bson:"failureReasons" json:"failureReasons"`
}

type QualityStandardReference struct {
	Section string `bson:"section" json:"section"`
	Label   string `bson:"label" json:"label"`
}

type QualityLocation struct {
	Kind        string   `bson:"kind" json:"kind"`
	HeadingPath []string `bson:"headingPath" json:"headingPath"`
	BlockID     *string  `bson:"blockId" json:"blockId"`
	LineStart   *int     `bson:"lineStart" json:"lineStart"`
	LineEnd     *int     `bson:"lineEnd" json:"lineEnd"`
	Quote       *string  `bson:"quote" json:"quote"`
	Occurrence  *int     `bson:"occurrence" json:"occurrence"`
	Confidence  string   `bson:"confidence" json:"confidence"`
	// Lark sheet anchors (objType=sheet).
	SheetID *string `bson:"sheetId,omitempty" json:"sheetId,omitempty"`
	Range   *string `bson:"range,omitempty" json:"range,omitempty"`
	// Lark bitable anchors (objType=bitable).
	TableID  *string `bson:"tableId,omitempty" json:"tableId,omitempty"`
	RecordID *string `bson:"recordId,omitempty" json:"recordId,omitempty"`
	FieldID  *string `bson:"fieldId,omitempty" json:"fieldId,omitempty"`
	// Lark minutes anchors when a stable segment id is available.
	SegmentID *string `bson:"segmentId,omitempty" json:"segmentId,omitempty"`
	// Optional multi-document identity (primary vs reference).
	DocumentRef *QualityDocumentRef `bson:"documentRef,omitempty" json:"documentRef,omitempty"`
}

type QualityRebasedLocation struct {
	LocationIndex int             `bson:"locationIndex" json:"locationIndex"`
	Location      QualityLocation `bson:"location" json:"location"`
}

type QualityLocationOverrideInput struct {
	FindingID string                   `bson:"findingId" json:"findingId"`
	Locations []QualityRebasedLocation `bson:"locations" json:"locations"`
}

type QualityWorkingLocationOverride struct {
	FindingID  string                   `bson:"findingId" json:"findingId"`
	RoundID    string                   `bson:"roundId" json:"roundId"`
	ArtifactID string                   `bson:"artifactId" json:"artifactId"`
	Checksum   string                   `bson:"checksum" json:"checksum"`
	Locations  []QualityRebasedLocation `bson:"locations" json:"locations"`
	UpdatedAt  time.Time                `bson:"updatedAt" json:"updatedAt"`
}

type QualitySourceGuard struct {
	SnapshotID    *string `bson:"snapshotId" json:"snapshotId"`
	ContentHash   *string `bson:"contentHash" json:"contentHash"`
	SourceVersion *string `bson:"sourceVersion" json:"sourceVersion"`
}

type QualityPatchChange struct {
	ChangeID           string  `bson:"changeId" json:"changeId"`
	Action             string  `bson:"action" json:"action"`
	LocationIndex      int     `bson:"locationIndex" json:"locationIndex"`
	ExpectedTargetText string  `bson:"expectedTargetText" json:"expectedTargetText"`
	NewContent         *string `bson:"newContent" json:"newContent"`
	ContentFormat      string  `bson:"contentFormat" json:"contentFormat"`
	ChangeSummary      string  `bson:"changeSummary" json:"changeSummary"`
}

type QualityManualItem struct {
	ItemID        string `bson:"itemId" json:"itemId"`
	Instruction   string `bson:"instruction" json:"instruction"`
	LocationIndex int    `bson:"locationIndex" json:"locationIndex"`
}

type QualityWritePlan struct {
	PlanID      string               `bson:"planId" json:"planId"`
	Mode        string               `bson:"mode" json:"mode"`
	RiskLevel   string               `bson:"riskLevel" json:"riskLevel"`
	Reason      string               `bson:"reason" json:"reason"`
	SourceGuard QualitySourceGuard   `bson:"sourceGuard" json:"sourceGuard"`
	ManualItems []QualityManualItem  `bson:"manualItems" json:"manualItems"`
	Changes     []QualityPatchChange `bson:"changes" json:"changes"`
}

type QualityFinding struct {
	ID            string                     `bson:"id" json:"id"`
	Title         string                     `bson:"title" json:"title"`
	Severity      string                     `bson:"severity" json:"severity"`
	Deduction     float64                    `bson:"deduction" json:"deduction"`
	Role          string                     `bson:"role" json:"role"`
	Standards     []QualityStandardReference `bson:"standards" json:"standards"`
	Tags          []string                   `bson:"tags" json:"tags"`
	Status        string                     `bson:"status" json:"status"`
	StatusNote    *string                    `bson:"statusNote" json:"statusNote"`
	LocationLabel string                     `bson:"locationLabel" json:"locationLabel"`
	Locations     []QualityLocation          `bson:"locations" json:"locations"`
	Excerpt       string                     `bson:"excerpt" json:"excerpt"`
	Suggestion    string                     `bson:"suggestion" json:"suggestion"`
	Rationale     string                     `bson:"rationale" json:"rationale"`
	WritePlan     QualityWritePlan           `bson:"writePlan" json:"writePlan"`
	// DocumentRef optionally scopes the finding to a primary/reference doc.
	DocumentRef *QualityDocumentRef `bson:"documentRef,omitempty" json:"documentRef,omitempty"`
}

// QualityAIResult is the canonical Schema v1.2 payload persisted by the
// platform after normalizing recoverable model-output differences.
type QualityAIResult struct {
	SchemaVersion  string                  `bson:"schemaVersion" json:"schemaVersion"`
	ReviewState    string                  `bson:"reviewState" json:"reviewState"`
	Meta           QualityReviewMeta       `bson:"meta" json:"meta"`
	Source         QualityReviewSourceMeta `bson:"source" json:"source"`
	Classification QualityClassification   `bson:"classification" json:"classification"`
	Score          *QualityScore           `bson:"score" json:"score"`
	Findings       []QualityFinding        `bson:"findings" json:"findings"`
	Messages       []string                `bson:"messages" json:"messages"`
}

type QualityResolution struct {
	ResolutionID string               `bson:"resolutionId" json:"resolutionId"`
	FindingID    string               `bson:"findingId" json:"findingId"`
	Action       string               `bson:"action" json:"action"`
	Reason       string               `bson:"reason,omitempty" json:"reason,omitempty"`
	Changes      []QualityPatchChange `bson:"changes" json:"changes"`
	Artifact     *QualityArtifactRef  `bson:"artifact,omitempty" json:"artifact,omitempty"`
	ActorID      string               `bson:"actorId" json:"actorId"`
	CreatedAt    time.Time            `bson:"createdAt" json:"createdAt"`
}

// QualityLarkWriteTarget records Lark-native writeback intent. UpdatedBody may
// remain empty for Lark paths that mutate the cloud object in place.
type QualityLarkWriteTarget struct {
	ObjType        string `bson:"objType" json:"-"`
	ObjectID       string `bson:"objectId" json:"-"`
	LocationKey    string `bson:"locationKey" json:"-"`
	RevisionBefore string `bson:"revisionBefore" json:"-"`
	RevisionAfter  string `bson:"revisionAfter,omitempty" json:"-"`
}

// QualityWritebackOperation is the recoverable cross-store intent for one
// finding write. The artifact mutation is idempotent by OperationID; Mongo
// remains the source of truth for whether the resolution was finalized.
type QualityWritebackOperation struct {
	OperationID       string                         `bson:"operationId" json:"-"`
	FindingID         string                         `bson:"findingId" json:"-"`
	CycleID           string                         `bson:"cycleId" json:"-"`
	RoundID           string                         `bson:"roundId" json:"-"`
	Stage             string                         `bson:"stage" json:"-"`
	ExpectedArtifact  QualityArtifactRef             `bson:"expectedArtifact" json:"-"`
	TargetArtifact    *QualityArtifactRef            `bson:"targetArtifact,omitempty" json:"-"`
	TargetLark        *QualityLarkWriteTarget        `bson:"targetLark,omitempty" json:"-"`
	Changes           []QualityPatchChange           `bson:"changes" json:"-"`
	UpdatedBody       []byte                         `bson:"updatedBody,omitempty" json:"-"`
	LocationOverrides []QualityLocationOverrideInput `bson:"locationOverrides,omitempty" json:"-"`
	Resolution        QualityResolution              `bson:"resolution" json:"-"`
	Revision          bool                           `bson:"revision,omitempty" json:"-"`
	CreatedAt         time.Time                      `bson:"createdAt" json:"-"`
	UpdatedAt         time.Time                      `bson:"updatedAt" json:"-"`
}

// ExpectedPatchContentFormat returns the writePlan.changes[].contentFormat that
// matches a skill/platform source snapshot. Empty means structured_patch is
// not supported for that source (e.g. minutes).
func ExpectedPatchContentFormat(sourceType string, objType *string) string {
	switch sourceType {
	case QualitySourceMarkdown:
		return QualityContentMarkdown
	case QualitySourceRichTextHTML:
		return QualityContentRichTextHTML
	case QualitySourceLark:
		kind := ""
		if objType != nil {
			kind = *objType
		}
		switch kind {
		case "", QualityLarkObjDocx:
			return QualityContentLarkDocxBlocks
		case QualityLarkObjSheet:
			return QualityContentLarkSheetValues
		case QualityLarkObjBitable:
			return QualityContentLarkBitableRecord
		default:
			return ""
		}
	default:
		return QualityContentPlainText
	}
}

type QualityReviewError struct {
	Code      string `bson:"code" json:"code"`
	Message   string `bson:"message" json:"message"`
	Retryable bool   `bson:"retryable" json:"retryable"`
}

// QualityManualPassActor identifies the user who explicitly allowed a failed
// quality review to continue. It is stored separately from the AI failure so
// the original error and attempt history remain intact.
type QualityManualPassActor struct {
	UserID   string `bson:"userId" json:"userId"`
	UserName string `bson:"userName" json:"userName"`
}

type QualityAttempt struct {
	AttemptNo   int                 `bson:"attemptNo" json:"attemptNo"`
	CycleID     string              `bson:"cycleId" json:"cycleId"`
	Status      string              `bson:"status" json:"status"`
	MessageID   string              `bson:"messageId" json:"messageId"`
	TraceID     string              `bson:"traceId" json:"traceId"`
	ThreadID    string              `bson:"threadId,omitempty" json:"threadId,omitempty"`
	TriggeredBy string              `bson:"triggeredBy,omitempty" json:"triggeredBy,omitempty"`
	StartedAt   time.Time           `bson:"startedAt" json:"startedAt"`
	CompletedAt *time.Time          `bson:"completedAt,omitempty" json:"completedAt,omitempty"`
	Error       *QualityReviewError `bson:"error,omitempty" json:"error,omitempty"`
}

// QualityReviewUnit is the mutable workflow projection. Successful AI output
// and user resolution audit belong exclusively to QualityReviewRound.
type QualityReviewUnit struct {
	ID                       any                              `bson:"_id,omitempty" json:"-"`
	UnitID                   string                           `bson:"unitId" json:"unitId"`
	RequirementID            string                           `bson:"requirementId" json:"requirementId"`
	ReviewWorkItemID         string                           `bson:"reviewWorkItemId" json:"reviewWorkItemId"`
	SourceWorkItemID         string                           `bson:"sourceWorkItemId" json:"sourceWorkItemId"`
	SourceTitle              string                           `bson:"sourceTitle" json:"sourceTitle"`
	SourceCompletionVersion  string                           `bson:"sourceCompletionVersion,omitempty" json:"sourceCompletionVersion,omitempty"`
	Status                   string                           `bson:"status" json:"status"`
	AutoPassReason           string                           `bson:"autoPassReason,omitempty" json:"autoPassReason,omitempty"`
	CycleID                  string                           `bson:"cycleId,omitempty" json:"cycleId,omitempty"`
	CycleNo                  int                              `bson:"cycleNo" json:"cycleNo"`
	ThreadID                 string                           `bson:"threadId,omitempty" json:"-"`
	CurrentRoundID           string                           `bson:"currentRoundId,omitempty" json:"currentRoundId,omitempty"`
	CurrentRoundNo           int                              `bson:"currentRoundNo" json:"currentRoundNo"`
	SourceArtifact           *QualityArtifactRef              `bson:"sourceArtifact,omitempty" json:"sourceArtifact,omitempty"`
	WorkingArtifact          *QualityArtifactRef              `bson:"workingArtifact,omitempty" json:"workingArtifact,omitempty"`
	WorkingLocationOverrides []QualityWorkingLocationOverride `bson:"workingLocationOverrides,omitempty" json:"workingLocationOverrides,omitempty"`
	InternalArtifactIDs      []string                         `bson:"internalArtifactIds" json:"-"`
	PendingWriteback         *QualityWritebackOperation       `bson:"pendingWriteback,omitempty" json:"-"`
	Attempts                 []QualityAttempt                 `bson:"attempts" json:"-"`
	Error                    *QualityReviewError              `bson:"error,omitempty" json:"error,omitempty"`
	ManualPass               bool                             `bson:"manualPass,omitempty" json:"manualPass,omitempty"`
	ManualPassReason         string                           `bson:"manualPassReason,omitempty" json:"manualPassReason,omitempty"`
	ManualPassedBy           *QualityManualPassActor          `bson:"manualPassedBy,omitempty" json:"manualPassedBy,omitempty"`
	ManualPassedAt           *time.Time                       `bson:"manualPassedAt,omitempty" json:"manualPassedAt,omitempty"`
	Permissions              map[string]bool                  `bson:"-" json:"permissions,omitempty"`
	CreatedAt                time.Time                        `bson:"createdAt" json:"createdAt"`
	UpdatedAt                time.Time                        `bson:"updatedAt" json:"updatedAt"`
}

// QualityReviewRound is the immutable AI score snapshot plus append-only user
// resolution audit for one successful scoring round.
type QualityReviewRound struct {
	ID               any                 `bson:"_id,omitempty" json:"-"`
	RoundID          string              `bson:"roundId" json:"roundId"`
	UnitID           string              `bson:"unitId" json:"unitId"`
	CycleID          string              `bson:"cycleId" json:"cycleId"`
	RoundNo          int                 `bson:"roundNo" json:"roundNo"`
	AttemptMessageID string              `bson:"attemptMessageId,omitempty" json:"-"`
	ThreadID         string              `bson:"threadId,omitempty" json:"-"`
	Artifact         QualityArtifactRef  `bson:"artifact" json:"artifact"`
	AIResult         QualityAIResult     `bson:"aiResult" json:"aiResult"`
	Resolutions      []QualityResolution `bson:"resolutions" json:"resolutions"`
	CreatedAt        time.Time           `bson:"createdAt" json:"createdAt"`
}

type QualityRoundSummary struct {
	RoundID     string    `json:"roundId"`
	RoundNo     int       `json:"roundNo"`
	ReviewState string    `json:"reviewState"`
	Percentage  *int      `json:"percentage"`
	Reviewable  bool      `json:"reviewable"`
	Passed      bool      `json:"passed"`
	CreatedAt   time.Time `json:"createdAt"`
}

type QualityReviewView struct {
	WorkItemID               string                            `json:"workItemId"`
	TaskStatus               string                            `json:"taskStatus"`
	SourceWorkItem           QualityReviewSource               `json:"sourceWorkItem"`
	Unit                     QualityReviewUnit                 `json:"unit"`
	CurrentRound             *QualityReviewRound               `json:"-"`
	RoundSummaries           []QualityRoundSummary             `json:"roundSummaries"`
	CollaborationWorkItemID  string                            `json:"collaborationWorkItemId"`
	NeedsArtifactSelection   bool                              `json:"needsArtifactSelection"`
	Candidates               []QualityReviewCandidateResponse  `json:"candidates"`
	Lark                     *QualityLarkContext               `json:"lark,omitempty"`
}

type QualityReviewSource struct {
	WorkItemID        string `json:"workItemId"`
	Title             string `json:"title"`
	AssigneeUserID    string `json:"assigneeUserId"`
	Status            string `json:"status"`
	CompletionVersion string `json:"completionVersion"`
}

type QualityMutationGuard struct {
	CycleID            string `json:"cycleId"`
	RoundID            string `json:"roundId"`
	ExpectedArtifactID string `json:"expectedArtifactId"`
	ExpectedChecksum   string `json:"expectedChecksum"`
}

type QualityReselectRequest struct {
	CycleID            string `json:"cycleId"`
	RoundID            string `json:"roundId"`
	ExpectedArtifactID string `json:"expectedArtifactId"`
	ExpectedChecksum   string `json:"expectedChecksum"`
	ArtifactID         string `json:"artifactId"`
}

type QualityRoundDetail struct {
	Round   QualityReviewRound `json:"round"`
	Preview string             `json:"preview"`
}

type QualityMultimodalImage struct {
	ID       string `json:"id"`
	MIMEType string `json:"mimeType"`
	Data     []byte `json:"-"`
	Skipped  string `json:"skipped,omitempty"`
}

type QualityDocumentSnapshot struct {
	Text     string                   `json:"text"`
	Hash     string                   `json:"hash"`
	Images   []QualityMultimodalImage `json:"images"`
	Warnings []string                 `json:"warnings"`
}

// RawJSON is useful for audit/debug consumers without turning the immutable
// AI result into a second, independently mutable representation.
func (r QualityAIResult) RawJSON() json.RawMessage {
	data, _ := json.Marshal(r)
	return data
}
