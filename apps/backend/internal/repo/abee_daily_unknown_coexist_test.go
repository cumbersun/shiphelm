package repo

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestDailyHistoricalTodoSnapshotOnlyAdvancesAfterSent(t *testing.T) {
	db, delivery, old, draft := dailyTwoPhaseFixture(t)
	ctx := context.Background()
	statuses := []string{"todo", "done", "queued", "fulfilled", "cancelled"}
	previous := make([]AbeeDailyTodoStatusItem, 0, len(statuses))
	for _, status := range statuses {
		previous = append(previous, AbeeDailyTodoStatusItem{ItemID: uuid.NewString(), Status: status})
	}
	raw, err := EncodeAbeeDailyTodoStatusSnapshot(previous)
	if err != nil {
		t.Fatal(err)
	}
	claim := dailyTwoPhaseClaim(t, delivery, old, draft)
	if _, err := delivery.FreezeDraft(ctx, *claim, `{"window":"old"}`, raw, time.Now(), ""); err != nil {
		t.Fatal(err)
	}
	if err := delivery.MarkSent(ctx, old.ID, "om_previous"); err != nil {
		t.Fatal(err)
	}
	next := old
	next.ID, next.LocalDate = uuid.NewString(), old.LocalDate.AddDate(0, 0, 1)
	next.WindowStart, next.WindowEnd = old.WindowEnd, old.WindowEnd.AddDate(0, 0, 1)
	if err := db.Exec(`INSERT INTO lark_abee_daily_summary_jobs(id,environment,app_id,chat_id,local_date,run_kind,window_start,window_end,status,attempt_count,locked_until) VALUES (?::uuid,?,?,?,?,?,?,?,'CLAIMED',1,now()+interval '1 hour')`, next.ID, next.Environment, next.AppID, next.ChatID, next.LocalDate.Format(time.DateOnly), next.RunKind, next.WindowStart, next.WindowEnd).Error; err != nil {
		t.Fatal(err)
	}
	current := append([]AbeeDailyTodoStatusItem(nil), previous...)
	current[0].Status, current[1].Status, current[2].Status = "cancelled", "todo", "fulfilled"
	currentRaw, err := EncodeAbeeDailyTodoStatusSnapshot(current)
	if err != nil {
		t.Fatal(err)
	}
	claim = dailyTwoPhaseClaim(t, delivery, next, draft)
	if _, err := delivery.FreezeDraft(ctx, *claim, `{"window":"next"}`, currentRaw, time.Now(), ""); err != nil {
		t.Fatal(err)
	}
	future := next
	future.LocalDate, future.WindowStart, future.WindowEnd = next.LocalDate.AddDate(0, 0, 1), next.WindowEnd, next.WindowEnd.AddDate(0, 0, 1)
	reader := NewAbeeDailyTodoStatusSnapshotRepository(db)
	check := func(expected []AbeeDailyTodoStatusItem) {
		t.Helper()
		got, present, err := reader.LatestPublishedTodoStatuses(ctx, future)
		if err != nil || !present {
			t.Fatalf("published baseline: %v", err)
		}
		gotRaw, _ := EncodeAbeeDailyTodoStatusSnapshot(got)
		wantRaw, _ := EncodeAbeeDailyTodoStatusSnapshot(expected)
		if string(gotRaw) != string(wantRaw) {
			t.Fatalf("wrong historical status: got=%s want=%s", gotRaw, wantRaw)
		}
	}
	// The newer UNKNOWN window must not replace the preceding SENT baseline.
	check(previous)
	if err := delivery.MarkSent(ctx, next.ID, "om_next"); err != nil {
		t.Fatal(err)
	}
	check(current)
}

func TestDailyUnknownOldWindowAndNewWindowKeepIndependentSendIntents(t *testing.T) {
	db, delivery, old, draft := dailyTwoPhaseFixture(t)
	ctx := context.Background()
	claim := dailyTwoPhaseClaim(t, delivery, old, draft)
	oldContent := `{"window":"old"}`
	frozen, err := delivery.FreezeDraft(ctx, *claim, oldContent, []byte(`[]`), time.Now(), "")
	if err != nil || frozen == nil {
		t.Fatalf("old freeze: %v", err)
	}
	next := old
	next.ID = uuid.NewString()
	next.LocalDate = old.LocalDate.AddDate(0, 0, 1)
	next.WindowStart, next.WindowEnd = old.WindowEnd, old.WindowEnd.AddDate(0, 0, 1)
	if err := db.Exec(`INSERT INTO lark_abee_daily_summary_jobs(id,environment,app_id,chat_id,local_date,run_kind,window_start,window_end,status,attempt_count,locked_until) VALUES (?::uuid,?,?,?,?,?,?,?,'CLAIMED',1,now()+interval '1 hour')`, next.ID, next.Environment, next.AppID, next.ChatID, next.LocalDate.Format(time.DateOnly), next.RunKind, next.WindowStart, next.WindowEnd).Error; err != nil {
		t.Fatal(err)
	}
	current := dailyTwoPhaseClaim(t, delivery, next, draft)
	if current.Job.ID != next.ID {
		t.Fatal("old unknown was reclaimed")
	}
	newContent := `{"window":"new"}`
	fresh, err := delivery.FreezeDraft(ctx, *current, newContent, []byte(`[]`), time.Now(), "")
	if err != nil || fresh == nil || fresh.IntentID == frozen.IntentID || fresh.Content != newContent {
		t.Fatalf("new window mixed with old: %v", err)
	}
	for n := 0; n < 3; n++ {
		if c, e := delivery.ClaimDraft(ctx); e != nil || c != nil {
			t.Fatalf("unknown reclaimed: %v", e)
		}
	}
	if e := delivery.MarkSent(ctx, next.ID, "om_new_confirmed"); e != nil {
		t.Fatal(e)
	}
	var exact bool
	if e := db.Raw(`SELECT (SELECT count(*)=2 FROM lark_abee_daily_summary_send_intents) AND (SELECT status='SEND_UNKNOWN' AND content=? FROM lark_abee_daily_summary_send_intents WHERE job_id=?::uuid) AND (SELECT status='SENT' AND content=? AND message_id='om_new_confirmed' FROM lark_abee_daily_summary_send_intents WHERE job_id=?::uuid) AS exact`, oldContent, old.ID, newContent, next.ID).Scan(&exact).Error; e != nil || !exact {
		t.Fatalf("coexistence changed old evidence: %v", e)
	}
	t.Log("two nonoverlapping daily windows retain separate intents; old unknown unchanged; neither intent can be claimed again")
}
