package review

import (
	"context"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/bson"
)

func TestValidateCollaborationConfirmAcceptsCompleteSix(t *testing.T) {
	t.Parallel()
	unit, round, current := confirmFixtures()
	req := validConfirmRequest(unit, round, current.Snapshot)
	if err := ValidateCollaborationConfirm(unit, round, current, true, true, req); err != nil {
		t.Fatalf("legal confirm: %v", err)
	}
}

func TestValidateCollaborationManualConfirmAfterAIFailure(t *testing.T) {
	t.Parallel()
	unit, round, current := confirmFixtures()
	unit.Status = CollaborationFailed
	unit.CurrentRoundID = ""
	req := validConfirmRequest(unit, round, current.Snapshot)
	req.RoundID = ""
	if err := ValidateCollaborationManualConfirm(unit, current, true, true, req); err != nil {
		t.Fatalf("manual confirm: %v", err)
	}
	req.SourceArtifactChecksum = "old"
	assertCollabCode(t, ValidateCollaborationManualConfirm(unit, current, true, true, req), "COLLABORATION_VERSION_STALE", 409)
	unit.Status = CollaborationWaitingAI
	assertCollabCode(t, ValidateCollaborationManualConfirm(unit, current, true, true, req), "COLLABORATION_CYCLE_STALE", 409)
}

func TestCollaborationConfirmRejectsPreviouslyReviewedPRD(t *testing.T) {
	t.Parallel()
	unit, round, current := confirmFixtures()
	current.Snapshot.ArtifactID = "new-prd"
	req := validConfirmRequest(unit, round, current.Snapshot)
	assertCollabCode(t, ValidateCollaborationConfirm(unit, round, current, true, true, req), "COLLABORATION_VERSION_STALE", 409)
	unit.Status = CollaborationFailed
	assertCollabCode(t, ValidateCollaborationManualConfirm(unit, current, true, true, req), "COLLABORATION_VERSION_STALE", 409)
}

func TestManualCollaborationRoundDoesNotClaimAIPrediction(t *testing.T) {
	t.Parallel()
	unit, round, _ := confirmFixtures()
	unit.Status = CollaborationConfirmed
	unit.CurrentRoundID = round.RoundID
	round.Origin = "manual"
	round.Confirmation = &CollaborationConfirmation{ConfirmedValues: validConfirmValues()}
	owner := true
	view := BuildCollaborationCurrentView("work", "requirement", "quality", QualityPassed, unit, round, &owner)
	if view.AIPrediction != nil || view.Decisions == nil || view.Confirmation == nil {
		t.Fatalf("manual round should have confirmed decisions without AI prediction: %+v", view)
	}
}

