package productacceptance

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Every table is transaction-local: this test never changes application rows
// or shared schema, even when the connection points at a development database.
func TestResultSelectionCompletesTaskAtomicallyPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_AUTO_COMPLETE_TEST_DSN")
	if dsn == "" {
		t.Skip("requires development PostgreSQL connection; uses temporary tables only")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	for _, tc := range []struct {
		name                                    string
		result                                  Result
		same, fail, forbidden, stale, completed bool
	}{
		{name: "completed correction", result: Passed, completed: true}, {name: "completed same result", result: Passed, completed: true, same: true}, {name: "completed correction failure", result: Passed, completed: true, fail: true}, {name: "completed wrong reviewer", result: Passed, completed: true, forbidden: true}, {name: "completed stale result", result: Passed, completed: true, stale: true},
		{name: "not required", result: NotRequired}, {name: "passed", result: Passed}, {name: "conditional", result: ConditionalPassed}, {name: "failed", result: Failed},
		{name: "same legacy result", result: Passed, same: true}, {name: "completion event failure", result: Passed, fail: true},
		{name: "wrong reviewer", result: Passed, forbidden: true}, {name: "stale result", result: Passed, stale: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tx := db.Begin()
			if tx.Error != nil {
				t.Fatal(tx.Error)
			}
			defer tx.Rollback()
			exec := func(q string, args ...any) {
				t.Helper()
				if err := tx.Exec(q, args...).Error; err != nil {
					t.Fatal(err)
				}
			}
			exec(`CREATE TEMP TABLE missions(id uuid PRIMARY KEY,task_type text,status text,started_at timestamptz,completed_at timestamptz,updated_at timestamptz,updated_by uuid,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE mission_acceptance_records(mission_id uuid PRIMARY KEY,selection_id uuid,requirement_id uuid,role text,reviewer_id uuid,execution_pd_id uuid,assignment_state text,snapshot_ids jsonb,explanation text NOT NULL DEFAULT '',result text,result_version bigint DEFAULT 0,updated_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE product_acceptance_action_receipts(id uuid DEFAULT gen_random_uuid(),receipt_scope text,scope_id uuid,mission_id uuid,idempotency_key text,request_fingerprint text,actor_id uuid,action text,response jsonb DEFAULT '{}',reason text,old_result text,new_result text,result_version bigint,event_id uuid,created_at timestamptz,explanation text NOT NULL DEFAULT '',UNIQUE(receipt_scope,scope_id,idempotency_key)) ON COMMIT DROP;
CREATE TEMP TABLE acceptance_completion_events(id uuid PRIMARY KEY,event_type text) ON COMMIT DROP;`)
			mission, reviewer, req := uuid.NewString(), uuid.NewString(), uuid.NewString()
			exec(`INSERT INTO missions(id,task_type,status) VALUES (?,'acceptance','pending')`, mission)
			exec(`INSERT INTO mission_acceptance_records(mission_id,requirement_id,reviewer_id,assignment_state) VALUES (?,?,?,'assigned')`, mission, req, reviewer)
			if tc.same {
				exec(`UPDATE mission_acceptance_records SET result='passed' WHERE mission_id=?`, mission)
			}
			if tc.completed {
				exec(`UPDATE missions SET status='completed',completed_at=now() WHERE id=?`, mission)
				initialResult := Failed
				if tc.same {
					initialResult = Passed
				}
				exec(`UPDATE mission_acceptance_records SET result=?,result_version=2 WHERE mission_id=?`, initialResult, mission)
			}
			var originalCompletion *time.Time
			if err := tx.Raw("SELECT completed_at FROM missions WHERE id=?", mission).Row().Scan(&originalCompletion); err != nil {
				t.Fatal(err)
			}
			actor := reviewer
			if tc.forbidden {
				actor = uuid.NewString()
			}
			input := ResultInput{MissionID: mission, ActorID: actor, Result: tc.result, ExpectedVersion: 0, IdempotencyKey: strings.Repeat("k", 200)}
			if tc.result == NotRequired {
				input.Explanation = "无需产品方案"
			}
			if tc.completed {
				input.ExpectedVersion = 2
			}
			if tc.stale {
				input.ExpectedVersion = 3
			}
			writer := func(bound *gorm.DB, event Event) error {
				if err := bound.Exec(`INSERT INTO acceptance_completion_events VALUES (?,?)`, event.ID, event.Type).Error; err != nil {
					return err
				}
				if tc.fail && (tc.completed || event.Type == "product_acceptance.task_completed") {
					return errors.New("completion outbox failed")
				}
				return nil
			}
			store := NewStore(tx)
			_, err := store.SaveResult(context.Background(), input, writer)
			var state struct {
				Status string

				CompletedAt *string
			}
			if e := tx.Table("missions").Where("id=?", mission).Take(&state).Error; e != nil {
				t.Fatal(e)
			}
			if tc.fail || tc.forbidden || tc.stale {
				expectedStatus := "pending"
				if tc.completed {
					expectedStatus = "completed"
				}
				if err == nil || state.Status != expectedStatus {
					t.Fatalf("failed write did not roll back: %+v %v", state, err)
				}
				for _, table := range []string{"product_acceptance_action_receipts", "acceptance_completion_events"} {
					var count int64
					tx.Table(table).Count(&count)
					if count != 0 {
						t.Fatalf("partial %s write", table)
					}
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if state.Status != "completed" || state.CompletedAt == nil {
				t.Fatalf("selection did not complete task: %+v", state)
			}
			var events []string
			tx.Table("acceptance_completion_events").Order("ctid").Pluck("event_type", &events)
			want := []string{"product_acceptance.result_confirmed", "product_acceptance.task_completed"}
			if tc.completed {
				want = []string{"product_acceptance.result_changed"}
			}
			if tc.same {
				want = []string{"product_acceptance.task_completed"}
				if tc.completed {
					want = nil
				}
			}
			if tc.completed {
				var completion *time.Time
				if err := tx.Raw("SELECT completed_at FROM missions WHERE id=?", mission).Row().Scan(&completion); err != nil || completion == nil || !completion.Equal(*originalCompletion) {
					t.Fatalf("result correction changed completion time: %v %v", completion, err)
				}
			}
			if strings.Join(events, ",") != strings.Join(want, ",") {
				t.Fatalf("events=%v", events)
			}
			if _, err = store.SaveResult(context.Background(), input, writer); err != nil {
				t.Fatalf("retry: %v", err)
			}
			var count int64
			tx.Table("acceptance_completion_events").Count(&count)
			if count != int64(len(want)) {
				t.Fatal("retry duplicated completion")
			}
			if tc.result == NotRequired {
				var saved Record
				if err := tx.Where("mission_id=?", mission).Take(&saved).Error; err != nil || saved.Explanation != input.Explanation {
					t.Fatalf("explanation not persisted: %+v %v", saved, err)
				}
				corrected := input
				corrected.Explanation = "无需产品方案，补充业务说明"
				corrected.ExpectedVersion = saved.ResultVersion
				corrected.IdempotencyKey = "correct-explanation"
				out, err := store.SaveResult(context.Background(), corrected, writer)
				if err != nil || !out.Changed || out.ResultVersion != saved.ResultVersion+1 {
					t.Fatalf("explanation correction: %+v %v", out, err)
				}
				var historyReason string
				if err := tx.Table("product_acceptance_action_receipts").Where("receipt_scope='result_history' AND mission_id=? AND result_version=?", mission, out.ResultVersion).Pluck("explanation", &historyReason).Error; err != nil || historyReason != corrected.Explanation {
					t.Fatalf("missing explanation history: %s %v", historyReason, err)
				}
			}
		})
	}
}
