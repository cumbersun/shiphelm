package taskprogress

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	bugv1 "gateai_aicp/packages/data-platform-contract/bugprogress/v1"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// All relations are connection-local temporary tables. The migration is
// applied only after removing public qualifiers and setting pg_temp exclusively.
func bugIntegrationDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("TASK_PROGRESS_POSTGRES_TEST_DSN")
	if dsn == "" {
		t.Skip("TASK_PROGRESS_POSTGRES_TEST_DSN is not set")
	}
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal("cannot connect to integration database")
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	pool.SetMaxOpenConns(1)
	pool.SetMaxIdleConns(1)
	t.Cleanup(func() { _ = pool.Close() })
	for _, sql := range []string{
		`SET search_path TO pg_temp`,
		`CREATE TEMP TABLE bugs (id uuid PRIMARY KEY,bug_no text,space_id uuid,requirement_id uuid,project_id uuid,primary_business_id text NOT NULL DEFAULT '',status text,severity text,discovery_phase text,created_at timestamptz,updated_at timestamptz DEFAULT NOW(),deleted_at timestamptz)`,
		`CREATE TEMP TABLE requirements (id uuid PRIMARY KEY,project_id uuid,status text,deleted_at timestamptz)`,
		`CREATE TEMP TABLE projects (id uuid PRIMARY KEY,space_id uuid,deleted_at timestamptz)`,
		`CREATE TEMP TABLE space_business (business_id text,space_id uuid,created_at timestamptz,deleted_at timestamptz)`,
		`CREATE TEMP TABLE parent_business_info (id uuid,business_id text,space_id uuid)`,
		`CREATE TEMP TABLE work_items (id uuid PRIMARY KEY,assignee_user_id text,status text,deleted_at timestamptz)`,
		`CREATE TEMP TABLE bug_work_items (bug_id uuid,work_item_id uuid)`,
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile("../../sql/migrations/add_bug_progress_engine.sql")
	if err != nil {
		t.Fatal(err)
	}
	schema := strings.ReplaceAll(string(raw), "public.", "")
	schema = strings.ReplaceAll(schema, "CREATE TABLE IF NOT EXISTS", "CREATE TEMP TABLE IF NOT EXISTS")
	schema = strings.ReplaceAll(strings.ReplaceAll(schema, "BEGIN;", ""), "COMMIT;", "")
	if err := db.Exec(schema).Error; err != nil {
		t.Fatal(err)
	}
	// Prove re-applying the additive migration is safe.
	if err := db.Exec(schema).Error; err != nil {
		t.Fatal(err)
	}
	r := validBugResult()
	if err := db.Exec(`INSERT INTO bugs(id,bug_no,space_id,status,severity,discovery_phase,created_at) VALUES (?::uuid,'BUG-1',?::uuid,'new','blocker','prod',?)`, r.BugID, r.WorkspaceID, r.Result.EvaluatedAt.Add(-time.Hour)).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO work_items VALUES ('40000000-0000-4000-8000-000000000001',?,'completed',NULL)`, r.Result.NextHandlerUserIDs[0]).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO bug_work_items VALUES (?::uuid,'40000000-0000-4000-8000-000000000001')`, r.BugID).Error; err != nil {
		t.Fatal(err)
	}
	return db
}

func bugCount(t *testing.T, db *gorm.DB, table string) int64 {
	t.Helper()
	var n int64
	if err := db.Table(table).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	return n
}

