package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/repo"
	"strings"
	"testing"
	"time"
)

func rollingQCConfig() config.LarkAbeeConf {
	return config.LarkAbeeConf{TodoDebugEnabled: true, TodoDebugRollingEnabled: true, TodoContractDigest: strings.Repeat("a", 64), TodoDebugRunID: "qc-cycle", TodoDebugChatIDs: []string{"oc_one", "oc_two"}, TodoDebugWindowStart: "2026-10-26T10:00:00+08:00", TodoDebugWindowEnd: "2026-10-26T12:00:00+08:00", TodoTaskDebugDispatchEnd: "2026-10-26T12:30:00+08:00", TodoTaskDispatchEnabled: true, TodoTaskCleanupEnabled: true, TodoTaskAppLinkHost: "applink.larksuite.com"}
}

func TestAbeeTodoRollingCampaignScopeAndDispatch(t *testing.T) {
	c := rollingQCConfig()
	start, _ := time.Parse(time.RFC3339, c.TodoDebugWindowStart)
	if _, e := abeeTodoDebugWorkerConfig("test", "abee-dev", c); e != nil {
		t.Fatal(e)
	}
	joined := abeeTodoDebugSnapshotFake{ids: c.TodoDebugChatIDs, fresh: true}
	in, _, e := ResolveAbeeTodoTaskDispatch(context.Background(), joined, "test", "abee-dev", c, start.Add(20*time.Minute))
	if e != nil || !in.CreateEnabled || !in.DebugRolling || in.DebugCreateDelay != 5*time.Minute {
		t.Fatalf("input=%+v err=%v", in, e)
	}
	for _, env := range []string{"prod", "pre"} {
		if _, e := abeeTodoDebugWorkerConfig(env, "abee-dev", c); e == nil {
			t.Fatalf("rolling leaked to %s", env)
		}
	}

	if _, _, e := ResolveAbeeTodoTaskDispatch(context.Background(), abeeTodoDebugSnapshotFake{ids: []string{"oc_one"}, fresh: true}, "test", "abee-dev", c, start.Add(20*time.Minute)); e == nil {
		t.Fatal("unjoined allowed chat accepted")
	}
	if _, _, e := ResolveAbeeTodoTaskDispatch(context.Background(), abeeTodoDebugSnapshotFake{ids: c.TodoDebugChatIDs, fresh: false}, "test", "abee-dev", c, start.Add(20*time.Minute)); e == nil {
		t.Fatal("stale membership accepted")
	}
	expired, _, e := ResolveAbeeTodoTaskDispatch(context.Background(), joined, "test", "abee-dev", c, start.Add(150*time.Minute))
	if e != nil || expired.CreateEnabled || !expired.CleanupEnabled {
		t.Fatalf("expiry must stop creates and retain cleanup: %+v %v", expired, e)
	}
	c.TodoTaskDebugDispatchEnd = start.Add(121 * time.Hour).Format(time.RFC3339)
	if _, e := abeeTodoDebugWorkerConfig("test", "abee-dev", c); e == nil {
		t.Fatal("unbounded campaign accepted")
	}
}

func TestAbeeTodoRollingWindowsAreContiguousAndDoNotSkipSlowReview(t *testing.T) {
	c := rollingQCConfig()
	start, _ := time.Parse(time.RFC3339, c.TodoDebugWindowStart)
	campaign, e := buildAbeeTodoRollingCampaign("test", c, c.TodoDebugChatIDs)
	if e != nil {
		t.Fatal(e)
	}
	w, ready, e := campaign.next(start, start.Add(4*time.Minute))
	if e != nil || ready {
		t.Fatalf("premature window %+v %v", w, e)
	}
	w, ready, e = campaign.next(start, start.Add(17*time.Minute))
	if e != nil || !ready || !w.WindowStart.Equal(start) || !w.WindowEnd.Equal(start.Add(5*time.Minute)) {
		t.Fatalf("skipped delayed first batch %+v %v", w, e)
	}
	w, ready, e = campaign.next(w.WindowEnd, start.Add(17*time.Minute))
	if e != nil || !ready || !w.WindowStart.Equal(start.Add(5*time.Minute)) || !w.WindowEnd.Equal(start.Add(10*time.Minute)) {
		t.Fatalf("second batch %+v %v", w, e)
	}
	_, ready, e = campaign.next(campaign.end, start.Add(3*time.Hour))
	if e != nil || ready {
		t.Fatal("read beyond campaign")
	}
}

