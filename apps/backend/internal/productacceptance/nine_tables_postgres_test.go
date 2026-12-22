package productacceptance

import (
	"context"
	"encoding/json"
	"errors"
	"gateai_aicp/apps/backend/internal/repo"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func compactTestTransaction(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_RELEASE_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable empty PostgreSQL database")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.Close() })
	var name string
	if err := db.Raw(`SELECT current_database()`).Scan(&name).Error; err != nil || !strings.HasPrefix(name, "product_acceptance_release_") {
		t.Fatal("disposable database required", err)
	}
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	t.Cleanup(func() { tx.Rollback() })
	compactExec(t, tx, `CREATE TABLE missions(id uuid PRIMARY KEY,status text NOT NULL DEFAULT 'pending',deleted_at timestamptz);
CREATE TABLE work_item_acceptance_reports(id uuid PRIMARY KEY);
CREATE TABLE work_items(id uuid PRIMARY KEY,requirement_id text,deleted_at timestamptz);
CREATE TABLE requirement_nodes(id uuid PRIMARY KEY,deleted_at timestamptz);
CREATE TABLE activity_outbox(id uuid PRIMARY KEY,operation_id varchar(128) NOT NULL,event_payload jsonb NOT NULL,status varchar(32) NOT NULL DEFAULT 'pending',retry_count integer NOT NULL DEFAULT 0,next_retry_at timestamptz NOT NULL DEFAULT now(),last_error text,created_at timestamptz NOT NULL DEFAULT now(),updated_at timestamptz NOT NULL DEFAULT now());`)
	return tx
}

func compactExec(t *testing.T, tx *gorm.DB, query string, args ...any) {
	t.Helper()
	if err := tx.Exec(query, args...).Error; err != nil {
		t.Fatal(err)
	}
}
func compactSQL(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return regexp.MustCompile(`(?m)^(BEGIN;|COMMIT;)\s*$`).ReplaceAllString(string(raw), "")
}

func TestNineTableUpgradePostgres(t *testing.T) {
	for _, collision := range []bool{false, true} {
		name := "preserve-and-repeat"
		if collision {
			name = "collision-rolls-back"
		}
		t.Run(name, func(t *testing.T) {
			tx := compactTestTransaction(t)
			compactExec(t, tx, compactSQL(t, "testdata/legacy_fourteen_tables.sql"))
			req, selection, mission, actor := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
			history, override, event := uuid.NewString(), uuid.NewString(), uuid.NewString()
			compactExec(t, tx, `INSERT INTO missions(id,task_type) VALUES (?,'acceptance');
`, mission)
			compactExec(t, tx, `INSERT INTO product_acceptance_claims(requirement_id,source) VALUES (?,'manual')`, req)
			compactExec(t, tx, `INSERT INTO product_acceptance_selections(id,requirement_id,candidate_revision,role,mode,frozen_facts,group_counts,mission_id) VALUES (?,?,1,'owner','manual','{}','{}',?)`, selection, req, mission)
			compactExec(t, tx, `INSERT INTO mission_acceptance_records(mission_id,selection_id,requirement_id,role,reviewer_id,execution_pd_id,assignment_state,snapshot_ids) VALUES (?,?,?,'owner',?,?,'assigned','[]')`, mission, selection, req, actor, uuid.NewString())
			compactExec(t, tx, `INSERT INTO product_acceptance_action_receipts(mission_id,idempotency_key,request_fingerprint,actor_id,action,response,reason) VALUES (?,'result-key','original-hash',?,'result','{"result":"passed","resultVersion":1,"changed":true}','original reason')`, mission, actor)
			compactExec(t, tx, `INSERT INTO mission_acceptance_result_history(id,mission_id,idempotency_key,request_fingerprint,new_result,result_version,actor_id,event_id) VALUES (?,?,'result-key','original-hash','passed',1,?,?)`, history, mission, actor, event)
			compactExec(t, tx, `INSERT INTO product_acceptance_management_receipts(actor_id,idempotency_key,request_fingerprint,action,requirement_id,selection_id,reason,response) VALUES (?,'same-key','management-hash','manual',?,?,'manual reason','{"selectionId":"historical-selection","existing":false}')`, actor, req, selection)
			compactExec(t, tx, `INSERT INTO product_acceptance_assignment_overrides(id,selection_id,version,reviewer_id,actor_id,reason) VALUES (?,?,2,?,?,'old assignment')`, override, selection, actor, actor)
			expected := map[string]string{}
			states := []string{"pending", "error", "sending", "sent", "skipped"}
			var firstTask, firstAlert string
			for i, state := range states {
				for _, kind := range []string{"task", "alert"} {
					id := uuid.NewString()
					if firstTask == "" && kind == "task" {
						firstTask = id
					}
					if firstAlert == "" && kind == "alert" {
						firstAlert = id
					}
					var leaseOwner, leaseUntil, message any
					if state == "sending" {
						leaseOwner, leaseUntil = "previous-worker", time.Now().Add(time.Hour)
					}
					if state == "sent" {
						message = "original-provider-message"
					}
					table := "product_acceptance_deliveries"
					if kind == "task" {
						compactExec(t, tx, `INSERT INTO product_acceptance_deliveries(id,mission_id,recipient_id,event_key,payload,state,attempt_count,lease_owner,lease_token,lease_until,message_id,last_error,next_attempt_at) VALUES (?,?,?,?,'{"preserve":"payload"}',?,3,?,7,?,?,'original diagnostic',clock_timestamp()-interval '1 second')`, id, mission, actor, uuid.NewString(), state, leaseOwner, leaseUntil, message)
					} else {
						table = "product_acceptance_alert_deliveries"
						compactExec(t, tx, `INSERT INTO product_acceptance_alert_deliveries(id,environment,policy_key,recipient_id,version,payload,state,attempt_count,lease_owner,lease_token,lease_until,message_id,last_error,next_attempt_at) VALUES (?,'production','weekly',?,?,'{"changed":[],"resolved":[]}',?,3,?,7,?,?,'original diagnostic',clock_timestamp()-interval '1 second')`, id, actor, i+1, state, leaseOwner, leaseUntil, message)
					}
					var snapshot string
					if err := tx.Raw(`SELECT (to_jsonb(d)-'id'-'created_at')::text FROM `+table+` d WHERE id=?`, id).Scan(&snapshot).Error; err != nil {
						t.Fatal(err)
					}
					expected[id] = snapshot
				}
			}
			compactExec(t, tx, `INSERT INTO product_acceptance_alert_states(environment,policy_key,recipient_id,version,fingerprint,payload,updated_at) VALUES ('production','weekly',?,5,'original-digest-fingerprint','[]','2026-11-05 01:02:03+00')`, actor)
			var originalDigest string
			if err := tx.Raw(`SELECT to_jsonb(s)::text FROM product_acceptance_alert_states s`).Scan(&originalDigest).Error; err != nil {
				t.Fatal(err)
			}
			ordinary := uuid.NewString()
			compactExec(t, tx, `INSERT INTO activity_outbox(id,operation_id,event_payload,status,retry_count,last_error) VALUES (?,'ordinary','{"objectType":"feedback","feedbackDelivery":{"status":"pending"}}','pending',4,'ordinary error')`, ordinary)
			var before string
			if err := tx.Raw(`SELECT to_jsonb(o)::text FROM activity_outbox o WHERE id=?`, ordinary).Scan(&before).Error; err != nil {
				t.Fatal(err)
			}
			migration := compactSQL(t, "../../sql/migrations/20261105_product_acceptance_nine_tables.sql")
			if collision {
				compactExec(t, tx, `UPDATE product_acceptance_alert_deliveries SET id=? WHERE id=?`, firstTask, firstAlert)
				compactExec(t, tx, `SAVEPOINT collision_probe`)
				if err := tx.Exec(migration).Error; err == nil {
					t.Fatal("UUID collision silently overwrote existing row")
				}
				compactExec(t, tx, `ROLLBACK TO SAVEPOINT collision_probe`)
				var count int64
				if err := tx.Table("product_acceptance_deliveries").Count(&count).Error; err != nil || count != 5 {
					t.Fatal("failed migration changed legacy data", count, err)
				}
				compactExec(t, tx, `UPDATE product_acceptance_alert_deliveries SET id=? WHERE id=?`, firstAlert, firstTask)
			}
			compactExec(t, tx, migration)
			compactExec(t, tx, migration)
			var migratedDigest string
			if err := tx.Raw(`SELECT jsonb_build_object('environment',environment,'policy_key',policy_key,'recipient_id',recipient_id,'version',version,'fingerprint',fingerprint,'payload',payload,'updated_at',updated_at)::text FROM product_acceptance_deliveries WHERE kind='alert_state'`).Scan(&migratedDigest).Error; err != nil || migratedDigest != originalDigest {
				t.Fatal("alert digest state changed", originalDigest, migratedDigest, err)
			}
			var tables int
			if err := tx.Raw(`SELECT count(*) FROM pg_tables WHERE schemaname='public' AND (tablename LIKE 'product_acceptance_%' OR tablename LIKE 'mission_acceptance_%')`).Scan(&tables).Error; err != nil || tables != 9 {
				t.Fatal("not nine tables", tables, err)
			}
			for id, want := range expected {
				var row struct{ Body string }
				if err := tx.Raw(`SELECT ((to_jsonb(d)-'id'-'created_at'-'kind'-'updated_at') - CASE WHEN kind='task' THEN ARRAY['environment','policy_key','version','fingerprint'] ELSE ARRAY['mission_id','event_key','fingerprint'] END)::text AS body FROM product_acceptance_deliveries d WHERE id=?`, id).Scan(&row).Error; err != nil {
					t.Fatal(err)
				}
				var actual, original any
				json.Unmarshal([]byte(row.Body), &actual)
				json.Unmarshal([]byte(want), &original)
				if !reflect.DeepEqual(actual, original) {
					t.Fatalf("notification metadata changed: %s got=%s want=%s", id, row.Body, want)
				}
			}
			var after string
			if err := tx.Raw(`SELECT to_jsonb(o)::text FROM activity_outbox o WHERE id=?`, ordinary).Scan(&after).Error; err != nil || after != before {
				t.Fatal("ordinary outbox row changed", err)
			}
			store := NewStore(tx)
			response, err := store.receipt(context.Background(), mission, "result-key", actor, "original-hash")
			if err != nil || !strings.Contains(string(response), "passed") {
				t.Fatal("task retry response lost", string(response), err)
			}
			if _, err := store.receipt(context.Background(), mission, "result-key", actor, "different"); !errors.Is(err, ErrConflict) {
				t.Fatal("idempotency conflict lost", err)
			}
			management, err := store.managementReceipt(context.Background(), actor, "same-key", "management-hash")
			if err != nil || !strings.Contains(string(management), "historical-selection") {
				t.Fatal("management response lost", err)
			}
			var n int64
			if err := tx.Table("product_acceptance_action_receipts").Where("id IN ?", []string{history, override}).Count(&n).Error; err != nil || n != 2 {
				t.Fatal("audit identities lost", n, err)
			}
			if err := tx.Table("product_acceptance_claims").Where("requirement_id=?", req).Count(&n).Error; err != nil || n != 1 {
				t.Fatal("participation lost", n, err)
			}
			if err := tx.Table("product_acceptance_selections").Where("id=? AND mission_id=?", selection, mission).Count(&n).Error; err != nil || n != 1 {
				t.Fatal("task binding lost", n, err)
			}
			// Upgrade the intermediate nine-table release to the current eight.
			eight := compactSQL(t, "../../sql/migrations/20261105_product_acceptance_eight_tables.sql")
			if collision {
				compactExec(t, tx, `INSERT INTO product_acceptance_action_receipts(id,receipt_scope,scope_id,actor_id,idempotency_key,request_fingerprint,action) VALUES (?,'management',?,?,'collision-eight','hash','probe')`, firstTask, actor, actor)
				compactExec(t, tx, `SAVEPOINT eight_collision`)
				if err := tx.Exec(eight).Error; err == nil {
					t.Fatal("eight-table migration ignored UUID collision")
				}
				compactExec(t, tx, `ROLLBACK TO SAVEPOINT eight_collision`)
				compactExec(t, tx, `DELETE FROM product_acceptance_action_receipts WHERE id=?`, firstTask)
			}
			compactExec(t, tx, eight)
			compactExec(t, tx, eight)
			if err := tx.Raw(`SELECT count(*) FROM pg_tables WHERE schemaname='public' AND (tablename LIKE 'product_acceptance_%' OR tablename LIKE 'mission_acceptance_%')`).Scan(&tables).Error; err != nil || tables != 8 {
				t.Fatal("not eight tables", tables, err)
			}
			for id, want := range expected {
				var body string
				if err := tx.Raw(`SELECT ((response-'kind'-'updated_at') - CASE WHEN response->>'kind'='task' THEN ARRAY['environment','policy_key','version','fingerprint'] ELSE ARRAY['mission_id','event_key','fingerprint'] END)::text FROM product_acceptance_action_receipts WHERE id=? AND receipt_scope='notification'`, id).Scan(&body).Error; err != nil {
					t.Fatal(err)
				}
				var actual, original any
				json.Unmarshal([]byte(body), &actual)
				json.Unmarshal([]byte(want), &original)
				if !reflect.DeepEqual(actual, original) {
					t.Fatal("eight-table migration changed intent", id, body, want)
				}
			}
			// Unexpired migrated leases remain owned; sent/skipped are never claimed.
			for _, kind := range []string{"task", "alert"} {
				for i := 0; i < 2; i++ {
					var d AlertDelivery
					if result := store.claimNotification(context.Background(), kind, AlertScope{Environment: "production", PolicyKey: "weekly"}, "new-worker", time.Minute, &d); result.Error != nil || result.RowsAffected != 1 {
						t.Fatal("pending/error recovery failed", result.Error)
					}
					if d.LeaseToken != 8 || d.AttemptCount != 4 {
						t.Fatal("lease/retry counters reset", d)
					}
					if err := store.finishNotification(context.Background(), kind, d.ID, "new-worker", d.LeaseToken, d.AttemptCount, "sent", "recovered-message", ""); err != nil {
						t.Fatal(err)
					}
				}
				var d AlertDelivery
				if result := store.claimNotification(context.Background(), kind, AlertScope{Environment: "production", PolicyKey: "weekly"}, "new-worker", time.Minute, &d); result.Error != nil || result.RowsAffected != 0 {
					t.Fatal("sent/skipped/live lease was reclaimed", d, result.Error)
				}
			}
			compactExec(t, tx, compactSQL(t, "../../sql/migrations/20261105_product_acceptance_seven_tables.sql"))
			compactExec(t, tx, compactSQL(t, "../../sql/migrations/20261105_product_acceptance_seven_tables.sql"))
			var finalTables int
			if err := tx.Raw(`SELECT count(*) FROM pg_tables WHERE schemaname='public' AND (tablename LIKE 'product_acceptance_%' OR tablename LIKE 'mission_acceptance_%')`).Scan(&finalTables).Error; err != nil || finalTables != 7 {
				t.Fatal("not seven tables", finalTables, err)
			}

		})
	}
}

func TestNotificationDeliveryRetryAndIsolationPostgres(t *testing.T) {
	tx := compactTestTransaction(t)
	compactExec(t, tx, compactSQL(t, "../../sql/releases/REQ-5263-preproduction/01_schema.sql"))
	store := NewStore(tx)
	id, mission, recipient := uuid.NewString(), uuid.NewString(), uuid.NewString()
	compactExec(t, tx, `INSERT INTO missions(id,task_type) VALUES (?,'acceptance')`, mission)
	fields := map[string]any{"mission_id": mission, "recipient_id": recipient, "event_key": "created", "payload": json.RawMessage(`{"title":"飞书复验通知"}`)}
	if err := store.enqueueNotification(context.Background(), id, "task", fields, time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	var first Delivery
	if result := store.claimNotification(context.Background(), "task", AlertScope{}, "worker-a", time.Minute, &first); result.Error != nil || result.RowsAffected != 1 {
		t.Fatal(result.Error)
	}
	if err := store.FinishDelivery(context.Background(), first, "error", "", "uncertain provider response"); err != nil {
		t.Fatal(err)
	}
	compactExec(t, tx, `UPDATE product_acceptance_action_receipts SET response=response || jsonb_build_object('next_attempt_at',clock_timestamp()-interval '1 second') WHERE id=?`, id)
	retry, err := store.ClaimDelivery(context.Background(), "worker-b", time.Minute)
	if err != nil || retry == nil || retry.ID != id || retry.AttemptCount != 2 || retry.LeaseToken != 2 || string(retry.Payload) != string(first.Payload) {
		t.Fatal("retry identity/payload changed", retry, err)
	}
	if err := store.FinishDelivery(context.Background(), first, "sent", "stale-message", ""); !errors.Is(err, ErrLeaseLost) {
		t.Fatal("stale sender accepted", err)
	}
	if err := store.FinishDelivery(context.Background(), *retry, "sent", "lark-message", ""); err != nil {
		t.Fatal(err)
	}
	if d, err := store.ClaimDelivery(context.Background(), "worker-c", time.Minute); err != nil || d != nil {
		t.Fatal("sent notification resent", d, err)
	}
	var count int64
	if err := tx.Table("activity_outbox").Count(&count).Error; err != nil || count != 0 {
		t.Fatal("review notice wrote platform outbox", count, err)
	}
	ordinary := uuid.NewString()
	compactExec(t, tx, `INSERT INTO activity_outbox(id,operation_id,event_payload,status) VALUES (?,'ordinary-feedback','{"objectType":"feedback","feedbackNotification":{"stage":"created"}}','pending')`, ordinary)
	publicRows, err := repo.NewActivityOutboxRepository(tx).FetchPending(context.Background(), 50, time.Now().UTC().Add(time.Second))
	if err != nil || len(publicRows) != 1 || publicRows[0].ID != ordinary {
		t.Fatal("ordinary activity consumer mixed private notifications", publicRows, err)
	}
	feedbackRows, err := (repo.FeedbackNotificationDeliveryRepository{DB: tx}).Claim(context.Background(), 50, time.Now().UTC().Add(time.Second))
	if err != nil || len(feedbackRows) != 1 || feedbackRows[0].ID != ordinary {
		t.Fatal("feedback notification consumer mixed private notifications", feedbackRows, err)
	}
	if err := store.enqueueNotification(context.Background(), uuid.NewString(), "task", fields, time.Now()); err == nil {
		t.Fatal("duplicate business notification accepted")
	}
}

func TestEightTableUpgradeFromFreshNinePostgres(t *testing.T) {
	tx := compactTestTransaction(t)
	compactExec(t, tx, compactSQL(t, "testdata/legacy_nine_tables.sql"))
	mission, recipient, id := uuid.NewString(), uuid.NewString(), uuid.NewString()
	compactExec(t, tx, `INSERT INTO missions(id,task_type) VALUES (?,'acceptance')`, mission)
	compactExec(t, tx, `INSERT INTO product_acceptance_deliveries(id,mission_id,recipient_id,event_key,payload) VALUES (?,?,?,'old-created','{"title":"legacy"}')`, id, mission, recipient)
	compactExec(t, tx, `INSERT INTO product_acceptance_deliveries(kind,recipient_id,environment,policy_key,version,fingerprint,payload,state) VALUES ('alert_state',?,'production','weekly-v1',2,'old-digest','[]','digest')`, recipient)
	migration := compactSQL(t, "../../sql/migrations/20261105_product_acceptance_eight_tables.sql")
	compactExec(t, tx, migration)
	compactExec(t, tx, migration)
	compactExec(t, tx, compactSQL(t, "../../sql/migrations/20261105_product_acceptance_seven_tables.sql"))
	compactExec(t, tx, compactSQL(t, "../../sql/migrations/20261105_product_acceptance_seven_tables.sql"))
	// Fresh installation SQL remains repeatable after this distinct upgrade path.
	compactExec(t, tx, compactSQL(t, "../../sql/releases/REQ-5263-preproduction/01_schema.sql"))
	var absent bool
	if err := tx.Raw(`SELECT to_regclass('public.product_acceptance_deliveries') IS NULL`).Scan(&absent).Error; err != nil || !absent {
		t.Fatal("dedicated table remains", err)
	}
	var digest AlertState
	if err := tx.Table(alertStateRows + " AS state").Take(&digest).Error; err != nil || digest.Fingerprint != "old-digest" || digest.Version != 2 {
		t.Fatal("alert state lost", digest, err)
	}
	store := NewStore(tx)
	delivery, err := store.ClaimDelivery(context.Background(), "drain-legacy", time.Minute)
	if err != nil || delivery == nil || delivery.ID != id || delivery.MissionID != mission || delivery.RecipientID != recipient {
		t.Fatal("legacy pending task lost", delivery, err)
	}
	if err := store.FinishDelivery(context.Background(), *delivery, "sent", "legacy-message", ""); err != nil {
		t.Fatal(err)
	}
	if again, err := store.ClaimDelivery(context.Background(), "no-replay", time.Minute); err != nil || again != nil {
		t.Fatal("legacy task resent", again, err)
	}
}

func TestSevenTableUpgradePostgres(t *testing.T) {
	tx := compactTestTransaction(t)
	compactExec(t, tx, compactSQL(t, "testdata/legacy_eight_tables.sql"))
	compactExec(t, tx, `CREATE TABLE storage_objects(id uuid PRIMARY KEY,bucket text,object_key text,status text);
 INSERT INTO storage_objects VALUES ('aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa','bucket-1','published/evidence.md','active');
 INSERT INTO product_acceptance_rejected_objects(id,bucket,object_key,state) VALUES ('bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb','bucket-1','artifacts/rejected.md','pending');`)
	mission, recipient := uuid.NewString(), uuid.NewString()
	compactExec(t, tx, `INSERT INTO missions(id,task_type) VALUES (?,'normal')`, mission)
	store := NewStore(tx)
	id := uuid.NewString()
	if err := store.enqueueNotification(context.Background(), id, "task", map[string]any{"mission_id": mission, "recipient_id": recipient, "event_key": "old-created", "payload": json.RawMessage(`{"title":"legacy"}`)}, time.Now()); err != nil {
		t.Fatal(err)
	}
	var before, after string
	if err := tx.Raw(`SELECT response::text FROM product_acceptance_action_receipts WHERE id=?`, id).Scan(&before).Error; err != nil {
		t.Fatal(err)
	}
	migration := compactSQL(t, "../../sql/migrations/20261105_product_acceptance_seven_tables.sql")
	// Unexpected consumers must block removal instead of cascading into other features.
	compactExec(t, tx, `CREATE VIEW ordinary_cleanup_dependency AS SELECT id FROM product_acceptance_rejected_objects; SAVEPOINT cleanup_dependency`)
	if err := tx.Exec(migration).Error; err == nil {
		t.Fatal("migration cascaded into another feature")
	}
	compactExec(t, tx, `ROLLBACK TO SAVEPOINT cleanup_dependency`)
	var queued int64
	if err := tx.Table("product_acceptance_rejected_objects").Count(&queued).Error; err != nil || queued != 1 {
		t.Fatal("failed migration lost queue", queued, err)
	}
	compactExec(t, tx, `DROP VIEW ordinary_cleanup_dependency`)
	compactExec(t, tx, migration)
	compactExec(t, tx, migration)
	compactExec(t, tx, compactSQL(t, "../../sql/releases/REQ-5263-preproduction/01_schema.sql"))
	var absent bool
	if err := tx.Raw(`SELECT to_regclass('public.product_acceptance_rejected_objects') IS NULL`).Scan(&absent).Error; err != nil || !absent {
		t.Fatal("cleanup table remains", err)
	}
	if err := tx.Raw(`SELECT response::text FROM product_acceptance_action_receipts WHERE id=?`, id).Scan(&after).Error; err != nil || before != after {
		t.Fatal("notification altered", err)
	}
	var count int64
	if err := tx.Table("storage_objects").Where("object_key='published/evidence.md' AND status='active'").Count(&count).Error; err != nil || count != 1 {
		t.Fatal("storage metadata altered", err)
	}
	if err := tx.Table("missions").Where("id=? AND task_type='normal' AND status='pending'", mission).Count(&count).Error; err != nil || count != 1 {
		t.Fatal("ordinary mission altered", err)
	}
}
