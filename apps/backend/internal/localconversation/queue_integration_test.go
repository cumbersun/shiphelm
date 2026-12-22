package localconversation

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"testing"
	"time"
)

func TestQueuePostgreSQL(t *testing.T) {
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
	defer sqlDB.Close()
	schema := "queue_" + randomHex(t, 6)
	must := func(sql string, args ...any) {
		t.Helper()
		if err := db.Exec(sql, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	must("CREATE SCHEMA " + schema)
	defer db.Exec("DROP SCHEMA " + schema + " CASCADE")
	must("SET search_path TO " + schema)
	for _, file := range []string{"add_local_cli_conversation_v1.sql", "add_local_conversation_queue.sql", "add_local_conversation_queue.sql", "add_local_execution_reliability.sql"} {
		body, err := os.ReadFile("../../sql/migrations/" + file)
		if err != nil {
			t.Fatal(err)
		}
		must(string(body))
	}
	must("ALTER TABLE local_conversations ADD COLUMN IF NOT EXISTS workflow_step_id uuid")
	user, conv, run, msg := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	must("INSERT INTO local_conversations(id,user_id,title) VALUES(?,?,'queue')", conv, user)
	must("INSERT INTO local_conversation_messages(id,conversation_id,role,content) VALUES(?,?,'user','old')", msg, conv)
	must("INSERT INTO local_conversation_runs(id,conversation_id,user_id,user_message_id,provider,prompt_snapshot,status) VALUES(?,?,?,?,'codex','old','queued')", run, conv, user, msg)
	repo := NewRepository(db).(QueueRepository)
	ctx := context.Background()
	if _, err := repo.SetQueuePaused(ctx, "someone-else", conv, true); err == nil {
		t.Fatal("foreign owner paused queue")
	}
	if _, err := repo.SetQueuePaused(ctx, user, conv, true); err != nil {
		t.Fatal(err)
	}
	var c Conversation
	db.First(&c, "id=?", conv)
	if !c.QueuePaused {
		t.Fatal("pause not persisted")
	}
	prepared := PreparedRequestContext{Prompt: "frozen material\nnew", Meta: json.RawMessage(`{"materials":[{"id":"task","name":"任务说明"}]}`)}
	if err := repo.EditQueuedRun(ctx, user, run, 1, "new", prepared); err != nil {
		t.Fatal(err)
	}
	var r Run
	db.First(&r, "id=?", run)
	var m Message
	db.First(&m, "id=?", msg)
	if r.PromptSnapshot != prepared.Prompt || m.Content != "new" || r.StateVersion != 2 {
		t.Fatal("edit not atomic", r, m)
	}
	if err := repo.EditQueuedRun(ctx, user, run, 1, "stale", prepared); err != ErrStateVersionConflict {
		t.Fatal("stale edit accepted", err)
	}
	must("UPDATE local_conversation_runs SET status='running' WHERE id=?", run)
	if err := repo.EditQueuedRun(ctx, user, run, 2, "late", prepared); err != ErrRunNotCancellable {
		t.Fatal("running edit accepted", err)
	}
	if _, err := repo.SetQueuePaused(ctx, user, conv, false); err != nil {
		t.Fatal(err)
	}
	must("UPDATE local_conversation_runs SET status='failed',finished_at=? WHERE id=?", time.Now(), run)
	db.First(&c, "id=?", conv)
	if !c.QueuePaused {
		t.Fatal("failure did not pause subsequent queue")
	}
	// A new send after failure must not inherit the pause of an empty queue.
	gateway := uuid.NewString()
	must(`INSERT INTO local_gateway_devices(id,user_id,platform,arch,device_token_hash,last_seen_at,capabilities) VALUES(?,?,'darwin','arm64',?,now(),'["conversation_ws_v1"]'::jsonb)`, gateway, user, uuid.NewString())
	must(`UPDATE local_conversations SET provider='codex',gateway_id=? WHERE id=?`, gateway, conv)
	send := func(content string) {
		t.Helper()
		_, _, err := NewRepository(db).CreateMessageRun(ctx, CreateMessageRunInput{ConversationID: conv, UserID: user, Content: content, ClientRequestID: uuid.NewString()})
		if err != nil {
			t.Fatal(err)
		}
	}
	send("new attempt")
	db.First(&c, "id=?", conv)
	if c.QueuePaused {
		t.Fatal("empty failed queue blocked new send")
	}
	if _, err := repo.SetQueuePaused(ctx, user, conv, true); err != nil {
		t.Fatal(err)
	}
	send("keep pending work paused")
	db.First(&c, "id=?", conv)
	if !c.QueuePaused {
		t.Fatal("new send resumed existing pending queue")
	}

}
