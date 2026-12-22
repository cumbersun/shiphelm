package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/repo"
	"testing"
	"time"
)

func TestAbeeTodoQueryCursorBoundToMessageActorAndMembership(t *testing.T) {
	now := time.Now().UTC()
	scope := abeeTodoQueryScope{environment: "test", appID: "app", actor: "ou_me", assignee: "ou_me", messageID: "om_one", groups: []repo.AbeeDailyChatCandidate{{ChatID: "oc_a", Generation: 1}}, cutoff: now}
	key := []byte("disposable-test-key-only")
	after := repo.AbeeTodoStatusCursor{ID: "00000000-0000-4000-8000-000000000001", RecognizedAt: now.Add(-time.Minute)}
	token, err := encodeAbeeTodoQueryCursor(scope, after, key)
	if err != nil {
		t.Fatal(err)
	}
	got, cutoff, err := decodeAbeeTodoQueryCursor(token, scope, key, now.Add(time.Minute))
	if err != nil || got.ID != after.ID || !cutoff.Equal(now) {
		t.Fatalf("cursor roundtrip %v", err)
	}
	for _, kind := range []string{"actor", "message", "view", "generation", "app", "environment", "tampered", "expired"} {
		candidate := scope
		candidate.groups = append([]repo.AbeeDailyChatCandidate(nil), scope.groups...)
		raw := token
		clock := now
		switch kind {
		case "actor":
			candidate.actor = "ou_other"
		case "message":
			candidate.messageID = "om_other"
		case "view":
			candidate.assignee = ""
		case "generation":
			candidate.groups[0].Generation++
		case "app":
			candidate.appID = "other"
		case "environment":
			candidate.environment = "prod"
		case "tampered":
			raw = token + "a"
		case "expired":
			clock = now.Add(31 * time.Minute)
		}
		if _, _, err := decodeAbeeTodoQueryCursor(raw, candidate, key, clock); err == nil {
			t.Fatalf("accepted %s cursor", kind)
		}
	}
}

func TestAbeeTodoQueryRechecksMembershipBeforeReturning(t *testing.T) {
	now := time.Now()
	scope := abeeTodoQueryScope{environment: "test", appID: "app", actor: "ou_me", assignee: "ou_me", messageID: "om_one", groups: []repo.AbeeDailyChatCandidate{{ChatID: "oc_a", Generation: 1}}, cutoff: now}
	rows := &todoQueryRowsFake{items: []repo.AbeeTodoItem{{ID: "one", Environment: "test", AppID: "app", ChatID: "oc_a", MembershipGeneration: 1, AssigneeOpenID: "ou_me", RecognizedAt: now.Add(-time.Minute), RunKind: "daily", Status: "PENDING", Summary: "private"}}}
	for _, changed := range []bool{false, true} {
		calls := 0
		resolve := func(context.Context) (abeeTodoQueryScope, error) {
			calls++
			s := scope
			if changed && calls > 1 {
				s.groups = nil
			}
			return s, nil
		}
		got, err := runAbeeTodoQuerySession(context.Background(), resolve, rows, &todoQueryRemoteFake{}, "", 10, []byte("disposable-test-key-only"), now)
		if changed && (err == nil || len(got.Items) != 0) {
			t.Fatal("revoked scope returned contents")
		}
		if !changed && (err != nil || len(got.Items) != 1 || calls != 2) {
			t.Fatalf("valid scoped read failed %+v %v calls=%d", got, err, calls)
		}
	}
}
