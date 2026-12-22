package repo

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func TestOrdinaryDeliveryRejectsMissingScope(t *testing.T) {
	r := NewAbeeDailyOrdinaryDeliveryRepository(nil, "test", "app", "", "", time.Minute).(AbeeDailyTwoPhaseDeliveryRepository)
	if _, err := r.ClaimDraft(context.Background()); err == nil {
		t.Fatal("missing scope accepted")
	}
	j := NewAbeeDailyOrdinaryScopedJobRepository(nil, "test", "app", "", "", "08:30")
	if _, err := j.ClaimOrdinaryDailyJobs(context.Background(), "test", "app", 1, 60, time.Minute); err == nil {
		t.Fatal("missing scope accepted")
	}
}

func TestOrdinaryDeliveryIntegrationDailyAndDebug(t *testing.T) {
	for _, debug := range []bool{false, true} {
		t.Run(fmt.Sprint(debug), func(t *testing.T) {
			db, _, job, draft := dailyTwoPhaseFixture(t)
			ctx := context.Background()
			joined := job.WindowStart
			job.GroupScope = "unbound"
			job.MembershipGeneration = 1
			job.MembershipJoinedAt = &joined
			runID := ""
			if debug {
				runID = "ordinary-short"
				job.RunKind = "debug"
				job.DebugRunID = runID
				job.WindowEnd = job.WindowStart.Add(5 * time.Minute)
			}
			if err := db.Exec(`DELETE FROM lark_chat_bindings`).Error; err != nil {
				t.Fatal(err)
			}
			members := NewAbeeGroupMembershipRepository(db)
			if _, err := members.ApplyCompleteSnapshot(ctx, job.Environment, job.AppID, []string{job.ChatID}, joined); err != nil {
				t.Fatal(err)
			}
			if _, err := members.ApplyCompleteSnapshot(ctx, job.Environment, job.AppID, []string{job.ChatID}, time.Now().Add(-time.Second)); err != nil {
				t.Fatal(err)
			}
			if err := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET group_scope='unbound',membership_generation=1,membership_joined_at=?,run_kind=?,debug_run_id=?,window_end=? WHERE id=?::uuid`, joined, job.RunKind, runID, job.WindowEnd, job.ID).Error; err != nil {
				t.Fatal(err)
			}
			jobs := NewAbeeDailyOrdinaryScopedJobRepository(db, job.Environment, job.AppID, job.ChatID, runID, "08:30")
			if err := jobs.AdvanceOrdinaryThreadCoverage(ctx, job, joined, job.WindowEnd, nil, 5*time.Minute); err != nil {
				t.Fatal(err)
			}
			// Generation claims are valid, but this predicate must not accept them for publication.
			if ok, err := jobs.OrdinaryDailyJobQualified(ctx, job, 5*time.Minute); err != nil || !ok {
				t.Fatalf("generation qualified=%v err=%v", ok, err)
			}
			if ok, err := jobs.OrdinaryDailyPublicationQualified(ctx, job, 5*time.Minute); err != nil || ok {
				t.Fatalf("generation mistaken for publication: %v %v", ok, err)
			}
			delivery := NewAbeeDailyOrdinaryDeliveryRepository(db, job.Environment, job.AppID, job.ChatID, runID, 5*time.Minute).(*abeeDailyQueuedDeliveryRepository)
			c := dailyTwoPhaseClaim(t, delivery, job, draft)
			if ok, err := jobs.OrdinaryDailyPublicationQualified(ctx, c.Job, 5*time.Minute); err != nil || !ok {
				t.Fatalf("publication qualified=%v err=%v", ok, err)
			}
			wrong := c.Job
			wrong.MembershipGeneration++
			if ok, err := jobs.OrdinaryDailyPublicationQualified(ctx, wrong, 5*time.Minute); err != nil || ok {
				t.Fatalf("wrong generation qualified=%v err=%v", ok, err)
			}
			frozen, err := delivery.FreezeDraft(ctx, *c, `{"final":true}`, []byte(`[]`), time.Now(), "")
			if err != nil || frozen == nil {
				t.Fatalf("freeze err=%v", err)
			}
			if next, err := delivery.ClaimDraft(ctx); err != nil || next != nil {
				t.Fatalf("unknown reclaimed: %v %v", next, err)
			}
			if err := delivery.MarkSent(ctx, job.ID, "om_ordinary"); err != nil {
				t.Fatal(err)
			}
			next := job
			next.LocalDate = job.LocalDate.AddDate(0, 0, 1)
			next.WindowStart = job.WindowEnd
			got, err := jobs.LatestPublishedOrdinaryItems(ctx, next)
			if err != nil || string(got) == "[]" {
				t.Fatalf("same generation baseline: %s %v", got, err)
			}
			next.MembershipGeneration++
			if _, present, err := jobs.LatestPublishedTodoStatuses(ctx, next); err != nil || present {
				t.Fatalf("old generation task baseline leaked: %v", err)
			}
			got, err = jobs.LatestPublishedOrdinaryItems(ctx, next)
			if err != nil || string(got) != "[]" {
				t.Fatalf("old generation baseline leaked: %s %v", got, err)
			}
		})
	}
}

func TestOrdinaryDeliveryIntegrationBindingChangeAndScopeIsolation(t *testing.T) {
	db, _, job, draft := dailyTwoPhaseFixture(t)
	ctx := context.Background()
	joined := job.WindowStart
	job.GroupScope = "unbound"
	job.MembershipGeneration = 1
	job.MembershipJoinedAt = &joined
	if err := db.Exec(`DELETE FROM lark_chat_bindings`).Error; err != nil {
		t.Fatal(err)
	}
	members := NewAbeeGroupMembershipRepository(db)
	if _, err := members.ApplyCompleteSnapshot(ctx, job.Environment, job.AppID, []string{job.ChatID}, joined); err != nil {
		t.Fatal(err)
	}
	if _, err := members.ApplyCompleteSnapshot(ctx, job.Environment, job.AppID, []string{job.ChatID}, time.Now().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`UPDATE lark_abee_daily_summary_jobs SET group_scope='unbound',membership_generation=1,membership_joined_at=? WHERE id=?::uuid`, joined, job.ID).Error; err != nil {
		t.Fatal(err)
	}
	jobs := NewAbeeDailyOrdinaryScopedJobRepository(db, job.Environment, job.AppID, job.ChatID, "", "08:30")
	if err := jobs.AdvanceOrdinaryThreadCoverage(ctx, job, joined, job.WindowEnd, nil, 5*time.Minute); err != nil {
		t.Fatal(err)
	}
	r := NewAbeeDailyOrdinaryDeliveryRepository(db, job.Environment, job.AppID, job.ChatID, "", 5*time.Minute).(*abeeDailyQueuedDeliveryRepository)
	c := dailyTwoPhaseClaim(t, r, job, draft)
	other := NewAbeeDailyOrdinaryDeliveryRepository(db, job.Environment, job.AppID, "oc_other", "", 5*time.Minute).(AbeeDailyTwoPhaseDeliveryRepository)
	if _, err := other.FreezeDraft(ctx, *c, `{"final":true}`, []byte(`[]`), time.Now(), ""); err == nil {
		t.Fatal("foreign scope froze draft")
	}
	if err := db.Exec(`INSERT INTO lark_chat_bindings(chat_id,bind_source) VALUES (?,'manual')`, job.ChatID).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := r.FreezeDraft(ctx, *c, `{"final":true}`, []byte(`[]`), time.Now(), ""); err == nil {
		t.Fatal("new manual binding did not block freeze")
	}
	dailyTwoPhaseNoIntent(t, db)
}

func TestOrdinaryDeliveryIntegrationDebugEnqueueClaimIsPinned(t *testing.T) {
	db, _, job, _ := dailyTwoPhaseFixture(t)
	ctx := context.Background()
	joined := time.Now().Add(-time.Hour).Truncate(time.Second)
	job.GroupScope = "unbound"
	job.MembershipGeneration = 1
	job.MembershipJoinedAt = &joined
	job.RunKind = "debug"
	job.DebugRunID = "ordinary-short"
	job.WindowStart = joined
	job.WindowEnd = joined.Add(5 * time.Minute)
	if err := db.Exec(`DELETE FROM lark_chat_bindings`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`DELETE FROM lark_abee_daily_summary_jobs`).Error; err != nil {
		t.Fatal(err)
	}
	members := NewAbeeGroupMembershipRepository(db)
	if _, err := members.ApplyCompleteSnapshot(ctx, job.Environment, job.AppID, []string{job.ChatID}, joined); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Add(-time.Second)
	if _, err := members.ApplyCompleteSnapshot(ctx, job.Environment, job.AppID, []string{job.ChatID}, now); err != nil {
		t.Fatal(err)
	}
	jobs := NewAbeeDailyOrdinaryScopedJobRepository(db, job.Environment, job.AppID, job.ChatID, job.DebugRunID, "08:30")
	if ok, err := jobs.EnqueueOrdinaryDebugChat(ctx, job, now, 5*time.Minute); err != nil || !ok {
		t.Fatalf("enqueue=%v err=%v", ok, err)
	}
	if ok, err := jobs.EnqueueOrdinaryDebugChat(ctx, job, now, 5*time.Minute); err != nil || ok {
		t.Fatalf("duplicate=%v err=%v", ok, err)
	}
	pending, err := jobs.ListOrdinaryBackfillJobs(ctx, job.Environment, job.AppID, []string{job.ChatID}, 1, 5*time.Minute)
	if err != nil || len(pending) != 1 {
		t.Fatalf("prefill jobs=%d err=%v", len(pending), err)
	}
	job = pending[0]

	if got, err := jobs.ClaimOrdinaryDailyJobs(ctx, job.Environment, job.AppID, 1, 60, 5*time.Minute); err != nil || len(got) != 0 {
		t.Fatalf("incomplete coverage claimed: %d %v", len(got), err)
	}
	if err := jobs.AdvanceOrdinaryThreadCoverage(ctx, job, joined, job.WindowEnd, nil, 5*time.Minute); err != nil {
		t.Fatal(err)
	}
	other := NewAbeeDailyOrdinaryScopedJobRepository(db, job.Environment, job.AppID, "oc_other", job.DebugRunID, "08:30")
	if got, err := other.ClaimOrdinaryDailyJobs(ctx, job.Environment, job.AppID, 1, 60, 5*time.Minute); err != nil || len(got) != 0 {
		t.Fatalf("foreign chat claimed: %d %v", len(got), err)
	}
	if err := db.Exec(`INSERT INTO lark_abee_daily_summary_jobs(environment,app_id,chat_id,local_date,run_kind,debug_run_id,window_start,window_end,group_scope,membership_generation,membership_joined_at,attempt_count) SELECT environment,app_id,'oc_other',local_date,run_kind,debug_run_id,window_start,window_end,group_scope,membership_generation,membership_joined_at,4 FROM lark_abee_daily_summary_jobs WHERE id=?::uuid`, job.ID).Error; err != nil {
		t.Fatal(err)
	}
	got, err := jobs.ClaimOrdinaryDailyJobs(ctx, job.Environment, job.AppID, 1, 60, 5*time.Minute)
	if err != nil || len(got) != 1 || got[0].RunKind != "debug" || got[0].DebugRunID != job.DebugRunID {
		t.Fatalf("scoped debug claim: %d %v", len(got), err)
	}
	var untouched int64
	if err := db.Table("lark_abee_daily_summary_jobs").Where("chat_id='oc_other' AND status='PENDING' AND attempt_count=4").Count(&untouched).Error; err != nil || untouched != 1 {
		t.Fatalf("exhausted mutated foreign chat: %d %v", untouched, err)
	}

}

func TestOrdinaryDeliveryIntegrationTaskGenerationFilter(t *testing.T) {
	db, _, job, _ := dailyTwoPhaseFixture(t)
	ctx := context.Background()
	if err := db.Exec(`CREATE TABLE lark_abee_group_todos(id uuid PRIMARY KEY DEFAULT gen_random_uuid(),environment text,app_id text,chat_id text,run_kind text,debug_run_id text,membership_generation integer,recognized_at timestamptz)`).Error; err != nil {
		t.Fatal(err)
	}
	for _, generation := range []int{1, 2} {
		if err := db.Exec(`INSERT INTO lark_abee_group_todos(environment,app_id,chat_id,run_kind,debug_run_id,membership_generation,recognized_at) VALUES (?,?,?,'daily','',?,?)`, job.Environment, job.AppID, job.ChatID, generation, job.WindowStart).Error; err != nil {
			t.Fatal(err)
		}
	}
	reader := NewAbeeDailyOrdinaryTodoStatusReader(db, 2)
	items, _, complete, err := reader.ListStatusCandidates(ctx, job.Environment, job.AppID, job.ChatID, "daily", "", job.WindowEnd, AbeeTodoStatusCursor{}, 10)
	if err != nil || !complete || len(items) != 1 || items[0].MembershipGeneration != 2 {
		t.Fatalf("generation isolation: len=%d complete=%v err=%v", len(items), complete, err)
	}
}
