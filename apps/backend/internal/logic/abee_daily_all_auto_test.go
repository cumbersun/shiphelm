package logic

import (
	"context"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

type allAutoChatsFake struct{ ids []string }

func (f allAutoChatsFake) EligibleAutoChats(context.Context) ([]string, error) { return f.ids, nil }

type allAutoJobsFake struct{ jobs []repo.AbeeDailySummaryJob }

func (f *allAutoJobsFake) Enqueue(_ context.Context, job repo.AbeeDailySummaryJob) (bool, error) {
	f.jobs = append(f.jobs, job)
	return true, nil
}

func TestAllAutoDebugEnqueuesOnlyJoinedAutoBoundChats(t *testing.T) {
	start := time.Date(2026, 10, 12, 10, 0, 0, 0, abeeDailyZone)
	run := AbeeDailyDebugRun{Environment: "test", ChatName: "auto_requirement_chats", RunID: "req5237-all-20261012-1000", WindowStart: start, WindowEnd: start.Add(5 * time.Minute)}
	jobs := &allAutoJobsFake{}
	count, err := EnqueueAbeeDailyAllAutoDebugJobs(context.Background(),
		debugChatListerFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_joined"}, {ChatID: "oc_manual"}}},
		allAutoChatsFake{ids: []string{"oc_joined", "oc_removed"}}, jobs, run, "app-test")
	if err != nil || count != 1 || len(jobs.jobs) != 1 || jobs.jobs[0].ChatID != "oc_joined" || jobs.jobs[0].RunKind != "debug" {
		t.Fatalf("count=%d jobs=%+v err=%v", count, jobs.jobs, err)
	}
	run.Environment = "prod"
	if _, err := EnqueueAbeeDailyAllAutoDebugJobs(context.Background(), debugChatListerFake{}, allAutoChatsFake{}, jobs, run, "app-test"); err == nil {
		t.Fatal("production all-auto debug enqueue accepted")
	}
}

func TestAllAutoDebugEnqueuesOnlyConfiguredFourChats(t *testing.T) {
	start := time.Date(2026, 10, 19, 13, 20, 0, 0, abeeDailyZone)
	run := AbeeDailyDebugRun{Environment: "test", ChatName: "auto_requirement_chats", RunID: "req5237-delay-20261019-1320", WindowStart: start, WindowEnd: start.Add(10 * time.Minute)}
	ids := []string{"oc_a", "oc_b", "oc_c", "oc_d"}
	chats := []larkopenapi.ChatSummary{{ChatID: "oc_a"}, {ChatID: "oc_b"}, {ChatID: "oc_c"}, {ChatID: "oc_d"}, {ChatID: "oc_other"}}
	jobs := &allAutoJobsFake{}
	count, err := EnqueueAbeeDailyAllAutoDebugJobs(context.Background(), debugChatListerFake{chats: chats},
		allAutoChatsFake{ids: append(append([]string(nil), ids...), "oc_other")}, jobs, run, "app-test", ids...)
	if err != nil || count != 4 || len(jobs.jobs) != 4 {
		t.Fatalf("count=%d jobs=%+v err=%v", count, jobs.jobs, err)
	}
	for _, job := range jobs.jobs {
		if job.ChatID == "oc_other" {
			t.Fatal("out-of-scope group was enqueued")
		}
	}
	if _, err := EnqueueAbeeDailyAllAutoDebugJobs(context.Background(), debugChatListerFake{chats: chats},
		allAutoChatsFake{ids: []string{"oc_a", "oc_b", "oc_c"}}, jobs, run, "app-test", ids...); err == nil {
		t.Fatal("missing fourth one-click group should fail closed")
	}
}
