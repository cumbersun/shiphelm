package repo

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestAbeeDailyTodoStatusSnapshotRejectsInvalidAndCanonicalizes(t *testing.T) {
	id1, id2 := uuid.NewString(), uuid.NewString()
	if _, err := EncodeAbeeDailyTodoStatusSnapshot([]AbeeDailyTodoStatusItem{{ItemID: id1, Status: "done"}, {ItemID: id1, Status: "todo"}}); err == nil {
		t.Fatal("duplicate item was accepted")
	}
	for _, raw := range [][]byte{[]byte(`null`), []byte(`[{}]`), []byte(`[{'item_id':'x'}]`),
		[]byte(`[{"item_id":"` + id1 + `","status":"done","extra":true}]`)} {
		if _, err := validateAbeeDailyTodoStatusSnapshot(raw); err == nil {
			t.Fatalf("invalid snapshot accepted: %s", raw)
		}
	}
	encoded, err := EncodeAbeeDailyTodoStatusSnapshot([]AbeeDailyTodoStatusItem{{ItemID: id2, Status: "todo"}, {ItemID: id1, Status: "done"}})
	if err != nil {
		t.Fatal(err)
	}
	items, err := validateAbeeDailyTodoStatusSnapshot(encoded)
	if err != nil || len(items) != 2 || items[0].ItemID > items[1].ItemID {
		t.Fatalf("canonical snapshot=%s err=%v", encoded, err)
	}
}

