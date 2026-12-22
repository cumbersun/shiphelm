package taskprogress

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestDefaultOperationPreservesExplicitCommentOperation(t *testing.T) {
	t.Parallel()
	if got := defaultOperation(""); got != "NONE" {
		t.Fatalf("empty operation = %q", got)
	}
	if got := defaultOperation("UPDATED"); got != "UPDATED" {
		t.Fatalf("explicit operation = %q", got)
	}
}

func TestEnqueueManualReplayRequiresEnabledTriggerAndKnownWorkItem(t *testing.T) {
	database, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: database, PreferSimpleProtocol: true}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	service := NewService(db, nil)
	service.SetWorkers(NewTriggerWorker(db, &triggerPublisherFake{}, time.Second), nil)
	if err := service.EnqueueManualReplay(context.Background(), "work-1"); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("disabled EnqueueManualReplay() error = %v", err)
	}
	service.EnableTriggers()
	mock.ExpectQuery(`(?s)SELECT p.space_id::text.*FROM work_items wi`).WithArgs("work-1").
		WillReturnRows(sqlmock.NewRows([]string{"workspace_id", "work_item_id", "requirement_id"}))
	if err := service.EnqueueManualReplay(context.Background(), "work-1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing EnqueueManualReplay() error = %v", err)
	}
	mock.ExpectQuery(`(?s)SELECT p.space_id::text.*FROM work_items wi`).WithArgs("work-1").
		WillReturnRows(sqlmock.NewRows([]string{"workspace_id", "work_item_id", "requirement_id"}).AddRow("space-1", "work-1", "req-1"))
	if err := service.EnqueueManualReplay(context.Background(), "work-1"); err != nil {
		t.Fatalf("EnqueueManualReplay() error = %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestTriggerPartitionKeyIncludesWorkspaceAndWorkItem(t *testing.T) {
	t.Parallel()
	if got := triggerPartitionKey("space-1", "work-1"); got != "space-1:work-1" {
		t.Fatalf("partition key = %q", got)
	}
}

func TestHealthyTriggerDoesNotWriteOutbox(t *testing.T) {
	database, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: database, PreferSimpleProtocol: true}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	service := NewService(db, nil)
	service.SetWorkers(NewTriggerWorker(db, &triggerPublisherFake{}, time.Second), nil)
	service.EnableTriggers()
	mock.ExpectQuery(`(?s)SELECT p.space_id::text.*FROM work_items wi`).WithArgs("work-1").
		WillReturnRows(sqlmock.NewRows([]string{"workspace_id", "work_item_id", "requirement_id"}).AddRow("space-1", "work-1", "req-1"))
	if err := service.EnqueueManualReplay(context.Background(), "work-1"); err != nil {
		t.Fatalf("healthy enqueue must not write the compensation table: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestCommentTriggerMarksExistingProjectionAsWaiting(t *testing.T) {
	t.Parallel()
	if !shouldMarkProjectionWaiting(TriggerInput{CommentID: "comment-1", Operation: "CREATED"}) {
		t.Fatal("created comment must mark the current projection as waiting")
	}
	if shouldMarkProjectionWaiting(TriggerInput{CommentID: "comment-1", Operation: "DELETED"}) {
		t.Fatal("deleted comment runs deterministic cleanup and must not wait for AI")
	}
	if shouldMarkProjectionWaiting(TriggerInput{ChangedFields: []string{"STATUS"}, Operation: "NONE"}) {
		t.Fatal("field trigger must not wait for AI")
	}
}

func TestRequirementCommentDeletionIncludesHistoricalTargets(t *testing.T) {
	t.Parallel()

	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery(`(?s)FROM work_items wi.*wi\.work_item_type = 'requirement' AND p\.space_id IS NOT NULL.*UNION.*FROM task_progress_result_history h.*historical_wi\.work_item_type = 'requirement' AND NULLIF`).
		WithArgs("req-1", "req-1").
		WillReturnRows(sqlmock.NewRows([]string{"workspace_id", "work_item_id", "requirement_id"}).
			AddRow("space-1", "work-current", "req-1").
			AddRow("space-1", "work-historical", "req-1"))

	targets, err := NewService(db, nil).resolveTriggerTargets(context.Background(), TriggerInput{
		RequirementID: "req-1", TriggerType: TriggerRequirementCommentChanged, Operation: "DELETED",
	})
	if err != nil {
		t.Fatalf("resolveTriggerTargets() error = %v", err)
	}
	if len(targets) != 2 || targets[0].WorkItemID != "work-current" || targets[1].WorkItemID != "work-historical" {
		t.Fatalf("targets = %#v", targets)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