func TestBugLinkedWorkItemPostgresIntegration(t *testing.T) {
	db := bugIntegrationDB(t)
	s := NewService(db, nil)
	r := validBugResult()
	ctx := context.Background()
	for _, deleted := range []bool{false, true} {
		if err := db.Transaction(func(tx *gorm.DB) error {
			bound := s.WithTransaction(tx, nil)
			before, err := bound.CaptureBugWorkItemMutation(ctx, "40000000-0000-4000-8000-000000000001")
			if err != nil {
				return err
			}
			if before == nil {
				t.Fatal("linked Bug missing")
			}
			if deleted {
				err = tx.Exec(`UPDATE work_items SET deleted_at=NOW()`).Error
			} else {
				err = tx.Exec(`UPDATE work_items SET assignee_user_id='30000000-0000-4000-8000-000000000002'`).Error
			}
			if err != nil {
				return err
			}
			return bound.CompleteBugMutation(ctx, before, r.BugID, time.Now())
		}); err != nil {
			t.Fatal(err)
		}
	}
	c, err := s.GetBugContext(ctx, r.BugID)
	if err != nil {
		t.Fatal(err)
	}
	if c.ProgressRevision != 3 || len(c.AssigneeUserIDs) != 0 || bugCount(t, db, "bug_progress_trigger_outbox") != 2 {
		t.Fatalf("context=%+v", c)
	}
	var payloads []struct{ EventPayload []byte }
	if err := db.Raw(`SELECT event_payload FROM bug_progress_trigger_outbox ORDER BY created_at`).Scan(&payloads).Error; err != nil {
		t.Fatal(err)
	}
	var first, second bugv1.Event
	if err := json.Unmarshal(payloads[0].EventPayload, &first); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(payloads[1].EventPayload, &second); err != nil {
		t.Fatal(err)
	}
	if first.OldAssigneeUserIDs[0] == first.NewAssigneeUserIDs[0] || len(second.NewAssigneeUserIDs) != 0 || second.OldAssigneeUserIDs[0] != first.NewAssigneeUserIDs[0] {
		t.Fatal("event handler transition lost")
	}
}

func TestBugAbeePostgresIntegration(t *testing.T) {
	db := bugIntegrationDB(t)
	metricLabels := map[string]string{"schedule": "immediate", "outcome": "published"}
	beforeLag := bugMetricValue(t, "aicp_bug_progress_abee_receipt_lag_seconds", metricLabels, "count")
	s := NewService(db, nil)
	s.EnableBugAbee()
	store := &fakeBugCommentStore{}
	w := NewBugAbeeWorker(db, nil)
	w.comments = store
	ctx := context.Background()
	r := validBugResult()
	// Use an already due instant regardless of the integration run's date.
	r.ContextFetchedAt = time.Now().UTC().Add(-time.Minute)
	r.Result.EvaluatedAt = r.ContextFetchedAt
	for _, reason := range []string{"依据 A", "依据 B", "依据 A"} {
		r.Result.ReasonText = reason
		r.CalculationID = uuid.NewString()
		if _, err := s.PutBugResult(ctx, r.BugID, r); err != nil {
			t.Fatal(err)
		}
		if worked, err := w.ProcessOnce(ctx); err != nil || !worked {
			t.Fatalf("worked=%v err=%v", worked, err)
		}
		r.EngineGeneration++
	}
	if len(store.docs) != 3 {
		t.Fatalf("A -> B -> A must publish three intents, got %d", len(store.docs))
	}
	if bugMetricValue(t, "aicp_bug_progress_abee_receipt_lag_seconds", metricLabels, "count") != beforeLag+3 {
		t.Fatal("persisted not-before was not observed for committed publications")
	}
	var current struct {
		AbeeCommentID, LastPublishedSemanticHash, AbeeProjectionStatus string
		AbeePublishedAt                                                *time.Time
	}
	if err := db.Table("bug_progress_current").Scan(&current).Error; err != nil {
		t.Fatal(err)
	}
	if current.AbeeCommentID == "" || current.AbeePublishedAt == nil || current.AbeeProjectionStatus != "SUCCEEDED" {
		t.Fatalf("receipt=%+v", current)
	}
	// Same semantic result retains its locator and creates no new intent.
	r.CalculationID = uuid.NewString()
	got, err := s.PutBugResult(ctx, r.BugID, r)
	if err != nil || got.AbeeCommentID != current.AbeeCommentID {
		t.Fatalf("result=%+v err=%v", got, err)
	}
	if worked, err := w.ProcessOnce(ctx); err != nil || worked {
		t.Fatalf("duplicate delivery: worked=%v err=%v", worked, err)
	}
	// A scheduled publication cannot be delivered early and is cancelled by close.
	r.EngineGeneration++
	r.CalculationID = uuid.NewString()
	r.Result.ReasonText = "挂起依据"
	if _, err := s.PutBugResult(ctx, r.BugID, r); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`UPDATE bug_progress_abee_outbox SET send_not_before=NOW()+INTERVAL '1 hour' WHERE state='PENDING'`).Error; err != nil {
		t.Fatal(err)
	}
	if worked, err := w.ProcessOnce(ctx); err != nil || worked {
		t.Fatalf("early publication: worked=%v err=%v", worked, err)
	}
	if err := db.Transaction(func(tx *gorm.DB) error {
		bound := s.WithTransaction(tx, nil)
		before, err := bound.CaptureBugMutation(ctx, r.BugID)
		if err != nil {
			return err
		}
		if err := tx.Exec(`UPDATE bugs SET status='closed'`).Error; err != nil {
			return err
		}
		return bound.CompleteBugMutation(ctx, before, r.BugID, time.Now())
	}); err != nil {
		t.Fatal(err)
	}
	var pending int64
	if err := db.Table("bug_progress_abee_outbox").Where("state IN ('PENDING','RUNNING','FAILED_RETRYABLE')").Count(&pending).Error; err != nil {
		t.Fatal(err)
	}
	if pending != 0 {
		t.Fatal("close left a pending publication")
	}
}

