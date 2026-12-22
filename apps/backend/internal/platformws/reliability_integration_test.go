package platformws

import (
	"context"
	"encoding/json"
	"gateai_aicp/apps/backend/internal/gatewaydevice"
	"gateai_aicp/apps/backend/internal/localconversation"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestReconnectAndCapacityPostgreSQL(t *testing.T) {
	dsn := os.Getenv("LOCAL_CONVERSATION_POSTGRES_TEST_DSN")
	if dsn == "" {
		t.Skip("dedicated PostgreSQL required")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	pool.SetMaxOpenConns(1)
	schema := "reliability_" + time.Now().Format("150405000000")
	must := func(q string, args ...any) {
		t.Helper()
		if err := db.Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	must("CREATE SCHEMA " + schema)
	must("SET search_path TO " + schema)
	t.Cleanup(func() { db.Exec("DROP SCHEMA " + schema + " CASCADE"); pool.Close() })
	for _, name := range []string{"add_local_cli_conversation_v1.sql", "add_local_conversation_queue.sql", "add_local_execution_reliability.sql", "add_local_execution_reliability.sql"} {
		body, err := os.ReadFile("../../sql/migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		must(string(body))
	}
	must("ALTER TABLE local_conversations ADD COLUMN IF NOT EXISTS workflow_step_id uuid")
	user, conv, gateway, run, msg, request, boot := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	must("INSERT INTO local_gateway_devices(id,user_id,platform,arch,device_token_hash) VALUES(?,?,'darwin','arm64','test')", gateway, user)
	must("INSERT INTO local_conversations(id,user_id,gateway_id,title) VALUES(?,?,?,'test')", conv, user, gateway)
	must("INSERT INTO local_conversation_messages(id,conversation_id,role,content) VALUES(?,?,'user','hello')", msg, conv)
	must("INSERT INTO local_conversation_runs(id,conversation_id,user_id,user_message_id,gateway_id,provider,prompt_snapshot,status,dispatch_request_id,dispatched_at) VALUES(?,?,?,?,?,'codex','hello','dispatched',?,now())", run, conv, user, msg, gateway, request)
	ctx := context.Background()
	repo := localconversation.NewRepository(db)
	backend := &SQLBackend{db: db, runs: repo}
	if err := backend.Rejected(ctx, gateway, run, request, protocol.RunRejectedPayload{Code: protocol.ErrNoCapacity, Message: "busy", Retryable: true}); err != nil {
		t.Fatal(err)
	}
	var saved localconversation.Run
	db.First(&saved, "id=?", run)
	if saved.Status != localconversation.RunDispatched || saved.FinishedAt != nil {
		t.Fatalf("capacity failed run: %+v", saved)
	}
	rows, err := backend.ClaimDispatches(ctx, gateway, 20)
	if err != nil || len(rows) != 0 {
		t.Fatalf("retry has no backoff: %v %v", rows, err)
	}
	// A stale rejection cannot change the current dispatch or its backoff.
	beforeRetry := saved.DispatchRetryCount
	if err := backend.Rejected(ctx, gateway, run, uuid.NewString(), protocol.RunRejectedPayload{Code: protocol.ErrProviderUnavailable}); err != nil {
		t.Fatal(err)
	}
	saved = localconversation.Run{}
	db.First(&saved, "id=?", run)
	if saved.Status != "dispatched" || saved.DispatchRetryCount != beforeRetry {
		t.Fatal("stale rejection changed run")
	}
	// Retry after process restart preserves the exact dispatch identity/payload.
	original, _ := json.Marshal(dispatchForRun(saved, request))
	must("UPDATE local_conversation_runs SET next_dispatch_at=now()-interval '1 second' WHERE id=?", run)
	backend = &SQLBackend{db: db, runs: repo}
	rows, err = backend.ClaimDispatches(ctx, gateway, 20)
	if err != nil || len(rows) != 1 {
		t.Fatalf("retry missing: %v %v", rows, err)
	}
	replay, _ := json.Marshal(rows[0])
	if string(original) != string(replay) {
		t.Fatal("retry changed immutable dispatch")
	}
	// Backoff stays bounded even after many capacity responses.
	for i := 0; i < 8; i++ {
		if err := backend.Rejected(ctx, gateway, run, request, protocol.RunRejectedPayload{Code: protocol.ErrNoCapacity, Retryable: true}); err != nil {
			t.Fatal(err)
		}
	}
	saved = localconversation.Run{}
	db.First(&saved, "id=?", run)
	delay := time.Until(*saved.NextDispatchAt)
	if delay < 45*time.Second || delay > 61*time.Second {
		t.Fatalf("unbounded retry delay: %v", delay)
	}
	if err := backend.Accepted(ctx, gateway, run, boot, protocol.RunAcceptedPayload{DispatchVersion: 1, AcceptedAt: protocol.RFC3339Time{Time: time.Now().UTC()}}); err != nil {
		t.Fatal(err)
	}
	if err := backend.Rejected(ctx, gateway, run, request, protocol.RunRejectedPayload{Code: protocol.ErrProviderUnavailable}); err != nil {
		t.Fatal(err)
	}
	saved = localconversation.Run{}
	db.First(&saved, "id=?", run)
	if saved.Status != "dispatched" || saved.StatusReasonCode != nil {
		t.Fatal("late rejection replaced accepted run")
	}

	reconcile, err := backend.Hello(ctx, gatewaydevice.Device{ID: gateway}, boot, uuid.NewString(), protocol.HelloPayload{Capabilities: []string{}, ActiveRuns: []protocol.RunPresence{{RunID: run, ExecutionBootID: boot, LocalState: "running"}}})
	if err != nil || len(reconcile) != 1 || reconcile[0].PlatformStatus != "dispatched" {
		t.Fatalf("hello promoted unprojected start: %v %v", reconcile, err)
	}
	started := protocol.RunEvent{Seq: 1, EventType: protocol.EventLifecycle, Name: protocol.EventRunStarted, ExecutionBootID: boot, EmittedAt: protocol.RFC3339Time{Time: time.Now()}, Data: json.RawMessage(`{}`)}
	ack, err := repo.PersistEventBatch(ctx, gateway, run, []protocol.RunEvent{started})
	if err != nil || ack.PersistedThroughSeq != 1 || ack.Status != "running" {
		t.Fatalf("start not persisted: %v %v", ack, err)
	}
	// Repeated started never becomes a new lifecycle transition.
	started.Seq = 2
	if _, err := repo.PersistEventBatch(ctx, gateway, run, []protocol.RunEvent{started}); err == nil {
		t.Fatal("accepted a second start")
	}
	must("UPDATE local_conversation_runs SET status='running_unconfirmed' WHERE id=?", run)
	reconcile, err = backend.Hello(ctx, gatewaydevice.Device{ID: gateway}, boot, uuid.NewString(), protocol.HelloPayload{Capabilities: []string{}, ActiveRuns: []protocol.RunPresence{{RunID: run, ExecutionBootID: boot}}})
	if err != nil || reconcile[0].PlatformStatus != "running" {
		t.Fatal("confirmed running did not recover", err)
	}
	// A new Gateway boot reports the crashed old boot. Repeating the hello or
	// replaying already persisted events must not resurrect or dispatch the run.
	newBoot := uuid.NewString()
	staleHello := protocol.HelloPayload{OrphanedRuns: []protocol.OrphanedRun{{RunID: run, ExecutionBootID: uuid.NewString(), Reason: "orphan_process_group_reaped"}}}
	if _, err := backend.Hello(ctx, gatewaydevice.Device{ID: gateway}, newBoot, uuid.NewString(), staleHello); err != nil {
		t.Fatal(err)
	}
	saved = localconversation.Run{}
	db.First(&saved, "id=?", run)
	if saved.Status != "running" {
		t.Fatal("orphan from another execution boot interrupted the current run")
	}
	orphanHello := protocol.HelloPayload{OrphanedRuns: []protocol.OrphanedRun{{RunID: run, ExecutionBootID: boot, Reason: "orphan_process_group_reaped"}}}
	for i := 0; i < 2; i++ {
		reconciled, err := backend.Hello(ctx, gatewaydevice.Device{ID: gateway}, newBoot, uuid.NewString(), orphanHello)
		if err != nil || len(reconciled) != 1 || reconciled[0].PlatformStatus != "interrupted" {
			t.Fatalf("orphan report was not acknowledged: %+v %v", reconciled, err)
		}
	}
	saved = localconversation.Run{}
	if err := db.First(&saved, "id=?", run).Error; err != nil {
		t.Fatal(err)
	}
	if saved.Status != "interrupted" || saved.FinishedAt == nil {
		t.Fatalf("orphan stayed active: %s", saved.Status)
	}
	var paused bool
	if err := db.Raw("SELECT queue_paused FROM local_conversations WHERE id=?", conv).Scan(&paused).Error; err != nil || !paused {
		t.Fatalf("orphan did not pause queue: %v %v", paused, err)
	}
	started.Seq = 1
	if _, err := repo.PersistEventBatch(ctx, gateway, run, []protocol.RunEvent{started}); err != nil {
		t.Fatal(err)
	}
	saved = localconversation.Run{}
	if err := db.First(&saved, "id=?", run).Error; err != nil || saved.Status != "interrupted" {
		t.Fatalf("outbox replay resurrected run: %s %v", saved.Status, err)
	}
	if rows, err := backend.ClaimDispatches(ctx, gateway, 20); err != nil || len(rows) != 0 {
		t.Fatalf("orphan automatically reexecuted: %v %v", rows, err)
	}

}
