package logic

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

func TestAbeeTodoDebugWorkerConfigRequiresIsolatedTestAndContract(t *testing.T) {
	conf := config.LarkAbeeConf{TodoDebugEnabled: true, TodoContractDigest: strings.Repeat("b", 64),
		TodoDebugRunID: "short-window", TodoDebugChatIDs: []string{"oc_group"},
		TodoDebugWindowStart: "2026-10-19T10:00:00+08:00", TodoDebugWindowEnd: "2026-10-19T10:05:00+08:00",
		TodoDebugCreateAfter: "2026-10-19T10:10:00+08:00"}
	if age, err := abeeTodoDebugWorkerConfig("test", "abee-dev", conf); err != nil || age != 10*time.Minute {
		t.Fatalf("valid debug age=%v err=%v", age, err)
	}
	conf.TodoEnabled = true
	if _, err := abeeTodoDebugWorkerConfig("test", "abee-dev", conf); err == nil {
		t.Fatal("debug and formal mode overlapped")
	}
	conf.TodoEnabled = false
	for _, environment := range []string{"pre", "prod", ""} {
		if _, err := abeeTodoDebugWorkerConfig(environment, "abee-dev", conf); err == nil {
			t.Fatalf("%s allowed debug", environment)
		}
	}
	conf.TodoContractDigest = ""
	if _, err := abeeTodoDebugWorkerConfig("test", "abee-dev", conf); err == nil {
		t.Fatal("debug started without a pinned expert contract")
	}
}

func TestAbeeTodoDebugGroupUsesReviewedNoTodoPathAndExactAllowlist(t *testing.T) {
	start := time.UnixMilli(1792378800000).Add(-time.Minute)
	end := start.Add(5 * time.Minute)
	message := todoEvidenceMessage("om_one", "只是讨论一下")
	reader := &abeeTodoForwardReader{abeeDailyHistoryFake: &abeeDailyHistoryFake{
		chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, chatItems: []larkopenapi.ChatMessage{message},
	}, contents: []larkopenapi.ChatMessage{message}}
	member := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{
		State: repo.AbeeGroupJoined, Generation: 3, JoinedAt: start,
	}}
	run := AbeeTodoDebugRun{RunID: "short-window", ChatIDs: []string{"oc_group"},
		WindowStart: start, WindowEnd: end, CreateAfter: end.Add(5 * time.Minute)}
	input := AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: run.RunID,
		DebugCreateAfter: run.CreateAfter, ContractDigest: strings.Repeat("b", 64), MembershipMaxAge: 5 * time.Minute}
	runs := &abeeTodoRunStoreFake{}
	items := &abeeTodoSubmitStoreFake{}
	result, err := RunAbeeTodoDebugGroup(context.Background(), "oc_group", run, member,
		abeeTodoBindingFake{scope: "unbound"}, reader, &abeeTodoThreadIndexFake{}, runs, items,
		&abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"none"}],"candidates":[]}`},
		&abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"checked"}],"verdicts":[]}`},
		input, func() time.Time { return end.Add(time.Minute) })
	if err != nil || result.Disposition != "no_todo" || !runs.recorded || items.called || runs.frozen.DebugRunID != run.RunID {
		t.Fatalf("debug review=%+v run=%+v submit=%v err=%v", result, runs, items.called, err)
	}
	reader.chatReads = 0
	if _, err := RunAbeeTodoDebugGroup(context.Background(), "oc_other", run, member,
		abeeTodoBindingFake{scope: "unbound"}, reader, &abeeTodoThreadIndexFake{}, runs, items,
		nil, nil, input, func() time.Time { return end.Add(time.Minute) }); err == nil || reader.chatReads != 0 {
		t.Fatalf("unlisted chat was read: reads=%d err=%v", reader.chatReads, err)
	}
}

func TestAbeeTodoDebugGroupBlocksUnknownOldThreadCoverage(t *testing.T) {
	start := time.UnixMilli(1792378800000).Add(-time.Minute)
	end := start.Add(5 * time.Minute)
	reader := &abeeTodoForwardReader{abeeDailyHistoryFake: &abeeDailyHistoryFake{
		chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}},
	}}
	run := AbeeTodoDebugRun{RunID: "short-window", ChatIDs: []string{"oc_group"},
		WindowStart: start, WindowEnd: end, CreateAfter: end.Add(5 * time.Minute)}
	input := AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: run.RunID,
		DebugCreateAfter: run.CreateAfter, ContractDigest: strings.Repeat("b", 64), MembershipMaxAge: 5 * time.Minute}
	member := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{
		State: repo.AbeeGroupJoined, Generation: 3, JoinedAt: start.Add(-time.Hour),
	}}
	runs := &abeeTodoRunStoreFake{}
	_, err := RunAbeeTodoDebugGroup(context.Background(), "oc_group", run, member,
		abeeTodoBindingFake{scope: "unbound"}, reader, &abeeTodoThreadIndexFake{}, runs,
		&abeeTodoSubmitStoreFake{}, nil, nil, input, func() time.Time { return end.Add(time.Minute) })
	if !errors.Is(err, ErrAbeeThreadCoverageUnknown) || runs.frozen.ChatID != "" {
		t.Fatalf("missing old-thread coverage reached agents: run=%+v err=%v", runs.frozen, err)
	}
}

