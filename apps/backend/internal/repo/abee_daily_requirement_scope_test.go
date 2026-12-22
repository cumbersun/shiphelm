package repo

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func manualRequirementDebugFixture(t *testing.T) (*gorm.DB, *AbeeDailyRequirementDebugStores, time.Time) {
	t.Helper()
	db := dailyTwoPhaseIntegrationDB(t)
	if err := db.Exec(`ALTER TABLE lark_chat_bindings ADD COLUMN created_by uuid;
CREATE TABLE users(id uuid PRIMARY KEY,user_key text,deleted_at timestamptz)`).Error; err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"add_lark_abee_daily_threads.sql", "add_lark_abee_daily_message_index.sql"} {
		raw, err := os.ReadFile("../../sql/migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(string(raw)).Error; err != nil {
			t.Fatal(err)
		}
	}
	start := time.Now().In(time.FixedZone("UTC+8", 8*3600)).Add(-time.Hour).Truncate(10 * time.Minute)
	owner := uuid.NewString()
	if err := db.Exec(`INSERT INTO users(id,user_key) VALUES (?::uuid,'known-creator')`, owner).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO lark_chat_bindings(chat_id,bind_source,created_at,created_by) VALUES ('oc_manual','manual',?,?::uuid),('oc_auto','auto',?,?::uuid)`, start, owner, start, owner).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO lark_chat_bindings(chat_id,object_type,bind_source,created_at,created_by) VALUES ('oc_project','project','manual',?,?::uuid)`, start, owner).Error; err != nil {
		t.Fatal(err)
	}
	s, err := NewAbeeDailyAllRequirementDebugStores(db, "test", "isolated-app", "qc-daily", start, start.Add(2*time.Hour), start.Add(3*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	return db, s, start
}

func manualRequirementDraft(t *testing.T, s *AbeeDailyRequirementDebugStores, start time.Time, windows ...time.Duration) *AbeeDailyDraftClaim {
	t.Helper()
	ctx := context.Background()
	window := 10 * time.Minute
	if len(windows) > 0 {
		window = windows[0]
	}
	j := AbeeDailySummaryJob{Environment: "test", AppID: "isolated-app", ChatID: "oc_manual", RunKind: "debug", LocalDate: time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, start.Location()), WindowStart: start, WindowEnd: start.Add(window), DebugRunID: "qc-daily-" + start.Format("20060102-1504")}
	if made, err := s.Jobs.Enqueue(ctx, j); err != nil || !made {
		t.Fatalf("enqueue manual: %v %v", made, err)
	}
	jobs := s.Jobs.(*abeeDailySummaryJobRepository)
	if got, err := jobs.ClaimRecurringDebugPrefix(ctx, "qc-daily", 10, 120); err != nil || len(got) != 0 {
		t.Fatalf("manual claimed before coverage: %v %v", got, err)
	}
	day := j.LocalDate
	if !day.Before(start) {
		day = start.Add(-time.Second)
	}
	if err := s.Threads.MarkCovered(ctx, j.Environment, j.AppID, j.ChatID, day, start); err != nil {
		t.Fatal(err)
	}
	got, err := jobs.ClaimRecurringDebugPrefix(ctx, "qc-daily", 10, 120)
	if err != nil || len(got) != 1 || got[0].AttemptCount != 1 {
		t.Fatalf("manual prepared claim: %v %v", got, err)
	}
	d := AbeeDailyDeliveryDraft{Version: 2, BaseCard: json.RawMessage(`{"elements":[]}`), StateSnapshot: json.RawMessage(`[]`), PreviousStateSnapshot: json.RawMessage(`[]`), BodySourcesComplete: true, BodySources: []AbeeDailyBodySource{{MessageID: "om_body", ChatID: j.ChatID, Version: strings.Repeat("a", 64)}}}
	r := s.Delivery.(*abeeDailyQueuedDeliveryRepository)
	if err := r.StageDraft(ctx, got[0], d, time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	c, err := r.ClaimDraft(ctx)
	if err != nil || c == nil {
		t.Fatalf("manual draft not claimable: %v", err)
	}
	c.BodySourceCheck = &AbeeDailyBodySourceCheck{Outcome: "verified", Expected: 1, Checked: 1, CheckedAt: time.Now().UTC()}
	return c
}

func TestAllRequirementDebugManualClaimDraftAndFinalReceipt(t *testing.T) {
	for _, window := range []time.Duration{5 * time.Minute, 10 * time.Minute, 20 * time.Minute} {
		t.Run(window.String(), func(t *testing.T) {
			db, s, start := manualRequirementDebugFixture(t)
			ctx := context.Background()
			c := manualRequirementDraft(t, s, start, window)
			r := s.Delivery.(*abeeDailyQueuedDeliveryRepository)
			frozen, err := r.FreezeDraft(ctx, *c, `{"elements":[]}`, []byte(`[]`), time.Now().UTC(), "")
			if err != nil || frozen == nil {
				t.Fatalf("manual final freeze failed: %v", err)
			}
			if err := r.MarkSent(ctx, c.Job.ID, "om_manual_delivered"); err != nil {
				t.Fatal(err)
			}
			var row struct{ Status, MessageID string }
			if err := db.Raw(`SELECT j.status,i.message_id FROM lark_abee_daily_summary_jobs j JOIN lark_abee_daily_summary_send_intents i ON i.job_id=j.id WHERE j.id=?::uuid`, c.Job.ID).Scan(&row).Error; err != nil || row.Status != "SENT" || row.MessageID != "om_manual_delivered" {
				t.Fatalf("manual receipt missing: %+v %v", row, err)
			}
			if next, err := r.ClaimDraft(ctx); err != nil || next != nil {
				t.Fatalf("delivered original reclaimed: %+v %v", next, err)
			}

		})
	}
}

func TestAllRequirementDebugManualBindingChangesFenceSending(t *testing.T) {
	for _, change := range []string{"creator", "unbind", "rebind"} {
		t.Run(change, func(t *testing.T) {
			db, s, start := manualRequirementDebugFixture(t)
			c := manualRequirementDraft(t, s, start)
			var query string
			switch change {
			case "creator":
				query = `UPDATE lark_chat_bindings SET created_by=gen_random_uuid() WHERE chat_id='oc_manual'`
			case "unbind":
				query = `UPDATE lark_chat_bindings SET deleted_at=now() WHERE chat_id='oc_manual'`
			case "rebind":
				query = `UPDATE lark_chat_bindings SET object_id=gen_random_uuid() WHERE chat_id='oc_manual'`
			}
			if err := db.Exec(query).Error; err != nil {
				t.Fatal(err)
			}
			if _, err := s.Delivery.(AbeeDailyTwoPhaseDeliveryRepository).FreezeDraft(context.Background(), *c, `{"elements":[]}`, []byte(`[]`), time.Now().UTC(), ""); err == nil {
				t.Fatal("changed manual binding was sent")
			}
			dailyTwoPhaseNoIntent(t, db)
		})
	}
}

func TestAllRequirementDebugRejectsForeignScopeAndAmbiguousCreator(t *testing.T) {
	db, s, start := manualRequirementDebugFixture(t)
	ctx := context.Background()
	for _, env := range []string{"prod", "staging"} {
		if _, err := NewAbeeDailyAllRequirementDebugStores(db, env, "isolated-app", "qc-daily", start, start.Add(time.Hour), start.Add(2*time.Hour)); err == nil {
			t.Fatal("non-test manual scope allowed")
		}
	}
	if err := s.Messages.Observe(ctx, "test", "other-app", "oc_manual", "om_foreign", "ou_author", start.Add(time.Minute)); err == nil {
		t.Fatal("foreign app observation allowed")
	}
	if _, err := s.Threads.BackfillCursor(ctx, "prod", "isolated-app", "oc_manual"); err == nil {
		t.Fatal("foreign environment history allowed")
	}
	owner := uuid.NewString()
	if err := db.Exec(`INSERT INTO users(id,user_key) VALUES (?::uuid,'another-creator')`, owner).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO lark_chat_bindings(chat_id,bind_source,created_by) VALUES ('oc_manual','manual',?::uuid)`, owner).Error; err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Jobs.CreatorForChat(ctx, "oc_manual"); err == nil {
		t.Fatal("ambiguous manual creator used as caller")
	}
}

func TestAllRequirementDebugPreservesAutoEpochAndFingerprint(t *testing.T) {
	db, s, start := manualRequirementDebugFixture(t)
	ctx := context.Background()
	before, err := dailyBindingVersion(db, "oc_auto")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO lark_chat_bindings(chat_id,bind_source,created_at) VALUES ('oc_auto','manual',?)`, start.Add(-20*24*time.Hour)).Error; err != nil {
		t.Fatal(err)
	}
	after, err := dailyBindingVersion(db, "oc_auto", s.scope)
	if err != nil || after != before {
		t.Fatalf("manual association changed existing auto fingerprint: %v", err)
	}
	ordinary, err := NewAbeeDailyThreadRepository(db).BackfillCursor(ctx, "test", "isolated-app", "oc_auto")
	if err != nil {
		t.Fatal(err)
	}
	expanded, err := s.Threads.BackfillCursor(ctx, "test", "isolated-app", "oc_auto")
	if err != nil || !ordinary.Equal(expanded) {
		t.Fatalf("manual association moved existing auto epoch: %v %v", expanded, err)
	}
}

