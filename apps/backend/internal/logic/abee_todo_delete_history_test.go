package logic

import (
	"context"
	"errors"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	larktask "github.com/larksuite/oapi-sdk-go/v3/service/task/v2"
	"strconv"
	"testing"
	"time"
)

type todoDeleteHistoryStoreFake struct {
	onPrepare          func()
	rejectPrepare      bool
	saved              bool
	completed          *time.Time
	prepareErr         error
	deferred, finished int
	confirmed          bool
}

func (f *todoDeleteHistoryStoreFake) PrepareClaimedDelete(_ context.Context, _ repo.AbeeTodoItem, completed *time.Time) (bool, error) {
	if f.prepareErr != nil {
		return false, f.prepareErr
	}
	if f.rejectPrepare {
		return false, nil
	}
	f.saved = true
	f.completed = completed
	if f.onPrepare != nil {
		f.onPrepare()
	}
	return true, nil
}
func (f *todoDeleteHistoryStoreFake) DeferUnsentDelete(context.Context, repo.AbeeTodoItem) (bool, error) {
	f.deferred++
	return true, nil
}
func (f *todoDeleteHistoryStoreFake) FinishClaimedDelete(_ context.Context, _ repo.AbeeTodoItem, confirmed bool) (bool, error) {
	f.finished++
	f.confirmed = confirmed
	return true, nil
}

type todoDeleteHistorySenderFake struct {
	store              *todoDeleteHistoryStoreFake
	task               *larktask.Task
	readErr, deleteErr error
	deletes            int
}

func (f *todoDeleteHistorySenderFake) GetTodoTask(context.Context, string) (*larktask.Task, error) {
	return f.task, f.readErr
}
func (f *todoDeleteHistorySenderFake) DeleteTodoTask(context.Context, string) error {
	f.deletes++
	if !f.store.saved {
		return errors.New("remote delete preceded durable completion fact")
	}
	return f.deleteErr
}
func TestAbeeTodoDeletePreservesCompletionBeforeRemoteDeletion(t *testing.T) {
	guid, status, completed := "task-one", "done", strconv.FormatInt(time.Now().Add(-time.Minute).UnixMilli(), 10)
	item := repo.AbeeTodoItem{ID: "one", Environment: "test", AppID: "abee-dev", TaskGUID: guid, Status: "DELETING", Revision: 3}
	for _, lost := range []bool{false, true} {
		store := &todoDeleteHistoryStoreFake{}
		sender := &todoDeleteHistorySenderFake{store: store, task: &larktask.Task{Guid: &guid, Status: &status, CompletedAt: &completed}}
		if lost {
			sender.deleteErr = errors.New("response lost")
		}
		err := RunAbeeTodoClaimedDelete(context.Background(), store, sender, item)
		if (err != nil) != lost || sender.deletes != 1 || !store.saved || store.completed == nil || store.completed.UnixMilli() <= 0 || store.finished != 1 || store.confirmed == lost {
			t.Fatalf("lost=%v store=%+v sender=%+v err=%v", lost, store, sender, err)
		}
	}
}
func TestAbeeTodoDeleteDefersUnsentFailuresWithoutInventingUnknown(t *testing.T) {
	guid, status := "task-one", "done"
	item := repo.AbeeTodoItem{ID: "one", Environment: "test", AppID: "abee-dev", TaskGUID: guid, Status: "DELETING", Revision: 3}
	for _, kind := range []string{"read_error", "missing_completion_time", "persist_error", "wrong_guid", "future_completion"} {
		t.Run(kind, func(t *testing.T) {
			completed := strconv.FormatInt(time.Now().Add(-time.Minute).UnixMilli(), 10)
			store := &todoDeleteHistoryStoreFake{}
			sender := &todoDeleteHistorySenderFake{store: store, task: &larktask.Task{Guid: &guid, Status: &status, CompletedAt: &completed}}
			switch kind {
			case "read_error":
				sender.readErr = errors.New("not found or forbidden")
			case "missing_completion_time":
				sender.task.CompletedAt = nil
			case "persist_error":
				store.prepareErr = errors.New("database unavailable")
			case "future_completion":
				future := strconv.FormatInt(time.Now().Add(time.Hour).UnixMilli(), 10)
				sender.task.CompletedAt = &future
			case "wrong_guid":
				other := "other"
				sender.task.Guid = &other
			}
			err := RunAbeeTodoClaimedDelete(context.Background(), store, sender, item)
			if err == nil || sender.deletes != 0 || store.finished != 0 || store.deferred != 1 {
				t.Fatalf("store=%+v sender=%+v err=%v", store, sender, err)
			}
		})
	}
}