func TestBugAbeeUncertainReceiptPostgresIntegration(t *testing.T) {
	for _, scenario := range []string{"return-to-A", "close", "unpublished-B"} {
		t.Run(scenario, func(t *testing.T) {
			db := bugIntegrationDB(t)
			s := NewService(db, nil)
			s.EnableBugAbee()
			store := &fakeBugCommentStore{}
			worker := NewBugAbeeWorker(db, nil)
			worker.comments = store
			ctx := context.Background()
			r := validBugResult()
			r.ContextFetchedAt = time.Now().UTC().Add(-time.Minute)
			r.Result.EvaluatedAt = r.ContextFetchedAt
			r.Result.ReasonText = "依据 A"
			if _, err := s.PutBugResult(ctx, r.BugID, r); err != nil {
				t.Fatal(err)
			}
			if worked, err := worker.ProcessOnce(ctx); err != nil || !worked {
				t.Fatalf("A: %v %v", worked, err)
			}
			hashA := bugSemanticHash(r.Result)
			r.EngineGeneration++
			r.CalculationID = uuid.NewString()
			r.Result.ReasonText = "依据 B"
			if _, err := s.PutBugResult(ctx, r.BugID, r); err != nil {
				t.Fatal(err)
			}
			// The trigger and function live in pg_temp; no business relation is touched.
			if err := db.Exec(`CREATE FUNCTION pg_temp.reject_bug_receipt() RETURNS trigger LANGUAGE plpgsql AS $body$
			BEGIN IF NEW.engine_generation=2 AND NEW.state='SUCCEEDED' THEN RAISE EXCEPTION 'injected receipt failure'; END IF; RETURN NEW; END; $body$;
			CREATE TRIGGER reject_bug_receipt BEFORE UPDATE ON bug_progress_abee_outbox FOR EACH ROW EXECUTE FUNCTION pg_temp.reject_bug_receipt()`).Error; err != nil {
				t.Fatal(err)
			}
			if scenario == "unpublished-B" {
				store.err = errors.New("Mongo unavailable")
			}
			if worked, err := worker.ProcessOnce(ctx); !worked || err == nil {
				t.Fatalf("expected failed B receipt: %v %v", worked, err)
			}
			store.err = nil
			if err := db.Exec(`DROP TRIGGER reject_bug_receipt ON bug_progress_abee_outbox; UPDATE bug_progress_abee_outbox SET available_at=NOW()+INTERVAL '1 hour' WHERE engine_generation=2`).Error; err != nil {
				t.Fatal(err)
			}
			if scenario == "close" {
				if err := db.Transaction(func(tx *gorm.DB) error {
					bound := s.WithTransaction(tx, nil)
					before, err := bound.CaptureBugMutation(ctx, r.BugID)
					if err != nil {
						return err
					}
					if err := tx.Exec(`UPDATE bugs SET status='closed'`).Error; err != nil {
						return err
					}
					return bound.CompleteBugMutation(ctx, before, r.BugID, time.Now())
				}); err != nil {
					t.Fatal(err)
				}
			} else {
				r.EngineGeneration++
				r.CalculationID = uuid.NewString()
				r.Result.ReasonText = "依据 A"
				if got, err := s.PutBugResult(ctx, r.BugID, r); err != nil || got.AbeeProjectionStatus != "PENDING" {
					t.Fatalf("A must wait for B receipt: %+v %v", got, err)
				}
			}
			if worked, err := worker.ProcessOnce(ctx); err != nil || worked {
				t.Fatalf("new publication overtook uncertain B: %v %v", worked, err)
			}
			if err := db.Exec(`UPDATE bug_progress_abee_outbox SET available_at=NOW()-INTERVAL '1 minute' WHERE engine_generation=2`).Error; err != nil {
				t.Fatal(err)
			}
			for i := 0; i < 2; i++ {
				if _, err := worker.ProcessOnce(ctx); err != nil {
					t.Fatal(err)
				}
			}
			var current struct{ CalculationState, LastPublishedSemanticHash, AbeeProjectionStatus, AbeeCommentID string }
			if err := db.Table("bug_progress_current").Scan(&current).Error; err != nil {
				t.Fatal(err)
			}
			wantCount := 3
			if scenario == "close" {
				wantCount = 2
				if current.CalculationState != bugv1.StateRemoved || current.AbeeProjectionStatus != "CANCELLED" {
					t.Fatalf("close revived: %+v", current)
				}
			} else {
				if current.LastPublishedSemanticHash != hashA || current.AbeeProjectionStatus != "SUCCEEDED" {
					t.Fatalf("A not reconciled: %+v", current)
				}
				if scenario == "unpublished-B" {
					wantCount = 1
				}
			}
			if len(store.docs) != wantCount {
				t.Fatalf("publications=%d want=%d", len(store.docs), wantCount)
			}
			var pending int64
			if err := db.Table("bug_progress_abee_outbox").Where("state IN ('PENDING','RUNNING','FAILED_RETRYABLE')").Count(&pending).Error; err != nil {
				t.Fatal(err)
			}
			if pending != 0 {
				t.Fatalf("unsettled intents=%d", pending)
			}
		})
	}
}