func TestManualCollaborationRoundOmitsUniqueAIAttemptKey(t *testing.T) {
	t.Parallel()
	raw, err := bson.Marshal(CollaborationAssessmentRound{RoundID: "manual", Origin: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	var document bson.M
	if err := bson.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	if _, exists := document["attemptMessageId"]; exists {
		t.Fatal("manual round must not claim a unique AI attempt key")
	}
}

func TestValidateCollaborationConfirmRejectsNonePlusOtherTS(t *testing.T) {
	t.Parallel()
	unit, round, current := confirmFixtures()
	req := validConfirmRequest(unit, round, current.Snapshot)
	req.Decisions.TsNotificationForms = []string{CollaborationValueNone, CollaborationValueGroupMessage}
	err := ValidateCollaborationConfirm(unit, round, current, true, true, req)
	assertCollabCode(t, err, "COLLABORATION_DECISIONS_INVALID", 409)
}

func TestValidateCollaborationConfirmRejectsPending(t *testing.T) {
	t.Parallel()
	unit, round, current := confirmFixtures()
	req := validConfirmRequest(unit, round, current.Snapshot)
	req.Decisions.SecurityAcceptance = CollaborationValuePending
	err := ValidateCollaborationConfirm(unit, round, current, true, true, req)
	assertCollabCode(t, err, "COLLABORATION_DECISIONS_INVALID", 409)
}

func TestValidateCollaborationConfirmRejectsMissingItem(t *testing.T) {
	t.Parallel()
	unit, round, current := confirmFixtures()
	req := validConfirmRequest(unit, round, current.Snapshot)
	req.Decisions.SeoAcceptance = ""
	err := ValidateCollaborationConfirm(unit, round, current, true, true, req)
	assertCollabCode(t, err, "COLLABORATION_DECISIONS_INVALID", 409)
}

func TestValidateCollaborationConfirmRejectsQualityNotPassed(t *testing.T) {
	t.Parallel()
	unit, round, current := confirmFixtures()
	current.QualityPassed = false
	err := ValidateCollaborationConfirm(unit, round, current, true, true, validConfirmRequest(unit, round, current.Snapshot))
	assertCollabCode(t, err, "COLLABORATION_QUALITY_NOT_PASSED", 409)
}

func TestValidateCollaborationConfirmRejectsSourceIncomplete(t *testing.T) {
	t.Parallel()
	unit, round, current := confirmFixtures()
	err := ValidateCollaborationConfirm(unit, round, current, false, true, validConfirmRequest(unit, round, current.Snapshot))
	assertCollabCode(t, err, "COLLABORATION_SOURCE_NOT_COMPLETED", 409)
}

func TestValidateCollaborationConfirmRejectsNonOwner(t *testing.T) {
	t.Parallel()
	unit, round, current := confirmFixtures()
	err := ValidateCollaborationConfirm(unit, round, current, true, false, validConfirmRequest(unit, round, current.Snapshot))
	assertCollabCode(t, err, "COLLABORATION_FORBIDDEN", 403)
}

func TestValidateCollaborationConfirmRejectsStaleArtifact(t *testing.T) {
	t.Parallel()
	unit, round, current := confirmFixtures()
	req := validConfirmRequest(unit, round, current.Snapshot)
	req.SourceArtifactChecksum = "old-sum"
	err := ValidateCollaborationConfirm(unit, round, current, true, true, req)
	assertCollabCode(t, err, "COLLABORATION_VERSION_STALE", 409)
}

func TestValidateCollaborationConfirmRejectsStaleCycle(t *testing.T) {
	t.Parallel()
	unit, round, current := confirmFixtures()
	req := validConfirmRequest(unit, round, current.Snapshot)
	req.CycleID = "cycle-old"
	err := ValidateCollaborationConfirm(unit, round, current, true, true, req)
	assertCollabCode(t, err, "COLLABORATION_CYCLE_STALE", 409)
}

func TestCollaborationConfirmConcurrentSecondIsStale(t *testing.T) {
	t.Parallel()
	store := newMemoryCollaborationStore()
	unit, round, current := confirmFixtures()
	storedUnit, err := store.EnsureUnit(context.Background(), *unit)
	if err != nil {
		t.Fatal(err)
	}
	storedUnit, err = store.StartCycle(context.Background(), storedUnit.UnitID, current.Snapshot.CompletionVersion, current.Snapshot)
	if err != nil {
		t.Fatal(err)
	}
	round.UnitID = storedUnit.UnitID
	round.CycleID = storedUnit.CycleID
	store.rounds[round.RoundID] = round
	storedUnit.CurrentRoundID = round.RoundID
	storedUnit.Status = CollaborationPendingConfirmation
	store.units[storedUnit.UnitID] = storedUnit

	first, err := store.Confirm(context.Background(), storedUnit.UnitID, storedUnit.CycleID, round.RoundID, nil, CollaborationConfirmation{
		ConfirmedValues: validConfirmValues(),
		ConfirmedBy:     map[string]string{"userId": "u1"},
	})
	if err != nil {
		t.Fatalf("first confirm: %v", err)
	}
	if first.Status != CollaborationConfirmed {
		t.Fatalf("status=%s", first.Status)
	}
	_, err = store.Confirm(context.Background(), storedUnit.UnitID, storedUnit.CycleID, round.RoundID, nil, CollaborationConfirmation{
		ConfirmedValues: validConfirmValues(),
		ConfirmedBy:     map[string]string{"userId": "u2"},
	})
	assertCollabCode(t, err, "COLLABORATION_CONFIRMATION_STALE", 409)
}

func TestCollaborationCurrentViewHidesResultWhenInvalidated(t *testing.T) {
	t.Parallel()
	unit, round, current := confirmFixtures()
	unit.Status = CollaborationPendingConfirmation
	unit.CurrentRoundID = round.RoundID
	changed := current.Snapshot
	changed.Checksum = "new-sum"
	if !ShouldInvalidateCollaborationUnit(unit, changed) {
		t.Fatal("changed FINAL must invalidate current result")
	}
	unit.Status = CollaborationInvalidated
	unit.CurrentRoundID = ""
	view := BuildCollaborationCurrentView("collab-1", "req-1", "quality-1", QualityPassed, unit, nil, nil)
	if view.AIPrediction != nil || view.Decisions != nil || view.Confirmation != nil {
		t.Fatalf("invalidated current view must not expose old result: %+v", view)
	}
	if view.Status != CollaborationInvalidated {
		t.Fatalf("view status=%s", view.Status)
	}
}

func TestValidateCollaborationRetryOnlyWhenFailed(t *testing.T) {
	t.Parallel()
	unit, _, current := confirmFixtures()
	unit.Status = CollaborationPendingConfirmation
	err := ValidateCollaborationRetry(unit, current, true, true, CollaborationRetryRequest{CycleID: unit.CycleID, SourceArtifactID: current.Snapshot.ArtifactID, SourceArtifactChecksum: current.Snapshot.Checksum})
	if err == nil {
		t.Fatal("pending_confirmation must not retry")
	}
	unit.Status = CollaborationFailed
	unit.CanRetry = true
	if err := ValidateCollaborationRetry(unit, current, true, true, CollaborationRetryRequest{CycleID: unit.CycleID, SourceArtifactID: current.Snapshot.ArtifactID, SourceArtifactChecksum: current.Snapshot.Checksum}); err != nil {
		t.Fatalf("failed unit should retry: %v", err)
	}
}

func TestValidateCollaborationRetryRejectsRunningAttempt(t *testing.T) {
	t.Parallel()
	unit, _, current := confirmFixtures()
	unit.Status = CollaborationFailed
	unit.Attempts = []CollaborationAttempt{{CycleID: unit.CycleID, Status: AttemptRunning}}
	err := ValidateCollaborationRetry(unit, current, true, true, CollaborationRetryRequest{CycleID: unit.CycleID, SourceArtifactID: current.Snapshot.ArtifactID, SourceArtifactChecksum: current.Snapshot.Checksum})
	assertCollabCode(t, err, "COLLABORATION_ATTEMPT_RUNNING", 409)
}

func TestProjectConfirmDecisionsWritesTagCodes(t *testing.T) {
	t.Parallel()
	values := validConfirmValues()
	values.Promotion = CollaborationValueYes
	values.TsNotificationForms = []string{CollaborationValueGroupMessage}
	projected := ProjectConfirmDecisions(values)
	if projected.Promotion.TagCode == nil || *projected.Promotion.TagCode != CollaborationTagPromo {
		t.Fatalf("promotion tagCode=%v", projected.Promotion.TagCode)
	}
	if len(projected.TsNotificationForms.TagCodes) != 1 || projected.TsNotificationForms.TagCodes[0] != CollaborationTagTSGroup {
		t.Fatalf("ts tagCodes=%v", projected.TsNotificationForms.TagCodes)
	}
}

func confirmFixtures() (*CollaborationAssessmentUnit, *CollaborationAssessmentRound, CollaborationCurrentView) {
	snapshot := CollaborationSourceSnapshot{
		ArtifactID: "artifact-1", Checksum: "sum-1", ContentHash: "hash-1", CompletionVersion: "src:v1",
	}
	unit := &CollaborationAssessmentUnit{
		UnitID: "unit-1", RequirementID: "req-1", SourceWorkItemID: "src-1", ReviewWorkItemID: "collab-1",
		CycleID: "cycle-1", CurrentRoundID: "round-1", Status: CollaborationPendingConfirmation, SourceArtifact: snapshot,
		SourceCompletionVersion: snapshot.CompletionVersion,
	}
	round := &CollaborationAssessmentRound{RoundID: "round-1", UnitID: "unit-1", CycleID: "cycle-1", RoundNo: 1, Source: snapshot}
	current := CollaborationCurrentView{QualityPassed: true, Snapshot: snapshot}
	return unit, round, current
}

func validConfirmRequest(unit *CollaborationAssessmentUnit, round *CollaborationAssessmentRound, snapshot CollaborationSourceSnapshot) CollaborationConfirmRequest {
	return CollaborationConfirmRequest{
		CycleID: unit.CycleID, RoundID: round.RoundID,
		SourceArtifactID: snapshot.ArtifactID, SourceArtifactChecksum: snapshot.Checksum, SourceContentHash: snapshot.ContentHash,
		Decisions: validConfirmValues(),
	}
}

func assertCollabCode(t *testing.T, err error, code string, status int) {
	t.Helper()
	typed, ok := IsReviewError(err)
	if !ok {
		t.Fatalf("want %s, got %#v", code, err)
	}
	if typed.Code != code || typed.HTTPStatus != status {
		t.Fatalf("err=%s/%d, want %s/%d", typed.Code, typed.HTTPStatus, code, status)
	}
	if !strings.Contains(typed.Error(), code) {
		t.Fatalf("error string %q should contain code", typed.Error())
	}
}

func (s *memoryCollaborationStore) GetRoundByID(roundID string) (*CollaborationAssessmentRound, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	round, ok := s.rounds[roundID]
	if !ok {
		return nil, nil
	}
	copied := *round
	return &copied, nil
}

func (s *memoryCollaborationStore) ListRoundsByCycle(_ context.Context, unitID, cycleID string) ([]CollaborationAssessmentRound, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []CollaborationAssessmentRound{}
	for _, round := range s.rounds {
		if round.UnitID == unitID && round.CycleID == cycleID {
			out = append(out, *round)
		}
	}
	return out, nil
}

func (s *memoryCollaborationStore) Confirm(_ context.Context, unitID, cycleID, roundID string, expectedConfirmedAt *time.Time, confirmation CollaborationConfirmation) (*CollaborationAssessmentUnit, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	round, ok := s.rounds[roundID]
	if !ok || round.UnitID != unitID || round.CycleID != cycleID {
		return nil, NewError(409, "COLLABORATION_CYCLE_STALE", "collaboration cycle changed", true)
	}
	if expectedConfirmedAt == nil && round.Confirmation != nil {
		return nil, NewError(409, "COLLABORATION_CONFIRMATION_STALE", "confirmation already changed", true)
	}
	if expectedConfirmedAt != nil && (round.Confirmation == nil || round.Confirmation.ConfirmedAt == nil || !round.Confirmation.ConfirmedAt.Equal(*expectedConfirmedAt)) {
		return nil, NewError(409, "COLLABORATION_CONFIRMATION_STALE", "confirmation already changed", true)
	}
	now := time.Now().UTC()
	confirmation.ConfirmedAt = &now
	copiedConf := confirmation
	round.Confirmation = &copiedConf
	unit := s.units[unitID]
	unit.Status = CollaborationConfirmed
	unit.Error = nil
	copied := *unit
	return &copied, nil
}

func (s *memoryCollaborationStore) Invalidate(_ context.Context, unitID string) (*CollaborationAssessmentUnit, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	unit, ok := s.units[unitID]
	if !ok {
		return nil, nil
	}
	unit.Status = CollaborationInvalidated
	unit.CurrentRoundID = ""
	copied := *unit
	return &copied, nil
}
