package logic

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/repo"
)

type todoQueryProfilesFake struct {
	calls  []string
	lookup func(string) (larkabee.LarkUserProfile, error)
}

func (f *todoQueryProfilesFake) GetUserProfile(_ context.Context, id string) (larkabee.LarkUserProfile, error) {
	f.calls = append(f.calls, id)
	return f.lookup(id)
}

func TestAbeeTodoQueryReturnsVerifiedNamesAndRechecksAccessAfterLookup(t *testing.T) {
	for _, mode := range []string{"current_owner", "profile_failure", "revoked"} {
		t.Run(mode, func(t *testing.T) {
			now := time.Now()
			scope := abeeTodoQueryScope{environment: "test", appID: "app", actor: "ou_me", messageID: "om_ask", groups: []repo.AbeeDailyChatCandidate{{ChatID: "oc_a", Generation: 1}}, cutoff: now}
			rows := &todoQueryRowsFake{items: []repo.AbeeTodoItem{{ID: "item", Environment: "test", AppID: "app", ChatID: "oc_a", MembershipGeneration: 1, AssigneeOpenID: "ou_original", RecognizedAt: now.Add(-time.Minute), RunKind: "daily", Status: "CREATED", TaskGUID: "guid"}}}
			profiles := &todoQueryProfilesFake{lookup: func(id string) (larkabee.LarkUserProfile, error) {
				if mode == "profile_failure" {
					return larkabee.LarkUserProfile{}, errors.New("profile unavailable")
				}
				return larkabee.LarkUserProfile{Name: "真实负责人"}, nil
			}}
			resolve := func(context.Context) (abeeTodoQueryScope, error) {
				if mode == "revoked" && len(profiles.calls) > 0 {
					return abeeTodoQueryScope{}, ErrAbeeTodoQueryForbidden
				}
				return scope, nil
			}
			got, err := runAbeeTodoQuerySession(context.Background(), resolve, rows, &todoQueryRemoteFake{status: "todo"}, "", 10, []byte("disposable-test-key-only"), now, profiles)
			if mode == "revoked" {
				if err == nil || len(got.Items) > 0 {
					t.Fatal("returned private results after profile lookup revoked access")
				}
				return
			}
			if err != nil || len(got.Items) != 1 {
				t.Fatalf("query failed: %+v %v", got, err)
			}
			if len(profiles.calls) != 1 || profiles.calls[0] != "ou_me" {
				t.Fatalf("must resolve only remotely verified owner, got %v", profiles.calls)
			}
			if mode == "current_owner" && got.Items[0].AssigneeNames["ou_me"] != "真实负责人" {
				t.Fatalf("verified owner name lost: %+v", got.Items[0])
			}
			if mode == "profile_failure" && (got.Items[0].Status != "todo" || len(got.Items[0].AssigneeNames) > 0) {
				t.Fatal("name failure must retain task fact without guessing name")
			}
		})
	}
}

func TestAbeeTodoQueryNamesPreserveSharedOwnersAndBoundLookups(t *testing.T) {
	profiles := &todoQueryProfilesFake{lookup: func(id string) (larkabee.LarkUserProfile, error) {
		return larkabee.LarkUserProfile{Name: "name-" + id}, nil
	}}
	items := []AbeeTodoQueryItem{
		{Status: "todo", AssigneesVerified: true, AssigneeOpenIDs: []string{"ou_a", "ou_b", "ou_a"}},
		{Status: "todo", AssigneesVerified: true, AssigneeOpenIDs: []string{"ou_b"}},
		{Status: "unverified", AssigneesVerified: true, AssigneeOpenID: "ou_unknown"},
		{Status: "todo", OriginalAssigneeOpenID: "ou_original", AssigneeOpenID: "ou_unknown"},
	}
	enrichAbeeTodoQueryNames(context.Background(), items, profiles)
	if len(profiles.calls) != 2 || len(items[0].AssigneeNames) != 2 || items[1].AssigneeNames["ou_b"] != "name-ou_b" || len(items[2].AssigneeNames) != 0 || len(items[3].AssigneeNames) != 0 {
		t.Fatalf("names escaped current verified owner sets or repeated reads: %+v %+v", profiles.calls, items)
	}
	profiles.calls = nil
	items = nil
	for i := 0; i < 25; i++ {
		items = append(items, AbeeTodoQueryItem{Status: "todo", AssigneesVerified: true, AssigneeOpenID: fmt.Sprintf("ou_%d", i)})
	}
	enrichAbeeTodoQueryNames(context.Background(), items, profiles)
	if len(profiles.calls) != 20 || len(items[24].AssigneeNames) != 0 {
		t.Fatal("profile lookup exceeded per-page budget")
	}
}
