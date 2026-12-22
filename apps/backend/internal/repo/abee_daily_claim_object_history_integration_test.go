package repo

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

func TestDailyClaimCarriesScopeIntoPublishedObjectHistory(t *testing.T) {
	db, delivery, prior, draft := dailyTwoPhaseFixture(t)
	ctx := context.Background()
	prior.GroupScope = "auto_requirement"
	ref := AbeeDailyObjectReference{SourceMessageID: "om_prior", AuthorOpenID: "ou_author", SourceVersion: strings.Repeat("a", 64), Reference: "REQ-6493", ObjectType: "requirement", ObjectID: "11111111-1111-4111-8111-111111111111", SeenAt: time.Now().Add(-time.Hour)}
	draft.ObjectReferences = []AbeeDailyObjectReference{ref}
	claim := dailyTwoPhaseClaim(t, delivery, prior, draft)
	claim.ObjectSnapshot, _ = json.Marshal([]AbeeDailyObjectFact{{AbeeDailyObjectReference: ref, Outcome: "verified", Status: "in_progress", CheckedAt: time.Now()}})
	if _, err := delivery.FreezeDraft(ctx, *claim, `{"elements":[]}`, []byte(`[]`), time.Now(), ""); err != nil {
		t.Fatal(err)
	}
	if err := delivery.MarkSent(ctx, prior.ID, "om_published"); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO lark_abee_group_memberships(environment,app_id,chat_id,state,first_seen_at,joined_at,last_observed_at) VALUES (?,?,?,'joined',?,?,now())`, prior.Environment, prior.AppID, prior.ChatID, prior.WindowStart, prior.WindowStart).Error; err != nil {
		t.Fatal(err)
	}
	migration, err := os.ReadFile("../../sql/migrations/add_lark_abee_daily_threads.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(string(migration)).Error; err != nil {
		t.Fatal(err)
	}
	next := AbeeDailySummaryJob{Environment: prior.Environment, AppID: prior.AppID, ChatID: prior.ChatID, RunKind: "daily", LocalDate: prior.WindowEnd, WindowStart: prior.WindowEnd, WindowEnd: prior.WindowEnd.AddDate(0, 0, 1)}
	if err := db.Exec(`INSERT INTO lark_abee_daily_thread_coverage(environment,app_id,chat_id,covered_from,covered_until) VALUES (?,?,?,?,?)`, next.Environment, next.AppID, next.ChatID, prior.WindowStart, next.WindowEnd).Error; err != nil {
		t.Fatal(err)
	}
	jobs := NewAbeeDailySummaryJobRepository(db)
	if created, err := jobs.Enqueue(ctx, next); err != nil || !created {
		t.Fatalf("enqueue: created=%v err=%v", created, err)
	}
	claimed, err := jobs.Claim(ctx, 1, 300)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("claim: rows=%d err=%v", len(claimed), err)
	}
	// Never fill GroupScope by hand: this must be the actual persisted claim.
	if claimed[0].GroupScope != "auto_requirement" {
		t.Fatalf("claim dropped persisted group scope: %q", claimed[0].GroupScope)
	}
	history, err := NewAbeeDailyObjectStateRepository(db).LoadPublishedObjects(ctx, claimed[0], 7)
	if err != nil || len(history.References) != 1 || len(history.Facts) != 1 {
		t.Fatalf("next quiet day lost published object state: %+v err=%v", history, err)
	}
	lostScope := claimed[0]
	lostScope.GroupScope = ""
	if _, err := NewAbeeDailyObjectStateRepository(db).LoadPublishedObjects(ctx, lostScope, 7); err == nil {
		t.Fatal("missing scope silently became an empty published history")
	}
}