func TestAbeeTodoRollingPlanUsesReviewTimeAndKeepsBusinessDeadline(t *testing.T) {
	evidence := todoPlanEvidence(t, "请整理登录问题")
	review := AbeeTodoReview{Ready: true, ResultDigest: strings.Repeat("a", 64), RecognizedAt: time.Date(2026, 10, 19, 11, 30, 0, 0, abeeDailyZone), Accepted: []AbeeTodoExtractCandidate{{CandidateHandle: "c1", SourceHandle: "om_one", EvidenceQuote: "请整理登录问题", Action: "整理登录问题", Decision: "create", AssigneeKind: "absent", SourceSenderOpenID: "ou_sender"}}}
	in := AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: "qc-cycle", DebugCreateDelay: 5 * time.Minute}
	plan, e := PlanAbeeTodoReviewedRun(evidence, review, in)
	if e != nil || len(plan) != 1 || !plan[0].Item.CreateAfter.Equal(review.RecognizedAt.Add(5*time.Minute)) || plan[0].Item.DueDate != "2026-10-20" {
		t.Fatalf("plan=%+v err=%v", plan, e)
	}
	in.RunKind = "daily"
	in.DebugRunID = ""
	if _, e := PlanAbeeTodoReviewedRun(evidence, review, in); e == nil {
		t.Fatal("accelerated schedule leaked into formal mode")
	}
}

func TestAbeeTodoRollingAllowsBoundedEveningQC(t *testing.T) {
	c := rollingQCConfig()
	c.TodoDebugWindowStart = "2026-10-26T10:25:00+08:00"
	c.TodoDebugWindowEnd = "2026-10-26T21:30:00+08:00"
	c.TodoTaskDebugDispatchEnd = "2026-10-26T22:00:00+08:00"
	start, _ := time.Parse(time.RFC3339, c.TodoDebugWindowStart)
	if _, err := abeeTodoDebugWorkerConfig("test", "abee-dev", c); err != nil {
		t.Fatal(err)
	}
	joined := abeeTodoDebugSnapshotFake{ids: c.TodoDebugChatIDs, fresh: true}
	at := time.Date(2026, 10, 26, 21, 40, 0, 0, abeeDailyZone)
	in, _, err := ResolveAbeeTodoTaskDispatch(context.Background(), joined, "test", "abee-dev", c, at)
	if err != nil || !in.CreateEnabled || !in.DebugRolling || in.DebugCreateDelay != 5*time.Minute {
		t.Fatalf("evening scope=%+v err=%v", in, err)
	}
	in.LeaseSeconds = 120
	if _, err := RunAbeeTodoTaskTick(context.Background(), &abeeTodoTaskTickStoreFake{}, &abeeTodoTaskTickSenderFake{}, func(context.Context, repo.AbeeTodoItem) (AbeeTodoEvidence, error) { return AbeeTodoEvidence{}, nil }, in); err != nil {
		t.Fatalf("evening dispatch execution rejected: %v", err)
	}
	expired, _, err := ResolveAbeeTodoTaskDispatch(context.Background(), joined, "test", "abee-dev", c, at.Add(20*time.Minute))
	if err != nil || expired.CreateEnabled {
		t.Fatalf("22:00 did not stop creation: %+v %v", expired, err)
	}
	c.TodoTaskDebugDispatchEnd = start.Add(120*time.Hour + time.Minute).Format(time.RFC3339)
	if _, err := abeeTodoDebugWorkerConfig("test", "abee-dev", c); err == nil {
		t.Fatal("unbounded campaign accepted")
	}
}

func TestAbeeTodoRollingContinuesSameCampaignUntilNextMidnight(t *testing.T) {
	c := rollingQCConfig()
	c.TodoDebugRunID = "req6493-qc-20261026-am3"
	c.TodoDebugWindowStart = "2026-10-26T10:25:00+08:00"
	c.TodoDebugWindowEnd = "2026-10-27T23:30:00+08:00"
	c.TodoTaskDebugDispatchEnd = "2026-10-28T00:00:00+08:00"
	campaign, e := buildAbeeTodoRollingCampaign("test", c, c.TodoDebugChatIDs)
	if e != nil {
		t.Fatal(e)
	}
	if campaign.id != c.TodoDebugRunID {
		t.Fatal("extension replaced campaign identity")
	}
	joined := abeeTodoDebugSnapshotFake{ids: c.TodoDebugChatIDs, fresh: true}
	in, _, e := ResolveAbeeTodoTaskDispatch(context.Background(), joined, "test", "abee-dev", c, campaign.dispatchEnd.Add(-time.Second))
	if e != nil || !in.CreateEnabled {
		t.Fatalf("dispatch before final midnight %+v %v", in, e)
	}
	in, _, e = ResolveAbeeTodoTaskDispatch(context.Background(), joined, "test", "abee-dev", c, campaign.dispatchEnd)
	if e != nil || in.CreateEnabled {
		t.Fatalf("dispatch did not expire exactly %+v %v", in, e)
	}
}

