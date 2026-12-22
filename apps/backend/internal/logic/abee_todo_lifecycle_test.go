package logic

import (
	"testing"
	"time"
)

func TestAbeeTodoLifecycleCancellationSurvivesInflightCreation(t *testing.T) {
	state := AbeeTodoLifecycle{Status: AbeeTodoPrechecking}
	state, action, err := AdvanceAbeeTodo(state, AbeeTodoEvent{Kind: AbeeTodoStartCreate})
	if err != nil || state.Status != AbeeTodoCreating || action != AbeeTodoActionCreate {
		t.Fatalf("start create: state=%+v action=%q err=%v", state, action, err)
	}
	state, action, err = AdvanceAbeeTodo(state, AbeeTodoEvent{Kind: AbeeTodoCancel})
	if err != nil || state.Status != AbeeTodoCancelPending || action != AbeeTodoActionNone {
		t.Fatalf("cancel in flight: state=%+v action=%q err=%v", state, action, err)
	}
	state, action, err = AdvanceAbeeTodo(state, AbeeTodoEvent{Kind: AbeeTodoCreated, TaskGUID: "guid-1"})
	if err != nil || state.Status != AbeeTodoCancelPending || state.TaskGUID != "guid-1" || action != AbeeTodoActionDelete {
		t.Fatalf("late create: state=%+v action=%q err=%v", state, action, err)
	}
	state, action, err = AdvanceAbeeTodo(state, AbeeTodoEvent{Kind: AbeeTodoDeleted})
	if err != nil || state.Status != AbeeTodoCancelled || action != AbeeTodoActionNone {
		t.Fatalf("deleted: state=%+v action=%q err=%v", state, action, err)
	}
	if _, _, err := AdvanceAbeeTodo(state, AbeeTodoEvent{Kind: AbeeTodoStartCreate}); err == nil {
		t.Fatal("cancelled item was resurrected")
	}
}

func TestAbeeTodoLifecycleUnknownResultNeverBlindlyCreatesAgain(t *testing.T) {
	state, _, _ := AdvanceAbeeTodo(AbeeTodoLifecycle{Status: AbeeTodoPrechecking}, AbeeTodoEvent{Kind: AbeeTodoStartCreate})
	state, action, err := AdvanceAbeeTodo(state, AbeeTodoEvent{Kind: AbeeTodoCreateUnknown})
	if err != nil || state.Status != AbeeTodoUnknown || action != AbeeTodoActionReconcile {
		t.Fatalf("unknown create: state=%+v action=%q err=%v", state, action, err)
	}
	if _, _, err := AdvanceAbeeTodo(state, AbeeTodoEvent{Kind: AbeeTodoStartCreate}); err == nil {
		t.Fatal("unknown creation was blindly retried")
	}
	state, action, err = AdvanceAbeeTodo(state, AbeeTodoEvent{Kind: AbeeTodoCancel})
	if err != nil || state.Status != AbeeTodoCancelPending || action != AbeeTodoActionReconcile {
		t.Fatalf("cancel unknown create: state=%+v action=%q err=%v", state, action, err)
	}
	state, action, err = AdvanceAbeeTodo(state, AbeeTodoEvent{Kind: AbeeTodoCreated, TaskGUID: "guid-late"})
	if err != nil || state.Status != AbeeTodoCancelPending || action != AbeeTodoActionDelete {
		t.Fatalf("reconciled late creation: state=%+v action=%q err=%v", state, action, err)
	}
}

func TestAbeeTodoLifecyclePreservesCompletionHistoryOnLaterCancellation(t *testing.T) {
	completedAt := time.Date(2026, 10, 20, 9, 0, 0, 0, time.FixedZone("UTC+8", 8*60*60))
	state := AbeeTodoLifecycle{Status: AbeeTodoCreatedStatus, TaskGUID: "guid-1"}
	state, action, err := AdvanceAbeeTodo(state, AbeeTodoEvent{Kind: AbeeTodoComplete, CompletedAt: completedAt})
	if err != nil || state.Status != AbeeTodoCompleted || !state.CompletedAt.Equal(completedAt) || action != AbeeTodoActionNone {
		t.Fatalf("complete: state=%+v action=%q err=%v", state, action, err)
	}
	state, action, err = AdvanceAbeeTodo(state, AbeeTodoEvent{Kind: AbeeTodoCancel})
	if err != nil || state.Status != AbeeTodoCancelPending || !state.CompletedAt.Equal(completedAt) || action != AbeeTodoActionDelete {
		t.Fatalf("cancel after completion: state=%+v action=%q err=%v", state, action, err)
	}
	state, _, err = AdvanceAbeeTodo(state, AbeeTodoEvent{Kind: AbeeTodoDeleted})
	if err != nil || state.Status != AbeeTodoCancelled || !state.CompletedAt.Equal(completedAt) {
		t.Fatalf("historical completion lost: state=%+v err=%v", state, err)
	}
}

func TestAbeeTodoPrecheckBlockedCanCancelWithoutRemoteDelete(t *testing.T) {
	state, action, err := AdvanceAbeeTodo(AbeeTodoLifecycle{Status: AbeeTodoPrecheckBlock}, AbeeTodoEvent{Kind: AbeeTodoCancel})
	if err != nil || state.Status != AbeeTodoCancelled || action != AbeeTodoActionNone {
		t.Fatalf("blocked cancellation: state=%+v action=%q err=%v", state, action, err)
	}
	if _, _, err := AdvanceAbeeTodo(AbeeTodoLifecycle{Status: AbeeTodoPrecheckBlock}, AbeeTodoEvent{Kind: AbeeTodoStartCreate}); err == nil {
		t.Fatal("blocked preflight was retried as a new remote create")
	}
}
