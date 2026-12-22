/**
 * @file apps/backend/internal/localconversation/migration_integration_test.go
 * @module backend/local-conversation
 * @description 在隔离 PostgreSQL schema 中重复执行 migration，并核对冻结表、字段、约束和索引。
 * @owner Snow-Web3-BE
 */
package localconversation

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/lib/pq"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestMigrationPostgreSQLIntegration(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("LOCAL_CONVERSATION_POSTGRES_TEST_DSN"))
	if dsn == "" {
		t.Skip("LOCAL_CONVERSATION_POSTGRES_TEST_DSN is not set (dedicated test PostgreSQL URL)")
	}
	migration, err := os.ReadFile("../../sql/migrations/add_local_cli_conversation_v1.sql")
	if err != nil {
		t.Fatal(err)
	}

	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	schema := "local_conversation_it_" + randomHex(t, 6)
	quotedSchema := pq.QuoteIdentifier(schema)
	if _, err := conn.ExecContext(ctx, "CREATE SCHEMA "+quotedSchema); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		if _, cleanupErr := conn.ExecContext(cleanupCtx, "DROP SCHEMA IF EXISTS "+quotedSchema+" CASCADE"); cleanupErr != nil {
			t.Errorf("drop integration schema %s: %v", schema, cleanupErr)
		}
	}()
	if _, err := conn.ExecContext(ctx, "SET search_path TO "+quotedSchema); err != nil {
		t.Fatal(err)
	}
	for pass := 1; pass <= 2; pass++ {
		if _, err := conn.ExecContext(ctx, string(migration)); err != nil {
			t.Fatalf("migration pass %d: %v", pass, err)
		}
	}

	queueMigration, err := os.ReadFile("../../sql/migrations/add_local_conversation_queue.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(ctx, string(queueMigration)); err != nil {
		t.Fatal(err)
	}
	// Exercise an existing installation, including the former space index and data.
	if _, err := conn.ExecContext(ctx, `ALTER TABLE local_conversations ADD COLUMN space_id UUID;
CREATE INDEX idx_local_conversations_user_space_updated ON local_conversations(user_id, space_id, updated_at DESC);
INSERT INTO local_conversations(id,user_id,space_id,title) VALUES ('00000000-0000-0000-0000-000000000011','00000000-0000-0000-0000-000000000012','00000000-0000-0000-0000-000000000013','preserved');`); err != nil {
		t.Fatal(err)
	}
	upgrade, err := os.ReadFile("../../sql/migrations/drop_local_conversations_space_id.sql")
	if err != nil {
		t.Fatal(err)
	}
	for pass := 0; pass < 2; pass++ {
		if _, err := conn.ExecContext(ctx, string(upgrade)); err != nil {
			t.Fatal(err)
		}
	}
	var title string
	if err := conn.QueryRowContext(ctx, `SELECT title FROM local_conversations WHERE id='00000000-0000-0000-0000-000000000011'`).Scan(&title); err != nil || title != "preserved" {
		t.Fatalf("upgrade lost conversation: %q %v", title, err)
	}
	// Actual repository query against requirements without a space_id column.
	if _, err := conn.ExecContext(ctx, `CREATE TABLE requirements(id UUID PRIMARY KEY, deleted_at TIMESTAMPTZ);
CREATE TABLE work_items(id UUID PRIMARY KEY, requirement_id TEXT, deleted_at TIMESTAMPTZ);
ALTER TABLE local_conversations ADD COLUMN IF NOT EXISTS workflow_step_id uuid;
INSERT INTO requirements(id) VALUES ('00000000-0000-0000-0000-000000000021');
INSERT INTO work_items(id,requirement_id) VALUES ('00000000-0000-0000-0000-000000000022','00000000-0000-0000-0000-000000000021');`); err != nil {
		t.Fatal(err)
	}
	orm, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	task := "00000000-0000-0000-0000-000000000022"
	created, err := NewRepository(orm).CreateConversation(ctx, CreateConversationInput{UserID: "00000000-0000-0000-0000-000000000012", WorkItemID: &task})
	if err != nil {
		t.Fatal(err)
	}
	if created.RequirementID == nil || *created.RequirementID != "00000000-0000-0000-0000-000000000021" {
		t.Fatalf("task scope not inherited: %+v", created)
	}
	if _, err := conn.ExecContext(ctx, `DROP TABLE work_items; DROP TABLE requirements;`); err != nil {
		t.Fatal(err)
	}
	content := "first message"
	first := CreateConversationInput{UserID: "00000000-0000-0000-0000-000000000012", InitialContent: &content, ClientRequestID: "00000000-0000-0000-0000-000000000031"}
	var before, after int
	_ = conn.QueryRowContext(ctx, `SELECT count(*) FROM local_conversations`).Scan(&before)
	if _, err := NewRepository(orm).CreateConversation(ctx, first); err == nil {
		t.Fatal("first send without provider accepted")
	}
	_ = conn.QueryRowContext(ctx, `SELECT count(*) FROM local_conversations`).Scan(&after)
	if after != before {
		t.Fatal("failed first send left empty conversation")
	}
	if _, err := conn.ExecContext(ctx, `INSERT INTO local_gateway_devices(id,user_id,platform,arch,device_token_hash,last_seen_at,capabilities,provider_capabilities) VALUES ('00000000-0000-0000-0000-000000000041','00000000-0000-0000-0000-000000000012','darwin','arm64','test',now(),'["conversation_ws_v1","conversation_permissions_v1"]','[{"provider":"codex","available":true}]')`); err != nil {
		t.Fatal(err)
	}
	firstRow, err := NewRepository(orm).CreateConversation(ctx, first)
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := NewRepository(orm).CreateConversation(ctx, first)
	if err != nil || replayed.ID != firstRow.ID {
		t.Fatalf("first send retry duplicated: %+v %v", replayed, err)
	}
	if firstRow.SendReceipt == nil || replayed.SendReceipt == nil || firstRow.SendReceipt.Message.ID != replayed.SendReceipt.Message.ID || firstRow.SendReceipt.Run.ID != replayed.SendReceipt.Run.ID {
		t.Fatal("first send and replay must return the same renderable receipt")
	}
	lookup := &sqlRepository{db: orm}
	receipt, err := lookup.FindSendReceipt(ctx, first.UserID, first.ClientRequestID)
	if err != nil || receipt == nil || receipt.SendReceipt.Message.ID != firstRow.SendReceipt.Message.ID {
		t.Fatalf("lookup receipt: %v %v", receipt, err)
	}
	for _, scope := range [][2]string{{"00000000-0000-0000-0000-000000000099", first.ClientRequestID}, {first.UserID, "00000000-0000-0000-0000-000000000099"}} {
		missing, err := lookup.FindSendReceipt(ctx, scope[0], scope[1])
		if err != nil || missing != nil {
			t.Fatalf("unowned or unknown receipt leaked: %v %v", missing, err)
		}
	}
	for _, table := range []string{"local_conversation_messages", "local_conversation_runs"} {
		var count int
		if err := conn.QueryRowContext(ctx, `SELECT count(*) FROM `+table+` WHERE conversation_id=$1`, firstRow.ID).Scan(&count); err != nil || count != 1 {
			t.Fatalf("%s count=%d error=%v", table, count, err)
		}
	}
	first.UserID = "00000000-0000-0000-0000-000000000099"
	if _, err := NewRepository(orm).CreateConversation(ctx, first); err == nil {
		t.Fatal("different user reused another user's first send")
	}

	expectedColumns := map[string][]string{
		"local_gateway_devices": {
			"id", "user_id", "device_name", "platform", "arch", "device_token_hash", "gateway_version", "protocol_version", "capabilities", "provider_capabilities", "last_boot_id", "last_connection_id", "last_seen_at", "bound_at", "revoked_at", "created_at", "updated_at",
		},
		"local_conversations": {
			"id", "user_id", "requirement_id", "work_item_id", "gateway_id", "title", "provider", "provider_locked_at", "current_provider_session_id", "workspace_ref", "last_model", "status", "state_version", "archived_at", "created_at", "updated_at", "queue_paused", "workflow_step_id",
		},
		"local_conversation_messages": {
			"id", "conversation_id", "run_id", "reply_to_message_id", "role", "content", "content_meta", "client_request_id", "created_at", "updated_at",
		},
		"local_conversation_runs": {
			"id", "conversation_id", "user_id", "user_message_id", "assistant_message_id", "gateway_id", "provider", "model", "provider_session_id_before", "provider_session_id_after", "workspace_ref", "agent_snapshot", "skill_refs", "local_skill_refs", "file_refs", "prompt_snapshot", "status", "status_reason_code", "status_reason_message", "dispatch_version", "dispatch_request_id", "accepted_boot_id", "state_version", "persisted_through_seq", "final_text", "usage", "exit_code", "created_at", "dispatched_at", "accepted_at", "started_at", "stopping_at", "unconfirmed_at", "finished_at", "updated_at",
		},
		"local_conversation_run_events": {
			"run_id", "seq", "conversation_id", "event_type", "event_name", "execution_boot_id", "data", "raw_payload", "payload_sha256", "emitted_at", "created_at", "expires_at",
		},
	}
	for table, want := range expectedColumns {
		rows, err := conn.QueryContext(ctx, `SELECT column_name FROM information_schema.columns WHERE table_schema=$1 AND table_name=$2 ORDER BY ordinal_position`, schema, table)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for rows.Next() {
			var column string
			if err := rows.Scan(&column); err != nil {
				rows.Close()
				t.Fatal(err)
			}
			got = append(got, column)
		}
		if err := rows.Close(); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s columns\n got: %v\nwant: %v", table, got, want)
		}
	}

	expectedIndexes := []string{
		"idx_local_conversations_user_requirement_updated", "idx_local_conversations_user_status_updated", "idx_local_conversations_user_work_item_updated",
		"idx_local_messages_conversation_created", "idx_local_run_events_conversation_created", "idx_local_run_events_expiry", "idx_local_runs_conversation_created", "idx_local_runs_gateway_active", "idx_local_runs_gateway_dispatch",
		"local_conversation_messages_pkey", "local_conversation_run_events_pkey", "local_conversation_runs_pkey", "local_conversations_pkey", "local_gateway_devices_pkey",
		"uq_local_gateway_devices_active_user", "uq_local_gateway_devices_token_hash", "uq_local_messages_client_request", "uq_local_messages_run_assistant", "uq_local_run_user_message", "uq_local_runs_one_active_per_conversation",
	}
	sort.Strings(expectedIndexes)
	assertNames(t, ctx, conn, `SELECT indexname FROM pg_indexes WHERE schemaname=$1 ORDER BY indexname`, schema, expectedIndexes)

	expectedConstraints := []string{
		"ck_local_run_event_type", "ck_local_run_status", "fk_local_conversation_gateway", "fk_local_message_reply", "fk_local_message_run", "fk_local_run_assistant_message", "uq_local_run_user_message",
	}
	assertNames(t, ctx, conn, `SELECT con.conname FROM pg_constraint con JOIN pg_namespace ns ON ns.oid=con.connamespace WHERE ns.nspname=$1 AND con.conname = ANY($2) ORDER BY con.conname`, schema, expectedConstraints)

	assertColumnMetadata(t, ctx, conn, schema, "local_gateway_devices", "device_token_hash", "bytea", "NO", "")
	assertColumnMetadata(t, ctx, conn, schema, "local_gateway_devices", "provider_capabilities", "jsonb", "NO", "[]")
	assertColumnMetadata(t, ctx, conn, schema, "local_conversation_runs", "dispatch_version", "integer", "NO", "1")
	assertColumnMetadata(t, ctx, conn, schema, "local_conversation_runs", "final_text", "text", "YES", "")
	assertColumnMetadata(t, ctx, conn, schema, "local_conversation_run_events", "expires_at", "timestamp with time zone", "NO", "90 days")
}

