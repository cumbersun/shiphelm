package logic

import (
	"context"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
)

func TestAbeeTodoTaskDispatchScopeRequiresCleanupAndFreshDebugAllowlist(t *testing.T) {
	start := time.Date(2026, 10, 20, 10, 0, 0, 0, time.FixedZone("CST", 8*3600))
	createAfter := start.Add(10 * time.Minute)
	conf := config.LarkAbeeConf{TodoDebugEnabled: true, TodoTaskDispatchEnabled: true,
		TodoTaskCleanupEnabled: true, TodoTaskAppLinkHost: "applink.feishu.cn",
		TodoContractDigest: strings.Repeat("a", 64), TodoDebugRunID: "short-one",
		TodoDebugChatIDs: []string{"oc_one", "oc_two"}, TodoDebugWindowStart: start.Format(time.RFC3339),
		TodoDebugWindowEnd:       start.Add(5 * time.Minute).Format(time.RFC3339),
		TodoDebugCreateAfter:     createAfter.Format(time.RFC3339),
		TodoTaskDebugDispatchEnd: createAfter.Add(5 * time.Minute).Format(time.RFC3339)}
	joined := abeeTodoDebugSnapshotFake{ids: []string{"oc_one", "oc_two"}, fresh: true}
	for _, scenario := range []struct {
		name   string
		now    time.Time
		wantOn bool
	}{
		{name: "before", now: createAfter.Add(-time.Second)},
		{name: "inside", now: createAfter.Add(time.Minute), wantOn: true},
		{name: "end exclusive", now: createAfter.Add(5 * time.Minute)},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			input, maxAge, err := ResolveAbeeTodoTaskDispatch(context.Background(), joined, "test", "abee-dev", conf, scenario.now)
			if err != nil || input.CreateEnabled != scenario.wantOn || input.CleanupEnabled != true ||
				maxAge <= 0 || (scenario.wantOn && (input.DebugRunID != "short-one" || len(input.AllowedChatIDs) != 2)) {
				t.Fatalf("scope=%+v age=%v err=%v", input, maxAge, err)
			}
		})
	}
	conf.TodoTaskCleanupEnabled = false
	if _, _, err := ResolveAbeeTodoTaskDispatch(context.Background(), joined, "test", "abee-dev", conf, createAfter.Add(time.Minute)); err == nil {
		t.Fatal("new creates allowed without deletion compensation")
	}
	conf.TodoTaskCleanupEnabled = true
	if _, _, err := ResolveAbeeTodoTaskDispatch(context.Background(), abeeTodoDebugSnapshotFake{ids: []string{"oc_one"}, fresh: true}, "test", "abee-dev", conf, createAfter.Add(time.Minute)); err == nil {
		t.Fatal("removed test group passed allowlist")
	}
	if _, _, err := ResolveAbeeTodoTaskDispatch(context.Background(), joined, "pre", "abee-dev", conf, createAfter.Add(time.Minute)); err == nil {
		t.Fatal("test short-window dispatch leaked into pre")
	}
	conf.TodoDebugEnabled = false
	conf.TodoEnabled = true
	if _, _, err := ResolveAbeeTodoTaskDispatch(context.Background(), joined, "test", "abee-dev", conf, createAfter.Add(time.Minute)); err == nil {
		t.Fatal("unbounded formal dispatch reached test before short-window acceptance")
	}
}

func TestAbeeTodoDispatchDoesNotReadRecoveryLists(t *testing.T) {
	input, _, err := ResolveAbeeTodoTaskDispatch(context.Background(), nil, "test", "abee-dev", config.LarkAbeeConf{
		TodoTaskCleanupEnabled: true, TodoTaskRecoveryTasklistGUID: "dedicated-list",
	}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	store := &abeeTodoTaskTickStoreFake{}
	sender := &abeeTodoTaskTickSenderFake{}
	// This sender lacks tasklist reads. Cleanup on the production dispatch
	// path must still tick while an independent worker owns those reads.
	if _, err := RunAbeeTodoTaskTick(context.Background(), store, sender, nil, input); err != nil {
		t.Fatal(err)
	}
}