func TestAllRequirementDebugNeverBorrowsKnownCreatorFromUnknownBinding(t *testing.T) {
	db, s, _ := manualRequirementDebugFixture(t)
	if err := db.Exec(`INSERT INTO lark_chat_bindings(chat_id,bind_source,created_by) VALUES ('oc_manual','manual',gen_random_uuid())`).Error; err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Jobs.CreatorForChat(context.Background(), "oc_manual"); err == nil {
		t.Fatal("unknown binding creator was discarded in favor of a known caller")
	}
}

func TestAllRequirementDebugRejectsWrongCampaignWindowsAndLateEvents(t *testing.T) {
	db, s, start := manualRequirementDebugFixture(t)
	ctx := context.Background()
	j := AbeeDailySummaryJob{Environment: "test", AppID: "isolated-app", ChatID: "oc_manual", RunKind: "debug", LocalDate: time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, start.Location()), WindowStart: start, WindowEnd: start.Add(10 * time.Minute), DebugRunID: "qc-daily-" + start.Format("20060102-1504")}
	for _, change := range []string{"app", "prefix", "before", "after"} {
		bad := j
		switch change {
		case "app":
			bad.AppID = "other-app"
		case "prefix":
			bad.DebugRunID = "foreign-" + start.Format("20060102-1504")
		case "before":
			bad.WindowStart = start.Add(-10 * time.Minute)
			bad.WindowEnd = start
			bad.DebugRunID = "qc-daily-" + bad.WindowStart.Format("20060102-1504")
		case "after":
			bad.WindowStart = s.scope.end
			bad.WindowEnd = s.scope.end.Add(10 * time.Minute)
			bad.DebugRunID = "qc-daily-" + bad.WindowStart.Format("20060102-1504")
		}
		made, err := s.Jobs.Enqueue(ctx, bad)
		if made {
			t.Fatalf("outside %s scope enqueued: %v", change, err)
		}
	}
	for _, at := range []time.Time{start.Add(-time.Second), s.scope.end, s.scope.stop} {
		if err := s.Messages.Observe(ctx, "test", "isolated-app", "oc_manual", "om_outside", "ou_author", at); err != nil {
			t.Fatal(err)
		}
	}
	var n int64
	if err := db.Table("lark_abee_daily_message_index").Count(&n).Error; err != nil || n != 0 {
		t.Fatalf("outside events were stored: %d %v", n, err)
	}
}

