package logic

import (
	"reflect"
	"testing"

	"gateai_aicp/apps/backend/internal/review"
)

func TestQualityConfirmedStringSliceKeepsSupportedUniqueClientTypes(t *testing.T) {
	got := qualityConfirmedStringSlice([]any{" web ", "APP", "BE", "web", "服务端", "desktop", 42})
	want := []string{"web", "APP", "BE"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected confirmed client types: got %v want %v", got, want)
	}
}

func TestQualityConfirmedStringSliceReturnsEmptyForInvalidValue(t *testing.T) {
	if got := qualityConfirmedStringSlice("web"); len(got) != 0 {
		t.Fatalf("expected invalid scalar client types to be ignored, got %v", got)
	}
}

func TestQualityAttemptTriggerUserIDUsesTheMatchingPersistedAttempt(t *testing.T) {
	unit := &review.QualityReviewUnit{Attempts: []review.QualityAttempt{
		{MessageID: "first-message", TriggeredBy: "11111111-1111-4111-8111-111111111111"},
		{MessageID: "retry-message", TriggeredBy: "22222222-2222-4222-8222-222222222222"},
	}}
	if got := qualityAttemptTriggerUserID(unit, "first-message"); got != "11111111-1111-4111-8111-111111111111" {
		t.Fatalf("qualityAttemptTriggerUserID() = %q", got)
	}
	if got := qualityAttemptTriggerUserID(unit, "missing-message"); got != "" {
		t.Fatalf("missing attempt user = %q", got)
	}
}

func TestPreviousFailedQualityAttemptUsesOriginalAttemptMetadata(t *testing.T) {
	unit := &review.QualityReviewUnit{Attempts: []review.QualityAttempt{
		{AttemptNo: 1, Status: review.AttemptFailed, ThreadID: "previous-thread", MessageID: "previous-message", TriggeredBy: "previous-user"},
		{AttemptNo: 2, Status: review.AttemptRunning, MessageID: "current-message", TriggeredBy: "current-user"},
	}}

	previous := previousFailedQualityAttempt(unit, "current-message")
	if previous == nil || previous.ThreadID != "previous-thread" || previous.TriggeredBy != "previous-user" {
		t.Fatalf("previousFailedQualityAttempt() = %+v", previous)
	}
}

func TestQualityFailureCanBeConfirmedForExecutionFailure(t *testing.T) {
	unit := &review.QualityReviewUnit{Status: review.QualityFailed}
	if !qualityFailureCanBeConfirmed(unit, nil) {
		t.Fatal("failed quality execution must support manual confirmation")
	}
}

func TestQualityFailureCanBeConfirmedForInsufficientMaterial(t *testing.T) {
	unit := &review.QualityReviewUnit{Status: review.QualityPendingActions, CurrentRoundID: "round-1"}
	round := &review.QualityReviewRound{RoundID: "round-1", AIResult: review.QualityAIResult{ReviewState: "insufficient_material"}}
	if !qualityFailureCanBeConfirmed(unit, round) {
		t.Fatal("insufficient material result must support manual confirmation")
	}
}

func TestQualityFailureCannotBeConfirmedForNormalLowScore(t *testing.T) {
	unit := &review.QualityReviewUnit{Status: review.QualityPendingActions, CurrentRoundID: "round-1"}
	round := &review.QualityReviewRound{RoundID: "round-1", AIResult: review.QualityAIResult{ReviewState: "completed"}}
	if qualityFailureCanBeConfirmed(unit, round) {
		t.Fatal("completed scoring result must not support failure confirmation")
	}
}

func TestValidateQualityFailureGuardRejectsStaleCycleOrRound(t *testing.T) {
	unit := &review.QualityReviewUnit{CycleID: "cycle-2", CurrentRoundID: "round-2"}
	if err := validateQualityFailureGuard(unit, review.ConfirmQualityFailureRequest{CycleID: "cycle-1", RoundID: "round-2"}); err == nil {
		t.Fatal("stale cycle must be rejected")
	}
	if err := validateQualityFailureGuard(unit, review.ConfirmQualityFailureRequest{CycleID: "cycle-2", RoundID: "round-1"}); err == nil {
		t.Fatal("stale round must be rejected")
	}
	if err := validateQualityFailureGuard(unit, review.ConfirmQualityFailureRequest{CycleID: "cycle-2", RoundID: "round-2"}); err != nil {
		t.Fatalf("current cycle and round should pass: %v", err)
	}
}
