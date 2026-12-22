package review

import (
	"encoding/json"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/bson"
)

func TestReviewHTTPMapperReturnsStableTypedShape(t *testing.T) {
	round := &AIReviewRound{
		RoundID:        "round-1",
		ReviewType:     TypeRequirementInfo,
		ManualFallback: true,
		SourceSnapshot: ReviewSourceSnapshot{},
		AISuggestion:   &AISuggestion{Values: ConfirmValues{}, Reasons: map[string]string{}},
		Confirmation: &ReviewConfirmation{
			ConfirmedValues: RequirementInfoValues{},
			FieldChanges: []FieldChange{{
				Field: "title", SourceValue: "旧标题", AISuggestedValue: "建议标题", ConfirmedValue: "确认标题",
				ChangedFromSource: true, ChangedFromSuggestion: true,
			}},
			ConfirmedBy: map[string]string{"userId": "user-1", "userName": "用户"},
		},
	}
	response := ToCurrentReviewResponse(&CurrentReview{
		WorkItemID: "work-1", ReviewType: TypeRequirementInfo, CurrentRound: round,
		SourceSnapshot: round.SourceSnapshot, AISuggestion: round.AISuggestion, Confirmation: round.Confirmation,
		Permissions: map[string]bool{"canRetry": true},
	})
	if response.SourceSnapshot == nil || response.CurrentRound == nil {
		t.Fatal("current round and source snapshot must be present")
	}
	if !response.CurrentRound.ManualFallback {
		t.Fatal("manual fallback state must be exposed to the frontend")
	}
	if response.SourceSnapshot.EditableFields.ClientTypes == nil || response.SourceSnapshot.ContextFields.BusinessLines == nil {
		t.Fatal("snapshot collections must use empty arrays instead of null")
	}
	if response.AISuggestion.Signals == nil || response.Confirmation.ConfirmedValues.ClientTypes == nil {
		t.Fatal("suggestion and confirmation collections must use empty arrays")
	}
	if response.Confirmation.FieldChanges.Description.SourceValue != "" || response.Confirmation.FieldChanges.ClientTypes.SourceValue == nil {
		t.Fatal("historically missing field changes must be filled with typed empty values")
	}
	if !response.Permissions.CanRetry || response.Permissions.CanConfirm {
		t.Fatalf("unexpected permissions: %+v", response.Permissions)
	}

	encoded, err := json.Marshal(response)
	if err != nil {
		t.Fatalf("marshal response: %v", err)
	}
	var document map[string]any
	if err := json.Unmarshal(encoded, &document); err != nil {
		t.Fatalf("decode response JSON: %v", err)
	}
	confirmation := document["confirmation"].(map[string]any)
	if _, isObject := confirmation["fieldChanges"].(map[string]any); !isObject {
		t.Fatalf("fieldChanges must be an object: %s", encoded)
	}
}

func TestReviewSourceSnapshotDecodesHistoricalBSON(t *testing.T) {
	historical, err := bson.Marshal(bson.M{
		"sourceSnapshot": bson.M{
			"editableFields": bson.M{"title": "历史标题", "complexity": nil, "clientTypes": nil},
			"contextFields":  bson.M{"project": nil},
		},
	})
	if err != nil {
		t.Fatalf("marshal historical BSON: %v", err)
	}
	var stored struct {
		SourceSnapshot ReviewSourceSnapshot `bson:"sourceSnapshot"`
	}
	if err := bson.Unmarshal(historical, &stored); err != nil {
		t.Fatalf("typed snapshot must decode historical BSON: %v", err)
	}
	normalized := normalizeReviewSourceSnapshot(stored.SourceSnapshot)
	if normalized.EditableFields.Title != "历史标题" || normalized.EditableFields.Complexity != "" {
		t.Fatalf("unexpected historical values: %+v", normalized.EditableFields)
	}
	if normalized.EditableFields.ClientTypes == nil || normalized.ContextFields.BusinessLines == nil {
		t.Fatal("missing historical collections must be normalized to empty arrays")
	}
}

func TestQualityReviewHTTPMapperReturnsCompletePermissionsAndArrays(t *testing.T) {
	view := ToQualityReviewViewResponse(&QualityReviewView{WorkItemID: "quality-1"})
	if view.ReviewType != TypeRequirementQuality || view.Resolutions == nil || view.RoundSummaries == nil || view.WorkingLocationOverrides == nil {
		t.Fatalf("unexpected empty quality view: %+v", view)
	}
	payload, err := json.Marshal(view)
	if err != nil {
		t.Fatalf("marshal quality view: %v", err)
	}
	var object map[string]any
	if err := json.Unmarshal(payload, &object); err != nil {
		t.Fatalf("decode quality view: %v", err)
	}
	if _, exists := object["units"]; exists {
		t.Fatalf("single-task quality response must not expose units: %s", payload)
	}
	if _, exists := object["sourceWorkItem"]; !exists {
		t.Fatalf("quality response must expose sourceWorkItem: %s", payload)
	}
	if view.Permissions.CanApplyStructured || view.Permissions.CanEditManual || view.Permissions.CanMarkNotApplicable || view.Permissions.CanConfirmAll || view.Permissions.CanRetry || view.Permissions.CanConfirmFailure {
		t.Fatalf("missing permissions must map to a complete false object: %+v", view.Permissions)
	}
}

