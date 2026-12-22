package logic

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
)

type abeeTodoTaskTickStore interface {
	abeeTodoCreateStore
	abeeTodoDeleteStore
	ClaimTasklistUnknownCreates(context.Context, string, string, int, int) ([]repo.AbeeTodoItem, error)
	ReleaseExpiredPrechecks(context.Context, string, string) (int64, error)
	MarkExpiredCreatesUnknown(context.Context, string, string) (int64, error)
	MarkExpiredDeletesUnknown(context.Context, string, string) (int64, error)
	ReconcileRecalledSources(context.Context, string, string) ([]repo.AbeeTodoItem, error)
	ClaimPendingDeletes(context.Context, string, string, int, int) ([]repo.AbeeTodoItem, error)
	ClaimDue(context.Context, string, string, int, int, ...string) ([]repo.AbeeTodoItem, error)
}

type abeeTodoTaskSender interface {
	abeeTodoTaskCreator
	abeeTodoTaskDeleter
}

type AbeeTodoTaskTickInput struct {
	Environment              string
	AppID                    string
	RunKind                  string
	DebugRunID               string
	DebugWindowStart         time.Time
	DebugWindowEnd           time.Time
	DebugRolling             bool
	DebugCreateDelay         time.Duration
	DebugWindowSize          time.Duration
	DebugCadenceStart        time.Time
	DebugPreviousWindowSize  time.Duration
	DebugPreviousCreateDelay time.Duration
	DebugCreateAfter         time.Time
	AllowedChatIDs           []string
	CreateEnabled            bool
	CleanupEnabled           bool
	RecoveryTasklistGUID     string
	separateTasklistRecovery bool
	AppLinkHost              string
	Concurrency              int
	ItemTimeout              time.Duration
	LeaseSeconds             int
}

type AbeeTodoTaskTickResult struct {
	DeleteClaims int
	CreateClaims int
}

