package logic

import (
	"context"
	"testing"

	"gateai_aicp/apps/backend/internal/repo"
)

type fakeAbeeTodoLifecycleStore struct {
	item        repo.AbeeTodoItem
	conflictOne bool
	writes      int
}

func (f *fakeAbeeTodoLifecycleStore) Load(context.Context, string, string, string) (repo.AbeeTodoItem, bool, error) {
	return f.item, true, nil
}

func (f *fakeAbeeTodoLifecycleStore) UpdateLifecycle(_ context.Context, _, _, _ string, revision int64, next repo.AbeeTodoLifecycleUpdate) (bool, error) {
	f.writes++
	if f.conflictOne {
		f.conflictOne = false
		f.item = repo.AbeeTodoItem{Status: "CREATED", TaskGUID: "guid-1", Revision: revision + 1}
		return false, nil
	}
	if revision != f.item.Revision {
		return false, nil
	}
	f.item.Status, f.item.TaskGUID = next.Status, next.TaskGUID
	f.item.Revision++
	return true, nil
}

func TestPersistAbeeTodoEventReevaluatesCancelAfterConcurrentCreate(t *testing.T) {
	store := &fakeAbeeTodoLifecycleStore{item: repo.AbeeTodoItem{Status: "CREATING", Revision: 1}, conflictOne: true}
	action, err := PersistAbeeTodoEvent(context.Background(), store, "id", "test", "cli_1", AbeeTodoEvent{Kind: AbeeTodoCancel})
	if err != nil || action != AbeeTodoActionDelete || store.item.Status != "CANCEL_PENDING" || store.writes != 2 {
		t.Fatalf("action=%q item=%+v writes=%d err=%v", action, store.item, store.writes, err)
	}
}

func TestPersistAbeeTodoEventNeverIssuesActionBeforeDurableWrite(t *testing.T) {
	store := &fakeAbeeTodoLifecycleStore{item: repo.AbeeTodoItem{Status: "CREATING", Revision: 1}, conflictOne: true}
	store.conflictOne = true
	action, err := PersistAbeeTodoEvent(context.Background(), store, "id", "test", "cli_1", AbeeTodoEvent{Kind: AbeeTodoCreated, TaskGUID: "guid-2"})
	if err == nil || action != AbeeTodoActionNone {
		t.Fatalf("conflicting remote identity yielded action=%q err=%v", action, err)
	}
}
