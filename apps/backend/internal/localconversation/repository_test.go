/**
 * @file apps/backend/internal/localconversation/repository_test.go
 * @module backend/local-conversation
 * @description TDD 验证私有权限查询、Message+Run 原子创建和 Run CAS 转换。
 * @owner Snow-Web3-BE
 */
package localconversation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"gateai_aicp/packages/local-conversation-contract/protocol"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func newRepositoryMock(t *testing.T) (Repository, sqlmock.Sqlmock, func()) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	cleanup := func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
		_ = sqlDB.Close()
	}
	return NewRepository(db), mock, cleanup
}

func TestArchiveLocksOwnerAndRejectsQueuedRun(t *testing.T) {
	repository, mock, cleanup := newRepositoryMock(t)
	defer cleanup()
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .*local_conversations.*user_id.*FOR UPDATE`).WithArgs("conversation", "owner", 1).WillReturnRows(sqlmock.NewRows([]string{"id", "user_id"}).AddRow("conversation", "owner"))
	mock.ExpectQuery(`SELECT count\(\*\).*local_conversation_runs`).WithArgs("conversation", RunQueued, RunDispatched, RunRunning, RunRunningUnconfirmed, RunStopping).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectRollback()
	if err := repository.SetConversationArchived(context.Background(), "owner", "conversation", true); !errors.Is(err, ErrConversationHasActiveRun) {
		t.Fatalf("archive queued: %v", err)
	}
}

func TestConversationRejectsMismatchedTaskScope(t *testing.T) {
	repository, mock, cleanup := newRepositoryMock(t)
	defer cleanup()
	mock.ExpectQuery(`SELECT .*FROM work_items.*JOIN requirements`).WithArgs("task").WillReturnRows(sqlmock.NewRows([]string{"requirement_id"}).AddRow("real-requirement"))
	task := "task"
	requirement := "wrong-requirement"
	_, err := repository.CreateConversation(context.Background(), CreateConversationInput{UserID: "owner", RequirementID: &requirement, WorkItemID: &task})
	if err == nil {
		t.Fatal("mismatched requirement accepted")
	}
}

func TestMessageCannotOverrideSettingsDuringActiveRun(t *testing.T) {
	repository, mock, cleanup := newRepositoryMock(t)
	defer cleanup()
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .*local_conversations.*FOR UPDATE`).WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "status", "provider", "gateway_id"}).AddRow("conversation", "owner", "active", "codex", "gateway"))
	mock.ExpectQuery(`SELECT count\(\*\).*local_conversation_runs`).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectRollback()
	model := "other-model"
	_, _, err := repository.CreateMessageRun(context.Background(), CreateMessageRunInput{ConversationID: "conversation", UserID: "owner", Content: "hello", Model: &model})
	if !errors.Is(err, ErrRunActive) {
		t.Fatalf("override: %v", err)
	}
}

func TestSendReportsWhyBoundGatewayIsUnavailable(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		exists, valid, online bool
		want                  string
	}{
		{"revoked", true, false, false, "conversation gateway binding expired"},
		{"missing", false, false, false, "conversation gateway binding expired"},
		{"offline", true, true, false, "conversation gateway offline"},
		{"provider", true, true, true, "conversation provider unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repository, mock, cleanup := newRepositoryMock(t)
			defer cleanup()
			mock.ExpectBegin()
			mock.ExpectQuery(`SELECT .*local_conversations.*FOR UPDATE`).WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "status", "provider", "gateway_id"}).AddRow("conversation", "owner", "active", "codex", "old-device"))
			mock.ExpectQuery(`SELECT count\(\*\) FROM local_gateway_devices`).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
			rows := sqlmock.NewRows([]string{"valid", "online"})
			if tc.exists {
				rows.AddRow(tc.valid, tc.online)
			}
			mock.ExpectQuery(`SELECT revoked_at IS NULL AS valid`).WithArgs(sqlmock.AnyArg(), "old-device", "owner").WillReturnRows(rows)
			mock.ExpectRollback()
			_, _, err := repository.CreateMessageRun(context.Background(), CreateMessageRunInput{ConversationID: "conversation", UserID: "owner", Content: "hello"})
			if err == nil || err.Error() != tc.want {
				t.Fatalf("got %v, want %s", err, tc.want)
			}
		})
	}
}

