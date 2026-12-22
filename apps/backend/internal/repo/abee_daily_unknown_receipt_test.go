package repo

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestDailyUnknownReceiptDurableRecovery(t *testing.T) {
	db, r, j, draft := dailyTwoPhaseFixture(t)
	ctx := context.Background()
	c := dailyTwoPhaseClaim(t, r, j, draft)
	if _, e := r.FreezeDraft(ctx, *c, `{"immutable":"card"}`, []byte(`[]`), time.Now(), ""); e != nil {
		t.Fatal(e)
	}
	store := NewAbeeDailyUnknownReceiptRepository(db)
	if _, e := store.LoadUnknown(ctx, j.ID, j.Environment, j.AppID, "wrong-chat"); e == nil {
		t.Fatal("cross-chat load accepted")
	}
	receipt, e := store.LoadUnknown(ctx, j.ID, j.Environment, j.AppID, j.ChatID)
	if e != nil {
		t.Fatal(e)
	}
	changed := receipt
	changed.Content = "different"
	if e = store.ConfirmUnknown(ctx, changed, "om_wrong", receipt.AttemptedAt.Truncate(time.Millisecond)); e == nil {
		t.Fatal("changed immutable receipt accepted")
	}
	// Reconstruct the repository as after a process restart. Positive confirmation
	// must keep the original ID/card and never return it to PREPARED for a resend.
	store = NewAbeeDailyUnknownReceiptRepository(db)
	if e = store.ConfirmUnknown(ctx, receipt, "om_verified", receipt.AttemptedAt.Truncate(time.Millisecond)); e != nil {
		t.Fatal(e)
	}
	var status string
	if e = db.Raw(`SELECT j.status||':'||i.status||':'||i.message_id FROM lark_abee_daily_summary_jobs j JOIN lark_abee_daily_summary_send_intents i ON i.job_id=j.id WHERE j.id=?::uuid`, j.ID).Scan(&status).Error; e != nil {
		t.Fatal(e)
	}
	if status != "SENT:SENT:om_verified" {
		t.Fatal(status)
	}
	if _, e = store.LoadUnknown(ctx, j.ID, j.Environment, j.AppID, j.ChatID); e == nil {
		t.Fatal("sent receipt reloaded as unknown")
	}
	if e = store.ConfirmUnknown(ctx, receipt, "om_other", receipt.AttemptedAt.Truncate(time.Millisecond)); e == nil {
		t.Fatal("stale receipt overwrote confirmation")
	}
}

