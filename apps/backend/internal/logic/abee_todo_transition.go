package logic

import (
	"context"
	"fmt"

	"gateai_aicp/apps/backend/internal/repo"
)

type abeeTodoLifecycleStore interface {
	Load(context.Context, string, string, string) (repo.AbeeTodoItem, bool, error)
	UpdateLifecycle(context.Context, string, string, string, int64, repo.AbeeTodoLifecycleUpdate) (bool, error)
}

// PersistAbeeTodoEvent retries only local compare-and-swap conflicts. It never
// retries a remote create. The returned action is safe to attempt only after
// the new state has been committed, and its result needs its own durable event.
func PersistAbeeTodoEvent(ctx context.Context, store abeeTodoLifecycleStore, id, environment, appID string, event AbeeTodoEvent) (AbeeTodoAction, error) {
	if store == nil || event.Kind == AbeeTodoStartCreate {
		return AbeeTodoActionNone, fmt.Errorf("Abee TODO event requires a store and an observed result or user cancellation")
	}
	for attempt := 0; attempt < 3; attempt++ {
		item, found, err := store.Load(ctx, id, environment, appID)
		if err != nil {
			return AbeeTodoActionNone, err
		}
		if !found {
			return AbeeTodoActionNone, fmt.Errorf("Abee TODO item is missing in the requested scope")
		}
		current := AbeeTodoLifecycle{Status: AbeeTodoStatus(item.Status), TaskGUID: item.TaskGUID}
		if item.CompletedAt != nil {
			current.CompletedAt = *item.CompletedAt
		}
		next, action, err := AdvanceAbeeTodo(current, event)
		if err != nil {
			return AbeeTodoActionNone, err
		}
		if next == current {
			return action, nil
		}
		update := repo.AbeeTodoLifecycleUpdate{
			Status: next.Status.String(), TaskGUID: next.TaskGUID,
			RequestCancel: next.Status == AbeeTodoCancelPending || next.Status == AbeeTodoCancelled,
			RemoteDeleted: event.Kind == AbeeTodoDeleted,
		}
		if !next.CompletedAt.IsZero() {
			update.CompletedAt = &next.CompletedAt
		}
		updated, err := store.UpdateLifecycle(ctx, id, environment, appID, item.Revision, update)
		if err != nil {
			return AbeeTodoActionNone, err
		}
		if updated {
			return action, nil
		}
	}
	return AbeeTodoActionNone, fmt.Errorf("Abee TODO lifecycle changed concurrently; retry event after reloading")
}

func (s AbeeTodoStatus) String() string { return string(s) }