func TestConversationCreatedBeforeBindingUsesNewOwnedGateway(t *testing.T) {
	repository, mock, cleanup := newRepositoryMock(t)
	defer cleanup()
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .*local_conversations.*FOR UPDATE`).WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "status", "provider"}).AddRow("conversation", "owner", "active", "codex"))
	mock.ExpectQuery(`SELECT id FROM local_gateway_devices WHERE user_id=`).WithArgs("owner").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("new-device"))
	mock.ExpectExec(`UPDATE .*local_conversations.*gateway_id`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`SELECT count\(\*\) FROM local_gateway_devices`).WithArgs("new-device", "owner", sqlmock.AnyArg()).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectExec(`INSERT INTO "local_conversation_messages"`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`INSERT INTO "local_conversation_runs"`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE "local_conversation_messages"`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE "local_conversations"`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	_, run, err := repository.CreateMessageRun(context.Background(), CreateMessageRunInput{ConversationID: "conversation", UserID: "owner", Content: "hello"})
	if err != nil || run.GatewayID == nil || *run.GatewayID != "new-device" {
		t.Fatalf("run=%+v err=%v", run, err)
	}
}

func TestRunHistoryIncludesTerminalResultAndReason(t *testing.T) {
	repository, mock, cleanup := newRepositoryMock(t)
	defer cleanup()
	now := time.Now().UTC()
	mock.ExpectQuery(`SELECT r\.\* FROM local_conversation_runs r`).WithArgs("run", "owner", 1).WillReturnRows(sqlmock.NewRows([]string{"id", "status", "final_text", "status_reason_code", "status_reason_message", "started_at", "finished_at"}).AddRow("run", "failed", "partial", "provider_error", "CLI failed", now, now))
	run, err := repository.GetRun(context.Background(), "owner", "run")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(run)
	for _, field := range []string{`"final_text":"partial"`, `"status_reason_code":"provider_error"`, `"status_reason_message":"CLI failed"`, `"started_at":`, `"finished_at":`} {
		if !strings.Contains(string(body), field) {
			t.Errorf("missing %s: %s", field, body)
		}
	}
}

func TestPersistEventBatchCommitsBeforeReturningACK(t *testing.T) {
	repository, mock, cleanup := newRepositoryMock(t)
	defer cleanup()

	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .* FROM "local_conversation_runs" WHERE id = .*gateway_id = .*FOR UPDATE`).
		WithArgs("run-1", "gateway-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "conversation_id", "gateway_id", "status", "accepted_boot_id", "state_version", "persisted_through_seq"}).
			AddRow("run-1", "conversation-1", "gateway-1", string(RunDispatched), nil, 1, 0))
	mock.ExpectExec(`INSERT INTO "local_conversation_run_events"`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE "local_conversation_runs" SET`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE "local_conversations" SET`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	ack, err := repository.PersistEventBatch(context.Background(), "gateway-1", "run-1", []protocol.RunEvent{{
		Seq: 1, EventType: protocol.EventLifecycle, Name: protocol.EventRunStarted,
		ExecutionBootID: "boot-1", EmittedAt: protocol.RFC3339Time{Time: time.Now().UTC()}, Data: json.RawMessage(`{"provider":"codex"}`),
	}})
	if err != nil {
		t.Fatal(err)
	}
	if ack.PersistedThroughSeq != 1 || ack.Status != RunRunning {
		t.Fatalf("unexpected ack: %+v", ack)
	}
}

func TestDeleteExpiredEventsKeepsNonTerminalRuns(t *testing.T) {
	repository, mock, cleanup := newRepositoryMock(t)
	defer cleanup()
	cutoff := time.Now().UTC()
	mock.ExpectExec(`WITH expired AS .*JOIN local_conversation_runs.*status IN.*DELETE FROM local_conversation_run_events`).
		WithArgs(cutoff, 500).
		WillReturnResult(sqlmock.NewResult(0, 17))

	deleted, err := repository.DeleteExpiredEvents(context.Background(), cutoff, 500)
	if err != nil {
		t.Fatal(err)
	}
	if deleted != 17 {
		t.Fatalf("deleted = %d, want 17", deleted)
	}
}

