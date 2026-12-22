package review

import (
	"context"
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type recoverableInformationExecutor struct {
	threadID   string
	traceID    string
	messageID  string
	gateUserID string
	workItemID string
	result     *LimenExecution
	err        error
}

func (f *recoverableInformationExecutor) Execute(context.Context, ReviewSourceSnapshot, string, string, string, string) (*LimenExecution, error) {
	panic("fresh AI execution must not run while recovering an existing result")
}

func (f *recoverableInformationExecutor) RecoverInformation(_ context.Context, threadID, traceID, messageID, gateUserID, workItemID string) (*LimenExecution, error) {
	f.threadID, f.traceID, f.messageID, f.gateUserID, f.workItemID = threadID, traceID, messageID, gateUserID, workItemID
	return f.result, f.err
}

func TestNewFinalizationContextSurvivesExecutionCancellationAndKeepsValues(t *testing.T) {
	type contextKey string
	parent, cancelParent := context.WithCancel(context.WithValue(context.Background(), contextKey("trace"), "trace-1"))
	cancelParent()

	ctx, cancel := NewFinalizationContext(parent)
	defer cancel()
	if ctx.Err() != nil {
		t.Fatalf("finalization context inherited cancellation: %v", ctx.Err())
	}
	if got := ctx.Value(contextKey("trace")); got != "trace-1" {
		t.Fatalf("trace value = %v, want trace-1", got)
	}
	deadline, ok := ctx.Deadline()
	if !ok || time.Until(deadline) <= 0 || time.Until(deadline) > 10*time.Second {
		t.Fatalf("finalization deadline = %v, want a bounded live context", deadline)
	}
}

func TestRecoverPreviousAttemptUsesOriginalTriggerUser(t *testing.T) {
	previousUser := "original-user"
	executor := &recoverableInformationExecutor{result: &LimenExecution{ThreadID: "previous-thread"}}
	service := &Service{client: executor}
	round := &AIReviewRound{
		RoundID: "round-1", WorkItemID: "work-1",
		Attempts: []ReviewAttempt{
			{AttemptNo: 1, Status: AttemptFailed, ThreadID: "previous-thread", TraceID: "previous-trace", MessageID: "previous-message", TriggeredBy: ReviewAttemptActor{UserID: &previousUser}},
			{AttemptNo: 2, Status: AttemptRunning, MessageID: "current-message"},
		},
	}

	result, err := service.recoverPreviousAttempt(context.Background(), round)
	if err != nil || result == nil {
		t.Fatalf("recoverPreviousAttempt() result=%+v err=%v", result, err)
	}
	if executor.threadID != "previous-thread" || executor.traceID != "previous-trace" || executor.messageID != "previous-message" || executor.gateUserID != previousUser || executor.workItemID != "work-1" {
		t.Fatalf("unexpected recovery request: %+v", executor)
	}
}

func TestRecoverPreviousAttemptFailureStartsFreshAIReview(t *testing.T) {
	previousUser := "original-user"
	executor := &recoverableInformationExecutor{err: errors.New("download failed")}
	service := &Service{client: executor}
	round := &AIReviewRound{
		RoundID: "round-1", WorkItemID: "work-1",
		Attempts: []ReviewAttempt{
			{AttemptNo: 1, Status: AttemptFailed, ThreadID: "previous-thread", TraceID: "previous-trace", MessageID: "previous-message", TriggeredBy: ReviewAttemptActor{UserID: &previousUser}},
			{AttemptNo: 2, Status: AttemptRunning, MessageID: "current-message"},
		},
	}

	result, err := service.recoverPreviousAttempt(context.Background(), round)
	if err != nil || result != nil {
		t.Fatalf("recoverPreviousAttempt() result=%+v err=%v, want nil result and nil error", result, err)
	}
}

func TestCanConfirmInformationRoundAllowsExplicitManualFallback(t *testing.T) {
	tests := []struct {
		name  string
		round *AIReviewRound
		want  bool
	}{
		{
			name:  "successful AI attempt",
			round: &AIReviewRound{Status: RoundPendingConfirm, Attempts: []ReviewAttempt{{Status: AttemptSucceeded}}},
			want:  true,
		},
		{
			name:  "failed AI attempt with manual fallback",
			round: &AIReviewRound{Status: RoundPendingConfirm, ManualFallback: true, Attempts: []ReviewAttempt{{Status: AttemptFailed}}},
			want:  true,
		},
		{
			name:  "failed AI attempt without manual fallback",
			round: &AIReviewRound{Status: RoundPendingConfirm, Attempts: []ReviewAttempt{{Status: AttemptFailed}}},
			want:  false,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := canConfirmInformationRound(test.round); got != test.want {
				t.Fatalf("canConfirmInformationRound() = %t, want %t", got, test.want)
			}
		})
	}
}

