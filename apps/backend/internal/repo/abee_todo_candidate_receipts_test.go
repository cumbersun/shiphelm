package repo

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestAbeeTodoPartialCandidateRecoveryPreservesFirstIntent(t *testing.T) {
	dsn := os.Getenv("ABEE_TODO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable PostgreSQL DSN not configured")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []string{"recover_and_repeat", "quote_changed", "version_changed", "same_quote_ambiguous", "cancelled_stays_cancelled", "concurrent"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := context.Background()
			app := "candidate-receipt-" + uuid.NewString()
			store := NewAbeeTodoRepository(db)
			runs := NewAbeeTodoRunRepository(db)
			t.Cleanup(func() {
				for _, table := range []string{"lark_abee_group_todos", "lark_abee_group_todo_sources", "lark_abee_group_todo_runs"} {
					db.Exec("DELETE FROM "+table+" WHERE app_id=?", app)
				}
			})
			now := time.Now().UTC().Truncate(time.Second)
			due := now.Add(24 * time.Hour)
			run := AbeeTodoRun{Environment: "test", AppID: app, ChatID: "oc_group", MembershipGeneration: 2, RunKind: "debug", DebugRunID: "partial", WindowStart: now.Add(-time.Hour), WindowEnd: now.Add(-time.Minute), EvidenceDigest: strings.Repeat("a", 64), ContractDigest: strings.Repeat("b", 64), ResourcePartition: `{"enabled":true}`}
			firstID, e := runs.Freeze(ctx, run)
			if e != nil {
				t.Fatal(e)
			}
			base := AbeeTodoItem{Environment: "test", AppID: app, ChatID: "oc_group", SourceMessageID: "om_two", SourceVersion: "v1", MembershipGeneration: 2, RunKind: "debug", DebugRunID: "partial", Summary: "提交报表", AssigneeOpenID: "ou_owner", DueDate: due.In(time.FixedZone("UTC+8", 8*3600)).Format(time.DateOnly), DueAt: &due, RecognizedAt: now, CreateAfter: now.Add(time.Hour)}
			deferred := []AbeeTodoCandidateReceipt{{SourceMessageID: "om_two", SourceVersion: "v1", EvidenceQuote: "审批通过后发布页面", CandidateHandle: "pending-original"}}
			if scenario == "same_quote_ambiguous" {
				deferred = append(deferred, AbeeTodoCandidateReceipt{SourceMessageID: "om_two", SourceVersion: "v1", EvidenceQuote: "审批通过后发布页面", CandidateHandle: "another-original"})
			}
			first, e := store.SubmitReviewedRun(ctx, firstID, "test", app, run.EvidenceDigest, strings.Repeat("c", 64), []AbeeTodoSubmission{{CandidateHandle: "accepted-original", EvidenceQuote: "提交报表", DeferredCandidates: deferred, Item: base}})
			if e != nil || len(first) != 1 {
				t.Fatalf("first: %v %v", first, e)
			}
			if scenario == "cancelled_stays_cancelled" {
				db.Exec("UPDATE lark_abee_group_todos SET status='CANCELLED' WHERE id=?::uuid", first[0].ID)
			}
			ledger, e := store.SubmittedCandidateReceipts(ctx, "test", app, "oc_group", "debug", "partial", 2, []string{"om_two"})
			if e != nil || len(ledger["om_two"]) < 2 {
				t.Fatalf("pending identity not durably saved: %v %v", ledger, e)
			}
			actions, e := store.SubmittedSourceActions(ctx, "test", app, "oc_group", "debug", "partial", 2, []string{"om_two"})
			if e != nil || len(actions) != 1 || actions[0].ItemID != first[0].ID || actions[0].Summary != base.Summary || actions[0].SourceMessageID != "om_two" {
				t.Fatalf("related submission context missing: %+v %v", actions, e)
			}
			foreign, e := store.SubmittedSourceActions(ctx, "test", app, "oc_other", "debug", "partial", 2, []string{"om_two"})
			if e != nil || len(foreign) != 0 {
				t.Fatalf("prior actions crossed group scope: %+v %v", foreign, e)
			}
			next := run
			next.EvidenceDigest = strings.Repeat("d", 64)
			nextID, e := runs.Freeze(ctx, next)
			if e != nil {
				t.Fatal(e)
			}
			report := base
			report.RecognizedAt = now.Add(time.Minute)
			report.Summary = "换了标题但仍是原事项"
			recovered := report
			recovered.Summary = "发布页面" // Deliberately same owner and due date: these do not identify an action.
			quote := "审批通过后发布页面"
			if scenario == "quote_changed" {
				quote = "发布新页面"
			}
			if scenario == "version_changed" {
				recovered.SourceVersion = "v2"
			}
			proposal := []AbeeTodoSubmission{{CandidateHandle: "renamed-pending", EvidenceQuote: quote, Item: recovered}, {CandidateHandle: "renamed-accepted", EvidenceQuote: "提交报表", Item: report}}
			added, e := store.SubmitReviewedRun(ctx, nextID, "test", app, next.EvidenceDigest, strings.Repeat("e", 64), proposal)
			unsafe := scenario == "quote_changed" || scenario == "version_changed" || scenario == "same_quote_ambiguous"
			if unsafe {
				if !errors.Is(e, ErrAbeeTodoSourceReconciliation) {
					t.Fatalf("ambiguous recovery accepted: %+v %v", added, e)
				}
			} else {
				if e != nil || len(added) != 1 || added[0].Summary != "发布页面" {
					t.Fatalf("pending lost or existing repeated: %+v %v", added, e)
				}
				again, e := store.SubmitReviewedRun(ctx, nextID, "test", app, next.EvidenceDigest, strings.Repeat("e", 64), proposal)
				if e != nil || len(again) != 1 || again[0].ID != added[0].ID {
					t.Fatalf("restart replay changed identity: %+v %v", again, e)
				}
				third := run
				third.EvidenceDigest = strings.Repeat("f", 64)
				thirdID, e := runs.Freeze(ctx, third)
				if e != nil {
					t.Fatal(e)
				}
				for i := range proposal {
					proposal[i].Item.RecognizedAt = now.Add(2 * time.Minute)
				}
				var more []AbeeTodoItem
				if scenario == "concurrent" {
					var wg sync.WaitGroup
					errs := make(chan error, 2)
					for i := 0; i < 2; i++ {
						wg.Add(1)
						go func() {
							defer wg.Done()
							xs, err := store.SubmitReviewedRun(ctx, thirdID, "test", app, third.EvidenceDigest, strings.Repeat("e", 64), proposal)
							if err == nil && len(xs) != 0 {
								err = errors.New("concurrent retry duplicated items")
							}
							errs <- err
						}()
					}
					wg.Wait()
					close(errs)
					for err := range errs {
						if err != nil {
							t.Fatal(err)
						}
					}
				} else {
					more, e = store.SubmitReviewedRun(ctx, thirdID, "test", app, third.EvidenceDigest, strings.Repeat("e", 64), proposal)
				}
				if e != nil || len(more) != 0 {
					t.Fatalf("later retry duplicated original items: %+v %v", more, e)
				}
			}
			var count int64
			db.Raw("SELECT count(*) FROM lark_abee_group_todos WHERE app_id=?", app).Scan(&count)
			want := int64(2)
			if unsafe {
				want = 1
			}
			if count != want {
				t.Fatalf("count=%d want=%d", count, want)
			}
			old, _, e := store.Load(ctx, first[0].ID, "test", app)
			if e != nil || old.Summary != base.Summary || old.SourceItemKey != first[0].SourceItemKey {
				t.Fatalf("first intent was overwritten: %+v %v", old, e)
			}
			if scenario == "cancelled_stays_cancelled" && old.Status != "CANCELLED" {
				t.Fatal("cancelled intent resurrected")
			}
		})
	}
}
