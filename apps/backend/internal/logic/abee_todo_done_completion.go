package logic

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
	larktask "github.com/larksuite/oapi-sdk-go/v3/service/task/v2"
)

type abeeTodoCompletionStore interface {
	BeginDoneCompletion(context.Context, repo.AbeeTodoDoneProof, repo.AbeeTodoCompletionStart) (string, bool, error)
	FinishDoneCompletion(context.Context, string, repo.AbeeTodoItem, string, *time.Time) (bool, error)
}
type abeeTodoTaskCompleter interface {
	abeeTodoTaskGetter
	CompleteTodoTask(context.Context, string, int64) error
}

// RunAbeeTodoDoneCompletion performs at most one PATCH for a stable declaration.
// Before dispatch the database records EXECUTING; every lost result stays
// UNKNOWN until a read-only reconciliation. GET+PATCH is not remote CAS.
func RunAbeeTodoDoneCompletion(ctx context.Context, store abeeTodoCompletionStore, api abeeTodoTaskCompleter, proof repo.AbeeTodoDoneProof, activation time.Time, verify func(context.Context, repo.AbeeTodoItem) error, now func() time.Time) error {
	item := proof.Item
	if store == nil || api == nil || verify == nil || now == nil || activation.IsZero() || (item.Status != "CREATED" && item.Status != "COMPLETED") || item.TaskGUID == "" || item.SourceURL == "" || item.ID == "" {
		return fmt.Errorf("completion requires verified created item and dependencies")
	}
	action, err := strconv.ParseInt(proof.Reaction.ActionTime, 10, 64)
	if err != nil || action <= activation.UnixMilli() || action > now().UnixMilli() {
		return fmt.Errorf("Done declaration outside activation boundary")
	}
	if len(item.OwnerIDs()) > 1 {
		all, ok := repo.AbeeTodoOwnerDone(item, proof.Reactions)
		if !ok || all[len(all)-1].ReactionID != proof.Reaction.ReactionID {
			return fmt.Errorf("shared completion lacks every owner declaration")
		}
		action, _ = strconv.ParseInt(all[0].ActionTime, 10, 64)
		if action <= activation.UnixMilli() {
			return fmt.Errorf("shared Done predates activation")
		}
	}
	task, err := api.GetTodoTask(ctx, item.TaskGUID)
	if err != nil {
		return fmt.Errorf("completion pre-read unavailable")
	}
	completed, updated, err := requireAbeeTodoCompletionOwnership(item, task, now())
	if err != nil {
		return err
	}
	if completed == nil && updated.UnixMilli() >= action {
		return fmt.Errorf("task changed after Done; new declaration required")
	}
	if err := verify(ctx, item); err != nil {
		return err
	}
	if completed == nil {
		// Full source/resource verification can take time. Re-read the Task
		// immediately before durable dispatch and refuse any intervening edit.
		latest, readErr := api.GetTodoTask(ctx, item.TaskGUID)
		if readErr != nil {
			return fmt.Errorf("completion final pre-read unavailable")
		}
		latestCompleted, latestUpdated, readErr := requireAbeeTodoCompletionOwnership(item, latest, now())
		if readErr != nil {
			return readErr
		}
		if latestCompleted != nil {
			completed = latestCompleted
			updated = latestUpdated
		} else if !latestUpdated.Equal(updated) {
			return fmt.Errorf("Task changed during source verification")
		}
	}
	attempt := now().UTC().Truncate(time.Millisecond)
	proof.VerifiedAt = now().UTC()
	id, created, err := store.BeginDoneCompletion(ctx, proof, repo.AbeeTodoCompletionStart{TaskUpdatedAt: updated, ActivationAt: activation, AttemptAt: attempt, AlreadyDone: completed != nil})
	if err != nil {
		return err
	}
	if !created {
		return nil
	}
	finish := func(state string, completed *time.Time) error {
		persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		ok, err := store.FinishDoneCompletion(persistCtx, id, item, state, completed)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("completion result changed concurrently")
		}
		return nil
	}
	if completed != nil {
		return finish("OBSERVED_DONE", completed)
	}
	if err := ctx.Err(); err != nil {
		return errors.Join(err, finish("INVALIDATED", nil))
	}
	if !proof.NotAfter.IsZero() && !now().Before(proof.NotAfter) {
		return errors.Join(fmt.Errorf("Done window expired before dispatch"), finish("INVALIDATED", nil))
	}
	requestErr := api.CompleteTodoTask(ctx, item.TaskGUID, attempt.UnixMilli())
	// Even a transport success is only an ACK. A timeout may have succeeded.
	readCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	actual, readErr := api.GetTodoTask(readCtx, item.TaskGUID)
	if readErr == nil {
		observed, _, factErr := requireAbeeTodoCompletionOwnership(item, actual, now())
		if factErr == nil && observed != nil {
			return finish("VERIFIED", observed)
		}
	}
	return errors.Join(requestErr, fmt.Errorf("completion result unknown; reconcile GUID without repeating PATCH"), finish("UNKNOWN", nil))
}

