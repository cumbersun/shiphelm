package logic

import (
	"encoding/json"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/repo"
	"testing"
	"time"
)

func TestAbeeTodoDoneAllChatsProductionScope(t *testing.T) {
	var c config.LarkAbeeConf
	if err := json.Unmarshal([]byte(`{"TodoDoneEnabled":true,"MessageReactionsEnabled":true,"TodoContractDigest":"contract","TodoDoneActivationTime":"2026-11-06T00:00:00+08:00"}`), &c); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 6, 1, 0, 0, 0, time.UTC)
	if _, err := resolveAbeeTodoDoneSettings("prod", "app", c, now); err != nil {
		t.Fatal("default production all-chat Done rejected", err)
	}
	for _, env := range []string{"test", "pre"} {
		if _, err := resolveAbeeTodoDoneSettings(env, "app", c, now); err == nil {
			t.Fatal("global scope escaped production", env)
		}
	}
	for _, mutate := range []func(*config.LarkAbeeConf){
		func(c *config.LarkAbeeConf) { c.TodoDoneDebugRunID = "test" },
		func(c *config.LarkAbeeConf) { c.TodoDoneWindowEnd = now.Add(time.Hour).Format(time.RFC3339) },
	} {
		bad := c
		mutate(&bad)
		if _, err := resolveAbeeTodoDoneSettings("prod", "app", bad, now); err == nil {
			t.Fatal("contradictory global scope accepted")
		}
	}
	item := repo.AbeeTodoItem{Environment: "prod", AppID: "app", ChatID: "oc_unlisted", RunKind: "daily"}
	if !abeeTodoDoneCreationInScope(item, c) {
		t.Fatal("global Done must guard creation for unlisted group")
	}
	item.Environment = "test"
	if abeeTodoDoneCreationInScope(item, c) {
		t.Fatal("test task entered production global guard")
	}
}

func TestAbeeTodoDoneAllChatsTestScope(t *testing.T) {
	var c config.LarkAbeeConf
	_ = json.Unmarshal([]byte(`{"TodoDoneEnabled":true,"MessageReactionsEnabled":true,"TodoContractDigest":"contract","TodoDoneActivationTime":"2026-11-06T10:00:00+08:00","TodoDoneWindowEnd":"2026-11-06T12:00:00+08:00","TodoDoneDebugRunID":"global-test"}`), &c)
	now := time.Date(2026, 11, 6, 3, 0, 0, 0, time.UTC)
	if _, err := resolveAbeeTodoDoneSettings("test", "app", c, now); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveAbeeReactionSettings("test", "app", c); err != nil {
		t.Fatal(err)
	}
	item := repo.AbeeTodoItem{Environment: "test", AppID: "app", ChatID: "oc_not_pinned", RunKind: "debug", DebugRunID: "global-test"}
	if !abeeTodoDoneCreationInScope(item, c) {
		t.Fatal("all-chat test creation is not gated")
	}
	item.DebugRunID = "other"
	if abeeTodoDoneCreationInScope(item, c) {
		t.Fatal("other campaign gated")
	}
	c.TodoDoneWindowEnd = ""
	if _, err := resolveAbeeTodoDoneSettings("test", "app", c, now); err == nil {
		t.Fatal("unbounded test accepted")
	}
}

func TestAbeeTodoDoneLegacyListsDoNotRestrictDefaultGlobalScope(t *testing.T) {
	now := time.Date(2026, 11, 6, 3, 0, 0, 0, time.UTC)
	c := config.LarkAbeeConf{TodoDoneEnabled: true, MessageReactionsEnabled: true, TodoContractDigest: "contract", TodoDoneActivationTime: now.Add(-time.Minute).Format(time.RFC3339), TodoDoneChatIDs: []string{"oc_legacy"}, MessageReactionsChatIDs: []string{"oc_other_legacy"}}
	for _, env := range []string{"prod", "test"} {
		if env == "test" {
			c.TodoDoneDebugRunID = "global"
			c.TodoDoneWindowEnd = now.Add(time.Hour).Format(time.RFC3339)
		}
		settings, err := resolveAbeeTodoDoneSettings(env, "app", c, now)
		if err != nil || !settings.scope.AllChats || len(settings.scope.ChatIDs) != 0 {
			t.Fatalf("legacy Done list restricted %s: %#v %v", env, settings, err)
		}
		reactions, err := resolveAbeeReactionSettings(env, "app", c)
		if err != nil || !reactions.allChats || len(reactions.chatIDs) != 0 {
			t.Fatalf("legacy reaction list restricted %s: %#v %v", env, reactions, err)
		}
	}
}