func TestGetConversationAlwaysScopesByUser(t *testing.T) {
	repository, mock, cleanup := newRepositoryMock(t)
	defer cleanup()

	rows := sqlmock.NewRows([]string{"id", "user_id", "title", "status", "state_version"}).
		AddRow("conversation-1", "user-1", "title", "active", 1)
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT * FROM "local_conversations" WHERE id = $1 AND user_id = $2 LIMIT $3`)).
		WithArgs("conversation-1", "user-1", 1).
		WillReturnRows(rows)

	conversation, err := repository.GetConversation(context.Background(), "user-1", "conversation-1")
	if err != nil {
		t.Fatal(err)
	}
	if conversation.UserID != "user-1" {
		t.Fatalf("unexpected conversation: %+v", conversation)
	}
}

func TestCreateMessageRunRollsBackAtomically(t *testing.T) {
	repository, mock, cleanup := newRepositoryMock(t)
	defer cleanup()

	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .* FROM "local_conversations".*FOR UPDATE`).
		WithArgs("conversation-1", "user-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "title", "provider", "gateway_id", "status", "state_version"}).
			AddRow("conversation-1", "user-1", "title", "codex", "gateway-1", "active", 1))
	mock.ExpectQuery(`SELECT .* FROM "local_conversation_messages" WHERE conversation_id = .*client_request_id = .*role = .*LIMIT`).
		WithArgs("conversation-1", "11111111-1111-1111-1111-111111111111", "user", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectQuery(`SELECT count\(\*\) FROM local_gateway_devices`).
		WithArgs("gateway-1", "user-1", sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectExec(`INSERT INTO "local_conversation_messages"`).WillReturnError(errors.New("write failed"))
	mock.ExpectRollback()

	_, _, err := repository.CreateMessageRun(context.Background(), CreateMessageRunInput{
		ConversationID:  "conversation-1",
		UserID:          "user-1",
		ClientRequestID: "11111111-1111-1111-1111-111111111111",
		Content:         "hello",
		Provider:        "codex",
	})
	if err == nil {
		t.Fatal("expected atomic transaction error")
	}
}

func TestCreateMessageRunReturnsOriginalOnIdempotentRetry(t *testing.T) {
	repository, mock, cleanup := newRepositoryMock(t)
	defer cleanup()

	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .* FROM "local_conversations".*FOR UPDATE`).
		WithArgs("conversation-1", "user-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "title", "provider", "status", "state_version"}).
			AddRow("conversation-1", "user-1", "title", "codex", "active", 1))
	mock.ExpectQuery(`SELECT .* FROM "local_conversation_messages" WHERE conversation_id = .*client_request_id = .*role = .*LIMIT`).
		WithArgs("conversation-1", "11111111-1111-1111-1111-111111111111", "user", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "conversation_id", "run_id", "role", "content", "client_request_id"}).
			AddRow("message-1", "conversation-1", "run-1", "user", "hello", "11111111-1111-1111-1111-111111111111"))
	mock.ExpectQuery(`SELECT .* FROM "local_conversation_runs" WHERE id = .*LIMIT`).
		WithArgs("run-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "conversation_id", "user_id", "user_message_id", "provider", "prompt_snapshot", "status", "state_version", "persisted_through_seq"}).
			AddRow("run-1", "conversation-1", "user-1", "message-1", "codex", "hello", "queued", 1, 0))
	mock.ExpectCommit()

	message, run, err := repository.CreateMessageRun(context.Background(), CreateMessageRunInput{
		ConversationID: "conversation-1", UserID: "user-1",
		ClientRequestID: "11111111-1111-1111-1111-111111111111", Content: "hello", Provider: "codex",
	})
	if err != nil {
		t.Fatal(err)
	}
	if message.ID != "message-1" || run.ID != "run-1" {
		t.Fatalf("unexpected idempotent result: %+v %+v", message, run)
	}
}

func TestCreateMessageRunInheritsWorkspace(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		saved, requested, want *string
	}{
		{"inherit", ptrWorkspace("wsref_saved"), nil, ptrWorkspace("wsref_saved")},
		{"override", ptrWorkspace("wsref_saved"), ptrWorkspace("wsref_other"), ptrWorkspace("wsref_other")},
		{"default", nil, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repository, mock, cleanup := newRepositoryMock(t)
			defer cleanup()
			mock.ExpectBegin()
			mock.ExpectQuery(`SELECT .* FROM "local_conversations".*FOR UPDATE`).WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "provider", "gateway_id", "status", "workspace_ref", "last_model"}).AddRow("c", "u", "codex", "g", "active", tc.saved, "chosen-model"))
			if tc.requested != nil {
				mock.ExpectQuery(`SELECT count\(\*\).*local_conversation_runs`).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
			}
			mock.ExpectQuery(`SELECT count\(\*\) FROM local_gateway_devices`).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
			mock.ExpectExec(`INSERT INTO "local_conversation_messages"`).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec(`INSERT INTO "local_conversation_runs"`).WithArgs(sqlmock.AnyArg(), "c", "u", sqlmock.AnyArg(), "g", "codex", "chosen-model", nil, tc.want, "{}", "[]", "[]", "[]", "hello", sqlmock.AnyArg(), sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec(`UPDATE "local_conversation_messages"`).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec(`UPDATE "local_conversations"`).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectCommit()
			_, run, err := repository.CreateMessageRun(context.Background(), CreateMessageRunInput{ConversationID: "c", UserID: "u", Content: "hello", WorkspaceRef: tc.requested})
			if err != nil {
				t.Fatal(err)
			}
			if (run.WorkspaceRef == nil) != (tc.want == nil) || (tc.want != nil && *run.WorkspaceRef != *tc.want) {
				t.Fatalf("workspace=%v want=%v", run.WorkspaceRef, tc.want)
			}
		})
	}
}

func ptrWorkspace(value string) *string { return &value }

func TestTransitionRunUsesStateVersionCAS(t *testing.T) {
	repository, mock, cleanup := newRepositoryMock(t)
	defer cleanup()

	mock.ExpectBegin()
	mock.ExpectExec(`UPDATE "local_conversation_runs" SET .*state_version.* WHERE id = .*status = .*state_version =`).
		WithArgs(sqlmock.AnyArg(), RunDispatched, sqlmock.AnyArg(), "run-1", RunQueued, int64(4)).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	if err := repository.TransitionRun(context.Background(), "run-1", RunQueued, RunDispatched, 4, TransitionMetadata{}); err != nil {
		t.Fatal(err)
	}
}

func TestSendDoesNotRequireProviderReadiness(t *testing.T) {
	repository, mock, cleanup := newRepositoryMock(t)
	defer cleanup()
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .*local_conversations.*FOR UPDATE`).WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "status", "provider"}).AddRow("conversation", "owner", "active", "codex"))
	mock.ExpectQuery(`SELECT id FROM local_gateway_devices WHERE user_id=`).WithArgs("owner").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("new-device"))
	mock.ExpectExec(`UPDATE .*local_conversations.*gateway_id`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT count(*) FROM local_gateway_devices WHERE id=$1 AND user_id=$2 AND revoked_at IS NULL AND last_seen_at>$3 AND capabilities @> '["conversation_ws_v1"]'::jsonb`)+`$`).WithArgs("new-device", "owner", sqlmock.AnyArg()).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectExec(`INSERT INTO "local_conversation_messages"`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`INSERT INTO "local_conversation_runs"`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE "local_conversation_messages"`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE "local_conversations"`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	_, run, err := repository.CreateMessageRun(context.Background(), CreateMessageRunInput{ConversationID: "conversation", UserID: "owner", Content: "hello"})
	if err != nil || run.GatewayID == nil || *run.GatewayID != "new-device" {
		t.Fatalf("run=%+v err=%v", run, err)
	}
}

func TestSendIntoPausedEmptyQueueResumesButPreservesPendingQueue(t *testing.T) {
	for _, pending := range []int{0, 1} {
		t.Run(fmt.Sprint(pending), func(t *testing.T) {
			repo, mock, cleanup := newRepositoryMock(t)
			defer cleanup()
			mock.ExpectBegin()
			mock.ExpectQuery(`SELECT .*local_conversations.*FOR UPDATE`).WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "status", "provider", "gateway_id", "queue_paused"}).AddRow("c", "u", "active", "claude", "g", true))
			mock.ExpectQuery(`SELECT count\(\*\) FROM local_gateway_devices`).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
			mock.ExpectQuery(`SELECT count\(\*\).*local_conversation_runs`).WithArgs("c", RunQueued, RunDispatched, RunRunning, RunRunningUnconfirmed, RunStopping).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(pending))
			if pending == 0 {
				mock.ExpectExec(`UPDATE .*local_conversations.*queue_paused`).WillReturnResult(sqlmock.NewResult(0, 1))
			}
			mock.ExpectExec(`INSERT INTO "local_conversation_messages"`).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec(`INSERT INTO "local_conversation_runs"`).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec(`UPDATE "local_conversation_messages"`).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec(`UPDATE "local_conversations"`).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectCommit()
			_, run, err := repo.CreateMessageRun(context.Background(), CreateMessageRunInput{ConversationID: "c", UserID: "u", Content: "retry"})
			if err != nil || run.Status != RunQueued {
				t.Fatalf("run=%+v err=%v", run, err)
			}
		})
	}
}
