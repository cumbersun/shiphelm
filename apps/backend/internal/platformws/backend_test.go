/**
 * @file apps/backend/internal/platformws/backend_test.go
 * @module backend/platform-ws
 * @description TDD 验证 heartbeat 接收回执、未确认 dispatch 重发和同会话只领取最早 queued Run。
 * @owner Snow-Web3-BE
 */
package platformws

import (
	"context"
	"regexp"
	"testing"
	"time"

	"gateai_aicp/packages/local-conversation-contract/protocol"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func newPlatformBackendMock(t *testing.T) (*SQLBackend, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
		_ = sqlDB.Close()
	})
	return &SQLBackend{db: db}, mock
}

func TestHeartbeatPersistsAcceptedRunIDs(t *testing.T) {
	backend, mock := newPlatformBackendMock(t)
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta("UPDATE local_gateway_devices SET last_seen_at=$1,updated_at=$2 WHERE id=$3 AND last_boot_id=$4 AND last_connection_id=$5 AND revoked_at IS NULL")).
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), "gateway-1", "boot-1", "connection-1").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE "local_conversation_runs" SET .*accepted_at.*accepted_boot_id.*WHERE .*gateway_id.*status='dispatched'.*id IN`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	err := backend.Heartbeat(context.Background(), "gateway-1", "boot-1", "connection-1", protocol.HeartbeatPayload{AcceptedRunIDs: []string{"run-1"}})
	if err != nil {
		t.Fatal(err)
	}
}

func TestClaimDispatchesResendsUnacceptedBeforeClaimingQueued(t *testing.T) {
	backend, mock := newPlatformBackendMock(t)
	now := time.Now().UTC()
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT \* FROM "local_conversation_runs" WHERE .*gateway_id.*status = 'dispatched'.*accepted_at IS NULL.*ORDER BY dispatched_at ASC, id ASC.*LIMIT .*FOR UPDATE SKIP LOCKED`).
		WithArgs("gateway-1", sqlmock.AnyArg(), 2).
		WillReturnRows(sqlmock.NewRows([]string{"id", "conversation_id", "user_id", "provider", "prompt_snapshot", "dispatch_version", "dispatch_request_id", "state_version", "created_at", "updated_at"}).
			AddRow("run-dispatched", "conversation-1", "user-1", "codex", "hello", 1, "request-existing", 2, now, now))
	mock.ExpectExec(`UPDATE "local_conversation_runs" SET .*next_dispatch_at`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`SELECT \* FROM "local_conversation_runs" WHERE .*status = 'queued'.*id = \(SELECT first_queued.id.*ORDER BY first_queued.created_at ASC, first_queued.id ASC LIMIT 1\).*LIMIT .*FOR UPDATE SKIP LOCKED`).
		WithArgs("gateway-1", "gateway-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectCommit()

	dispatches, err := backend.ClaimDispatches(context.Background(), "gateway-1", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(dispatches) != 1 || dispatches[0].RunID != "run-dispatched" || dispatches[0].RequestID != "request-existing" {
		t.Fatalf("dispatches=%+v", dispatches)
	}
}