func TestBugResultPostgresIntegration(t *testing.T) {
	db := bugIntegrationDB(t)
	s := NewService(db, nil)
	s.EnableBugAbee()
	ctx := context.Background()
	r := validBugResult()
	c, err := s.GetBugContext(ctx, r.BugID)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.AssigneeUserIDs) != 1 {
		t.Fatal("completed work item must still supply Bug assignee")
	}
	got, err := s.PutBugResult(ctx, r.BugID, r)
	if err != nil {
		t.Fatal(err)
	}
	retry, err := s.PutBugResult(ctx, r.BugID, r)
	if err != nil || !retry.Replayed || retry.ResultID != got.ResultID {
		t.Fatalf("replay=%+v err=%v", retry, err)
	}
	if bugCount(t, db, "bug_progress_result_history") != 1 || bugCount(t, db, "bug_progress_abee_outbox") != 1 {
		t.Fatal("duplicate history or intent")
	}
	conflict := r
	conflict.Result.ReasonText = "different"
	if _, err := s.PutBugResult(ctx, r.BugID, conflict); !errors.Is(err, ErrConflict) {
		t.Fatalf("reused calculation err=%v", err)
	}
	wrong := r
	wrong.WorkspaceID = "20000000-0000-4000-8000-000000000002"
	if _, err := s.PutBugResult(ctx, r.BugID, wrong); !errors.Is(err, ErrForbidden) {
		t.Fatalf("wrong space err=%v", err)
	}
	wrong = r
	wrong.Result.NextHandlerUserIDs = []string{}
	if _, err := s.PutBugResult(ctx, r.BugID, wrong); !errors.Is(err, ErrConflict) {
		t.Fatalf("wrong handlers err=%v", err)
	}
	// Simulate a successful external receipt, then an unchanged recomputation.
	hash := bugSemanticHash(r.Result)
	if err := db.Exec(`UPDATE bug_progress_current SET last_published_semantic_hash=?,abee_comment_id='comment-1',abee_projection_status='SUCCEEDED'; UPDATE bug_progress_abee_outbox SET state='SUCCEEDED'`, hash).Error; err != nil {
		t.Fatal(err)
	}
	r.CalculationID = "calc-2"
	r.EngineGeneration = 2
	r.Result.EvaluatedAt = r.Result.EvaluatedAt.Add(time.Minute)
	got, err = s.PutBugResult(ctx, r.BugID, r)
	if err != nil || got.AbeeCommentID != "comment-1" || bugCount(t, db, "bug_progress_abee_outbox") != 1 {
		t.Fatalf("unchanged result=%+v err=%v", got, err)
	}
	old := validBugResult()
	old.CalculationID = "old-unseen"
	if _, err := s.PutBugResult(ctx, r.BugID, old); !errors.Is(err, ErrConflict) {
		t.Fatalf("old generation err=%v", err)
	}
	if err := db.Exec(`UPDATE bugs SET progress_revision=2,status='closed'`).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.PutBugResult(ctx, r.BugID, r); !errors.Is(err, ErrConflict) {
		t.Fatalf("old source revision err=%v", err)
	}
	r.SourceRevision = 2
	r.Result.SourceRevision = 2
	r.EngineGeneration = 3
	r.CalculationID = "closed"
	if _, err := s.PutBugResult(ctx, r.BugID, r); !errors.Is(err, ErrInvalidResult) {
		t.Fatalf("closed action err=%v", err)
	}
	r.Result = bugv1.Result{RuleID: "B01", RuleVersion: "bug-v1", Urgency: "NONE", ActionCode: "NONE", NextHandlerUserIDs: c.AssigneeUserIDs, SourceRevision: 2, CalculationState: bugv1.StateRemoved, EvaluatedAt: r.ContextFetchedAt.Add(2 * time.Minute)}
	if _, err := s.PutBugResult(ctx, r.BugID, r); err != nil {
		t.Fatal(err)
	}
	var state string
	db.Raw(`SELECT calculation_state FROM bug_progress_current`).Scan(&state)
	if state != bugv1.StateRemoved {
		t.Fatal("removed watermark missing")
	}
}

