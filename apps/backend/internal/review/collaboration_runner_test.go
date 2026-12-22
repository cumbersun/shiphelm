package review

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
)

func TestProcessCollaborationAssessmentLegalJSONPendingConfirmation(t *testing.T) {
	t.Parallel()
	store := newMemoryCollaborationStore()
	job := sampleCollaborationJob("job-1")
	unit, err := ProcessCollaborationAssessment(context.Background(), job, CollaborationAssessmentDeps{
		Current:  passedCurrent(job.Snapshot),
		Store:    store,
		Generate: successGenerator(t),
	})
	if err != nil {
		t.Fatalf("process: %v", err)
	}
	if unit.Status != CollaborationPendingConfirmation {
		t.Fatalf("status=%q, want pending_confirmation", unit.Status)
	}
	if unit.CurrentRoundID == "" {
		t.Fatal("current round must be set")
	}
	round, _ := store.GetRound(unit.CurrentRoundID)
	if round == nil || round.AIResult.Decisions.TsNotificationForms.Values[0] != CollaborationValueGroupMessage {
		t.Fatalf("AI prediction missing: %+v", round)
	}
	if round.Confirmation != nil {
		t.Fatal("E2 must not write PD confirmation")
	}
}

func TestProcessCollaborationAssessmentIllegalEnumFailsWithoutConfirmation(t *testing.T) {
	t.Parallel()
	store := newMemoryCollaborationStore()
	job := sampleCollaborationJob("job-2")
	unit, err := ProcessCollaborationAssessment(context.Background(), job, CollaborationAssessmentDeps{
		Current: passedCurrent(job.Snapshot),
		Store:   store,
		Generate: func(context.Context, CollaborationExecutionInput) (*CollaborationLimenExecution, error) {
			return nil, &LimenExecutionError{Code: "AI_RESPONSE_INVALID", Message: "tsNotificationForms none is exclusive"}
		},
	})
	if err != nil {
		t.Fatalf("failed attempt should be persisted, got %v", err)
	}
	if unit.Status != CollaborationFailed {
		t.Fatalf("status=%q, want failed", unit.Status)
	}
	if !unit.CanRetry {
		t.Fatal("failed unit must be retryable")
	}
	if unit.CurrentRoundID != "" {
		t.Fatal("failed enum must not project a confirmable round")
	}
}

func TestProcessCollaborationAssessmentChecksumChangedRejectsOldJob(t *testing.T) {
	t.Parallel()
	store := newMemoryCollaborationStore()
	job := sampleCollaborationJob("job-3")
	stale := job.Snapshot
	stale.Checksum = "changed"
	_, err := ProcessCollaborationAssessment(context.Background(), job, CollaborationAssessmentDeps{
		Current:  passedCurrent(stale),
		Store:    store,
		Generate: successGenerator(t),
	})
	if err == nil || !strings.Contains(err.Error(), "COLLABORATION_VERSION_STALE") {
		t.Fatalf("changed checksum must reject old job, got %v", err)
	}
	if store.roundCount() != 0 {
		t.Fatal("stale job must not write a round")
	}
}

func TestProcessCollaborationAssessmentDoesNotDuplicateRoundOnReplay(t *testing.T) {
	t.Parallel()
	store := newMemoryCollaborationStore()
	job := sampleCollaborationJob("job-4")
	job.AttemptMessageID = "attempt-message-fixed"
	deps := CollaborationAssessmentDeps{Current: passedCurrent(job.Snapshot), Store: store, Generate: successGenerator(t)}
	first, err := ProcessCollaborationAssessment(context.Background(), job, deps)
	if err != nil {
		t.Fatalf("first process: %v", err)
	}
	second, err := ProcessCollaborationAssessment(context.Background(), job, deps)
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if store.roundCount() != 1 {
		t.Fatalf("replay created %d rounds, want 1", store.roundCount())
	}
	if first.CurrentRoundID != second.CurrentRoundID {
		t.Fatalf("replay must reuse round %s vs %s", first.CurrentRoundID, second.CurrentRoundID)
	}
}