func randomHex(t *testing.T, bytes int) string {
	t.Helper()
	value := make([]byte, bytes)
	if _, err := rand.Read(value); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(value)
}

func assertNames(t *testing.T, ctx context.Context, conn *sql.Conn, query, schema string, want []string) {
	t.Helper()
	var rows *sql.Rows
	var err error
	if strings.Contains(query, "ANY($2)") {
		rows, err = conn.QueryContext(ctx, query, schema, pq.Array(want))
	} else {
		rows, err = conn.QueryContext(ctx, query, schema)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		got = append(got, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("names\n got: %v\nwant: %v", got, want)
	}
}

func assertColumnMetadata(t *testing.T, ctx context.Context, conn *sql.Conn, schema, table, column, wantType, wantNullable, defaultContains string) {
	t.Helper()
	var gotType, gotNullable string
	var gotDefault sql.NullString
	err := conn.QueryRowContext(ctx, `SELECT data_type,is_nullable,column_default FROM information_schema.columns WHERE table_schema=$1 AND table_name=$2 AND column_name=$3`, schema, table, column).Scan(&gotType, &gotNullable, &gotDefault)
	if err != nil {
		t.Fatal(err)
	}
	if gotType != wantType || gotNullable != wantNullable {
		t.Errorf("%s.%s metadata type=%q nullable=%q, want type=%q nullable=%q", table, column, gotType, gotNullable, wantType, wantNullable)
	}
	if defaultContains != "" && (!gotDefault.Valid || !strings.Contains(gotDefault.String, defaultContains)) {
		t.Errorf("%s.%s default=%q, want substring %q", table, column, gotDefault.String, defaultContains)
	}
}
