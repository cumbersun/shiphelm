package localconversation

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"gateai_aicp/packages/local-conversation-contract/protocol"
	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func integrationEventStore(t *testing.T) *MongoEventStore {
	t.Helper()
	uri := os.Getenv("LOCAL_CONVERSATION_MONGO_TEST_URI")
	if uri == "" {
		t.Skip("dedicated MongoDB required")
	}
	ctx := context.Background()
	client, err := mongo.Connect(ctx, options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	db := client.Database("execution_test_" + randomHex(t, 6))
	t.Cleanup(func() { db.Drop(context.Background()); client.Disconnect(context.Background()) })
	store, err := NewMongoEventStore(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	return store
}
func integrationStorageDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("LOCAL_CONVERSATION_POSTGRES_TEST_DSN")
	if dsn == "" {
		t.Skip("dedicated PostgreSQL required")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	schema := "storage_" + randomHex(t, 6)
	if err := db.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("SET search_path TO " + schema).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Exec("DROP SCHEMA " + schema + " CASCADE"); sqlDB.Close() })
	for _, name := range []string{"add_local_cli_conversation_v1.sql", "add_local_conversation_queue.sql", "add_local_conversation_artifacts.sql", "add_local_execution_reliability.sql"} {
		body, err := os.ReadFile("../../sql/migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(string(body)).Error; err != nil {
			t.Fatal(err)
		}
	}
	return db
}
func TestMongoEventStoreIntegration(t *testing.T) {
	store := integrationEventStore(t)
	ctx := context.Background()
	run := Run{ID: uuid.NewString(), ConversationID: uuid.NewString()}
	events := []protocol.RunEvent{}
	// 100 records > 20 MiB in total: read pages must stop on bytes as well as count.
	for i := 1; i <= 100; i++ {
		events = append(events, protocol.RunEvent{Seq: int64(i), EventType: protocol.EventText, Name: protocol.EventTextDelta, ExecutionBootID: "boot", EmittedAt: protocol.RFC3339Time{Time: time.Now().UTC()}, Data: json.RawMessage(`{"content":"` + strings.Repeat("x", 220000) + `","integer":9007199254740993}`)})
	}
	for _, event := range events {
		if err := store.Append(ctx, run, []protocol.RunEvent{event}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Append(ctx, run, events[:2]); err != nil {
		t.Fatal("idempotent retry", err)
	}
	count, _ := store.collection.CountDocuments(ctx, bson.M{"run_id": run.ID})
	if count != 100 {
		t.Fatal("duplicate records", count)
	}
	conflict := events[0]
	conflict.Data = json.RawMessage(`{"content":"different"}`)
	if err := store.Append(ctx, run, []protocol.RunEvent{conflict}); !errors.Is(err, ErrEventPayloadConflict) {
		t.Fatalf("conflict: %v", err)
	}
	var after int64
	for after < 99 {
		rows, err := store.Read(ctx, run.ID, after, 99, 500)
		if err != nil || len(rows) == 0 {
			t.Fatalf("read %d %v", after, err)
		}
		size := 0
		for _, row := range rows {
			after++
			if row.Seq != after || string(row.Data) != string(events[after-1].Data) {
				t.Fatal("serialization/order loss")
			}
			size += len(row.Data)
		}
		if size > 2<<20 {
			t.Fatal("unbounded response")
		}
	}
	if after != 99 {
		t.Fatal("exposed uncommitted tail", after)
	}
	rows, err := store.Read(ctx, "other", 0, 100, 50)
	if err != nil || len(rows) != 0 {
		t.Fatal("cross-run leak")
	}
}
func TestHybridStorageRecoveryAndHistoryIntegration(t *testing.T) {
	db := integrationStorageDB(t)
	store := integrationEventStore(t)
	repo := NewRepository(db, store).(*sqlRepository)
	ctx := context.Background()
	must := func(query string, args ...any) {
		t.Helper()
		if err := db.Exec(query, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	owner, conv, gateway, task, req := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	must(`INSERT INTO local_gateway_devices(id,user_id,platform,arch,device_token_hash) VALUES(?,?,'darwin','arm64','test')`, gateway, owner)
	must(`INSERT INTO local_conversations(id,user_id,title,work_item_id,requirement_id) VALUES(?,?,'history',?,?)`, conv, owner, task, req)
	seed := func(at time.Time, status string) Run {
		r := Run{ID: uuid.NewString(), ConversationID: conv, UserMessageID: uuid.NewString(), CreatedAt: at}
		must(`INSERT INTO local_conversation_messages(id,conversation_id,role,content,created_at) VALUES(?,?,'user','hello',?)`, r.UserMessageID, conv, at)
		must(`INSERT INTO local_conversation_runs(id,conversation_id,user_id,user_message_id,gateway_id,provider,prompt_snapshot,status,created_at) VALUES(?,?,?,?,?,'codex','hello',?,?)`, r.ID, conv, owner, r.UserMessageID, gateway, status, at)
		must(`UPDATE local_conversation_messages SET run_id=? WHERE id=?`, r.ID, r.UserMessageID)
		return r
	}
	at := time.Now().UTC().Add(-time.Hour).Truncate(time.Microsecond)
	for i := 0; i < 75; i++ {
		seed(at, "completed")
	} // Tied timestamps exercise cursor ID tiebreak.
	page, err := repo.History(ctx, owner, conv, "", 30)
	if err != nil || len(page.Runs) != 30 || !page.HasMore {
		t.Fatalf("initial %d %v", len(page.Runs), err)
	}
	if len(page.Messages) != 30 {
		t.Fatal("paired page missing messages")
	}
	seen := map[string]bool{}
	for {
		for _, r := range page.Runs {
			if seen[r.ID] {
				t.Fatal("duplicate page turn")
			}
			seen[r.ID] = true
		}
		if !page.HasMore {
			break
		}
		page, err = repo.History(ctx, owner, conv, page.OlderCursor, 30)
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(seen) != 75 {
		t.Fatal("missing turns", len(seen))
	}
	if _, err := repo.History(ctx, uuid.NewString(), conv, "", 30); !errors.Is(err, ErrConversationNotFound) {
		t.Fatal("foreign history", err)
	}
	latest, _ := repo.History(ctx, owner, conv, "", 30)
	active := seed(at.Add(time.Minute), "dispatched")
	delta, err := repo.SyncHistory(ctx, owner, conv, latest.LatestCursor, nil)
	if err != nil || len(delta.Runs) != 1 || len(delta.Messages) != 1 {
		t.Fatalf("new delta %v %v", delta, err)
	}
	known := []RunRevision{{ID: active.ID, Version: 1, Seq: 0}}
	empty, err := repo.SyncHistory(ctx, owner, conv, delta.LatestCursor, known)
	if err != nil || len(empty.Runs) != 0 || len(empty.Messages) != 0 {
		t.Fatalf("unchanged sync: %+v %v", empty, err)
	}
	boot := uuid.NewString()
	batch := []protocol.RunEvent{
		{Seq: 1, EventType: protocol.EventLifecycle, Name: protocol.EventRunStarted, ExecutionBootID: boot, EmittedAt: protocol.RFC3339Time{Time: time.Now().UTC()}, Data: json.RawMessage(`{"provider":"codex"}`)},
		{Seq: 2, EventType: protocol.EventLifecycle, Name: protocol.EventRunCompleted, ExecutionBootID: boot, EmittedAt: protocol.RFC3339Time{Time: time.Now().UTC()}, Data: json.RawMessage(`{"exit_code":0,"final_text":"done"}`)},
	}
	// Mongo succeeds, final PG projection fails. No ACK, no visible document tail.
	must(`CREATE FUNCTION fail_result() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'injected projection failure'; END $$`)
	must(`CREATE TRIGGER fail_result BEFORE INSERT ON local_conversation_messages FOR EACH ROW WHEN (NEW.role='assistant') EXECUTE FUNCTION fail_result()`)
	ack, err := repo.PersistEventBatch(ctx, gateway, active.ID, batch)
	if err == nil || ack.PersistedThroughSeq != 0 {
		t.Fatal("partial commit acknowledged")
	}
	count, _ := store.collection.CountDocuments(ctx, bson.M{"run_id": active.ID})
	if count != 2 {
		t.Fatal("expected Mongo tail", count)
	}
	rows, err := repo.ListEvents(ctx, owner, active.ID, 0, 50)
	if err != nil || len(rows) != 0 {
		t.Fatal("uncommitted tail visible")
	}
	must(`DROP TRIGGER fail_result ON local_conversation_messages`)
	for i := 0; i < 2; i++ {
		ack, err = repo.PersistEventBatch(ctx, gateway, active.ID, batch)
		if err != nil || ack.PersistedThroughSeq != 2 {
			t.Fatal("retry failed", ack, err)
		}
	}
	var pgEvents, answers int64
	db.Table("local_conversation_run_events").Count(&pgEvents)
	db.Model(&Message{}).Where("run_id=? AND role='assistant'", active.ID).Count(&answers)
	if pgEvents != 0 || answers != 1 {
		t.Fatal("incorrect persistence", pgEvents, answers)
	}
	summary, summaryErr := repo.GetRunSummary(ctx, owner, active.ID)
	if summaryErr != nil || summary.Status != RunCompleted || summary.FinalText == nil || *summary.FinalText != "done" || summary.PromptSnapshot != "" {
		t.Fatalf("summary: %+v %v", summary, summaryErr)
	}
	changed, err := repo.SyncHistory(ctx, owner, conv, delta.LatestCursor, known)
	if err != nil || len(changed.Runs) != 1 || len(changed.Messages) != 2 || changed.Runs[0].Status != RunCompleted {
		t.Fatalf("terminal delta %+v %v", changed, err)
	}
	rows, err = repo.ListEvents(ctx, uuid.NewString(), active.ID, 0, 50)
	if !errors.Is(err, ErrConversationNotFound) || len(rows) != 0 {
		t.Fatal("foreign event access")
	}
	// Approval/tool events remain original JSON and artifact evidence reads Mongo.
	artifactRun := seed(at.Add(2*time.Minute), "running")
	result := batch[1]
	result.Seq = 2
	tool := batch[0]
	tool.Name = "tool_result.completed"
	tool.EventType = "tool"
	tool.Data = json.RawMessage(`{"tool_name":"fileChange","output":"[{\"path\":\"docs/a.md\",\"kind\":\"add\"}]"}`)
	if _, err := repo.PersistEventBatch(ctx, gateway, artifactRun.ID, []protocol.RunEvent{tool, result}); err != nil {
		t.Fatal(err)
	}
	registry := NewArtifactRegistry(db, store)
	if err := registry.Sync(ctx, owner, task, []ArtifactEvidence{{RunID: artifactRun.ID, Source: "file_change", RawPath: "docs/a.md", Root: "/project", EventSeq: 1}}); err != nil {
		t.Fatal("Mongo artifact evidence", err)
	}
}
