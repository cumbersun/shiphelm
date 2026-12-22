package logic

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	larktask "github.com/larksuite/oapi-sdk-go/v3/service/task/v2"
)

type abeeTodoEditExecutionStore interface {
	MarkSourceEditDispatch(context.Context, repo.AbeeTodoEditIntent, time.Duration) (bool, error)
	FinishSourceEdit(context.Context, repo.AbeeTodoEditIntent, time.Duration) (bool, error)
	DeferSourceEdit(context.Context, repo.AbeeTodoEditIntent, string) (bool, error)
}
type abeeTodoTaskEditor interface {
	abeeTodoTaskGetter
	UpdateTodoTask(context.Context, string, larkopenapi.TodoTaskPatch) (*larktask.Task, error)
}

func abeeTodoEditDeadline(item repo.AbeeTodoItem) (int64, bool, error) {
	day, e := time.Parse(time.DateOnly, item.DueDate)
	if e != nil || day.Format(time.DateOnly) != item.DueDate {
		return 0, false, fmt.Errorf("invalid source edit deadline")
	}
	if item.DueAt != nil {
		if item.DueAt.IsZero() || item.DueAt.In(abeeDailyZone).Format(time.DateOnly) != item.DueDate {
			return 0, false, fmt.Errorf("conflicting source edit deadline")
		}
		return item.DueAt.UnixMilli(), true, nil
	}
	return day.UnixMilli(), false, nil
}
func requireAbeeTodoEditTask(item repo.AbeeTodoItem, task *larktask.Task, now time.Time) (time.Time, error) {
	_, updated, e := requireAbeeTodoCompletionOwnership(item, task, now)
	if e != nil {
		return time.Time{}, e
	}
	due, hasTime, e := abeeTodoEditDeadline(item)
	if e != nil {
		return time.Time{}, e
	}
	if task.Summary == nil || *task.Summary != item.Summary || task.Description == nil || *task.Description != item.Description || task.Due == nil || task.Due.Timestamp == nil || task.Due.IsAllDay == nil || *task.Due.Timestamp != strconv.FormatInt(due, 10) || *task.Due.IsAllDay == hasTime {
		return time.Time{}, fmt.Errorf("Task fields no longer match source edit snapshot")
	}
	return updated, nil
}
func abeeTodoEditPatch(before, after repo.AbeeTodoItem) (larkopenapi.TodoTaskPatch, bool, error) {
	var p larkopenapi.TodoTaskPatch
	if before.Summary != after.Summary {
		p.Summary = &after.Summary
	}
	if before.Description != after.Description {
		p.Description = &after.Description
	}
	oldDue, oldTimed, e := abeeTodoEditDeadline(before)
	if e != nil {
		return p, false, e
	}
	newDue, newTimed, e := abeeTodoEditDeadline(after)
	if e != nil {
		return p, false, e
	}
	if oldDue != newDue || oldTimed != newTimed {
		p.DueUnixMillis = &newDue
		p.DueHasTime = newTimed
	}
	return p, p.Summary != nil || p.Description != nil || p.DueUnixMillis != nil, nil
}

// RunAbeeTodoSourceEdit never creates, reassigns or completes a Task. An unknown
// PATCH can only be reconciled by GET. GET + PATCH is not remote compare-and-swap.
func RunAbeeTodoSourceEdit(ctx context.Context, store abeeTodoEditExecutionStore, api abeeTodoTaskEditor, intent repo.AbeeTodoEditIntent, verify func(context.Context) error, maxAge time.Duration, now func() time.Time) error {
	before, after := intent.Before, intent.After
	if store == nil || api == nil || now == nil || maxAge <= 0 || intent.ID == "" || before.ID == "" || intent.ItemID != before.ID || before.ID != after.ID || before.TaskGUID == "" || before.TaskGUID != after.TaskGUID || !repo.SameAbeeTodoOwners(before, after) || before.ObjectType != after.ObjectType || before.ObjectID != after.ObjectID || before.ObjectReference != after.ObjectReference || before.SourceURL != after.SourceURL {
		return fmt.Errorf("source edit requires immutable original Task identity")
	}
	finish := func() error {
		task, e := api.GetTodoTask(ctx, before.TaskGUID)
		if e != nil {
			return fmt.Errorf("source edit result read unavailable")
		}
		if _, e = requireAbeeTodoEditTask(after, task, now()); e != nil {
			return fmt.Errorf("source edit result remains unknown")
		}
		persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		ok, e := store.FinishSourceEdit(persistCtx, intent, maxAge)
		if e != nil {
			return e
		}
		if !ok {
			return fmt.Errorf("source edit result lost source or item scope")
		}
		return nil
	}
	deferChanged := func() error {
		ok, err := store.DeferSourceEdit(ctx, intent, "REMOTE_TASK_CHANGED")
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("source edit drift audit lost claim")
		}
		return nil
	}
	if intent.Status == "PATCH_UNKNOWN" {
		return finish()
	}
	if intent.Status != "PRECHECKING" || verify == nil {
		return fmt.Errorf("source edit requires durable claim and fresh evidence verifier")
	}
	task, e := api.GetTodoTask(ctx, before.TaskGUID)
	if e != nil {
		return fmt.Errorf("source edit pre-read unavailable")
	}
	updated, e := requireAbeeTodoEditTask(before, task, now())
	if e != nil {
		if err := deferChanged(); err != nil {
			return err
		}
		return e
	}
	if e = verify(ctx); e != nil {
		return fmt.Errorf("source edit evidence unavailable or changed")
	}
	latest, e := api.GetTodoTask(ctx, before.TaskGUID)
	if e != nil {
		return fmt.Errorf("source edit final pre-read unavailable")
	}
	latestUpdated, e := requireAbeeTodoEditTask(before, latest, now())
	if e != nil || !latestUpdated.Equal(updated) {
		if err := deferChanged(); err != nil {
			return err
		}
		return fmt.Errorf("Task changed during source edit verification")
	}
	patch, changed, e := abeeTodoEditPatch(before, after)
	if e != nil {
		return e
	}
	dispatched, e := store.MarkSourceEditDispatch(ctx, intent, maxAge)
	if e != nil {
		return e
	}
	if !dispatched {
		return fmt.Errorf("source edit lost source, item or lease before PATCH")
	}
	if changed {
		if _, e = api.UpdateTodoTask(ctx, before.TaskGUID, patch); e != nil {
			return fmt.Errorf("source edit PATCH result is unknown")
		}
	}
	return finish()
}
