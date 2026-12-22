package productacceptance

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestTestBenchClearReleasesPoolPostgres(t *testing.T) {
	db := ownerAssignmentFixtureDB(t)
	for _, phase := range []string{"frozen", "sampled", "created"} {
		t.Run(phase, func(t *testing.T) {
			tx := db.Begin()
			if tx.Error != nil {
				t.Fatal(tx.Error)
			}
			defer tx.Rollback()
			exec := func(q string, args ...any) { t.Helper(); compactExec(t, tx, q, args...) }
			ctx := context.Background()
			store := NewStore(tx)
			cutoff := time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC)
			store.now = func() time.Time { return cutoff }
			actor := ManagementActor{UserID: uuid.NewString(), CanManage: true}
			req, _ := seedManagementCandidate(t, tx, store)
			other, _ := seedManagementCandidate(t, tx, store)
			exec(`UPDATE requirements SET lead_business_id=(SELECT lead_business_id FROM requirements WHERE id=?),project_id=(SELECT project_id FROM requirements WHERE id=?) WHERE id=?`, req, req, other)

			var spaces []string
			if err := tx.Table("projects").Pluck("space_id", &spaces).Error; err != nil {
				t.Fatal(err)
			}
			config, _ := json.Marshal(map[string]any{"WeeklyPool": true, "Schedule": "17:00", "SpaceIDs": spaces})
			input := EstablishRunInput{Environment: "test", PolicyKey: TestBenchPolicyPrefix + "reset", InitialWeekStart: "2026-11-02", ScheduledAt: cutoff, ConfigSnapshot: config, Seed: 31}
			run, _, err := store.EstablishPreparedRun(ctx, input, "reset-owner", time.Minute, nil)
			if err != nil {
				t.Fatal(err)
			}
			if phase != "frozen" {
				if err := store.SampleRun(ctx, run.ID, "reset-owner", run.FencingToken); err != nil {
					t.Fatal(err)
				}
			}
			count := func(table, where string, args ...any) int64 {
				t.Helper()
				var n int64
				if err := tx.Table(table).Where(where, args...).Count(&n).Error; err != nil {
					t.Fatal(err)
				}
				return n
			}
			if phase != "frozen" && count("product_acceptance_selections", "run_id=? AND mode='not_selected'", run.ID) == 0 {
				t.Fatal("fixture must include an unselected participant")
			}

			if n := count("product_acceptance_claims", "run_id=?", run.ID); n != 2 {
				t.Fatal("pool did not reserve both requirements", n)
			}
			// Also cover a batch in another scenario, without requiring its selection step.
			extra := input
			extra.PolicyKey = TestBenchPolicyPrefix + "other-scenario"
			second, _, err := store.EstablishRun(ctx, extra)
			if err != nil {
				t.Fatal(err)
			}
			// Real policies, production test-console batches, manual participation and ordinary tasks survive.
			formalInput := input
			formalInput.PolicyKey = "weekly-v1"
			formal, _, err := store.EstablishRun(ctx, formalInput)
			if err != nil {
				t.Fatal(err)
			}
			prodInput := input
			prodInput.Environment = "production"
			prod, _, err := store.EstablishRun(ctx, prodInput)
			if err != nil {
				t.Fatal(err)
			}
			manualReq, formalReq, normalMission := uuid.NewString(), uuid.NewString(), uuid.NewString()
			exec(`INSERT INTO product_acceptance_claims(requirement_id,source) VALUES (?,'manual')`, manualReq)
			exec(`INSERT INTO product_acceptance_claims(requirement_id,source,run_id) VALUES (?,'automatic',?)`, formalReq, formal.ID)
			exec(`INSERT INTO missions(id,task_type,status) VALUES (?,'normal','pending')`, normalMission)

			exec(`INSERT INTO product_acceptance_action_receipts(receipt_scope,scope_id,mission_id,idempotency_key,request_fingerprint,actor_id,action) VALUES ('mission',?,?,'ordinary-action','hash',?,'save')`, normalMission, normalMission, actor.UserID)
			if err := store.enqueueNotification(ctx, uuid.NewString(), "task", map[string]any{"mission_id": normalMission, "recipient_id": actor.UserID, "event_key": "ordinary", "payload": json.RawMessage(`{}`)}, time.Now()); err != nil {
				t.Fatal(err)
			}
			var mission string
			if phase == "created" {
				var selection Selection
				if err := tx.Table("product_acceptance_selections").Where("run_id=? AND requirement_id=? AND role='owner'", run.ID, req).Take(&selection).Error; err != nil {
					t.Fatal(err)
				}
				mission = uuid.NewString()
				exec(`INSERT INTO missions(id,task_type,status) VALUES (?,'acceptance','pending')`, mission)
				exec(`UPDATE product_acceptance_selections SET mission_id=?,state='created' WHERE id=?`, mission, selection.ID)
				exec(`INSERT INTO mission_acceptance_records(mission_id,selection_id,requirement_id,role,reviewer_id,execution_pd_id,assignment_state,snapshot_ids) VALUES (?,?,?,'owner',?,?,'assigned','[]')`, mission, selection.ID, req, actor.UserID, actor.UserID)
				exec(`INSERT INTO product_acceptance_action_receipts(receipt_scope,scope_id,mission_id,idempotency_key,request_fingerprint,actor_id,action) VALUES ('mission',?,?,'old-action','hash',?,'save')`, mission, mission, actor.UserID)
				if err := store.enqueueNotification(ctx, uuid.NewString(), "task", map[string]any{"mission_id": mission, "recipient_id": actor.UserID, "event_key": "legacy", "payload": json.RawMessage(`{}`)}, time.Now()); err != nil {
					t.Fatal(err)
				}
			}
			// An active batch prevents ALL clearing, and cannot partially release the other scenario.
			if n, err := store.ClearTestBenchRuns(ctx, actor, "test"); !errors.Is(err, ErrConflict) || n != 0 {
				t.Fatal("busy clear accepted", n, err)
			}
			if n := count("product_acceptance_runs", "id=?", second.ID); n != 1 {
				t.Fatal("busy clear partially deleted a scenario")
			}
			if err := store.ReleaseTestBenchLease(ctx, run, "reset-owner"); err != nil {
				t.Fatal(err)
			}
			if _, err := store.ClearTestBenchRuns(ctx, ManagementActor{UserID: actor.UserID}, "test"); !errors.Is(err, ErrForbidden) {
				t.Fatal("unprivileged clear accepted", err)
			}
			if _, err := store.ClearTestBenchRuns(ctx, actor, "production"); !errors.Is(err, ErrForbidden) {
				t.Fatal("production clear accepted", err)
			}
			// Inject a dependency failure after tasks/receipts have been changed: rollback must restore all of them.
			exec(`CREATE FUNCTION clear_pool_reject_probe() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'clear pool unavailable'; END $$;
                CREATE TRIGGER clear_pool_reject_probe BEFORE DELETE ON product_acceptance_claims FOR EACH ROW EXECUTE FUNCTION clear_pool_reject_probe()`)
			if n, err := store.ClearTestBenchRuns(ctx, actor, "test"); err == nil || n != 0 {
				t.Fatal("failed clear reported success", n, err)
			}
			if n := count("product_acceptance_claims", "run_id=?", run.ID); n != 2 {
				t.Fatal("failed clear released participation", n)
			}
			if mission != "" && count("missions", "id=? AND deleted_at IS NULL", mission) != 1 {
				t.Fatal("failed clear archived task")
			}
			exec(`DROP TRIGGER clear_pool_reject_probe ON product_acceptance_claims; DROP FUNCTION clear_pool_reject_probe()`)
			if n, err := store.ClearTestBenchRuns(ctx, actor, "test"); err != nil || n != 2 {
				t.Fatal("clear failed", n, err)
			}
			for _, table := range []string{"product_acceptance_runs", "product_acceptance_run_candidates", "product_acceptance_claims", "product_acceptance_selections"} {
				field := "run_id"
				if table == "product_acceptance_runs" {
					field = "id"
				}
				if n := count(table, field+" IN (?,?)", run.ID, second.ID); n != 0 {
					t.Fatal("batch data remains", table, n)
				}
			}
			if mission != "" {
				if n := count("missions", "id=? AND deleted_at IS NOT NULL", mission); n != 1 {
					t.Fatal("test mission not archived")
				}
				if n := count("mission_acceptance_records", "mission_id=?", mission); n != 0 {
					t.Fatal("task record remains")
				}
				if n := count("product_acceptance_action_receipts", "mission_id=? OR response->>'mission_id'=?", mission, mission); n != 0 {
					t.Fatal("batch task receipts remain", n)
				}
			}
			if count("product_acceptance_runs", "id IN (?,?)", formal.ID, prod.ID) != 2 || count("product_acceptance_claims", "requirement_id IN (?,?)", manualReq, formalReq) != 2 || count("missions", "id=? AND deleted_at IS NULL", normalMission) != 1 {
				t.Fatal("clear touched unrelated business")
			}

			if count("product_acceptance_action_receipts", "mission_id=? OR response->>'mission_id'=?", normalMission, normalMission) != 2 {
				t.Fatal("ordinary task receipts removed")
			}
			if count("requirements", "id IN (?,?)", req, other) != 2 || count("product_acceptance_snapshots", "requirement_id IN (?,?)", req, other) != 2 {
				t.Fatal("source requirements or report evidence removed")
			}
			if n, err := store.ClearTestBenchRuns(ctx, actor, "test"); err != nil || n != 0 {
				t.Fatal("empty clear is not idempotent", n, err)
			}
			replacement, created, err := store.EstablishPreparedRun(ctx, input, "rerun-owner", time.Minute, nil)
			if err != nil || !created || replacement.ID == run.ID {
				t.Fatal("same scenario cannot rerun", created, err)
			}
			if n := count("product_acceptance_run_candidates", "run_id=? AND requirement_id IN (?,?)", replacement.ID, req, other); n != 2 {
				t.Fatal("original requirements failed to reenter pool", n)
			}
			if err := store.SampleRun(ctx, replacement.ID, "rerun-owner", replacement.FencingToken); err != nil {
				t.Fatal("rerun cannot sample", err)
			}
		})
	}
}