func TestQualityReviewHTTPMapperOnlyReturnsCurrentArtifactLocationOverrides(t *testing.T) {
	current := QualityWorkingLocationOverride{FindingID: "Q-01", RoundID: "round-1", ArtifactID: "artifact-2", Checksum: "checksum-2"}
	stale := QualityWorkingLocationOverride{FindingID: "Q-02", RoundID: "round-1", ArtifactID: "artifact-1", Checksum: "checksum-1"}
	view := ToQualityReviewViewResponse(&QualityReviewView{Unit: QualityReviewUnit{
		CurrentRoundID:           "round-1",
		WorkingArtifact:          &QualityArtifactRef{ArtifactID: "artifact-2", Checksum: "checksum-2"},
		WorkingLocationOverrides: []QualityWorkingLocationOverride{current, stale},
	}})
	if len(view.WorkingLocationOverrides) != 1 || view.WorkingLocationOverrides[0].FindingID != "Q-01" {
		t.Fatalf("working location overrides = %#v, want current artifact only", view.WorkingLocationOverrides)
	}
}

func TestQualityReviewHTTPMapperUsesCurrentRoundAsReviewSource(t *testing.T) {
	result := QualityAIResult{SchemaVersion: QualitySchemaVersion, ReviewState: "completed"}
	resolution := QualityResolution{ResolutionID: "resolution-1", FindingID: "Q-01", Action: QualityResolutionNotApplicable}
	view := ToQualityReviewViewResponse(&QualityReviewView{
		WorkItemID:   "quality-1",
		Unit:         QualityReviewUnit{UnitID: "unit-1", CurrentRoundID: "round-1"},
		CurrentRound: &QualityReviewRound{RoundID: "round-1", AIResult: result, Resolutions: []QualityResolution{resolution}},
	})
	if view.Review == nil || view.Review.ReviewState != "completed" {
		t.Fatalf("review = %#v, want current round AI result", view.Review)
	}
	if len(view.Resolutions) != 1 || view.Resolutions[0].ResolutionID != "resolution-1" {
		t.Fatalf("resolutions = %#v, want current round resolutions", view.Resolutions)
	}
}

func TestQualityReviewHTTPMapperReturnsCurrentAttemptStartedAt(t *testing.T) {
	older := time.Date(2026, 9, 3, 8, 0, 0, 0, time.UTC)
	current := time.Date(2026, 9, 3, 9, 30, 0, 0, time.UTC)
	view := ToQualityReviewViewResponse(&QualityReviewView{Unit: QualityReviewUnit{
		CycleID: "cycle-2",
		Attempts: []QualityAttempt{
			{AttemptNo: 3, CycleID: "cycle-2", StartedAt: current},
			{AttemptNo: 2, CycleID: "cycle-1", StartedAt: older},
		},
	}})
	if view.CurrentAttemptStartedAt == nil || !view.CurrentAttemptStartedAt.Equal(current) {
		t.Fatalf("currentAttemptStartedAt = %v, want %v", view.CurrentAttemptStartedAt, current)
	}
}

func TestQualityReviewHTTPMapperReturnsManualPassAuditAndPermission(t *testing.T) {
	passedAt := time.Date(2026, 9, 4, 4, 30, 0, 0, time.UTC)
	view := ToQualityReviewViewResponse(&QualityReviewView{Unit: QualityReviewUnit{
		ManualPass:       true,
		ManualPassReason: QualityManualPassReasonReviewFailed,
		ManualPassedBy:   &QualityManualPassActor{UserID: "user-1", UserName: "Snow"},
		ManualPassedAt:   &passedAt,
		Permissions:      map[string]bool{"canConfirmFailure": true},
	}})
	if !view.ManualPass || view.ManualPassReason != QualityManualPassReasonReviewFailed {
		t.Fatalf("manual pass audit missing: %+v", view)
	}
	if view.ManualPassedBy == nil || view.ManualPassedBy.UserName != "Snow" || view.ManualPassedAt == nil {
		t.Fatalf("manual pass actor or time missing: %+v", view)
	}
	if !view.Permissions.CanConfirmFailure {
		t.Fatalf("confirm failure permission missing: %+v", view.Permissions)
	}
}