func TestBugMutationAndScanPostgresIntegration(t *testing.T) {
	db := bugIntegrationDB(t)
	s := NewService(db, nil)
	ctx := context.Background()
	r := validBugResult()
	at := r.Result.EvaluatedAt
	rollback := errors.New("rollback mutation")
	mutate := func(tx *gorm.DB) error {
		svc := s.WithTransaction(tx, nil)
		before, err := svc.CaptureBugMutation(ctx, r.BugID)
		if err != nil {
			return err
		}
		if err := tx.Exec(`UPDATE bugs SET status='suspended' WHERE id=?::uuid`, r.BugID).Error; err != nil {
			return err
		}
		return svc.CompleteBugMutation(ctx, before, r.BugID, at)
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := mutate(tx); err != nil {
			return err
		}
		return rollback
	})
	if !errors.Is(err, rollback) || bugCount(t, db, "bug_progress_trigger_outbox") != 0 {
		t.Fatalf("rollback=%v", err)
	}
	if err := db.Transaction(mutate); err != nil {
		t.Fatal(err)
	}
	c, err := s.GetBugContext(ctx, r.BugID)
	if err != nil || c.ProgressRevision != 2 || c.LastSuspendedAt == nil || !c.LastSuspendedAt.Equal(at) {
		t.Fatalf("context=%+v err=%v", c, err)
	}
	if err := db.Transaction(mutate); err != nil {
		t.Fatal(err)
	}
	if bugCount(t, db, "bug_progress_trigger_outbox") != 1 {
		t.Fatal("no-op mutation emitted event")
	}
	var row struct{ EventPayload []byte }
	if err := db.Raw(`SELECT event_payload FROM bug_progress_trigger_outbox`).Scan(&row).Error; err != nil {
		t.Fatal(err)
	}
	var event bugv1.Event
	if err := json.Unmarshal(row.EventPayload, &event); err != nil {
		t.Fatal(err)
	}
	if err := event.Validate(); err != nil {
		t.Fatal(err)
	}
	if event.ProgressRevision != 2 || event.BugID != r.BugID || len(event.NewAssigneeUserIDs) != 1 {
		t.Fatalf("event=%+v", event)
	}
	page, err := s.ScanBugs(ctx, bugv1.ScanRequest{ScanAt: at.Add(time.Hour), Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].BugID != r.BugID || page.UpperBound == "" {
		t.Fatalf("page=%+v", page)
	}
}

