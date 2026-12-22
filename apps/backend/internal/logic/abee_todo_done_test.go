package logic

import (
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"testing"
)

func TestAbeeTodoDoneRequiresUniqueCurrentOwner(t *testing.T) {
	item := repo.AbeeTodoItem{ID: "one", AssigneeOpenID: "ou_b", SourceVersion: "v1", Status: "PENDING"}
	reactions := []larkopenapi.MessageReaction{{ReactionID: "r1", ActionTime: "123"}}
	reactions[0].Operator.OperatorID = "ou_b"
	reactions[0].Operator.OperatorType = "user"
	reactions[0].ReactionType.EmojiType = "DONE"
	if _, ok := selectAbeeTodoDone(item, []repo.AbeeTodoItem{item}, reactions); !ok {
		t.Fatal("unique owner's Done rejected")
	}
	other := item
	other.ID = "two"
	if _, ok := selectAbeeTodoDone(item, []repo.AbeeTodoItem{item, other}, reactions); ok {
		t.Fatal("ambiguous same-owner items accepted")
	}
	other.AssigneeOpenID = "ou_c"
	if _, ok := selectAbeeTodoDone(item, []repo.AbeeTodoItem{item, other}, reactions); !ok {
		t.Fatal("other owner's item should not cause ambiguity")
	}
	for _, actor := range []string{"ou_a", ""} {
		reactions[0].Operator.OperatorID = actor
		if _, ok := selectAbeeTodoDone(item, []repo.AbeeTodoItem{item}, reactions); ok {
			t.Fatal("wrong actor accepted")
		}
	}
	reactions[0].Operator.OperatorID = "ou_b"
	reactions[0].Operator.OperatorType = "app"
	if _, ok := selectAbeeTodoDone(item, []repo.AbeeTodoItem{item}, reactions); ok {
		t.Fatal("app accepted")
	}
	reactions[0].Operator.OperatorType = "user"
	reactions[0].ReactionType.EmojiType = "OK"
	if _, ok := selectAbeeTodoDone(item, []repo.AbeeTodoItem{item}, reactions); ok {
		t.Fatal("OK completed work")
	}
	if _, ok := selectAbeeTodoDone(item, []repo.AbeeTodoItem{item}, nil); ok {
		t.Fatal("removed Done accepted")
	}
}

func TestAbeeTodoFulfilledCannotCreateOrBecomeRemoteCompleted(t *testing.T) {
	current := AbeeTodoLifecycle{Status: AbeeTodoFulfilled}
	next, action, err := AdvanceAbeeTodo(current, AbeeTodoEvent{Kind: AbeeTodoCancel})
	if err != nil || next.Status != AbeeTodoCancelled || action != AbeeTodoActionNone {
		t.Fatal("local fulfillment recall", next, action, err)
	}
	for _, kind := range []AbeeTodoEventKind{AbeeTodoStartCreate, AbeeTodoCreated, AbeeTodoComplete} {
		if _, _, err := AdvanceAbeeTodo(current, AbeeTodoEvent{Kind: kind, TaskGUID: "remote"}); err == nil {
			t.Fatalf("unexpected transition %s", kind)
		}
	}
}

func TestSharedTodoDoneRequiresEveryOwnerAndUnambiguousSource(t *testing.T) {
	item := repo.AbeeTodoItem{ID: "shared", AssigneeOpenID: "ou_a", AssigneeOpenIDs: repo.AbeeTodoOwners{"ou_a", "ou_b"}, SourceVersion: "v1", Status: "CREATED"}
	a := larkopenapi.MessageReaction{ReactionID: "a", ActionTime: "123"}
	a.Operator.OperatorID = "ou_a"
	a.Operator.OperatorType = "user"
	a.ReactionType.EmojiType = "DONE"
	b := a
	b.ReactionID = "b"
	b.ActionTime = "124"
	b.Operator.OperatorID = "ou_b"
	if _, ok := selectAbeeTodoDone(item, []repo.AbeeTodoItem{item}, []larkopenapi.MessageReaction{a}); ok {
		t.Fatal("one owner completed shared task")
	}
	if got, ok := selectAbeeTodoDone(item, []repo.AbeeTodoItem{item}, []larkopenapi.MessageReaction{b, a}); !ok || got.ReactionID != "b" {
		t.Fatal("all-owner proof not selected deterministically")
	}
	other := item
	other.ID = "other"
	other.AssigneeOpenID = "ou_b"
	other.AssigneeOpenIDs = nil
	if _, ok := selectAbeeTodoDone(item, []repo.AbeeTodoItem{item, other}, []larkopenapi.MessageReaction{a, b}); ok {
		t.Fatal("ambiguous second-owner work completed")
	}
	if _, ok := selectAbeeTodoDone(item, []repo.AbeeTodoItem{item}, []larkopenapi.MessageReaction{a, b, b}); ok {
		t.Fatal("duplicate proof accepted")
	}
}
