package review

import (
	"reflect"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/bson"
)

func TestQualityUnitDoesNotOwnReviewOrResolutionData(t *testing.T) {
	unitType := reflect.TypeOf(QualityReviewUnit{})
	for _, field := range []string{"Review", "Resolutions"} {
		if _, exists := unitType.FieldByName(field); exists {
			t.Fatalf("QualityReviewUnit must not contain %s; successful score data belongs to QualityReviewRound", field)
		}
	}

	roundType := reflect.TypeOf(QualityReviewRound{})
	for _, field := range []string{"AIResult", "Resolutions"} {
		if _, exists := roundType.FieldByName(field); !exists {
			t.Fatalf("QualityReviewRound must contain %s", field)
		}
	}
}

func TestQualityUnitUpsertUpdateDoesNotWriteSamePathWithMultipleOperators(t *testing.T) {
	now := time.Date(2026, time.August, 18, 9, 0, 0, 0, time.UTC)
	update, err := qualityUnitUpsertUpdate(QualityReviewUnit{
		UnitID:           "unit-1",
		ReviewWorkItemID: "review-work-item-1",
		SourceWorkItemID: "source-work-item-1",
		SourceTitle:      "PRD 方案设计",
		CreatedAt:        now,
		UpdatedAt:        now,
	}, now)
	if err != nil {
		t.Fatalf("build quality unit upsert: %v", err)
	}

	insertDocument := bson.M{}
	raw, err := bson.Marshal(update["$setOnInsert"])
	if err != nil {
		t.Fatalf("marshal $setOnInsert: %v", err)
	}
	if err := bson.Unmarshal(raw, &insertDocument); err != nil {
		t.Fatalf("decode $setOnInsert: %v", err)
	}
	setDocument, ok := update["$set"].(bson.M)
	if !ok {
		t.Fatalf("$set type = %T, want bson.M", update["$set"])
	}
	for path := range setDocument {
		if _, exists := insertDocument[path]; exists {
			t.Errorf("Updating the path %q would create a conflict at %q", path, path)
		}
	}
	if got := setDocument["sourceTitle"]; got != "PRD 方案设计" {
		t.Errorf("$set.sourceTitle = %v, want updated source title", got)
	}
	if got := insertDocument["unitId"]; got != "unit-1" {
		t.Errorf("$setOnInsert.unitId = %v, want unit-1", got)
	}
	if _, exists := insertDocument["createdAt"]; !exists {
		t.Error("$setOnInsert must retain createdAt")
	}
	if attempts, exists := insertDocument["attempts"]; !exists || attempts == nil {
		t.Errorf("$setOnInsert.attempts = %v, want an empty array", attempts)
	}
}

func TestHasRunningQualityAttemptOnlyMatchesCurrentCycle(t *testing.T) {
	unit := &QualityReviewUnit{Attempts: []QualityAttempt{
		{CycleID: "cycle-old", Status: AttemptRunning},
		{CycleID: "cycle-current", Status: AttemptFailed},
	}}
	if HasRunningQualityAttempt(unit, "cycle-current") {
		t.Fatal("failed current-cycle attempt must not be treated as running")
	}
	unit.Attempts = append(unit.Attempts, QualityAttempt{CycleID: "cycle-current", Status: AttemptRunning})
	if !HasRunningQualityAttempt(unit, "cycle-current") {
		t.Fatal("running current-cycle attempt was not detected")
	}
}

func TestQualityWritebackResolutionAllowedUsesRoundHistory(t *testing.T) {
	if !qualityWritebackResolutionAllowed(nil, "Q-01", false) {
		t.Fatal("an unresolved finding must allow its first writeback")
	}
	applied := []QualityResolution{{FindingID: "Q-01", Action: QualityResolutionApplied}}
	if qualityWritebackResolutionAllowed(applied, "Q-01", false) {
		t.Fatal("an applied finding must reject another initial writeback")
	}
	if !qualityWritebackResolutionAllowed(applied, "Q-01", true) {
		t.Fatal("an applied finding must allow a manual revision")
	}
	notApplicable := []QualityResolution{{FindingID: "Q-01", Action: QualityResolutionNotApplicable}}
	if qualityWritebackResolutionAllowed(notApplicable, "Q-01", true) {
		t.Fatal("a not-applicable finding must remain immutable within the cycle")
	}
}