type abeeTodoDebugSnapshotFake struct {
	ids   []string
	fresh bool
	err   error
}

func (f abeeTodoDebugSnapshotFake) JoinedChats(context.Context, string, string, time.Time, time.Duration) ([]string, bool, error) {
	return f.ids, f.fresh, f.err
}

func TestAbeeTodoDebugTickIsolatesGroupsAndRejectsStaleOrExpiredRun(t *testing.T) {
	start := time.UnixMilli(1792378800000).Add(-time.Minute)
	end := start.Add(5 * time.Minute)
	conf := config.LarkAbeeConf{
		TodoDebugEnabled: true, TodoContractDigest: strings.Repeat("b", 64), TodoDebugRunID: "two-groups",
		TodoDebugChatIDs:     []string{"oc_one", "oc_two"},
		TodoDebugWindowStart: start.Format(time.RFC3339), TodoDebugWindowEnd: end.Format(time.RFC3339),
		TodoDebugCreateAfter: end.Add(5 * time.Minute).Format(time.RFC3339),
	}
	snapshot := abeeTodoDebugSnapshotFake{ids: []string{"oc_one", "oc_two"}, fresh: true}
	var visited []string
	process := func(_ context.Context, chatID string, _ AbeeTodoDebugRun) (AbeeTodoProcessResult, error) {
		visited = append(visited, chatID)
		if chatID == "oc_one" {
			return AbeeTodoProcessResult{}, errors.New("one group unavailable")
		}
		return AbeeTodoProcessResult{Disposition: "no_todo"}, nil
	}
	result, err := RunAbeeTodoDebugTick(context.Background(), snapshot, "test", "abee-dev", conf,
		end.Add(time.Minute), 5*time.Minute, process)
	if err == nil || result.EligibleGroups != 2 || result.FailedGroups != 1 || result.ProcessedGroups != 1 ||
		len(visited) != 2 || visited[0] != "oc_one" || visited[1] != "oc_two" {
		t.Fatalf("debug groups result=%+v visited=%v err=%v", result, visited, err)
	}
	visited = nil
	_, err = RunAbeeTodoDebugTick(context.Background(), abeeTodoDebugSnapshotFake{ids: snapshot.ids},
		"test", "abee-dev", conf, end.Add(time.Minute), 5*time.Minute, process)
	if err == nil || len(visited) != 0 {
		t.Fatalf("stale snapshot processed groups: %v %v", visited, err)
	}
	result, err = RunAbeeTodoDebugTick(context.Background(), snapshot, "test", "abee-dev", conf,
		end.Add(-time.Second), 5*time.Minute, process)
	if err != nil || result.ProcessedGroups != 0 || len(visited) != 0 {
		t.Fatalf("open window processed groups: %+v %v %v", result, visited, err)
	}
	_, err = RunAbeeTodoDebugTick(context.Background(), snapshot, "test", "abee-dev", conf,
		end.Add(5*time.Minute), 5*time.Minute, process)
	if !errors.Is(err, ErrAbeeTodoDebugExpired) || len(visited) != 0 {
		t.Fatalf("expired window processed groups: %v %v", visited, err)
	}
}

func TestAbeeTodoRollingRejoinKeepsPostJoinPartialWindow(t *testing.T) {
	start := time.UnixMilli(1792378800000).Add(-time.Minute)
	end := start.Add(5 * time.Minute)
	message := todoEvidenceMessage("om_one", "只是讨论一下")
	reader := &abeeTodoForwardReader{abeeDailyHistoryFake: &abeeDailyHistoryFake{
		chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, chatItems: []larkopenapi.ChatMessage{message},
	}, contents: []larkopenapi.ChatMessage{message}}
	member := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{
		State: repo.AbeeGroupJoined, Generation: 3, JoinedAt: start.Add(30*time.Second + 500*time.Millisecond),
	}}
	run := AbeeTodoDebugRun{RunID: "short-window", ChatIDs: []string{"oc_group"},
		WindowStart: start, WindowEnd: end, CreateAfter: end.Add(5 * time.Minute)}
	input := AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: run.RunID,
		DebugCreateAfter: run.CreateAfter, DebugCreateDelay: 10 * time.Minute, ContractDigest: strings.Repeat("b", 64), MembershipMaxAge: 5 * time.Minute}
	runs := &abeeTodoRunStoreFake{}
	items := &abeeTodoSubmitStoreFake{}
	result, err := RunAbeeTodoDebugGroup(context.Background(), "oc_group", run, member,
		abeeTodoBindingFake{scope: "unbound"}, reader, &abeeTodoThreadIndexFake{}, runs, items,
		&abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"none"}],"candidates":[]}`},
		&abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"checked"}],"verdicts":[]}`},
		input, func() time.Time { return end.Add(time.Minute) })
	if err != nil || result.Disposition != "no_todo" || !runs.recorded || items.called || runs.frozen.DebugRunID != run.RunID || !runs.frozen.WindowStart.Equal(start.Add(31*time.Second)) {
		t.Fatalf("debug review=%+v run=%+v submit=%v err=%v", result, runs, items.called, err)
	}
}