func TestAbeeTodoDeleteDoesNotInventCompletionOrCrossChangedClaim(t *testing.T) {
	guid, status := "task-one", "todo"
	item := repo.AbeeTodoItem{ID: "one", Environment: "test", AppID: "abee-dev", TaskGUID: guid, Status: "DELETING", Revision: 3}
	for _, scenario := range []string{"open", "changed_claim", "cancel_after_persist"} {
		t.Run(scenario, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			store := &todoDeleteHistoryStoreFake{}
			sender := &todoDeleteHistorySenderFake{store: store, task: &larktask.Task{Guid: &guid, Status: &status}}
			if scenario == "changed_claim" {
				store.rejectPrepare = true
			}
			if scenario == "cancel_after_persist" {
				store.onPrepare = cancel
			}
			err := RunAbeeTodoClaimedDelete(ctx, store, sender, item)
			if store.completed != nil {
				t.Fatal("invented completion for an open task")
			}
			if scenario == "open" {
				if err != nil || sender.deletes != 1 || !store.confirmed {
					t.Fatal("open task not deleted", err)
				}
			} else {
				if err == nil || sender.deletes != 0 || store.finished != 0 {
					t.Fatal("crossed lost/cancelled claim", err)
				}
			}
			if scenario == "cancel_after_persist" && store.deferred != 1 {
				t.Fatal("known unsent cancellation was not released")
			}
		})
	}
}

func TestAbeeTodoDeleteAlreadyMissingTaskConfirmsWithoutDelete(t *testing.T) {
	item := repo.AbeeTodoItem{ID: "one", Environment: "test", AppID: "abee-dev", TaskGUID: "original-guid", Status: "DELETING", Revision: 3}
	store := &todoDeleteHistoryStoreFake{}
	sender := &todoDeleteHistorySenderFake{store: store, readErr: &larkopenapi.TodoTaskAPIError{Code: 1470404}}
	if err := RunAbeeTodoClaimedDelete(context.Background(), store, sender, item); err != nil || sender.deletes != 0 || !store.saved || store.completed != nil || store.finished != 1 || !store.confirmed || store.deferred != 0 {
		t.Fatalf("exact remote absence not reconciled: err=%v store=%+v deletes=%d", err, store, sender.deletes)
	}
}
func TestAbeeTodoDeleteDenialCannotConfirmAbsence(t *testing.T) {
	item := repo.AbeeTodoItem{ID: "one", Environment: "test", AppID: "abee-dev", TaskGUID: "original-guid", Status: "DELETING", Revision: 3}
	for _, e := range []error{&larkopenapi.TodoTaskAPIError{Code: 1470403}, &larkopenapi.TodoTaskAPIError{Code: 99991672}, errors.New("HTTP 404 code=1470404 transport failure")} {
		store := &todoDeleteHistoryStoreFake{}
		sender := &todoDeleteHistorySenderFake{store: store, readErr: e}
		if err := RunAbeeTodoClaimedDelete(context.Background(), store, sender, item); err == nil || sender.deletes != 0 || store.finished != 0 || store.confirmed || store.deferred != 1 {
			t.Fatal("denial/transport error claimed deletion")
		}
	}
}
