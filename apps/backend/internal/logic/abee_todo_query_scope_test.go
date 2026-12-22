package logic

import (
	"context"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/repo"
)

type todoQueryScopeFake struct {
	message                   larkabee.LarkMessage
	mode                      string
	groups                    []repo.AbeeDailyChatCandidate
	fresh                     bool
	members                   map[string][]string
	memberErr                 map[string]error
	queriedChat, queriedActor string
}

func (f *todoQueryScopeFake) GetMessage(context.Context, string) (larkabee.LarkMessage, error) {
	return f.message, nil
}
func (f *todoQueryScopeFake) GetChatMode(context.Context, string) (string, error) { return f.mode, nil }
func (f *todoQueryScopeFake) QueryChatCandidates(_ context.Context, _, _ string, _ time.Time, _ time.Duration, _ int, chat, actor string) ([]repo.AbeeDailyChatCandidate, bool, error) {
	f.queriedChat, f.queriedActor = chat, actor
	return f.groups, f.fresh, nil
}
func (f *todoQueryScopeFake) ListChatMemberOpenIDs(_ context.Context, chat string) ([]string, error) {
	return f.members[chat], f.memberErr[chat]
}

func TestAbeeTodoQueryScopeNeverExpandsGroupToOtherGroups(t *testing.T) {
	now := time.Now()
	f := &todoQueryScopeFake{message: larkabee.LarkMessage{ChatID: "oc_here", SenderID: "ou_me", SenderIDType: "open_id", SenderType: "user", CreatedAt: now}, mode: "group", fresh: true, groups: []repo.AbeeDailyChatCandidate{{ChatID: "oc_here", Generation: 2}, {ChatID: "oc_other", Generation: 1}}, members: map[string][]string{"oc_here": {"ou_me"}, "oc_other": {"ou_me"}}}
	scope, err := resolveAbeeTodoQueryScope(context.Background(), f, f, f, "test", "app", "om_ask", "ou_me", "mine", now, 2*time.Minute)
	if err != nil || len(scope.groups) != 1 || scope.groups[0].ChatID != "oc_here" || scope.assignee != "ou_me" || f.queriedActor != "ou_me" || f.queriedChat != "oc_here" {
		t.Fatalf("scope=%+v err=%v", scope, err)
	}
	scope, err = resolveAbeeTodoQueryScope(context.Background(), f, f, f, "test", "app", "om_ask", "ou_me", "current_group", now, 2*time.Minute)
	if err != nil || scope.assignee != "" || len(scope.groups) != 1 {
		t.Fatalf("scope=%+v err=%v", scope, err)
	}
}

func TestAbeeTodoPrivateScopeIncludesOnlyCurrentAccessibleOwnGroups(t *testing.T) {
	now := time.Now()
	f := &todoQueryScopeFake{message: larkabee.LarkMessage{ChatID: "oc_dm", SenderID: "ou_me", SenderIDType: "open_id", SenderType: "user", CreatedAt: now}, mode: "p2p", fresh: true, groups: []repo.AbeeDailyChatCandidate{{ChatID: "oc_a", Generation: 2}, {ChatID: "oc_b", Generation: 1}}, members: map[string][]string{"oc_a": {"ou_me"}, "oc_b": {"ou_other"}}}
	scope, err := resolveAbeeTodoQueryScope(context.Background(), f, f, f, "test", "app", "om_ask", "ou_me", "mine", now, 2*time.Minute)
	if err != nil || len(scope.groups) != 1 || scope.groups[0].ChatID != "oc_a" || scope.assignee != "ou_me" || f.queriedActor != "ou_me" || f.queriedChat != "" {
		t.Fatalf("scope=%+v err=%v", scope, err)
	}
	if _, err = resolveAbeeTodoQueryScope(context.Background(), f, f, f, "test", "app", "om_ask", "ou_me", "current_group", now, 2*time.Minute); err == nil {
		t.Fatal("direct message may not list all group tasks")
	}
	f.memberErr = map[string]error{"oc_b": errors.New("lookup failed")}
	if _, err = resolveAbeeTodoQueryScope(context.Background(), f, f, f, "test", "app", "om_ask", "ou_me", "mine", now, 2*time.Minute); err == nil {
		t.Fatal("failed membership lookup returned a misleading complete result")
	}
}

func TestAbeeTodoQueryScopeRejectsForgedOrStaleContext(t *testing.T) {
	now := time.Now()
	for _, kind := range []string{"wrong_sender", "app_sender", "stale_message", "future_message", "stale_inventory", "left_group", "not_member", "unknown_mode", "wrong_id_type", "recalled_message"} {
		t.Run(kind, func(t *testing.T) {
			f := &todoQueryScopeFake{message: larkabee.LarkMessage{ChatID: "oc_here", SenderID: "ou_me", SenderIDType: "open_id", SenderType: "user", CreatedAt: now}, mode: "group", fresh: true, groups: []repo.AbeeDailyChatCandidate{{ChatID: "oc_here", Generation: 2}}, members: map[string][]string{"oc_here": {"ou_me"}}}
			switch kind {
			case "recalled_message":
				f.message.Deleted = true
			case "wrong_sender":
				f.message.SenderID = "ou_other"
			case "app_sender":
				f.message.SenderType = "app"
			case "stale_message":
				f.message.CreatedAt = now.Add(-31 * time.Minute)
			case "future_message":
				f.message.CreatedAt = now.Add(3 * time.Minute)
			case "stale_inventory":
				f.fresh = false
			case "left_group":
				f.groups = nil
			case "not_member":
				f.members = nil
			case "unknown_mode":
				f.mode = "private"
			case "wrong_id_type":
				f.message.SenderIDType = "user_id"
			}
			if _, err := resolveAbeeTodoQueryScope(context.Background(), f, f, f, "test", "app", "om_ask", "ou_me", "mine", now, 2*time.Minute); err == nil {
				t.Fatal("unsafe scope accepted")
			}
		})
	}
}
