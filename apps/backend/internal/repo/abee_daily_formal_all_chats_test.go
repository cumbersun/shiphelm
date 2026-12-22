package repo

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"testing"
	"time"
)

func TestDailyFormalAllChatsRealDBManualBindingAndDeparture(t *testing.T) {
	db := dailyTwoPhaseIntegrationDB(t)
	ctx := context.Background()
	now := time.Now().Add(-time.Second).Truncate(time.Second)
	zone := time.FixedZone("UTC+8", 8*3600)
	local := now.In(zone)
	end := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, zone)
	start := end.AddDate(0, 0, -1)
	joined := start.Add(time.Hour)
	members := NewAbeeGroupMembershipRepository(db)
	for _, at := range []time.Time{joined, now} {
		if _, err := members.ApplyCompleteSnapshot(ctx, "prod", "app", []string{"oc_manual"}, at); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Exec(`INSERT INTO lark_chat_bindings(chat_id,object_type,bind_source) VALUES ('oc_manual','project','manual')`).Error; err != nil {
		t.Fatal(err)
	}
	c := AbeeDailyChatCandidate{ChatID: "oc_manual", Scope: "other_binding", Generation: 1, JoinedAt: joined}
	legacy := NewAbeeDailyOrdinaryScopedJobRepository(db, "prod", "app", c.ChatID, "", "08:30")
	if ok, _ := legacy.EnqueueOrdinaryDailyChat(ctx, "prod", "app", c, start, start, end, now, 10*time.Minute); ok {
		t.Fatal("legacy pinned policy broadened")
	}
	r := NewAbeeDailyAllChatsOrdinaryJobRepository(db, "prod", "app", c.ChatID, "08:30")
	if ok, err := r.EnqueueOrdinaryDailyChat(ctx, "prod", "app", c, start, start, end, now, 10*time.Minute); err != nil || !ok {
		t.Fatalf("manual enqueue: %v %v", ok, err)
	}
	if ok, err := r.EnqueueOrdinaryDailyChat(ctx, "prod", "app", c, start, start, end, now, 10*time.Minute); err != nil || ok {
		t.Fatalf("duplicate enqueue: %v %v", ok, err)
	}
	jobs, err := r.ListOrdinaryBackfillJobs(ctx, "prod", "app", []string{c.ChatID}, 1, 10*time.Minute)
	if err != nil || len(jobs) != 1 {
		t.Fatalf("backfill: %v %v", jobs, err)
	}
	if err := r.AdvanceOrdinaryThreadCoverage(ctx, jobs[0], joined, end, nil, 10*time.Minute); err != nil {
		t.Fatal(err)
	}
	claimed, err := r.ClaimOrdinaryDailyJobs(ctx, "prod", "app", 1, 300, 10*time.Minute)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("claim: %v %v", claimed, err)
	}
	job := claimed[0]
	delivery := NewAbeeDailyAllChatsOrdinaryDeliveryRepository(db, "prod", "app", c.ChatID, 10*time.Minute).(*abeeDailyQueuedDeliveryRepository)
	draft := AbeeDailyDeliveryDraft{Version: 1, BaseCard: json.RawMessage(`{"elements":[]}`), StateSnapshot: json.RawMessage(`[]`)}
	if err := delivery.StageDraft(ctx, job, draft, time.Now().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	frozen, err := delivery.ClaimDraft(ctx)
	if err != nil || frozen == nil {
		t.Fatalf("manual draft delivery: %v %v", frozen, err)
	}
	// Auto requirement reassignment must invalidate the ordinary publication.
	if err := db.Exec(`UPDATE lark_chat_bindings SET object_type='requirement',bind_source='auto' WHERE chat_id='oc_manual'`).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := delivery.FreezeDraft(ctx, *frozen, `{"final":true}`, []byte(`[]`), time.Now(), ""); err == nil {
		t.Fatal("auto requirement also published through ordinary pipeline")
	}
	dailyTwoPhaseNoIntent(t, db)
	if err := db.Exec(`UPDATE lark_chat_bindings SET object_type='project',bind_source='manual' WHERE chat_id='oc_manual'`).Error; err != nil {
		t.Fatal(err)
	}
	if ok, err := r.OrdinaryDailyPublicationQualified(ctx, job, 10*time.Minute); err != nil || !ok {
		t.Fatalf("manual publication qualification %v %v", ok, err)
	}
	if _, err := members.ApplyCompleteSnapshot(ctx, "prod", "app", nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	if ok, err := r.OrdinaryDailyPublicationQualified(ctx, job, 10*time.Minute); err != nil || ok {
		t.Fatalf("departed job still qualified: %v %v", ok, err)
	}
}

func TestDailyFormalAllChatsRealDBBindingTransitionFence(t *testing.T) {
	db, _, job, _ := dailyTwoPhaseFixture(t)
	ctx := context.Background()
	other := job
	other.ID = uuid.NewString()
	if err := db.Exec(`INSERT INTO lark_abee_daily_summary_jobs(id,environment,app_id,chat_id,local_date,run_kind,window_start,window_end,group_scope,membership_generation,membership_joined_at,status) VALUES (?::uuid,?,?,?,?,?,?,?,?,1,?,'READY_TO_SEND')`, other.ID, job.Environment, job.AppID, job.ChatID, job.LocalDate.Format(time.DateOnly), "daily", job.WindowStart, job.WindowEnd, "unbound", job.WindowStart).Error; err != nil {
		t.Fatal(err)
	}
	// Independent connections contest the same date across requirement/ordinary scopes.
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, j := range []AbeeDailySummaryJob{job, other} {
		go func(j AbeeDailySummaryJob) {
			<-start
			results <- db.Transaction(func(tx *gorm.DB) error {
				if err := guardFormalDailyPublication(ctx, tx, j); err != nil {
					return err
				}
				time.Sleep(20 * time.Millisecond)
				return tx.Exec(`INSERT INTO lark_abee_daily_summary_send_intents(job_id,chat_id,intent_id,content,content_hash,status) VALUES (?::uuid,?,?,?,?,'SEND_UNKNOWN')`, j.ID, j.ChatID, j.ID, `{}`, "hash").Error
			})
		}(j)
	}
	close(start)
	passed := 0
	for i := 0; i < 2; i++ {
		if err := <-results; err == nil {
			passed++
		}
	}
	if passed != 1 {
		t.Fatalf("cross-pipeline send fence admitted %d", passed)
	}
	// The other app/date remains independent; hash locking does not merge identities.
	independent := job
	independent.LocalDate = job.LocalDate.AddDate(0, 0, 1)
	if err := db.Transaction(func(tx *gorm.DB) error { return guardFormalDailyPublication(ctx, tx, independent) }); err != nil {
		t.Fatal(err)
	}
}

func TestDailyFormalAllChatsRealDBInventoryOver1000AndNoTruncation(t *testing.T) {
	db := dailyTwoPhaseIntegrationDB(t)
	ctx := context.Background()
	r := NewAbeeGroupMembershipRepository(db)
	chats := make([]string, 1200)
	for i := range chats {
		chats[i] = fmt.Sprintf("oc_inventory_%d", i)
	}
	now := time.Now().Truncate(time.Second)
	if _, err := r.ApplyCompleteSnapshot(ctx, "prod", "app", chats, now); err != nil {
		t.Fatal(err)
	}
	rows, fresh, err := r.DailyChatCandidates(ctx, "prod", "app", now, time.Minute, 1200)
	if err != nil || !fresh || len(rows) != 1200 {
		t.Fatalf("inventory %d fresh %v err %v", len(rows), fresh, err)
	}
	if rows, _, err := r.DailyChatCandidates(ctx, "prod", "app", now, time.Minute, 1199); err == nil || len(rows) != 0 {
		t.Fatal("overflow silently truncated")
	}
}

func TestDailyFormalAllChatsRealDBFinalSendAndUnknown(t *testing.T) {
	db, _, job, draft := dailyTwoPhaseFixture(t)
	ctx := context.Background()
	joined := job.WindowStart
	job.GroupScope = "unbound"
	job.MembershipGeneration = 1
	job.MembershipJoinedAt = &joined
	if err := db.Exec(`UPDATE lark_chat_bindings SET bind_source='manual'`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET group_scope='unbound',membership_generation=1,membership_joined_at=? WHERE id=?::uuid`, joined, job.ID).Error; err != nil {
		t.Fatal(err)
	}
	members := NewAbeeGroupMembershipRepository(db)
	for _, at := range []time.Time{joined, time.Now().Add(-time.Second)} {
		if _, err := members.ApplyCompleteSnapshot(ctx, job.Environment, job.AppID, []string{job.ChatID}, at); err != nil {
			t.Fatal(err)
		}
	}
	jobs := NewAbeeDailyAllChatsOrdinaryJobRepository(db, job.Environment, job.AppID, job.ChatID, "08:30")
	if err := jobs.AdvanceOrdinaryThreadCoverage(ctx, job, joined, job.WindowEnd, nil, 5*time.Minute); err != nil {
		t.Fatal(err)
	}
	r := NewAbeeDailyAllChatsOrdinaryDeliveryRepository(db, job.Environment, job.AppID, job.ChatID, 5*time.Minute).(*abeeDailyQueuedDeliveryRepository)
	c := dailyTwoPhaseClaim(t, r, job, draft)
	card, err := r.FreezeDraft(ctx, *c, `{"final":true}`, []byte(`[]`), time.Now(), "")
	if err != nil || card == nil {
		t.Fatalf("freeze %v %v", card, err)
	}
	if retry, err := r.ClaimDraft(ctx); err != nil || retry != nil {
		t.Fatal("unknown delivery reclaimed")
	}
	if err := r.MarkSent(ctx, job.ID, "om_formal_all_test"); err != nil {
		t.Fatal(err)
	}
	var status string
	if err := db.Raw(`SELECT status FROM lark_abee_daily_summary_jobs WHERE id=?::uuid`, job.ID).Scan(&status).Error; err != nil || status != "SENT" {
		t.Fatalf("final status %s %v", status, err)
	}
	if retry, err := r.ClaimDraft(ctx); err != nil || retry != nil {
		t.Fatal("sent delivery reclaimed")
	}
}
