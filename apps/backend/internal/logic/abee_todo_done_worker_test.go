package logic

import (
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/repo"
	"testing"
	"time"
)

func TestAbeeTodoDoneWorkerScope(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	good := config.LarkAbeeConf{TodoDoneEnabled: true, TodoDoneChatIDs: []string{"oc_fixed"}, TodoDoneActivationTime: now.Add(-time.Minute).Format(time.RFC3339), TodoDoneWindowEnd: now.Add(time.Hour).Format(time.RFC3339), TodoDoneDebugRunID: "fixture", MessageReactionsEnabled: true, MessageReactionsChatIDs: []string{"oc_fixed"}, TodoContractDigest: "digest"}
	if _, err := resolveAbeeTodoDoneSettings("test", "app", good, now); err != nil {
		t.Fatal(err)
	}
	expired := good
	expired.TodoDoneWindowEnd = now.Add(-time.Second).Format(time.RFC3339)
	past, err := resolveAbeeTodoDoneSettings("test", "app", expired, now)
	if err != nil || past.writesAllowed(now) {
		t.Fatal("expired scope must retain read-only reconciliation", err)
	}

	for _, scenario := range []string{"disabled", "no-reactions", "no-debug-run", "no-end", "too-long"} {
		t.Run(scenario, func(t *testing.T) {
			c := good
			switch scenario {
			case "disabled":
				c.TodoDoneEnabled = false
			case "no-reactions":
				c.MessageReactionsEnabled = false
			case "no-chats":
				c.TodoDoneChatIDs = nil
			case "outside-reaction-scope":
				c.TodoDoneChatIDs = []string{"oc_other"}
			case "no-debug-run":
				c.TodoDoneDebugRunID = ""
			case "no-end":
				c.TodoDoneWindowEnd = ""
			case "too-long":
				c.TodoDoneWindowEnd = now.Add(5 * time.Hour).Format(time.RFC3339)
			}
			if _, err := resolveAbeeTodoDoneSettings("test", "app", c, now); err == nil {
				t.Fatal("unsafe configuration accepted")
			}
		})
	}
}

func TestAbeeTodoDoneCreationScopeDoesNotBlockOtherCampaigns(t *testing.T) {
	c := config.LarkAbeeConf{TodoDoneDebugRunID: "only", TodoDoneChatIDs: []string{"oc_fixed"}}
	for _, item := range []repo.AbeeTodoItem{{ChatID: "oc_other", DebugRunID: "only", RunKind: "debug"}, {ChatID: "oc_fixed", DebugRunID: "other", RunKind: "debug"}, {ChatID: "oc_fixed", RunKind: "daily"}} {
		if abeeTodoDoneCreationInScope(item, c) {
			t.Fatal("unrelated creation entered Done gate", item)
		}
	}
	if !abeeTodoDoneCreationInScope(repo.AbeeTodoItem{ChatID: "oc_fixed", DebugRunID: "only", RunKind: "debug"}, c) {
		t.Fatal("exact campaign not gated")
	}
}

func TestAbeeTodoDoneRollingEveningWindowExpiresExactly(t *testing.T) {
	start := time.Date(2026, 10, 26, 10, 25, 0, 0, abeeDailyZone)
	end := time.Date(2026, 10, 26, 22, 0, 0, 0, abeeDailyZone)
	c := config.LarkAbeeConf{TodoDoneEnabled: true, TodoDebugRollingEnabled: true, TodoDoneChatIDs: []string{"oc_fixed"}, MessageReactionsEnabled: true, MessageReactionsChatIDs: []string{"oc_fixed"}, TodoContractDigest: "digest", TodoDoneDebugRunID: "qc-cycle", TodoDoneActivationTime: start.Format(time.RFC3339), TodoDoneWindowEnd: end.Format(time.RFC3339)}
	settings, err := resolveAbeeTodoDoneSettings("test", "app", c, end.Add(-time.Minute))
	if err != nil || !settings.writesAllowed(end.Add(-time.Second)) || settings.writesAllowed(end) {
		t.Fatalf("evening Done bounds failed: %+v %v", settings, err)
	}
	c.TodoDebugRollingEnabled = false
	if _, err := resolveAbeeTodoDoneSettings("test", "app", c, end); err == nil {
		t.Fatal("fixed short-window guard unexpectedly widened")
	}
	c.TodoDebugRollingEnabled = true
	c.TodoDoneWindowEnd = start.Add(121 * time.Hour).Format(time.RFC3339)
	if _, err := resolveAbeeTodoDoneSettings("test", "app", c, end); err == nil {
		t.Fatal("unbounded rolling Done accepted")
	}
}

func TestAbeeTodoDoneRollingContinuesUntilNextMidnight(t *testing.T) {
	start := time.Date(2026, 10, 26, 10, 25, 0, 0, abeeDailyZone)
	end := time.Date(2026, 10, 28, 0, 0, 0, 0, abeeDailyZone)
	c := config.LarkAbeeConf{TodoDoneEnabled: true, TodoDebugRollingEnabled: true, TodoDoneChatIDs: []string{"oc_fixed"}, MessageReactionsEnabled: true, MessageReactionsChatIDs: []string{"oc_fixed"}, TodoContractDigest: "digest", TodoDoneDebugRunID: "qc-cycle", TodoDoneActivationTime: start.Format(time.RFC3339), TodoDoneWindowEnd: end.Format(time.RFC3339)}
	settings, e := resolveAbeeTodoDoneSettings("test", "app", c, end.Add(-time.Minute))
	if e != nil || !settings.writesAllowed(end.Add(-time.Second)) || settings.writesAllowed(end) {
		t.Fatalf("next midnight Done bounds %+v %v", settings, e)
	}
	c.TodoDebugRollingEnabled = false
	if _, e = resolveAbeeTodoDoneSettings("test", "app", c, end); e == nil {
		t.Fatal("fixed short window was widened")
	}
}

func TestAbeeTodoDoneRollingExtendsThroughOctober28(t *testing.T) {
	start := time.Date(2026, 10, 26, 10, 25, 0, 0, abeeDailyZone)
	end := time.Date(2026, 10, 29, 0, 0, 0, 0, abeeDailyZone)
	c := config.LarkAbeeConf{TodoDoneEnabled: true, TodoDebugRollingEnabled: true, TodoDoneChatIDs: []string{"oc_fixed"}, MessageReactionsEnabled: true, MessageReactionsChatIDs: []string{"oc_fixed"}, TodoContractDigest: "digest", TodoDoneDebugRunID: "qc-cycle", TodoDoneActivationTime: start.Format(time.RFC3339), TodoDoneWindowEnd: end.Format(time.RFC3339)}
	settings, err := resolveAbeeTodoDoneSettings("test", "app", c, end.Add(-time.Minute))
	if err != nil || !settings.writesAllowed(end.Add(-time.Second)) || settings.writesAllowed(end) {
		t.Fatalf("extended Done bounds: %+v %v", settings, err)
	}
}
