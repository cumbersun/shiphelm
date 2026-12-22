package platformws

import (
	"context"
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/localconversation"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"net/url"
	"os"
	"testing"
	"time"
)

func TestQueueDispatchPostgreSQL(t *testing.T) {
	dsn := os.Getenv("LOCAL_CONVERSATION_POSTGRES_TEST_DSN")
	if dsn == "" {
		t.Skip("dedicated PostgreSQL required")
	}
	admin, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := admin.DB()
	defer pool.Close()
	schema := "dispatch_" + fmt.Sprintf("%x", time.Now().UnixNano())
	if err = admin.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatal(err)
	}
	defer admin.Exec("DROP SCHEMA " + schema + " CASCADE")
	u, _ := url.Parse(dsn)
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := gorm.Open(postgres.Open(u.String()), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	dbPool, _ := db.DB()
	defer dbPool.Close()
	must := func(sql string, args ...any) {
		t.Helper()
		if err := db.Exec(sql, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{"add_local_cli_conversation_v1.sql", "add_local_conversation_queue.sql", "add_local_execution_reliability.sql"} {
		body, err := os.ReadFile("../../sql/migrations/" + file)
		if err != nil {
			t.Fatal(err)
		}
		must(string(body))
	}
	must("ALTER TABLE local_conversations ADD COLUMN IF NOT EXISTS workflow_step_id uuid")
	user, conv, gateway := uuid.NewString(), uuid.NewString(), uuid.NewString()
	must("INSERT INTO local_gateway_devices(id,user_id,platform,arch,device_token_hash) VALUES(?,?,'darwin','arm64','test')", gateway, user)
	must("INSERT INTO local_conversations(id,user_id,gateway_id,title,current_provider_session_id) VALUES(?,?,?,'test','latest-session')", conv, user, gateway)
	seed := func(n int) string {
		run, msg := uuid.NewString(), uuid.NewString()
		must("INSERT INTO local_conversation_messages(id,conversation_id,role,content,content_meta) VALUES(?,?,'user','hello','{}')", msg, conv)
		must("INSERT INTO local_conversation_runs(id,conversation_id,user_id,user_message_id,gateway_id,provider,prompt_snapshot,status,created_at) VALUES(?,?,?,?,?,'codex','hello','queued',?)", run, conv, user, msg, gateway, time.Now().Add(time.Duration(n)*time.Second))
		return run
	}
	first, second := seed(0), seed(1)
	backend := &SQLBackend{db: db}
	ctx := context.Background()
	repo := localconversation.NewRepository(db).(localconversation.QueueRepository)
	if _, err = repo.SetQueuePaused(ctx, user, conv, true); err != nil {
		t.Fatal(err)
	}
	rows, err := backend.ClaimDispatches(ctx, gateway, 20)
	if err != nil || len(rows) != 0 {
		t.Fatal("paused queue dispatched", rows, err)
	}
	_, _ = repo.SetQueuePaused(ctx, user, conv, false)
	rows, err = backend.ClaimDispatches(ctx, gateway, 20)
	if err != nil || len(rows) != 1 || rows[0].RunID != first {
		t.Fatal("FIFO failure", rows, err)
	}
	if rows[0].Payload.ProviderSessionID == nil || *rows[0].Payload.ProviderSessionID != "latest-session" {
		t.Fatal("lost resumed session")
	}
	if err = repo.EditQueuedRun(ctx, user, first, 1, "late", localconversation.PreparedRequestContext{Prompt: "late"}); err != localconversation.ErrRunNotCancellable {
		t.Fatal("dispatched run editable", err)
	}
	must("UPDATE local_conversation_runs SET status='completed',accepted_at=now() WHERE id=?", first)
	// A pause holding the conversation lock must win over a dispatcher that already selected a queued run.
	tx := db.Begin()
	var c localconversation.Conversation
	if err = tx.Raw("SELECT * FROM local_conversations WHERE id=? FOR UPDATE", conv).Scan(&c).Error; err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		rows, e := backend.ClaimDispatches(ctx, gateway, 20)
		if e == nil && len(rows) > 0 {
			e = fmt.Errorf("pause race dispatched %v", rows)
		}
		done <- e
	}()
	if err = tx.Exec("UPDATE local_conversations SET queue_paused=true WHERE id=?", conv).Error; err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit().Error; err != nil {
		t.Fatal(err)
	}
	select {
	case err = <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("dispatch deadlock")
	}
	// Revoked material access blocks the run and pauses successors, without sending frozen content.
	var r localconversation.Run
	db.First(&r, "id=?", second)
	meta, _ := json.Marshal(map[string]any{"materials": []map[string]string{{"id": "task:test", "name": "task"}}})
	must("UPDATE local_conversation_messages SET content_meta=?::jsonb WHERE id=?", string(meta), r.UserMessageID)
	backend.SetMaterialValidator(func(context.Context, string, string, []string) error { return fmt.Errorf("revoked") })
	_, _ = repo.SetQueuePaused(ctx, user, conv, false)
	rows, err = backend.ClaimDispatches(ctx, gateway, 20)
	if err != nil || len(rows) != 0 {
		t.Fatal("revoked material dispatched", rows, err)
	}
	db.First(&r, "id=?", second)
	db.First(&c, "id=?", conv)
	if r.Status != "failed" || !c.QueuePaused {
		t.Fatal("revoked access did not fail and pause", r, c)
	}
	backend.SetMaterialValidator(nil)
	must("UPDATE local_conversations SET status='archived',queue_paused=false WHERE id=?", conv)
	archivedRun := seed(4)
	rows, err = backend.ClaimDispatches(ctx, gateway, 20)
	if err != nil || len(rows) != 0 {
		t.Fatal("ordinary archived chat dispatched", rows, err)
	}
	must("UPDATE local_conversations SET workflow_step_id=? WHERE id=?", uuid.NewString(), conv)
	rows, err = backend.ClaimDispatches(ctx, gateway, 20)
	if err != nil || len(rows) != 1 || rows[0].RunID != archivedRun {
		t.Fatal("archived workflow queue did not dispatch", rows, err)
	}

}