func TestDailyUnknownScannerRestrictsCanonicalBoundedTestCampaign(t *testing.T) {
	db, r, j, draft := dailyTwoPhaseFixture(t)
	ctx := context.Background()
	claim := dailyTwoPhaseClaim(t, r, j, draft)
	if _, err := r.FreezeDraft(ctx, *claim, `{"immutable":"card"}`, []byte(`[]`), time.Now(), ""); err != nil {
		t.Fatal(err)
	}
	prefix := "qc-receipt-daily"
	run := prefix + "-" + j.WindowStart.In(time.FixedZone("UTC+8", 8*3600)).Format("20060102-1504")
	if err := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET run_kind='debug',debug_run_id=? WHERE id=?::uuid`, run, j.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`UPDATE lark_abee_daily_summary_send_intents SET updated_at=now()-interval '3 minutes' WHERE job_id=?::uuid`, j.ID).Error; err != nil {
		t.Fatal(err)
	}
	store := NewAbeeDailyUnknownReceiptRepository(db)
	s := AbeeDailyUnknownScanScope{Environment: j.Environment, AppID: j.AppID, Campaign: prefix, Start: j.WindowStart, End: j.WindowEnd}
	rows, err := store.ListUnknownCandidates(ctx, s, "", 10)
	if err != nil || len(rows) != 1 || rows[0].JobID != j.ID || rows[0].ChatID != j.ChatID {
		t.Fatalf("canonical unresolved candidate missing: rows=%v err=%v", rows, err)
	}
	for _, mode := range []string{"wrong_app", "prefix_neighbor", "unsettled", "after_cursor", "sent"} {
		t.Run(mode, func(t *testing.T) {
			copy := s
			after := ""
			switch mode {
			case "wrong_app":
				copy.AppID = "other-app"
			case "prefix_neighbor":
				copy.Campaign = prefix + "-other"
			case "unsettled":
				db.Exec(`UPDATE lark_abee_daily_summary_send_intents SET updated_at=now() WHERE job_id=?::uuid`, j.ID)
				defer db.Exec(`UPDATE lark_abee_daily_summary_send_intents SET updated_at=now()-interval '3 minutes' WHERE job_id=?::uuid`, j.ID)
			case "after_cursor":
				after = j.ID
			case "sent":
				db.Exec(`UPDATE lark_abee_daily_summary_jobs SET status='SENT' WHERE id=?::uuid`, j.ID)
				defer db.Exec(`UPDATE lark_abee_daily_summary_jobs SET status='SEND_UNKNOWN' WHERE id=?::uuid`, j.ID)
			}
			rows, err := store.ListUnknownCandidates(ctx, copy, after, 10)
			if err != nil || len(rows) != 0 {
				t.Fatalf("scope leak %s rows=%v err=%v", mode, rows, err)
			}
		})
	}
	for _, mode := range []string{"prod", "empty_campaign", "invalid_campaign", "long_window", "zero_limit", "large_limit"} {
		copy := s
		limit := 10
		switch mode {
		case "prod":
			copy.Environment = "prod"
		case "empty_campaign":
			copy.Campaign = ""
		case "invalid_campaign":
			copy.Campaign = strings.Repeat("x", 200)
		case "long_window":
			copy.End = copy.Start.Add(121 * time.Hour)
		case "zero_limit":
			limit = 0
		case "large_limit":
			limit = 101
		}
		if _, err := store.ListUnknownCandidates(ctx, copy, "", limit); err == nil {
			t.Fatalf("invalid scan scope accepted %s", mode)
		}
	}
}

func TestDailyUnknownReceiptKeepsActualRemoteSentAt(t *testing.T) {
	db, r, j, draft := dailyTwoPhaseFixture(t)
	ctx := context.Background()
	c := dailyTwoPhaseClaim(t, r, j, draft)
	if _, e := r.FreezeDraft(ctx, *c, `{"immutable":"card"}`, []byte(`[]`), time.Now(), ""); e != nil {
		t.Fatal(e)
	}
	if e := db.Exec(`UPDATE lark_abee_daily_summary_send_intents SET updated_at=now()-interval '3 minutes' WHERE job_id=?::uuid`, j.ID).Error; e != nil {
		t.Fatal(e)
	}
	store := NewAbeeDailyUnknownReceiptRepository(db)
	receipt, e := store.LoadUnknown(ctx, j.ID, j.Environment, j.AppID, j.ChatID)
	if e != nil {
		t.Fatal(e)
	}
	remoteAt := receipt.AttemptedAt.Add(time.Second).Truncate(time.Millisecond)
	for _, badAt := range []time.Time{{}, receipt.AttemptedAt.Add(-time.Second), receipt.AttemptedAt.Add(3 * time.Minute), time.Now().Add(time.Hour)} {
		if e = store.ConfirmUnknown(ctx, receipt, "om_bad_time", badAt); e == nil {
			t.Fatal("invalid remote receipt time accepted")
		}
	}
	if e = store.ConfirmUnknown(ctx, receipt, "om_actual_time", remoteAt); e != nil {
		t.Fatal(e)
	}
	var sentAt time.Time
	if e = db.Raw(`SELECT sent_at FROM lark_abee_daily_summary_send_intents WHERE job_id=?::uuid`, j.ID).Scan(&sentAt).Error; e != nil {
		t.Fatal(e)
	}
	if !sentAt.Equal(remoteAt) {
		t.Fatalf("reconciliation replaced actual remote send time with recovery time: got=%v want=%v", sentAt, remoteAt)
	}
}