func TestAllRequirementDebugResolvesActualManualRequirementContext(t *testing.T) {
	db, s, _ := manualRequirementDebugFixture(t)
	if err := db.Exec(`CREATE TABLE projects(id uuid PRIMARY KEY,space_id uuid NOT NULL,deleted_at timestamptz);
CREATE TABLE requirements(id uuid PRIMARY KEY,requirement_no text,title text,project_id uuid,deleted_at timestamptz)`).Error; err != nil {
		t.Fatal(err)
	}
	project := uuid.NewString()
	if err := db.Exec(`INSERT INTO projects(id,space_id) VALUES (?::uuid,gen_random_uuid())`, project).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO requirements(id,requirement_no,title,project_id) SELECT object_id,'REQ-MANUAL','手绑中文需求',?::uuid FROM lark_chat_bindings WHERE chat_id='oc_manual'`, project).Error; err != nil {
		t.Fatal(err)
	}
	rows, scope, err := s.RequirementsForChat(context.Background(), "oc_manual")
	if err != nil || scope != "manual_requirement" || len(rows) != 1 || rows[0].Title != "手绑中文需求" || rows[0].No != "REQ-MANUAL" {
		t.Fatalf("manual context wrong: %+v %s %v", rows, scope, err)
	}
	rows, scope, err = s.RequirementsForChat(context.Background(), "oc_project")
	if err != nil || scope != "other_binding" || len(rows) != 0 {
		t.Fatalf("project became default requirement: %+v %s %v", rows, scope, err)
	}
}

func TestAllRequirementDebugIncludesManualWithoutExpandingFormal(t *testing.T) {
	db, s, _ := manualRequirementDebugFixture(t)
	ctx := context.Background()
	formal, err := NewAbeeDailyThreadRepository(db).EligibleAutoChats(ctx)
	if err != nil || len(formal) != 1 || formal[0] != "oc_auto" {
		t.Fatalf("formal scope expanded: %v %v", formal, err)
	}
	got, err := s.Threads.EligibleAutoChats(ctx)
	if err != nil || len(got) != 2 || got[0] != "oc_auto" || got[1] != "oc_manual" {
		t.Fatalf("manual requirement still excluded: %v %v", got, err)
	}
	if _, key, err := s.Jobs.CreatorForChat(ctx, "oc_manual"); err != nil || key != "known-creator" {
		t.Fatalf("manual creator unavailable: %q %v", key, err)
	}
	if _, _, err := s.Jobs.CreatorForChat(ctx, "oc_project"); err == nil {
		t.Fatal("project binding became a requirement")
	}
}

func TestAllRequirementDebugManualCoverageAndFirstReplyIndex(t *testing.T) {
	db, s, start := manualRequirementDebugFixture(t)
	ctx := context.Background()
	if err := s.Messages.Observe(ctx, "test", "isolated-app", "oc_manual", "om_first_reply", "ou_author", start.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	ids, err := s.Threads.WindowMessageIDs(ctx, "test", "isolated-app", "oc_manual", start, start.Add(10*time.Minute))
	if err != nil || len(ids) != 1 || ids[0] != "om_first_reply" {
		t.Fatalf("first manual thread reply lost: %v %v", ids, err)
	}
	if err := s.Messages.ObserveRecall(ctx, "test", "isolated-app", "oc_manual", "om_first_reply", start.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	ids, err = s.Threads.RecalledMessageIDs(ctx, "test", "isolated-app", "oc_manual", start, start.Add(10*time.Minute))
	if err != nil || len(ids) != 1 {
		t.Fatalf("manual recall lost: %v %v", ids, err)
	}
	cursor, err := s.Threads.BackfillCursor(ctx, "test", "isolated-app", "oc_manual")
	day := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, start.Location())
	if err != nil || !cursor.Equal(day) {
		t.Fatalf("manual coverage start: %v %v", cursor, err)
	}
	if err := s.Threads.MarkCovered(ctx, "test", "isolated-app", "oc_manual", day, start.Add(10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	ready, err := s.Threads.CoverageReady(ctx, "test", "isolated-app", "oc_manual", start)
	if err != nil || !ready {
		t.Fatalf("manual coverage never becomes ready: %v %v", ready, err)
	}
	var count int64
	if err := db.Table("lark_abee_daily_message_index").Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("index row count=%d %v", count, err)
	}
}