// The real PostgreSQL path validates the receipt mapping and both enqueue and
// publication deduplication. Mongo is a fake; every table is connection-local.
func TestBugAbeeDailyReminderPostgresIntegration(t *testing.T) {
	for _, suspended := range []bool{false, true} {
		name := "normal"
		if suspended {
			name = "suspended"
		}
		t.Run(name, func(t *testing.T) {
			db := bugIntegrationDB(t)
			s := NewService(db, nil)
			s.EnableBugAbee()
			w := NewBugAbeeWorker(db, nil)
			comments := &fakeBugCommentStore{}
			w.comments = comments
			r := reminderResult(suspended, true)
			// Historical evaluation dates keep the real delivery worker's clock
			// independent of when this test is executed.
			zone := time.FixedZone("Asia/Shanghai", 8*60*60)
			today := time.Now().In(zone)
			eight := time.Date(today.Year(), today.Month(), today.Day(), 8, 0, 0, 0, zone).AddDate(0, 0, -2)
			r.Result.EvaluatedAt = eight.Add(-time.Minute)
			if suspended {
				if err := db.Exec(`UPDATE bugs SET status='suspended'`).Error; err != nil {
					t.Fatal(err)
				}
			} else {
				deadline := eight.Add(-time.Hour)
				r.Result.DeadlineAt = &deadline
			}
			put := func(at time.Time) *bugv1.ResultResponse {
				t.Helper()
				r.Result.EvaluatedAt, r.ContextFetchedAt = at, at
				r.CalculationID = uuid.NewString()
				got, err := s.PutBugResult(context.Background(), r.BugID, r)
				if err != nil {
					t.Fatal(err)
				}
				r.EngineGeneration++
				return got
			}
			deliver := func(want bool) {
				t.Helper()
				worked, err := w.ProcessOnce(context.Background())
				if err != nil || worked != want {
					t.Fatalf("delivery worked=%v want=%v err=%v", worked, want, err)
				}
			}
			receiptAt := func(at time.Time) {
				t.Helper()
				// Simulate publication on the frozen test calendar only.
				if err := db.Exec(`UPDATE bug_progress_current SET abee_published_at=?`, at).Error; err != nil {
					t.Fatal(err)
				}
			}
			put(eight.Add(-time.Minute))
			var due time.Time
			if err := db.Raw(`SELECT send_not_before FROM bug_progress_abee_outbox WHERE state='PENDING'`).Scan(&due).Error; err != nil {
				t.Fatal(err)
			}
			if !due.Equal(eight.Add(-time.Minute)) {
				t.Fatalf("changed result delayed until %v", due)
			}
			deliver(true)
			receiptAt(eight.Add(-time.Minute))
			put(eight)
			deliver(false) // The immediate conclusion earlier today already counts.

			nextDay := eight.AddDate(0, 0, 1)
			put(nextDay.Add(-time.Minute))
			deliver(false)
			wantStatus, wantComments := "PENDING", 2
			if suspended {
				wantStatus, wantComments = "SUCCEEDED", 1
			}
			if got := put(nextDay); got.AbeeProjectionStatus != wantStatus {
				t.Fatalf("daily reminder not queued: %+v", got)
			}
			if got := put(nextDay.Add(5 * time.Minute)); got.AbeeProjectionStatus != wantStatus {
				t.Fatalf("pending reminder lost: %+v", got)
			}
			if n := bugCount(t, db, "bug_progress_abee_outbox"); n != int64(wantComments) {
				t.Fatalf("five-minute scan duplicated intent: %d", n)
			}
			deliver(!suspended)
			if !suspended {
				receiptAt(nextDay.Add(5 * time.Minute))
			}
			put(nextDay.Add(10 * time.Minute))
			deliver(false)
			if comments.calls != wantComments {
				t.Fatalf("comments=%d want=%d", comments.calls, wantComments)
			}

			// A real conclusion change remains immediate, even after today's reminder.
			r.Result.ReasonText = "字段调整后的新依据"
			put(nextDay.Add(15 * time.Minute))
			deliver(true)
			receiptAt(nextDay.Add(15 * time.Minute))
			if comments.calls != wantComments+1 {
				t.Fatalf("changed conclusion suppressed: %d", comments.calls)
			}
			if suspended {
				r.Result.RuleID, r.Result.Urgency, r.Result.ActionRequired = "B02", "GREEN", false
				r.Result.ResultType, r.Result.ActionCode, r.Result.ActionText = "NO_ACTION", "NONE", ""
				r.Result.ReasonText = "挂起未超过两周"
			} else {
				deadline := nextDay.AddDate(0, 0, 3)
				r.Result.DeadlineAt, r.Result.Urgency = &deadline, "YELLOW"
				r.Result.ReasonText = "仍在修复时限内"
			}
			put(nextDay.Add(20 * time.Minute))
			deliver(true)
			receiptAt(nextDay.Add(20 * time.Minute))
			put(nextDay.AddDate(0, 0, 1))
			deliver(false)
			if comments.calls != wantComments+2 {
				t.Fatalf("within-limit Bug received a daily reminder: %d", comments.calls)
			}
		})
	}
}