// RunAbeeTodoTaskTick recovers durable claims and handles cancellation before
// any new task creation. A disabled create path can continue compensating
// already-created tasks. Unknown remote results are never auto-retried.
func RunAbeeTodoTaskTick(ctx context.Context, store abeeTodoTaskTickStore,
	sender abeeTodoTaskSender,
	preflight func(context.Context, repo.AbeeTodoItem) (AbeeTodoEvidence, error),
	input AbeeTodoTaskTickInput) (AbeeTodoTaskTickResult, error) {
	var result AbeeTodoTaskTickResult
	if store == nil || sender == nil || strings.TrimSpace(input.Environment) == "" ||
		strings.TrimSpace(input.AppID) == "" || input.LeaseSeconds < 1 || input.LeaseSeconds > 900 ||
		(!input.CreateEnabled && !input.CleanupEnabled) ||
		(input.CreateEnabled && (!input.CleanupEnabled || preflight == nil ||
			(input.AppLinkHost != "applink.feishu.cn" && input.AppLinkHost != "applink.larksuite.com"))) {
		return result, fmt.Errorf("Abee TODO task tick requires scoped dependencies and cleanup before creation")
	}
	concurrency := input.Concurrency
	if concurrency == 0 {
		concurrency = 1
	}
	timeout := input.ItemTimeout
	if timeout == 0 {
		timeout = 90 * time.Second
	}
	if concurrency < 1 || concurrency > 64 || timeout <= 0 || timeout >= time.Duration(input.LeaseSeconds)*time.Second {
		return result, fmt.Errorf("invalid TODO task concurrency or timeout/lease")
	}
	allowed := make(map[string]bool, len(input.AllowedChatIDs))
	if input.CreateEnabled {
		switch input.RunKind {
		case "daily":
			if input.DebugRunID != "" || len(input.AllowedChatIDs) != 0 || input.DebugRolling || input.DebugCreateDelay != 0 {
				return result, fmt.Errorf("formal Abee TODO task tick cannot use debug scope")
			}
		case "debug":
			if input.Environment != "test" || input.DebugRunID == "" || len(input.AllowedChatIDs) == 0 || len(input.AllowedChatIDs) > abeeTodoDebugMaxChats {
				return result, fmt.Errorf("debug Abee TODO task tick requires bounded test scope")
			}
			if input.DebugWindowStart.IsZero() || !input.DebugWindowStart.Before(input.DebugWindowEnd) ||
				(!input.DebugRolling && !input.DebugWindowEnd.Before(input.DebugCreateAfter)) ||
				(input.DebugRolling && (!validAbeeQCDuration(input.DebugCreateDelay) || input.DebugWindowEnd.Sub(input.DebugWindowStart) > abeeTodoRollingMaxDuration)) {
				return result, fmt.Errorf("debug Abee TODO task tick requires frozen campaign times")
			}
			for _, id := range input.AllowedChatIDs {
				if !strings.HasPrefix(id, "oc_") || len(id) <= 3 || allowed[id] {
					return result, fmt.Errorf("debug Abee TODO task tick has invalid or duplicate chat")
				}
				allowed[id] = true
			}
		default:
			return result, fmt.Errorf("Abee TODO task tick needs a reviewed run mode")
		}
	}
	if _, err := store.ReleaseExpiredPrechecks(ctx, input.Environment, input.AppID); err != nil {
		return result, err
	}
	if _, err := store.MarkExpiredCreatesUnknown(ctx, input.Environment, input.AppID); err != nil {
		return result, err
	}
	if _, err := store.MarkExpiredDeletesUnknown(ctx, input.Environment, input.AppID); err != nil {
		return result, err
	}
	if _, err := store.ReconcileRecalledSources(ctx, input.Environment, input.AppID); err != nil {
		return result, err
	}
	var deleteErrors []error
	if input.CleanupEnabled {
		deletes, err := store.ClaimPendingDeletes(ctx, input.Environment, input.AppID, concurrency, input.LeaseSeconds)
		if err != nil {
			return result, err
		}
		result.DeleteClaims = len(deletes)
		deleteIDs := make([]string, len(deletes))
		for i := range deletes {
			deleteIDs[i] = strconv.Itoa(i)
		}
		_, deleteErr := runAbeeTodoGroupBatch(ctx, deleteIDs, concurrency, func(deleteCtx context.Context, id string) (bool, error) {
			i, _ := strconv.Atoi(id)
			err := RunAbeeTodoClaimedDelete(deleteCtx, store, sender, deletes[i])
			return err == nil, err
		}, timeout)
		deleteErrors = append(deleteErrors, deleteErr)
	}
	recoveryErr := errors.Join(deleteErrors...)
	if input.CleanupEnabled && input.RecoveryTasklistGUID != "" && !input.separateTasklistRecovery {
		reader, ok := sender.(abeeTodoTasklistReader)
		if !ok {
			return result, fmt.Errorf("TODO recovery tasklist reader unavailable")
		}
		recoveryCtx, cancel := context.WithTimeout(ctx, timeout)
		_, reconcileErr := RunAbeeTodoTasklistRecovery(recoveryCtx, store, reader, input.Environment, input.AppID)
		cancel()
		recoveryErr = errors.Join(recoveryErr, reconcileErr)
	}
	if !input.CreateEnabled {
		return result, recoveryErr
	}
	var due []repo.AbeeTodoItem
	var err error
	if input.RunKind == "debug" {
		due, err = store.ClaimDue(ctx, input.Environment, input.AppID, concurrency, input.LeaseSeconds, input.DebugRunID)
	} else {
		due, err = store.ClaimDue(ctx, input.Environment, input.AppID, concurrency, input.LeaseSeconds)
	}
	if err != nil {
		return result, err
	}
	result.CreateClaims = len(due)
	var createErrors []error
	if recoveryErr != nil {
		createErrors = append(createErrors, recoveryErr)
	}
	ids := make([]string, len(due))
	for i := range due {
		ids[i] = fmt.Sprint(i)
	}
	_, batchErr := runAbeeTodoGroupBatch(ctx, ids, concurrency, func(ctx context.Context, id string) (bool, error) {
		i, _ := strconv.Atoi(id)
		item := due[i]
		if input.RunKind == "debug" && (!allowed[item.ChatID] || item.DebugRunID != input.DebugRunID || item.RunKind != "debug") {
			if blocked, err := store.BlockUnsentClaim(ctx, item, "DEBUG_SCOPE_CHANGED"); err != nil || !blocked {
				return false, errors.Join(fmt.Errorf("debug Abee TODO item outside exact scope"), err)
			} else {
				return false, fmt.Errorf("debug Abee TODO item outside exact scope")
			}
		}
		check := preflight
		if input.RunKind == "debug" {
			check = func(checkCtx context.Context, claimed repo.AbeeTodoItem) (AbeeTodoEvidence, error) {
				evidence, err := preflight(checkCtx, claimed)
				if err != nil {
					return AbeeTodoEvidence{}, err
				}
				start, startErr := time.Parse(time.RFC3339, evidence.WindowStart)
				end, endErr := time.Parse(time.RFC3339, evidence.WindowEnd)
				if evidence.pendingSourceEdit || evidence.pendingSourceRecovery {
					// Backend-attested edits and recovery reviews can use a different
					// window. Preserve campaign boundaries and the full buffer.
					delay := input.DebugCreateDelay
					if !validAbeeQCDuration(delay) || startErr != nil || endErr != nil || !start.Before(end) ||
						start.Before(input.DebugWindowStart) || end.After(input.DebugWindowEnd) ||
						claimed.RecognizedAt.Before(end) || claimed.CreateAfter.Before(claimed.RecognizedAt.Add(delay)) {
						return AbeeTodoEvidence{}, fmt.Errorf("Abee TODO edited item differs from bounded campaign")
					}
					return evidence, nil
				}
				if !input.DebugRolling && !claimed.CreateAfter.Equal(input.DebugCreateAfter) {
					return AbeeTodoEvidence{}, fmt.Errorf("Abee TODO debug creation time changed")
				}
				if input.DebugRolling {
					size, delay := input.DebugWindowSize, input.DebugCreateDelay
					if size == 0 {
						size = abeeTodoFormalWindowSize
					}
					anchor := input.DebugWindowStart
					if !input.DebugCadenceStart.IsZero() {
						if start.Before(input.DebugCadenceStart) {
							size = input.DebugPreviousWindowSize
							if size == 0 {
								size = abeeTodoFormalWindowSize
							}
							delay = input.DebugPreviousCreateDelay
							if delay == 0 {
								delay = abeeTodoRollingCreateDelay
							}
						} else {
							anchor = input.DebugCadenceStart
						}
					}
					validWindow := validAbeeQCWindow(size) && end.Sub(start) == size && start.Sub(anchor)%size == 0
					if validAbeeQCWindow(size) && evidence.membershipBaseline.Equal(start) && start.After(anchor) {
						// Only the complete live preflight can attest a first partial
						// membership window. Arbitrary short/model-supplied windows
						// still fail; the original cadence end and buffer remain fixed.
						canonical := anchor.Add((start.Sub(anchor) / size) * size)
						validWindow = start.After(canonical) && end.Equal(canonical.Add(size)) || validWindow
					}
					if startErr != nil || endErr != nil || start.Before(input.DebugWindowStart) || end.After(input.DebugWindowEnd) ||
						!validWindow ||
						claimed.CreateAfter.Before(claimed.RecognizedAt.Add(delay)) || claimed.RecognizedAt.Before(end) {
						return AbeeTodoEvidence{}, fmt.Errorf("Abee TODO rolling item differs from bounded reviewed batch")
					}
					return evidence, nil
				}
				if startErr != nil || endErr != nil || !start.Equal(input.DebugWindowStart) || !end.Equal(input.DebugWindowEnd) {
					return AbeeTodoEvidence{}, fmt.Errorf("Abee TODO debug reviewed window differs from current campaign")
				}
				return evidence, nil
			}
		}
		if _, err := RunAbeeTodoClaimedCreate(ctx, store, sender, item, check, input.AppLinkHost, input.LeaseSeconds, input.RecoveryTasklistGUID); err != nil {
			return false, fmt.Errorf("create Abee TODO %s: %w", item.ID, err)
		}
		return true, nil
	}, timeout)
	createErrors = append(createErrors, batchErr)
	return result, errors.Join(createErrors...)
}