// Requires a disposable PostgreSQL database with the daily jobs, send-intent,
// item snapshot and REQ-6493 TODO status migrations applied.
func TestAbeeDailyTodoStatusBaselineOnlyAfterConfirmedJob(t *testing.T) {
	db := dailyTwoPhaseIntegrationDB(t)
	ctx := context.Background()
	appID := "req6493-" + uuid.NewString()
	store := &abeeDailySummaryJobRepository{db: db}
	localDate := time.Date(2026, 10, 20, 0, 0, 0, 0, time.FixedZone("UTC+08:00", 8*3600))
	windowStart := localDate.UTC()
	windowEnd := localDate.AddDate(0, 0, 1).UTC()
	var row struct{ ID string }
	if err := db.Raw(`INSERT INTO lark_abee_daily_summary_jobs
(environment, app_id, chat_id, local_date, run_kind, window_start, window_end, status, attempt_count, locked_until)
VALUES ('test', ?, 'oc_group', ?::date, 'daily', ?, ?, 'CLAIMED', 1, now() + interval '1 hour') RETURNING id::text AS id`,
		appID, localDate.Format(time.DateOnly), windowStart, windowEnd).Scan(&row).Error; err != nil || row.ID == "" {
		t.Fatalf("seed job: id=%q err=%v", row.ID, err)
	}
	job := AbeeDailySummaryJob{ID: row.ID, Environment: "test", AppID: appID, ChatID: "oc_group", RunKind: "daily", LocalDate: localDate, AttemptCount: 1}
	snapshot, err := EncodeAbeeDailyTodoStatusSnapshot([]AbeeDailyTodoStatusItem{{ItemID: uuid.NewString(), Status: "done"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.StageTodoStatusSnapshot(ctx, job, snapshot); err != nil {
		t.Fatal(err)
	}
	next := job
	next.LocalDate = localDate.AddDate(0, 0, 1)
	if items, present, err := store.LatestPublishedTodoStatuses(ctx, next); err != nil || present || len(items) != 0 {
		t.Fatalf("unconfirmed claim became baseline: %+v present=%v err=%v", items, present, err)
	}
	if err := db.Exec(`INSERT INTO lark_abee_daily_summary_send_intents
(job_id, chat_id, intent_id, content, content_hash)
VALUES (?::uuid, 'oc_group', ?, 'synthetic card', repeat('a', 64))`, row.ID, row.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := store.StageTodoStatusSnapshot(ctx, job, []byte(`[]`)); err == nil {
		t.Fatal("existing send intent allowed status snapshot rewrite")
	}
	if err := db.Exec("UPDATE lark_abee_daily_summary_jobs SET status = 'SEND_UNKNOWN', locked_until = NULL WHERE id = ?::uuid", row.ID).Error; err != nil {
		t.Fatal(err)
	}
	if items, present, err := store.LatestPublishedTodoStatuses(ctx, next); err != nil || present || len(items) != 0 {
		t.Fatalf("unknown send became baseline: %+v present=%v err=%v", items, present, err)
	}
	if err := db.Exec("UPDATE lark_abee_daily_summary_jobs SET status = 'SENT' WHERE id = ?::uuid", row.ID).Error; err != nil {
		t.Fatal(err)
	}
	if items, present, err := store.LatestPublishedTodoStatuses(ctx, next); err != nil || !present || len(items) != 1 || items[0].Status != "done" {
		t.Fatalf("confirmed send baseline: %+v present=%v err=%v", items, present, err)
	}
	otherChat := next
	otherChat.ChatID = "oc_other"
	if items, present, err := store.LatestPublishedTodoStatuses(ctx, otherChat); err != nil || present || len(items) != 0 {
		t.Fatalf("cross-chat baseline leaked: %+v present=%v err=%v", items, present, err)
	}
	if err := store.StageTodoStatusSnapshot(ctx, job, []byte(`[]`)); err == nil {
		t.Fatal("confirmed job allowed snapshot rewrite")
	}
	if err := db.Exec(`INSERT INTO lark_abee_daily_summary_jobs
(environment, app_id, chat_id, local_date, run_kind, window_start, window_end, status)
VALUES ('test', ?, 'oc_group', ?::date, 'daily', ?, ?, 'SENT')`,
		appID, next.LocalDate.Format(time.DateOnly), windowEnd, windowEnd.Add(24*time.Hour)).Error; err != nil {
		t.Fatal(err)
	}
	third := next
	third.LocalDate = next.LocalDate.AddDate(0, 0, 1)
	if _, _, err := store.LatestPublishedTodoStatuses(ctx, third); err == nil {
		t.Fatal("confirmed snapshot gap was treated as an empty baseline")
	}
}

func TestAbeeDailyDebugTodoBaselineRequiresExactRun(t *testing.T) {
	for _, ordinary := range []bool{false, true} {
		t.Run(fmt.Sprint(ordinary), func(t *testing.T) {
			db, _, job, _ := dailyTwoPhaseFixture(t)
			job.RunKind = "debug"
			job.DebugRunID = "joint-20261023-1345"
			job.WindowStart = job.WindowStart.Add(14 * time.Hour)
			groupScope := "auto_requirement"
			if ordinary {
				groupScope = "unbound"
				job.GroupScope = groupScope
				job.MembershipGeneration = 1
				joined := job.WindowStart.Add(-time.Hour)
				job.MembershipJoinedAt = &joined
			}
			snapshot, err := EncodeAbeeDailyTodoStatusSnapshot([]AbeeDailyTodoStatusItem{{ItemID: uuid.NewString(), Status: "todo"}})
			if err != nil {
				t.Fatal(err)
			}
			if err := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET run_kind='debug',debug_run_id='joint-20261023-1220',status='SENT',locked_until=NULL,window_end=?,todo_status_snapshot=?::jsonb,group_scope=?,membership_generation=?,membership_joined_at=? WHERE id=?::uuid`, job.WindowStart.Add(-time.Hour), string(snapshot), groupScope, job.MembershipGeneration, job.MembershipJoinedAt, job.ID).Error; err != nil {
				t.Fatal(err)
			}
			store := &abeeDailySummaryJobRepository{db: db}
			if got, present, err := store.LatestPublishedTodoStatuses(context.Background(), job); err != nil || present || len(got) != 0 {
				t.Fatalf("another debug run leaked into task baseline: got=%+v present=%v err=%v", got, present, err)
			}
			if err := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET debug_run_id=? WHERE id=?::uuid`, job.DebugRunID, job.ID).Error; err != nil {
				t.Fatal(err)
			}
			if got, present, err := store.LatestPublishedTodoStatuses(context.Background(), job); err != nil || !present || len(got) != 1 {
				t.Fatalf("same run prior window baseline lost: got=%+v present=%v err=%v", got, present, err)
			}
		})
	}
}