func TestBugAbeeOfflineYellowPostgresIntegration(t *testing.T) {
	db := bugIntegrationDB(t)
	s := NewService(db, nil)
	s.EnableBugAbee()
	w := NewBugAbeeWorker(db, nil)
	comments := &fakeBugCommentStore{}
	w.comments = comments
	r := reminderResult(false, false)
	zone := time.FixedZone("Asia/Shanghai", 8*60*60)
	today := time.Now().In(zone)
	start := time.Date(today.Year(), today.Month(), today.Day(), 8, 0, 0, 0, zone).AddDate(0, 0, -2)
	deadline := start.Add(48 * time.Hour)
	r.Result.DeadlineAt = &deadline
	r.Result.Sources["discoveryPhase"] = "test"
	if err := db.Exec(`UPDATE bugs SET discovery_phase='test'`).Error; err != nil {
		t.Fatal(err)
	}
	put := func(at time.Time, want string) {
		t.Helper()
		r.Result.EvaluatedAt, r.ContextFetchedAt = at, at
		r.CalculationID = uuid.NewString()
		got, err := s.PutBugResult(context.Background(), r.BugID, r)
		if err != nil || got.AbeeProjectionStatus != want {
			t.Fatalf("result=%+v want=%s err=%v", got, want, err)
		}
		r.EngineGeneration++
	}
	deliver := func(at time.Time, want bool) {
		t.Helper()
		worked, err := w.ProcessOnce(context.Background())
		if err != nil || worked != want {
			t.Fatalf("delivery worked=%v want=%v err=%v", worked, want, err)
		}
		if want {
			// Match the persisted receipt to the frozen evaluation calendar.
			if err := db.Exec(`UPDATE bug_progress_current SET abee_published_at=?`, at).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	put(start, "PENDING")
	put(start.Add(5*time.Minute), "PENDING")
	if n := bugCount(t, db, "bug_progress_abee_outbox"); n != 1 {
		t.Fatalf("pending scans created %d intents", n)
	}
	deliver(start.Add(5*time.Minute), true)
	put(start.Add(10*time.Minute), "SUCCEEDED")
	deliver(start.Add(10*time.Minute), false)
	nextDay := start.AddDate(0, 0, 1)
	put(nextDay, "SUCCEEDED")
	deliver(nextDay, false)
	if comments.calls != 1 {
		t.Fatalf("unchanged yellow published %d comments", comments.calls)
	}

	// A changed basis still publishes immediately while the Bug remains yellow.
	r.Result.ReasonText = "字段调整后的新依据"
	r.TriggerCause = bugv1.CauseFieldChanged
	put(nextDay.Add(5*time.Minute), "PENDING")
	deliver(nextDay.Add(5*time.Minute), true)
	r.TriggerCause = bugv1.CauseScan
	put(nextDay.Add(10*time.Minute), "SUCCEEDED")
	deliver(nextDay.Add(10*time.Minute), false)
	if comments.calls != 2 || bugCount(t, db, "bug_progress_abee_outbox") != 2 {
		t.Fatalf("changed yellow comments=%d", comments.calls)
	}
	var urgency string
	if err := db.Raw(`SELECT urgency FROM bug_progress_current WHERE bug_id=?::uuid`, r.BugID).Scan(&urgency).Error; err != nil {
		t.Fatal(err)
	}
	if urgency != "YELLOW" {
		t.Fatalf("workbench result lost: %s", urgency)
	}
}
