package logic

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	larktask "github.com/larksuite/oapi-sdk-go/v3/service/task/v2"
)

type abeeTodoCreateStore interface {
	abeeTodoLifecycleStore
	RejectDeniedCreate(context.Context, repo.AbeeTodoItem) (bool, error)
	BlockUnsentClaim(context.Context, repo.AbeeTodoItem, string) (bool, error)
	PromotePrecheckedClaim(context.Context, repo.AbeeTodoItem, int, string, ...string) (repo.AbeeTodoItem, bool, error)
}

type abeeTodoTaskCreator interface {
	CreateTodoTask(context.Context, larkopenapi.TodoTaskInput) (*larktask.Task, error)
}

// RunAbeeTodoClaimedCreate performs at most one remote create request. Its
// caller supplies the full evidence preflight, which is run while the item is
// PRECHECKING. Once promoted to CREATING, any lost result is reconciled instead
// of retried. The returned DELETE action requires a separate durable worker.
func RunAbeeTodoClaimedCreate(ctx context.Context, store abeeTodoCreateStore,
	sender abeeTodoTaskCreator, item repo.AbeeTodoItem,
	preflight func(context.Context, repo.AbeeTodoItem) (AbeeTodoEvidence, error),
	appLinkHost string, leaseSeconds int, recoveryTasklistGUID ...string) (AbeeTodoAction, error) {
	if store == nil || sender == nil || preflight == nil || item.Status != "PRECHECKING" ||
		item.ID == "" || item.Environment == "" || item.AppID == "" || leaseSeconds < 1 || leaseSeconds > 900 {
		return AbeeTodoActionNone, fmt.Errorf("Abee TODO create requires a claimed precheck and complete dependencies")
	}
	block := func(code string, cause error) (AbeeTodoAction, error) {
		persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		blocked, err := store.BlockUnsentClaim(persistCtx, item, code)
		if err != nil {
			return AbeeTodoActionNone, errors.Join(cause, err)
		}
		if !blocked {
			return AbeeTodoActionNone, errors.Join(cause, fmt.Errorf("Abee TODO precheck changed concurrently"))
		}
		var refresh *abeeTodoPrecheckRefreshRequest
		if errors.As(cause, &refresh) && refresh.queue != nil {
			if err := refresh.queue(persistCtx); err != nil {
				return AbeeTodoActionNone, errors.Join(cause, err)
			}
			if waiter, ok := store.(interface {
				MarkReviewedRefreshQueued(context.Context, repo.AbeeTodoItem) (bool, error)
			}); ok {
				if _, err := waiter.MarkReviewedRefreshQueued(persistCtx, item); err != nil {
					return AbeeTodoActionNone, errors.Join(cause, err)
				}
			}
		}
		return AbeeTodoActionNone, cause
	}
	evidence, err := preflight(ctx, item)
	if err != nil {
		var progress *abeeTodoProgressGateError
		if errors.As(err, &progress) {
			if progress.Code != "PROGRESS_REPORTED_COMPLETE" && progress.Code != "PROGRESS_ASSIGNMENT_CHANGED" {
				if retries, ok := store.(interface {
					DeferProgressClaim(context.Context, repo.AbeeTodoItem, string) (bool, error)
				}); ok {
					deferred, retryErr := retries.DeferProgressClaim(ctx, item, progress.Code)
					if retryErr == nil && deferred {
						return AbeeTodoActionNone, err
					}
					return AbeeTodoActionNone, errors.Join(err, retryErr, fmt.Errorf("progress retry claim changed"))
				}
			}
			return block(progress.Code, err)
		}
		return block("PRECHECK_FAILED", err)
	}
	input, err := PrepareAbeeTodoTaskInput(item, evidence, appLinkHost)
	if err != nil {
		return block("SOURCE_LINK_UNVERIFIED", err)
	}
	if len(recoveryTasklistGUID) > 1 {
		return block("RECOVERY_LIST_INVALID", fmt.Errorf("ambiguous recovery tasklist"))
	}
	if len(recoveryTasklistGUID) == 1 {
		input.RecoveryTasklistGUID = recoveryTasklistGUID[0]
	}
	promoted, ok, err := store.PromotePrecheckedClaim(ctx, item, leaseSeconds, input.SourceURL, input.RecoveryTasklistGUID)
	if err != nil {
		return AbeeTodoActionNone, err
	}
	if !ok {
		return AbeeTodoActionNone, fmt.Errorf("Abee TODO claim changed before remote request")
	}
	result, requestErr := sender.CreateTodoTask(ctx, input)
	// A caller shutdown must not discard a response that already carries a
	// remote GUID. Persist the observed result with a short independent budget.
	persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	var rateLimit *larkopenapi.TodoTaskRateLimitError
	if result == nil && errors.As(requestErr, &rateLimit) {
		if retries, ok := store.(interface {
			DeferRateLimitedCreate(context.Context, repo.AbeeTodoItem, int) (bool, error)
		}); ok {
			deferred, persistErr := retries.DeferRateLimitedCreate(persistCtx, promoted, rateLimit.RetryAfterSeconds)
			if persistErr == nil && !deferred {
				persistErr = fmt.Errorf("rate limited create changed concurrently")
			}
			return AbeeTodoActionNone, errors.Join(requestErr, persistErr)
		}
	}
	if larkopenapi.IsTodoTaskCreateDenied(requestErr) && result == nil {
		rejected, persistErr := store.RejectDeniedCreate(persistCtx, promoted)
		if persistErr == nil && !rejected {
			persistErr = fmt.Errorf("Abee TODO scope rejection changed concurrently; reconcile durable state")
		}
		return AbeeTodoActionNone, errors.Join(requestErr, persistErr)
	}
	if requestErr != nil || result == nil || result.Guid == nil || strings.TrimSpace(*result.Guid) == "" {
		if requestErr == nil {
			requestErr = fmt.Errorf("Lark TODO create response omitted task GUID")
		}
		action, persistErr := PersistAbeeTodoEvent(persistCtx, store, promoted.ID, promoted.Environment,
			promoted.AppID, AbeeTodoEvent{Kind: AbeeTodoCreateUnknown})
		return action, errors.Join(requestErr, persistErr)
	}
	return PersistAbeeTodoEvent(persistCtx, store, promoted.ID, promoted.Environment, promoted.AppID,
		AbeeTodoEvent{Kind: AbeeTodoCreated, TaskGUID: *result.Guid})
}