func TestProcessCollaborationAssessmentNewCycleAfterSourceRecomplete(t *testing.T) {
	t.Parallel()
	store := newMemoryCollaborationStore()
	firstJob := sampleCollaborationJob("job-5a")
	first, err := ProcessCollaborationAssessment(context.Background(), firstJob, CollaborationAssessmentDeps{
		Current: passedCurrent(firstJob.Snapshot), Store: store, Generate: successGenerator(t),
	})
	if err != nil {
		t.Fatalf("first cycle: %v", err)
	}
	secondJob := sampleCollaborationJob("job-5b")
	secondJob.Snapshot.CompletionVersion = "src:v2"
	secondJob.Snapshot.Checksum = "sum-2"
	secondJob.Snapshot.ContentHash = "hash-2"
	second, err := ProcessCollaborationAssessment(context.Background(), secondJob, CollaborationAssessmentDeps{
		Current: passedCurrent(secondJob.Snapshot), Store: store, Generate: successGenerator(t),
	})
	if err != nil {
		t.Fatalf("second cycle: %v", err)
	}
	if first.CycleID == second.CycleID {
		t.Fatal("recomplete must start a new cycle")
	}
	if store.roundCount() != 2 {
		t.Fatalf("rounds=%d, want 2 historical rounds", store.roundCount())
	}
	if second.CurrentRoundID == first.CurrentRoundID {
		t.Fatal("old round must not remain the current projection")
	}
}

func TestShouldEnqueueCollaborationAssessment(t *testing.T) {
	t.Parallel()
	if ShouldEnqueueCollaborationAssessment(QualityPendingActions, true) {
		t.Fatal("pending_actions must not enqueue")
	}
	if ShouldEnqueueCollaborationAssessment(QualityPassed, false) {
		t.Fatal("passed without markdown FINAL must not enqueue")
	}
	if !ShouldEnqueueCollaborationAssessment(QualityPassed, true) {
		t.Fatal("passed + markdown FINAL must enqueue")
	}
}

func sampleCollaborationJob(id string) CollaborationJobInput {
	return CollaborationJobInput{
		JobID:            id,
		RequirementID:    "req-1",
		SourceWorkItemID: "src-1",
		ReviewWorkItemID: "collab-1",
		Snapshot: CollaborationSourceSnapshot{
			ArtifactID: "artifact-1", Checksum: "sum-1", ContentHash: "hash-1",
			CompletionVersion: "src:v1", Format: "md", Title: "PRD", Body: "# 需求",
		},
	}
}

func passedCurrent(snapshot CollaborationSourceSnapshot) func(context.Context, string) (CollaborationCurrentView, error) {
	return func(context.Context, string) (CollaborationCurrentView, error) {
		return CollaborationCurrentView{QualityPassed: true, Snapshot: snapshot}, nil
	}
}

func successGenerator(t *testing.T) func(context.Context, CollaborationExecutionInput) (*CollaborationLimenExecution, error) {
	t.Helper()
	return func(context.Context, CollaborationExecutionInput) (*CollaborationLimenExecution, error) {
		result, err := parseCollaborationAssessmentJSON(validCollaborationJSON())
		if err != nil {
			t.Fatalf("fixture: %v", err)
		}
		return &CollaborationLimenExecution{Result: *result, ThreadID: "thread-1"}, nil
	}
}

type memoryCollaborationStore struct {
	mu     sync.Mutex
	units  map[string]*CollaborationAssessmentUnit
	rounds map[string]*CollaborationAssessmentRound
}

func newMemoryCollaborationStore() *memoryCollaborationStore {
	return &memoryCollaborationStore{
		units:  map[string]*CollaborationAssessmentUnit{},
		rounds: map[string]*CollaborationAssessmentRound{},
	}
}