func TestNormalizeLegacyInformationFailureForManualConfirmation(t *testing.T) {
	legacy := &AIReviewRound{
		Status:   RoundWaitingAI,
		Attempts: []ReviewAttempt{{AttemptNo: 1, Status: AttemptFailed, Error: &ReviewAttemptError{Retryable: true}}},
	}
	if !normalizeLegacyInformationFailure(legacy) {
		t.Fatal("legacy failed round was not normalized")
	}
	if legacy.Status != RoundPendingConfirm || !legacy.ManualFallback {
		t.Fatalf("legacy round = %+v, want pending confirmation manual fallback", legacy)
	}
	if legacy.Attempts[0].Error.Retryable {
		t.Fatal("legacy failure remained retryable")
	}

	for _, round := range []*AIReviewRound{
		{Status: RoundWaitingAI, Attempts: []ReviewAttempt{{AttemptNo: 1, Status: AttemptRunning}}},
		{Status: RoundPendingConfirm, Attempts: []ReviewAttempt{{AttemptNo: 1, Status: AttemptFailed}}},
		{Status: RoundWaitingAI, ManualFallback: true, Attempts: []ReviewAttempt{{AttemptNo: 1, Status: AttemptFailed}}},
	} {
		if normalizeLegacyInformationFailure(round) {
			t.Fatalf("non-legacy round was normalized: %+v", round)
		}
	}
}

func TestGetCurrentPlaceholderDoesNotRequireMongo(t *testing.T) {
	tests := []struct {
		name             string
		reviewType       string
		taskStatus       string
		autoPassed       bool
		wantReviewStatus string
	}{
		{name: "quality review", reviewType: TypeRequirementQuality, taskStatus: "pending", wantReviewStatus: InstancePending},
		{name: "information not started", reviewType: TypeRequirementInfo, taskStatus: "pending", wantReviewStatus: InstancePending},
		{name: "AI disabled auto pass", reviewType: TypeRequirementInfo, taskStatus: "completed", autoPassed: true, wantReviewStatus: InstanceCompleted},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
			if err != nil {
				t.Fatal(err)
			}
			defer sqlDB.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			mock.ExpectQuery(regexp.QuoteMeta("FROM work_items wi")).WithArgs("work-1").WillReturnRows(
				sqlmock.NewRows([]string{"id", "requirement_id", "requirement_node_id", "status", "review_type", "node_code", "completed_at", "requirement_status", "auto_passed"}).
					AddRow("work-1", "req-1", "node-1", test.taskStatus, test.reviewType, "start_1", time.Now().UTC(), "ACTIVE", test.autoPassed),
			)
			service := NewService(db, nil, nil, time.Minute)
			got, err := service.GetCurrent(context.Background(), "work-1", true, true)
			if err != nil {
				t.Fatal(err)
			}
			if got.ReviewStatus != test.wantReviewStatus || got.AIStatus != "" || got.Permissions["canRetry"] || got.Permissions["canConfirm"] {
				t.Fatalf("current=%+v", got)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestValidateConfirmPreconditionsDoesNotRequireWorkflowNodeState(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}

	mock.ExpectQuery(regexp.QuoteMeta("SELECT id::text AS id, status FROM requirements WHERE id = $1 AND deleted_at IS NULL")).WithArgs("req-1").WillReturnRows(
		sqlmock.NewRows([]string{"id", "status"}).AddRow("req-1", "ACTIVE"),
	)
	service := NewService(db, nil, nil, time.Minute)
	err = service.validateConfirmPreconditions(context.Background(), db, &workItemRecord{
		RequirementID: "req-1",
		NodeID:        "info-review-node",
	}, false)
	if err != nil {
		t.Fatalf("validateConfirmPreconditions() error = %v, want nil without checking workflow node state", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
