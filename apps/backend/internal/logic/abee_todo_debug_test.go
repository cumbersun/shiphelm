package logic

import (
	"fmt"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

func TestAbeeTodoDebugRunRequiresTestJoinedAllowlistAndShortWindow(t *testing.T) {
	conf := config.LarkAbeeConf{
		TodoDebugEnabled: true, TodoDebugRunID: "req6493-smoke-1",
		TodoDebugChatIDs:     []string{"oc_one", "oc_two"},
		TodoDebugWindowStart: "2026-10-19T10:00:00+08:00",
		TodoDebugWindowEnd:   "2026-10-19T10:05:00+08:00",
		TodoDebugCreateAfter: "2026-10-19T10:07:00+08:00",
	}
	joined := []larkopenapi.ChatSummary{{ChatID: "oc_one"}, {ChatID: "oc_two"}}
	got, err := BuildAbeeTodoDebugRun("test", conf, joined)
	if err != nil || got.RunID != conf.TodoDebugRunID || len(got.ChatIDs) != 2 || got.WindowEnd.Sub(got.WindowStart).Minutes() != 5 {
		t.Fatalf("debug run = %+v, err=%v", got, err)
	}
	for _, change := range []func(*config.LarkAbeeConf){
		func(c *config.LarkAbeeConf) { c.TodoEnabled = true },
		func(c *config.LarkAbeeConf) { c.TodoDebugChatIDs = []string{"oc_one", "oc_one"} },
		func(c *config.LarkAbeeConf) { c.TodoDebugChatIDs = []string{"oc_one", "oc_missing"} },
		func(c *config.LarkAbeeConf) { c.TodoDebugWindowEnd = "2026-10-19T11:05:00+08:00" },
		func(c *config.LarkAbeeConf) { c.TodoDebugCreateAfter = "2026-10-19T10:04:00+08:00" },
		func(c *config.LarkAbeeConf) { c.TodoDebugRunID = "unsafe/run" },
	} {
		bad := conf
		change(&bad)
		if _, err := BuildAbeeTodoDebugRun("test", bad, joined); err == nil {
			t.Fatalf("accepted unsafe test config: %+v", bad)
		}
	}
	if _, err := BuildAbeeTodoDebugRun("prod", conf, joined); err == nil {
		t.Fatal("prod accepted TODO debug run")
	}
}

func TestTodoFixedWindowAcceptsAllJoinedTestGroupsWithinBound(t *testing.T) {
	conf := config.LarkAbeeConf{TodoDebugEnabled: true, TodoDebugRunID: "all-test-fixed", TodoDebugWindowStart: "2026-11-05T13:30:00+08:00", TodoDebugWindowEnd: "2026-11-05T13:50:00+08:00", TodoDebugCreateAfter: "2026-11-05T14:00:00+08:00"}
	var joined []larkopenapi.ChatSummary
	for i := 0; i < 22; i++ {
		id := fmt.Sprintf("oc_group_%d", i)
		conf.TodoDebugChatIDs = append(conf.TodoDebugChatIDs, id)
		joined = append(joined, larkopenapi.ChatSummary{ChatID: id})
	}
	if _, err := BuildAbeeTodoDebugRun("test", conf, joined); err != nil {
		t.Fatal(err)
	}
	if _, err := BuildAbeeTodoDebugRun("test", conf, joined[:21]); err == nil {
		t.Fatal("unjoined group allowed")
	}
	if _, err := BuildAbeeTodoDebugRun("prod", conf, joined); err == nil {
		t.Fatal("production debug allowed")
	}
	for len(conf.TodoDebugChatIDs) <= 64 {
		id := fmt.Sprintf("oc_extra_%d", len(conf.TodoDebugChatIDs))
		conf.TodoDebugChatIDs = append(conf.TodoDebugChatIDs, id)
		joined = append(joined, larkopenapi.ChatSummary{ChatID: id})
	}
	if _, err := BuildAbeeTodoDebugRun("test", conf, joined); err == nil {
		t.Fatal("unbounded group expansion")
	}
}