func requireAbeeTodoCompletionOwnership(item repo.AbeeTodoItem, task *larktask.Task, now time.Time) (*time.Time, time.Time, error) {
	invalid := func() (*time.Time, time.Time, error) {
		return nil, time.Time{}, fmt.Errorf("Task identity, current owner or state not verified")
	}
	if task == nil || task.Guid == nil || *task.Guid != item.TaskGUID || task.Extra == nil || *task.Extra != item.ID || task.Origin == nil || task.Origin.Href == nil || task.Origin.Href.Url == nil || *task.Origin.Href.Url != item.SourceURL || task.UpdatedAt == nil || task.Status == nil || task.Members == nil {
		return invalid()
	}
	updated, err := strconv.ParseInt(*task.UpdatedAt, 10, 64)
	if err != nil || updated <= 0 || updated > now.Add(2*time.Minute).UnixMilli() {
		return invalid()
	}
	owners := map[string]bool{}
	for _, member := range task.Members {
		if member == nil || member.Id == nil || member.Type == nil || member.Role == nil {
			return invalid()
		}
		if *member.Role == "assignee" {
			if *member.Type != "user" {
				return invalid()
			}
			owners[*member.Id] = true
		}
	}
	if len(item.OwnerIDs()) == 0 || len(owners) != len(item.OwnerIDs()) {
		return invalid()
	}
	for _, id := range item.OwnerIDs() {
		if !owners[id] {
			return invalid()
		}
	}
	if len(owners) > 1 && (task.Mode == nil || *task.Mode != 1) {
		return invalid()
	}
	switch *task.Status {
	case "todo":
		if task.CompletedAt != nil && *task.CompletedAt != "" && *task.CompletedAt != "0" {
			return invalid()
		}
		return nil, time.UnixMilli(updated).UTC(), nil
	case "done":
		if task.CompletedAt == nil {
			return invalid()
		}
		ms, err := strconv.ParseInt(*task.CompletedAt, 10, 64)
		if err != nil || ms <= 0 || ms > now.Add(2*time.Minute).UnixMilli() {
			return invalid()
		}
		at := time.UnixMilli(ms).UTC()
		return &at, time.UnixMilli(updated).UTC(), nil
	}
	return invalid()
}

// ReconcileAbeeTodoDoneCompletion never writes to Lark. An open task remains
// UNKNOWN: it may be a failed request or a subsequent human reopen.
func ReconcileAbeeTodoDoneCompletion(ctx context.Context, store abeeTodoCompletionStore, api abeeTodoTaskGetter, id string, item repo.AbeeTodoItem, now time.Time) error {
	if store == nil || api == nil || id == "" || item.TaskGUID == "" || now.IsZero() {
		return fmt.Errorf("completion reconciliation requires exact intent and GUID")
	}
	task, err := api.GetTodoTask(ctx, item.TaskGUID)
	if err != nil {
		return fmt.Errorf("completion reconciliation read unavailable")
	}
	completed, _, err := requireAbeeTodoCompletionOwnership(item, task, now)
	if err != nil {
		return err
	}
	status := "UNKNOWN"
	if completed != nil {
		status = "VERIFIED"
	}
	ok, err := store.FinishDoneCompletion(ctx, id, item, status, completed)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("completion reconciliation lost intent")
	}
	return nil
}