func (s *memoryCollaborationStore) EnsureUnit(_ context.Context, unit CollaborationAssessmentUnit) (*CollaborationAssessmentUnit, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.units {
		if existing.ReviewWorkItemID == unit.ReviewWorkItemID {
			copied := *existing
			return &copied, nil
		}
	}
	if unit.UnitID == "" {
		unit.UnitID = "unit-" + unit.ReviewWorkItemID
	}
	if unit.Status == "" {
		unit.Status = CollaborationWaitingAI
	}
	stored := unit
	s.units[stored.UnitID] = &stored
	copied := stored
	return &copied, nil
}

func (s *memoryCollaborationStore) StartCycle(_ context.Context, unitID, completionVersion string, snapshot CollaborationSourceSnapshot) (*CollaborationAssessmentUnit, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	unit, ok := s.units[unitID]
	if !ok {
		return nil, errors.New("unit not found")
	}
	if unit.SourceCompletionVersion == completionVersion && unit.Status != CollaborationInvalidated && unit.Status != CollaborationWaitingQualityReview {
		copied := *unit
		return &copied, nil
	}
	unit.SourceCompletionVersion = completionVersion
	unit.CycleID = "cycle-" + completionVersion
	unit.Status = CollaborationWaitingAI
	unit.CurrentRoundID = ""
	unit.SourceArtifact = snapshot
	copied := *unit
	return &copied, nil
}

func (s *memoryCollaborationStore) GetUnit(_ context.Context, unitID string) (*CollaborationAssessmentUnit, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	unit, ok := s.units[unitID]
	if !ok {
		return nil, nil
	}
	copied := *unit
	return &copied, nil
}

func (s *memoryCollaborationStore) GetRoundByAttemptMessageID(_ context.Context, messageID string) (*CollaborationAssessmentRound, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, round := range s.rounds {
		if round.AttemptMessageID == messageID {
			copied := *round
			return &copied, nil
		}
	}
	return nil, nil
}

func (s *memoryCollaborationStore) AppendAttempt(_ context.Context, unitID, cycleID string, attempt CollaborationAttempt) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	unit, ok := s.units[unitID]
	if !ok || unit.CycleID != cycleID {
		return errors.New("cycle stale")
	}
	unit.Attempts = append(unit.Attempts, attempt)
	unit.Status = CollaborationWaitingAI
	return nil
}

func (s *memoryCollaborationStore) CompleteAttempt(_ context.Context, unitID, cycleID, messageID, threadID string, result *CollaborationAIResult, failure *CollaborationAttemptError) (*CollaborationAssessmentUnit, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	unit, ok := s.units[unitID]
	if !ok || unit.CycleID != cycleID {
		return nil, errors.New("cycle stale")
	}
	if failure != nil {
		unit.Status = CollaborationFailed
		unit.Error = failure
		unit.CanRetry = failure.Retryable
		copied := *unit
		return &copied, nil
	}
	round := &CollaborationAssessmentRound{
		RoundID: fmt.Sprintf("round-%d", len(s.rounds)+1), UnitID: unitID, CycleID: cycleID,
		RoundNo: unit.CurrentRoundNo + 1, AttemptMessageID: messageID, ThreadID: threadID,
		AIResult: *result, Source: unit.SourceArtifact,
	}
	s.rounds[round.RoundID] = round
	unit.CurrentRoundID = round.RoundID
	unit.CurrentRoundNo = round.RoundNo
	unit.Status = CollaborationPendingConfirmation
	unit.Error = nil
	unit.CanRetry = false
	copied := *unit
	return &copied, nil
}

func (s *memoryCollaborationStore) GetRound(roundID string) (*CollaborationAssessmentRound, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	round, ok := s.rounds[roundID]
	if !ok {
		return nil, nil
	}
	copied := *round
	return &copied, nil
}

func (s *memoryCollaborationStore) roundCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.rounds)
}
