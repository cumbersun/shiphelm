package logic

import (
	"context"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

type debugChatListerFake struct {
	chats []larkopenapi.ChatSummary
	err   error
}

func (f debugChatListerFake) ListChats(context.Context) ([]larkopenapi.ChatSummary, error) {
	return f.chats, f.err
}

type debugJobEnqueuerFake struct {
	job        repo.AbeeDailySummaryJob
	calls      int
	err        error
	creatorErr error
}

func (f *debugJobEnqueuerFake) Enqueue(_ context.Context, job repo.AbeeDailySummaryJob) (bool, error) {
	f.calls++
	f.job = job
	return f.err == nil, f.err
}

func (f *debugJobEnqueuerFake) CreatorForChat(context.Context, string) (string, string, error) {
	if f.creatorErr != nil {
		return "", "", f.creatorErr
	}
	return "creator-id", "creator-key", nil
}

func TestEnqueueAbeeDailyDebugJobAcceptsAutoBoundTestGroup(t *testing.T) {
	start := time.Date(2026, 10, 10, 1, 0, 0, 0, abeeDailyZone)
	run := AbeeDailyDebugRun{Environment: "test", ChatName: "【日报E2E-可删】需求群", RunID: "req5237-bound-1", WindowStart: start, WindowEnd: start.Add(5 * time.Minute)}
	jobs := &debugJobEnqueuerFake{}
	created, err := EnqueueAbeeDailyDebugJob(context.Background(), debugChatListerFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_bound", Name: run.ChatName}}}, jobs, run, "app-test")
	if err != nil || !created || jobs.calls != 1 || jobs.job.ChatID != "oc_bound" {
		t.Fatalf("bound group not enqueued: created=%v calls=%d job=%+v err=%v", created, jobs.calls, jobs.job, err)
	}
	jobs = &debugJobEnqueuerFake{creatorErr: errors.New("no auto binding")}
	_, err = EnqueueAbeeDailyDebugJob(context.Background(), debugChatListerFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_unbound", Name: run.ChatName}}}, jobs, run, "app-test")
	if err == nil || jobs.calls != 0 {
		t.Fatalf("unbound group reached enqueue: calls=%d err=%v", jobs.calls, err)
	}
	jobs = &debugJobEnqueuerFake{}
	_, err = EnqueueAbeeDailyDebugJob(context.Background(), debugChatListerFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_bound", Name: run.ChatName}}}, jobs, run, "app-test", "oc_other")
	if err == nil || jobs.calls != 0 {
		t.Fatalf("wrong allowed chat reached enqueue: calls=%d err=%v", jobs.calls, err)
	}
}

func TestValidateAbeeDailyDebugRunIsTestOnlyAndPinned(t *testing.T) {
	start := time.Date(2026, 9, 23, 0, 0, 0, 0, abeeDailyZone)
	valid := AbeeDailyDebugRun{Environment: "test", ChatName: "@abee-test", RunID: "req5237-test-1", WindowStart: start, WindowEnd: start.Add(7 * 24 * time.Hour)}
	if err := ValidateAbeeDailyDebugRun(valid); err != nil {
		t.Fatalf("valid pinned debug run rejected: %v", err)
	}
	for name, run := range map[string]AbeeDailyDebugRun{
		"non-test environment": {Environment: "prod", ChatName: "@abee-test", RunID: valid.RunID, WindowStart: start, WindowEnd: start.Add(time.Hour)},
		"blank chat":           {Environment: "test", ChatName: "", RunID: valid.RunID, WindowStart: start, WindowEnd: start.Add(time.Hour)},
		"window too long":      {Environment: "test", ChatName: "@abee-test", RunID: valid.RunID, WindowStart: start, WindowEnd: start.Add(7*24*time.Hour + time.Second)},
		"empty run id":         {Environment: "test", ChatName: "@abee-test", WindowStart: start, WindowEnd: start.Add(time.Hour)},
	} {
		t.Run(name, func(t *testing.T) {
			if err := ValidateAbeeDailyDebugRun(run); err == nil {
				t.Fatal("invalid debug run accepted")
			}
		})
	}
}

func TestPreDebugRequiresExactAutoBoundChat(t *testing.T) {
	start := time.Date(2026, 10, 14, 11, 45, 0, 0, abeeDailyZone)
	run := AbeeDailyDebugRun{Environment: "staging", ChatName: "pre test group", RunID: "req5237-pre-20261014-1145", WindowStart: start, WindowEnd: start.Add(5 * time.Minute)}
	chats := debugChatListerFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_pre", Name: run.ChatName}}}
	jobs := &debugJobEnqueuerFake{}
	if _, err := EnqueueAbeeDailyDebugJob(context.Background(), chats, jobs, run, "app-pre"); err == nil || jobs.calls != 0 {
		t.Fatalf("pre debug without pinned chat was accepted: calls=%d err=%v", jobs.calls, err)
	}
	if _, err := EnqueueAbeeDailyDebugJob(context.Background(), chats, jobs, run, "app-pre", "oc_other"); err == nil || jobs.calls != 0 {
		t.Fatalf("pre debug with wrong chat was accepted: calls=%d err=%v", jobs.calls, err)
	}
	created, err := EnqueueAbeeDailyDebugJob(context.Background(), chats, jobs, run, "app-pre", "oc_pre")
	if err != nil || !created || jobs.calls != 1 || jobs.job.Environment != "staging" || jobs.job.ChatID != "oc_pre" {
		t.Fatalf("pinned pre debug not enqueued: created=%v calls=%d job=%+v err=%v", created, jobs.calls, jobs.job, err)
	}
}

func TestBuildRecurringAbeeDailyDebugRunUsesStableCompletedWindow(t *testing.T) {
	now := time.Date(2026, 9, 30, 17, 53, 42, 0, abeeDailyZone)
	run, err := BuildRecurringAbeeDailyDebugRun(now, "test", "@abee-test", "req5237-e2e", 5*time.Minute, 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	wantStart := time.Date(2026, 9, 30, 17, 45, 0, 0, abeeDailyZone)
	wantEnd := time.Date(2026, 9, 30, 17, 50, 0, 0, abeeDailyZone)
	if run.RunID != "req5237-e2e-20260930-1745" || !run.WindowStart.Equal(wantStart) || !run.WindowEnd.Equal(wantEnd) {
		t.Fatalf("run = %+v; want stable [17:45,17:50) test window", run)
	}

	otherTick, err := BuildRecurringAbeeDailyDebugRun(now.Add(30*time.Second), "test", "@abee-test", "req5237-e2e", 5*time.Minute, 5*time.Minute)
	if err != nil || otherTick.RunID != run.RunID || !otherTick.WindowStart.Equal(run.WindowStart) || !otherTick.WindowEnd.Equal(run.WindowEnd) {
		t.Fatalf("same bucket changed across worker ticks: run=%+v other=%+v err=%v", run, otherTick, err)
	}

	next, err := BuildRecurringAbeeDailyDebugRun(now.Add(2*time.Minute), "test", "@abee-test", "req5237-e2e", 5*time.Minute, 5*time.Minute)
	if err != nil || next.RunID == run.RunID || !next.WindowStart.Equal(wantEnd) || !next.WindowEnd.Equal(wantEnd.Add(5*time.Minute)) {
		t.Fatalf("next bucket = %+v err=%v", next, err)
	}
}

func TestBuildRecurringAbeeDailyDebugRunTrimsConfiguredPrefix(t *testing.T) {
	now := time.Date(2026, 9, 30, 17, 53, 42, 0, abeeDailyZone)
	run, err := BuildRecurringAbeeDailyDebugRun(now, "test", "@abee-test", " req5237-e2e ", 5*time.Minute, 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if run.RunID != "req5237-e2e-20260930-1745" {
		t.Fatalf("run id = %q; want trimmed prefix", run.RunID)
	}
}

func TestBuildRecurringAbeeDailyDebugRunRejectsUnsafeSchedule(t *testing.T) {
	now := time.Date(2026, 9, 30, 17, 53, 42, 0, abeeDailyZone)
	for name, args := range map[string]struct {
		environment, chatName, prefix string
		interval, window              time.Duration
	}{
		"non-test environment": {"prod", "@abee-test", "req5237-e2e", 5 * time.Minute, 5 * time.Minute},
		"blank chat":           {"test", "", "req5237-e2e", 5 * time.Minute, 5 * time.Minute},
		"too frequent":         {"test", "@abee-test", "req5237-e2e", time.Minute, time.Minute},
		"window overlaps":      {"test", "@abee-test", "req5237-e2e", 5 * time.Minute, 10 * time.Minute},
		"unsafe prefix":        {"test", "@abee-test", "req5237/e2e", 5 * time.Minute, 5 * time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := BuildRecurringAbeeDailyDebugRun(now, args.environment, args.chatName, args.prefix, args.interval, args.window); err == nil {
				t.Fatal("unsafe recurring debug schedule accepted")
			}
		})
	}
}

func TestResolveAbeeDailyDebugChatRequiresOneExactMatch(t *testing.T) {
	items := []larkopenapi.ChatSummary{{ChatID: "wrong", Name: "abee-test-old"}, {ChatID: "target", Name: "@abee-test"}}
	got, err := ResolveAbeeDailyDebugChat(items, "@abee-test")
	if err != nil || got.ChatID != "target" {
		t.Fatalf("resolved=%+v err=%v", got, err)
	}
	for name, chats := range map[string][]larkopenapi.ChatSummary{
		"missing":   {{ChatID: "other", Name: "other"}},
		"ambiguous": {{ChatID: "a", Name: "@abee-test"}, {ChatID: "b", Name: "@abee-test"}},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ResolveAbeeDailyDebugChat(chats, "@abee-test"); err == nil {
				t.Fatal("missing or ambiguous target accepted")
			}
		})
	}
}

func TestEnqueueAbeeDailyDebugJobUsesOnlyPinnedGroupAndStableWindow(t *testing.T) {
	start := time.Date(2026, 9, 23, 0, 0, 0, 0, abeeDailyZone)
	run := AbeeDailyDebugRun{Environment: "test", ChatName: "@abee-test", RunID: "one-shot-1", WindowStart: start, WindowEnd: start.Add(7 * 24 * time.Hour)}
	jobs := &debugJobEnqueuerFake{}
	created, err := EnqueueAbeeDailyDebugJob(context.Background(), debugChatListerFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_other", Name: "Other"}, {ChatID: "oc_test", Name: "@abee-test"}}}, jobs, run, "app-test")
	if err != nil || !created || jobs.calls != 1 || jobs.job.ChatID != "oc_test" || jobs.job.RunKind != "debug" || jobs.job.DebugRunID != run.RunID || !jobs.job.WindowStart.Equal(start) || !jobs.job.WindowEnd.Equal(run.WindowEnd) {
		t.Fatalf("created=%v enqueued=%+v calls=%d err=%v", created, jobs.job, jobs.calls, err)
	}

	jobs = &debugJobEnqueuerFake{}
	_, err = EnqueueAbeeDailyDebugJob(context.Background(), debugChatListerFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_test", Name: "@abee-test"}, {ChatID: "oc_duplicate", Name: "@abee-test"}}}, jobs, run, "app-test")
	if err == nil || jobs.calls != 0 {
		t.Fatalf("ambiguous group reached enqueue: calls=%d err=%v", jobs.calls, err)
	}
	_, err = EnqueueAbeeDailyDebugJob(context.Background(), debugChatListerFake{err: errors.New("access denied")}, jobs, run, "app-test")
	if err == nil || jobs.calls != 0 {
		t.Fatalf("failed chat lookup reached enqueue: calls=%d err=%v", jobs.calls, err)
	}
}
