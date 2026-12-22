package productacceptance

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// These cases use independently committed transactions and inspect PostgreSQL
// lock waits. No source/claim/sampling method is replaced by a test double.
func TestManualCreationAndAutomaticFreezeRacePostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_READ_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable acceptance accounting fixture")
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
	var name string
	var marker bool
	if err := db.Raw(`SELECT current_database(),to_regclass('public.acceptance_test_events') IS NOT NULL`).Row().Scan(&name, &marker); err != nil || !marker || !strings.HasPrefix(name, "product_acceptance_accounting_") {
		t.Fatal("dedicated accounting fixture required", err)
	}
	for _, winner := range []string{"manual", "automatic"} {
		t.Run(winner+" transaction first", func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			store := NewStore(db)
			cutoff := time.Date(2027, 11, 5, 9, 0, 0, 0, time.UTC)
			store.now = func() time.Time { return cutoff.Add(-time.Hour) }
			req, _ := seedManagementCandidate(t, db, store)
			pmo, reviewer := uuid.NewString(), uuid.NewString()
			if err := db.Exec(`INSERT INTO users(id,status) VALUES (?,'ACTIVE'),(?,'ACTIVE')`, pmo, reviewer).Error; err != nil {
				t.Fatal(err)
			}
			var missionsBefore int64
			if err := db.Table("missions").Count(&missionsBefore).Error; err != nil {
				t.Fatal(err)
			}
			actor := ManagementActor{UserID: pmo, CanManage: true}
			input := ManualReviewInput{RequirementID: req, Role: Leader, ReviewerID: reviewer, Reason: "explicit race arrangement", IdempotencyKey: "manual-race"}
			run, _, err := store.EstablishRun(ctx, EstablishRunInput{Environment: "manual-race-" + uuid.NewString(), PolicyKey: "weekly", InitialWeekStart: "2027-11-01", ScheduledAt: cutoff, ConfigSnapshot: withFixtureSpaces(t, db, json.RawMessage(`{"Schedule":"17:00","RevalidateSources":true}`)), Seed: 89})
			if err != nil {
				t.Fatal(err)
			}
			lease, err := store.AcquireRunLease(ctx, run.ID, "race-worker", time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			release := make(chan struct{})
			var once sync.Once
			unlock := func() { once.Do(func() { close(release) }) }
			defer unlock()
			ready := make(chan int, 1)
			type attempt struct {
				manual ManagementOutcome
				frozen int
				err    error
			}
			primary, secondary := make(chan attempt, 1), make(chan attempt, 1)
			write := func(tx *gorm.DB, e Event) error {
				return tx.Exec(`INSERT INTO acceptance_test_events(id) VALUES (?)`, e.ID).Error
			}
			heldWrite := func(tx *gorm.DB, e Event) error {
				if err := write(tx, e); err != nil {
					return err
				}
				var pid int
				if err := tx.Raw(`SELECT pg_backend_pid()`).Scan(&pid).Error; err != nil {
					return err
				}
				ready <- pid
				select {
				case <-release:
					return nil
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			manual := func(writer EventWriter) attempt {
				out, err := store.CreateManualReview(ctx, actor, input, SourceOptions{Schedule: "17:00"}, "https://codrive.test/board/"+req, writer)
				return attempt{manual: out, err: err}
			}
			freeze := func(hold bool) attempt {
				n := 0
				err := store.Transaction(ctx, func(bound *Store) error {
					var err error
					n, err = bound.FreezeRun(ctx, run.ID, "race-worker", lease.FencingToken)
					if err != nil || !hold {
						return err
					}
					var pid int
					if err := bound.DB().Raw(`SELECT pg_backend_pid()`).Scan(&pid).Error; err != nil {
						return err
					}
					ready <- pid
					select {
					case <-release:
						return nil
					case <-ctx.Done():
						return ctx.Err()
					}
				})
				return attempt{frozen: n, err: err}
			}
			if winner == "manual" {
				go func() { primary <- manual(heldWrite) }()
			} else {
				go func() { primary <- freeze(true) }()
			}
			var holder int
			select {
			case holder = <-ready:
			case out := <-primary:
				t.Fatal("first transaction failed before hold", out.err)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			if winner == "manual" {
				go func() { secondary <- freeze(false) }()
			} else {
				go func() { secondary <- manual(write) }()
			}
			poll := time.NewTicker(5 * time.Millisecond)
			defer poll.Stop()
			for {
				var waiting bool
				if err := db.WithContext(ctx).Raw(`SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND ?=ANY(pg_blocking_pids(pid)))`, holder).Scan(&waiting).Error; err != nil {
					t.Fatal(err)
				}
				if waiting {
					break
				}
				select {
				case out := <-secondary:
					t.Fatal("second operation bypassed held transaction", out)
				case <-ctx.Done():
					t.Fatal("no database lock wait observed", ctx.Err())
				case <-poll.C:
				}
			}
			unlock()
			var first, second attempt
			select {
			case first = <-primary:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			select {
			case second = <-secondary:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			if first.err != nil {
				t.Fatal("first commit", first.err)
			}
			if winner == "manual" {
				if first.manual.Mode != "manual" || first.manual.MissionID == "" || second.err != nil || second.frozen != 0 {
					t.Fatal("manual win did not exclude automatic pool", first, second)
				}
			} else {
				if first.frozen != 1 || !errors.Is(second.err, ErrConflict) {
					t.Fatal("automatic reservation did not reject manual creation", first, second)
				}
			}
			if err := store.SampleRun(ctx, run.ID, "race-worker", lease.FencingToken); err != nil {
				t.Fatal(err)
			}
			if winner == "automatic" {
				var selected SelectionRecord
				if err := db.Where("run_id=? AND requirement_id=? AND role='leader'", run.ID, req).Take(&selected).Error; err != nil || selected.Mode != "random" {
					t.Fatal("automatic identity", selected, err)
				}
				if _, err := store.OverrideSelectionAssignment(ctx, actor, OverrideAssignmentInput{SelectionID: selected.ID, ReviewerID: reviewer, Reason: "assign selected task", IdempotencyKey: "race-assign", ExpectedVersion: 0}); err != nil {
					t.Fatal(err)
				}
				mission, err := store.CreateReview(ctx, CreateReviewInput{SelectionID: selected.ID, RunOwner: "race-worker", FencingToken: lease.FencingToken, RequirementURL: "https://codrive.test/board/" + req, CreatedAt: cutoff.Add(time.Minute)}, write)
				if err != nil {
					t.Fatal(err)
				}
				input.IdempotencyKey = "manual-after-automatic-publication"
				existing, err := store.CreateManualReview(ctx, actor, input, SourceOptions{Schedule: "17:00"}, "https://codrive.test/board/"+req, write)
				if err != nil || !existing.Existing || existing.Mode != "random" || existing.MissionID != mission.ID {
					t.Fatal("existing automatic task reclassified or duplicated", existing, err)
				}
			}
			var claim Claim
			if err := db.Where("requirement_id=?", req).Take(&claim).Error; err != nil || claim.State != "committed" || claim.Source != winner {
				t.Fatal("wrong participation winner", claim, err)
			}
			var missions, manuals, automatic int64
			if err := db.Table("mission_acceptance_records").Where("requirement_id=?", req).Count(&missions).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Table("product_acceptance_selections").Where("requirement_id=? AND mode='manual'", req).Count(&manuals).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Table("product_acceptance_selections").Where("run_id=?", run.ID).Count(&automatic).Error; err != nil {
				t.Fatal(err)
			}
			wantManual, wantAutomatic := int64(1), int64(0)
			if winner == "automatic" {
				wantManual, wantAutomatic = 0, 2
			}
			var missionsAfter int64
			if err := db.Table("missions").Count(&missionsAfter).Error; err != nil || missionsAfter-missionsBefore != 1 {
				t.Fatal("orphan or duplicate Mission created", missionsBefore, missionsAfter, err)
			}
			if missions != 1 || manuals != wantManual || automatic != wantAutomatic {
				t.Fatal("duplicate or mixed arrangements", missions, manuals, automatic)
			}
		})
	}
}