func TestAbeeTodoRollingRestartPrioritizesFreshWindowAndKeepsBacklog(t *testing.T) {
	c := rollingQCConfig()
	campaign, e := buildAbeeTodoRollingCampaign("test", c, c.TodoDebugChatIDs)
	if e != nil {
		t.Fatal(e)
	}
	now := campaign.start.Add(37 * time.Minute)
	completed := []time.Time{campaign.start, campaign.start.Add(5 * time.Minute)}
	queue := newAbeeTodoRollingQueue(completed)
	run, ready, e := queue.next(campaign, now)
	if e != nil || !ready || !run.WindowStart.Equal(campaign.start.Add(30*time.Minute)) {
		t.Fatalf("restart blocked fresh window: %+v %v", run, e)
	}
	queue.finish(run.WindowStart, true, now)
	run, ready, e = queue.next(campaign, now)
	if e != nil || !ready || !run.WindowStart.Equal(campaign.start.Add(10*time.Minute)) {
		t.Fatalf("lost oldest unfinished window: %+v %v", run, e)
	}
	queue.finish(run.WindowStart, false, now)
	run, ready, e = queue.next(campaign, now)
	if e != nil || !ready || !run.WindowStart.Equal(campaign.start.Add(25*time.Minute)) {
		t.Fatalf("failed backlog blocked unrelated window: %+v %v", run, e)
	}
	queue.finish(run.WindowStart, true, now)
	// A failed older slot stays available for retry after its cooldown.
	run, ready, e = queue.next(campaign, now.Add(time.Minute))
	if e != nil || !ready || !run.WindowStart.Equal(campaign.start.Add(10*time.Minute)) {
		t.Fatalf("failed slot lost: %+v %v", run, e)
	}
	queue.finish(run.WindowStart, true, now)
	// The next closure takes priority without waiting for the entire backlog.
	run, ready, e = queue.next(campaign, now.Add(3*time.Minute))
	if e != nil || !ready || !run.WindowStart.Equal(campaign.start.Add(35*time.Minute)) {
		t.Fatalf("new batch starved: %+v %v", run, e)
	}
	_, ready, e = queue.next(campaign, campaign.dispatchEnd)
	if e != nil || ready {
		t.Fatalf("created work after deadline: %v %v", ready, e)
	}
}

func TestAbeeTodoRollingExtendsOriginalCampaignThroughOctober28(t *testing.T) {
	c := rollingQCConfig()
	c.TodoDebugRunID = "req6493-qc-20261026-am3"
	c.TodoDebugWindowStart = "2026-10-26T10:25:00+08:00"
	c.TodoDebugWindowEnd = "2026-10-28T23:30:00+08:00"
	c.TodoTaskDebugDispatchEnd = "2026-10-29T00:00:00+08:00"
	campaign, err := buildAbeeTodoRollingCampaign("test", c, c.TodoDebugChatIDs)
	if err != nil {
		t.Fatal(err)
	}
	if campaign.id != c.TodoDebugRunID || campaign.start.Format(time.RFC3339) != c.TodoDebugWindowStart {
		t.Fatal("extension replaced original campaign or backlog start")
	}
	joined := abeeTodoDebugSnapshotFake{ids: c.TodoDebugChatIDs, fresh: true}
	for _, at := range []time.Time{campaign.dispatchEnd.Add(-time.Second), campaign.dispatchEnd} {
		in, _, err := ResolveAbeeTodoTaskDispatch(context.Background(), joined, "test", "abee-dev", c, at)
		if err != nil || in.CreateEnabled != at.Before(campaign.dispatchEnd) {
			t.Fatalf("cutoff at %v: %+v %v", at, in, err)
		}
	}
	_, ready, err := campaign.next(campaign.end, campaign.dispatchEnd.Add(-time.Minute))
	if err != nil || ready {
		t.Fatal("collection continued after final slot")
	}
}

func TestAbeeTodoRollingTenMinutePlanUsesReviewTime(t *testing.T) {
	evidence := todoPlanEvidence(t, "请整理登录问题")
	review := AbeeTodoReview{Ready: true, ResultDigest: strings.Repeat("a", 64), RecognizedAt: time.Date(2026, 10, 19, 11, 30, 0, 0, abeeDailyZone), Accepted: []AbeeTodoExtractCandidate{{CandidateHandle: "c1", SourceHandle: "om_one", EvidenceQuote: "请整理登录问题", Action: "整理登录问题", Decision: "create", AssigneeKind: "absent", SourceSenderOpenID: "ou_sender"}}}
	in := AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: "qc-cycle", DebugCreateDelay: 10 * time.Minute}
	plan, e := PlanAbeeTodoReviewedRun(evidence, review, in)
	if e != nil || len(plan) != 1 || !plan[0].Item.CreateAfter.Equal(review.RecognizedAt.Add(10*time.Minute)) || plan[0].Item.DueDate != "2026-10-20" {
		t.Fatalf("plan=%+v err=%v", plan, e)
	}
	in.RunKind = "daily"
	in.DebugRunID = ""
	if _, e := PlanAbeeTodoReviewedRun(evidence, review, in); e == nil {
		t.Fatal("accelerated schedule leaked into formal mode")
	}
}
