package repo

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestAbeeTodoRepositoryEnqueuesOneFrozenSourceItem(t *testing.T) {
	db, mock, closeDB := newAbeeDailySendIntentTestDB(t)
	defer closeDB()
	store := NewAbeeTodoRepository(db)
	item := AbeeTodoItem{
		Environment: "test", AppID: "cli_1", ChatID: "oc_one",
		SourceMessageID: "om_one", SourceItemKey: "stable-a", SourceVersion: "v1",
		MembershipGeneration: 1,
		RunKind:              "debug", DebugRunID: "req6493-one", Summary: "核对接口",
		AssigneeOpenID: "ou_owner", DueDate: "2026-10-20",
		RecognizedAt: time.Date(2026, 10, 19, 10, 0, 0, 0, time.UTC),
		CreateAfter:  time.Date(2026, 10, 19, 10, 7, 0, 0, time.UTC),
	}
	mock.ExpectQuery(`(?s)WITH source_scope AS .*INSERT INTO lark_abee_group_todo_sources.*INSERT INTO lark_abee_group_todos.*ON CONFLICT.*DO NOTHING.*RETURNING id`).
		WithArgs(item.Environment, item.AppID, item.ChatID, item.SourceMessageID,
			item.Environment, item.AppID, item.ChatID, item.SourceMessageID, item.SourceItemKey,
			item.SourceVersion, item.MembershipGeneration, item.RunKind, item.DebugRunID, item.Summary, item.Description,
			item.AssigneeOpenID, item.AssigneeOpenIDs, item.DueDate, item.DueAt, item.ObjectType, item.ObjectID, item.ObjectReference, item.ObjectVerifiedAt, item.RecognizedAt.UTC(), item.CreateAfter.UTC()).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("00000000-0000-4000-8000-000000000001"))
	created, err := store.Enqueue(context.Background(), item)
	if err != nil || !created {
		t.Fatalf("enqueue created=%v err=%v", created, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeTodoRepositoryRejectsBadScopeBeforeDatabase(t *testing.T) {
	db, mock, closeDB := newAbeeDailySendIntentTestDB(t)
	defer closeDB()
	store := NewAbeeTodoRepository(db)
	if _, err := store.Enqueue(context.Background(), AbeeTodoItem{Environment: "prod", RunKind: "debug", DebugRunID: "test"}); err == nil {
		t.Fatal("accepted debug row outside test")
	}
	if validAbeeTodoScope(AbeeTodoItem{Environment: "test", AppID: "cli_1", ChatID: "oc_one", SourceMessageID: "om_1", SourceItemKey: "key", SourceVersion: "v1", RunKind: "daily", Summary: "核对", AssigneeOpenID: "ou_1", DueDate: "2026-10-20", RecognizedAt: time.Now(), CreateAfter: time.Now()}) {
		t.Fatal("accepted queued TODO without frozen membership generation")
	}
	if _, err := store.ClaimDue(context.Background(), "prod", "", 1, 60); err == nil {
		t.Fatal("accepted claim without app scope")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeTodoRepositoryClaimExcludesUnknownAndCancelled(t *testing.T) {
	db, mock, closeDB := newAbeeDailySendIntentTestDB(t)
	defer closeDB()
	store := NewAbeeTodoRepository(db)
	mock.ExpectQuery(`(?s)WITH candidates AS .*status = 'PENDING'.*FOR UPDATE SKIP LOCKED.*UPDATE lark_abee_group_todos.*status = 'PRECHECKING'.*RETURNING`).
		WithArgs("test", "cli_1", "debug", "req6493-one", 5, 120).
		WillReturnRows(sqlmock.NewRows([]string{"id", "environment", "app_id", "chat_id", "source_message_id", "source_item_key", "source_version", "run_kind", "debug_run_id", "summary", "description", "assignee_open_id", "due_date", "recognized_at", "create_after", "create_token", "status", "revision", "attempt_count"}))
	items, err := store.ClaimDue(context.Background(), "test", "cli_1", 5, 120, "req6493-one")
	if err != nil || len(items) != 0 {
		t.Fatalf("claim items=%+v err=%v", items, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeTodoRepositoryLifecycleUsesRevisionFence(t *testing.T) {
	db, mock, closeDB := newAbeeDailySendIntentTestDB(t)
	defer closeDB()
	store := NewAbeeTodoRepository(db)
	id := "00000000-0000-4000-8000-000000000001"
	mock.ExpectQuery(`(?s)UPDATE lark_abee_group_todos.*status = .*revision = revision \+ 1.*WHERE id = .*revision = .*RETURNING revision`).
		WithArgs("CANCEL_PENDING", "guid-late", nil, nil, true, false, id, "test", "cli_1", int64(2)).
		WillReturnRows(sqlmock.NewRows([]string{"revision"}).AddRow(3))
	updated, err := store.UpdateLifecycle(context.Background(), id, "test", "cli_1", 2,
		AbeeTodoLifecycleUpdate{Status: "CANCEL_PENDING", TaskGUID: "guid-late", RequestCancel: true})
	if err != nil || !updated {
		t.Fatalf("CAS updated=%v err=%v", updated, err)
	}
	mock.ExpectQuery(`(?s)UPDATE lark_abee_group_todos.*status = .*revision = revision \+ 1.*WHERE id = .*revision = .*RETURNING revision`).
		WithArgs("CREATED", "guid-late", nil, nil, false, false, id, "test", "cli_1", int64(2)).
		WillReturnRows(sqlmock.NewRows([]string{"revision"}))
	updated, err = store.UpdateLifecycle(context.Background(), id, "test", "cli_1", 2,
		AbeeTodoLifecycleUpdate{Status: "CREATED", TaskGUID: "guid-late"})
	if err != nil || updated {
		t.Fatalf("stale writer changed cancelled state: updated=%v err=%v", updated, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeTodoRepositoryExpiredCreateBecomesUnknownWithoutRetry(t *testing.T) {
	db, mock, closeDB := newAbeeDailySendIntentTestDB(t)
	defer closeDB()
	store := NewAbeeTodoRepository(db)
	mock.ExpectExec(`(?s)UPDATE lark_abee_group_todos.*status = 'CREATE_UNKNOWN'.*WHERE environment = .*status = 'CREATING'.*locked_until <= now\(\)`).
		WithArgs("test", "cli_1").WillReturnResult(sqlmock.NewResult(0, 1))
	count, err := store.MarkExpiredCreatesUnknown(context.Background(), "test", "cli_1")
	if err != nil || count != 1 {
		t.Fatalf("unknown count=%d err=%v", count, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAbeeTodoRepositoryLoadsScopedStateForTransition(t *testing.T) {
	db, mock, closeDB := newAbeeDailySendIntentTestDB(t)
	defer closeDB()
	store := NewAbeeTodoRepository(db)
	id := "00000000-0000-4000-8000-000000000001"
	mock.ExpectQuery(`(?s)SELECT .*FROM lark_abee_group_todos.*WHERE id = .*environment = .*app_id =`).
		WithArgs(id, "test", "cli_1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "status", "task_guid", "revision", "completed_at"}).
			AddRow(id, "CREATING", "", 2, nil))
	item, found, err := store.Load(context.Background(), id, "test", "cli_1")
	if err != nil || !found || item.Status != "CREATING" || item.Revision != 2 {
		t.Fatalf("load item=%+v found=%v err=%v", item, found, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
