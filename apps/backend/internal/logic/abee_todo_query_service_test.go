package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/repo"
	"testing"
	"time"
)

type todoQueryIdentityFake struct{ user string }

func (f todoQueryIdentityFake) Resolve(context.Context, string) (larkabee.UserIdentity, error) {
	return larkabee.UserIdentity{UserID: f.user}, nil
}
func TestAbeeTodoQueryAuthenticatedUserMustMatchMessageSender(t *testing.T) {
	now := time.Now()
	f := &todoQueryScopeFake{message: larkabee.LarkMessage{ChatID: "oc_here", SenderID: "ou_me", SenderIDType: "open_id", SenderType: "user", CreatedAt: now}, mode: "group", fresh: true, groups: []repo.AbeeDailyChatCandidate{{ChatID: "oc_here", Generation: 1}}, members: map[string][]string{"oc_here": {"ou_me"}}}
	for _, uid := range []string{"", "other", "user-me"} {
		scope, err := resolveAuthenticatedAbeeTodoQueryScope(context.Background(), "test", "app", uid, "om_ask", "mine", now, f, todoQueryIdentityFake{user: "user-me"}, f, f, 10*time.Minute)
		if uid == "user-me" && (err != nil || scope.actor != "ou_me") {
			t.Fatalf("valid user denied %v", err)
		}
		if uid != "user-me" && err == nil {
			t.Fatal("forged actor accepted")
		}
	}
}
