package logic

import (
	"context"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/taskprogress"
	"github.com/DATA-DOG/go-sqlmock"
)

func TestEnsureRequirementInfoReviewDoesNotQueueInitialTaskProgressCalculation(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()

	progress := taskprogress.NewService(logic.svcCtx.DefaultDB, nil)
	progress.EnableTriggers()
	progress.SetWorkers(taskprogress.NewTriggerWorker(logic.svcCtx.DefaultDB, &autoCreateTaskProgressPublisher{}, time.Second), nil)
	logic.svcCtx.TaskProgress = progress

	mock.ExpectQuery(`(?is)SELECT EXISTS.*workflow_node`).WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
	mock.ExpectQuery(`(?is)SELECT id FROM requirement_nodes`).
		WithArgs("req-1", review.InfoNodeCode).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("node-info"))
	mock.ExpectExec(`(?is)INSERT INTO work_items \([^)]*created_by, updated_by\s*\)\s*SELECT`).
		WillReturnResult(sqlmock.NewResult(0, 1))

	err := logic.lifecycle.ensureRequirementReviewWorkItemsInTx("req-1", "creator-1", &repo.RequirementTemplate{
		RequirementTemplateSummary: repo.RequirementTemplateSummary{IsDefault: true},
	})
	if err != nil {
		t.Fatalf("ensureRequirementReviewWorkItemsInTx: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("information review should be created without a TaskProgress trigger: %v", err)
	}
}

func TestHasIncompleteRequirementCompletionReview(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	mock.ExpectQuery(`(?is)select count\(\*\).*from work_items.*blocksNextNode`).
		WithArgs("req-1", review.TypeRequirementQuality).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	blocked, err := hasIncompleteRequirementCompletionReview(context.Background(), logic.svcCtx, "req-1")
	if err != nil {
		t.Fatal(err)
	}
	if !blocked {
		t.Fatal("expected unfinished review to block requirement completion")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestReviewConfirmationFinalizerCompletesRequirementAfterAllRealNodes(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	confirmedAt := time.Date(2026, 8, 13, 10, 0, 0, 0, time.UTC)
	actorUUID := "11111111-1111-4111-8111-111111111111"
	extra := `{"lifecycle":{"enabledRoleKeys":["PD"],"members":[],"cards":{}}}`
	mock.ExpectQuery(`(?is)select status, extra::text as extra.*from requirements.*for update`).
		WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"status", "extra"}).AddRow("ACTIVE", extra))
	mock.ExpectQuery(`(?is)select rn.status, r.role_key.*from requirement_nodes`).
		WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"status", "role_key"}).AddRow("completed", "PD"))
	mock.ExpectQuery(`(?is)select count\(\*\).*from work_items.*reviewType`).
		WithArgs("req-1", review.TypeRequirementQuality).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectExec(`(?is)update requirements.*set status = 'DONE'`).
		WithArgs(confirmedAt, confirmedAt, actorUUID, "req-1").WillReturnResult(sqlmock.NewResult(0, 1))
	reviewLogic := &RequirementReviewLogic{ctx: context.Background(), svcCtx: logic.svcCtx}
	if err := reviewLogic.finalizeRequirementAfterReviewInTx(context.Background(), logic.svcCtx.DefaultDB, "req-1", confirmedAt, actorUUID); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestReviewConfirmationFinalizerWaitsForQualityReview(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	confirmedAt := time.Date(2026, 8, 13, 10, 0, 0, 0, time.UTC)
	extra := `{"lifecycle":{"enabledRoleKeys":["PD"],"members":[],"cards":{}}}`
	mock.ExpectQuery(`(?is)select status, extra::text as extra.*from requirements.*for update`).
		WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"status", "extra"}).AddRow("ACTIVE", extra))
	mock.ExpectQuery(`(?is)select rn.status, r.role_key.*from requirement_nodes`).
		WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"status", "role_key"}).AddRow("completed", "PD"))
	mock.ExpectQuery(`(?is)select count\(\*\).*from work_items.*reviewType`).
		WithArgs("req-1", review.TypeRequirementQuality).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))

	reviewLogic := &RequirementReviewLogic{ctx: context.Background(), svcCtx: logic.svcCtx}
	if err := reviewLogic.finalizeRequirementAfterReviewInTx(context.Background(), logic.svcCtx.DefaultDB, "req-1", confirmedAt, "actor-1"); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestReplaceRequirementReviewFollowersOnlyReplacesWatchers(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	now := time.Date(2026, 8, 14, 12, 0, 0, 0, time.UTC)
	mock.ExpectExec(`(?is)update requirement_participants.*upper\(member_type\) = 'WATCHER'`).
		WithArgs(now, now, "actor-1", "req-1").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`(?is)select role_id from.*requirement_participants.*user_roles`).
		WithArgs("req-1", "user-1", "user-1").
		WillReturnRows(sqlmock.NewRows([]string{"role_id"}).AddRow("role-1"))
	mock.ExpectQuery(`(?is)select id::text.*from requirement_participants.*upper\(member_type\) = 'WATCHER'`).
		WithArgs("req-1", "user-1").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("watcher-1"))
	mock.ExpectExec(`(?is)update requirement_participants.*set role_id = .*member_type = 'WATCHER'.*where id =`).
		WithArgs("role-1", 1, now, now, "actor-1", "watcher-1").
		WillReturnResult(sqlmock.NewResult(0, 1))

	if err := replaceRequirementReviewFollowers(context.Background(), logic.svcCtx.DefaultDB, "req-1", []string{"user-1"}, now, "actor-1"); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
