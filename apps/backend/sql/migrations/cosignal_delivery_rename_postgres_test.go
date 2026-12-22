package migrations

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"
)

func TestCosignalDeliveryRenamePostgres(t *testing.T) {
	dsn := os.Getenv("COSIGNAL_MIGRATION_TEST_DSN")
	if dsn == "" {
		t.Skip("COSIGNAL_MIGRATION_TEST_DSN not set (isolated PostgreSQL only)")
	}
	migration, err := os.ReadFile("20261110_cosignal_research_deliveries_rename.sql")
	if err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile("20261109_cosignal_research_deliveries.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, conflict := range []bool{false, true} {
		name := "preserve-and-repeat"
		if conflict {
			name = "conflicting-target"
		}
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			conn := workflowCleanupDatabase(t, ctx, dsn)
			must := func(q string) {
				t.Helper()
				if _, err := conn.ExecContext(ctx, q); err != nil {
					t.Fatal(err)
				}
			}
			must(string(original))
			must(`INSERT INTO workflow_research_deliveries VALUES ('receipt','user','instance','step','request','dedupe','{"status":"succeeded","materials":[{"materialId":"original"}]}','2026-11-09T00:00:00Z');CREATE TABLE workflow_research_launches(id text);INSERT INTO workflow_research_launches VALUES ('untouched');`)
			snapshot := func(table string) string {
				var v string
				t.Helper()
				if e := conn.QueryRowContext(ctx, "SELECT row_to_json(t)::text FROM "+table+" t WHERE id='receipt'").Scan(&v); e != nil {
					t.Fatal(e)
				}
				return v
			}
			before := snapshot("workflow_research_deliveries")
			if conflict {
				must(`CREATE TABLE cosignal_research_deliveries(id text)`)
				if _, e := conn.ExecContext(ctx, string(migration)); e == nil {
					t.Fatal("conflicting tables silently accepted")
				}
				must("ROLLBACK")
				if snapshot("workflow_research_deliveries") != before {
					t.Fatal("conflict altered existing data")
				}
				return
			}
			for i := 0; i < 2; i++ {
				must(string(migration))
				if snapshot("cosignal_research_deliveries") != before {
					t.Fatal("receipt changed")
				}
			}
			var old sql.NullString
			if e := conn.QueryRowContext(ctx, "SELECT to_regclass('workflow_research_deliveries')::text").Scan(&old); e != nil || old.Valid {
				t.Fatal("old table still exists", e)
			}
			for _, name := range []string{"cosignal_research_deliveries_pkey", "cosignal_research_deliveries_idempotency_hash_key", "cosignal_research_deliveries_step"} {
				var exists bool
				if e := conn.QueryRowContext(ctx, "SELECT to_regclass($1) IS NOT NULL", name).Scan(&exists); e != nil || !exists {
					t.Fatal("missing renamed index", name, e)
				}
			}
			if _, e := conn.ExecContext(ctx, `INSERT INTO cosignal_research_deliveries SELECT 'other',user_id,instance_id,step_id,request_hash,idempotency_hash,response,created_at FROM cosignal_research_deliveries`); e == nil {
				t.Fatal("deduplication constraint lost")
			}
			var launch string
			if e := conn.QueryRowContext(ctx, "SELECT id FROM workflow_research_launches").Scan(&launch); e != nil || launch != "untouched" {
				t.Fatal("retired table changed")
			}
		})
	}
}
