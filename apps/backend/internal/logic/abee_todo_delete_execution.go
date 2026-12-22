package logic

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

type abeeTodoDeleteStore interface {
	PrepareClaimedDelete(context.Context, repo.AbeeTodoItem, *time.Time) (bool, error)
	DeferUnsentDelete(context.Context, repo.AbeeTodoItem) (bool, error)
	FinishClaimedDelete(context.Context, repo.AbeeTodoItem, bool) (bool, error)
}

type abeeTodoTaskDeleter interface {
	abeeTodoTaskGetter
	DeleteTodoTask(context.Context, string) error
}

// RunAbeeTodoClaimedDelete sends one delete for a durable DELETING claim.
// Errors after DELETE dispatch, including a timeout, stay DELETE_UNKNOWN; no
// retry or success inference is safe until the exact GUID is reconciled.
func RunAbeeTodoClaimedDelete(ctx context.Context, store abeeTodoDeleteStore,
	sender abeeTodoTaskDeleter, item repo.AbeeTodoItem) error {
	if store == nil || sender == nil || item.Status != "DELETING" ||
		item.ID == "" || item.Environment == "" || item.AppID == "" ||
		strings.TrimSpace(item.TaskGUID) == "" || item.Revision < 1 {
		return fmt.Errorf("Abee TODO delete requires a durable claimed GUID")
	}
	// Completion facts disappear after remote deletion. Capture them before any
	// delete, under the existing durable claim, without changing cancellation to
	// completion or inventing a timestamp from group messages.
	deferUnsent := func(cause error) error {
		persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		updated, err := store.DeferUnsentDelete(persistCtx, item)
		if err != nil {
			return errors.Join(cause, err)
		}
		if !updated {
			return errors.Join(cause, fmt.Errorf("Abee TODO unsent delete claim changed"))
		}
		return cause
	}
	now := time.Now()
	fact, err := ReadAbeeTodoTaskFact(ctx, sender, item.TaskGUID, now)
	missing := larkopenapi.IsTodoTaskNotFound(err)
	if err != nil && !missing {
		return deferUnsent(fmt.Errorf("Abee TODO deletion fact unavailable"))
	}
	var completed *time.Time
	if fact.Status == AbeeTodoRemoteDone {
		if fact.CompletedAt.IsZero() || fact.CompletedAt.After(now.Add(2*time.Minute)) {
			return deferUnsent(fmt.Errorf("Abee TODO deletion completion timestamp unavailable"))
		}
		observed := fact.CompletedAt
		completed = &observed
	}
	prepared, prepareErr := store.PrepareClaimedDelete(ctx, item, completed)
	if prepareErr != nil {
		return deferUnsent(fmt.Errorf("Abee TODO deletion fact could not be persisted"))
	}
	if !prepared {
		return fmt.Errorf("Abee TODO deletion preparation lost claim")
	}
	if err := ctx.Err(); err != nil {
		return deferUnsent(err)
	}
	// A structured missing-task response to the exact claimed GUID already
	// confirms absence. Preserve history and finish without another DELETE.
	var requestErr error
	if !missing {
		requestErr = sender.DeleteTodoTask(ctx, item.TaskGUID)
	}
	confirmed := requestErr == nil
	// The request context may be cancelled after a remote success. Persist with
	// an independent bounded context so that the claim does not silently expire.
	persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	updated, persistErr := store.FinishClaimedDelete(persistCtx, item, confirmed)
	if persistErr != nil {
		return errors.Join(requestErr, persistErr)
	}
	if !updated {
		return errors.Join(requestErr, fmt.Errorf("Abee TODO delete claim changed before result persisted"))
	}
	return requestErr
}
