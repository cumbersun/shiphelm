package logic

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

type abeeTodoStatusCandidatesReader interface {
	ListStatusCandidates(context.Context, string, string, string, string, string, time.Time,
		repo.AbeeTodoStatusCursor, int) ([]repo.AbeeTodoItem, repo.AbeeTodoStatusCursor, bool, error)
}

type AbeeTodoStatusScope struct {
	Environment string
	AppID       string
	ChatID      string
	RunKind     string
	DebugRunID  string
	WindowEnd   time.Time
}

// AbeeTodoStatusFact carries both local lifecycle and the latest verified
// remote state. Unverified never means open, done, missing or cancelled.
type AbeeTodoStatusFact struct {
	ItemID          string
	TaskGUID        string
	SourceMessageID string
	Summary         string
	SourceURL       string
	LocalStatus     string
	Status          string
	CheckedAt       time.Time
	CompletedAt     time.Time
	AssigneeOpenIDs []string
	// InitialObservation belongs only to the publication diff, not the stored
	// status snapshot. First seeing an old task does not prove a new change.
	InitialObservation bool `json:"-"`
	// Runtime-only diagnostics never become card/model input or baseline state.
	ReadFailureClass string `json:"-"`
	ReadFailureCode  int    `json:"-"`
}

// CollectAbeeTodoStatusFacts bounds group-scoped pagination and verifies each
// known live task by GUID. A single remote failure affects only that item's
// fact; incomplete candidate coverage fails the whole collection.
func CollectAbeeTodoStatusFacts(ctx context.Context, candidates abeeTodoStatusCandidatesReader,
	getter abeeTodoTaskGetter, scope AbeeTodoStatusScope, checkedAt time.Time, maxItems int,
) ([]AbeeTodoStatusFact, error) {
	return collectAbeeTodoStatusFacts(ctx, candidates, getter, scope, checkedAt, maxItems, 1)
}

func collectAbeeTodoStatusFacts(ctx context.Context, candidates abeeTodoStatusCandidatesReader,
	getter abeeTodoTaskGetter, scope AbeeTodoStatusScope, checkedAt time.Time, maxItems, concurrency int,
) ([]AbeeTodoStatusFact, error) {
	return collectAbeeTodoStatusFactsWithReadContext(ctx, ctx, candidates, getter, scope, checkedAt, maxItems, concurrency, 0, nil)
}

// Candidate coverage uses the caller context. Remote reads have their own
// budget: exhaustion yields explicit unknown facts, never a partial inventory.
func collectAbeeTodoStatusFactsWithReadContext(ctx, readCtx context.Context, candidates abeeTodoStatusCandidatesReader,
	getter abeeTodoTaskGetter, scope AbeeTodoStatusScope, checkedAt time.Time, maxItems, concurrency, offset int, priority map[string]bool,
) ([]AbeeTodoStatusFact, error) {
	if concurrency < 1 || concurrency > 16 || candidates == nil || getter == nil || strings.TrimSpace(scope.Environment) == "" ||
		strings.TrimSpace(scope.AppID) == "" || strings.TrimSpace(scope.ChatID) == "" ||
		scope.WindowEnd.IsZero() || checkedAt.IsZero() || maxItems < 1 || maxItems > 1000 ||
		(scope.RunKind == "daily" && scope.DebugRunID != "") ||
		(scope.RunKind == "debug" && (scope.Environment != "test" || strings.TrimSpace(scope.DebugRunID) == "")) ||
		(scope.RunKind != "daily" && scope.RunKind != "debug") {
		return nil, fmt.Errorf("Abee TODO status collection requires exact scope and bounded budget")
	}
	allItems := make([]repo.AbeeTodoItem, 0)
	var cursor repo.AbeeTodoStatusCursor
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		limit := maxItems - len(allItems)
		if limit > 100 {
			limit = 100
		}
		if limit < 1 {
			return nil, fmt.Errorf("Abee TODO status candidate budget exceeded")
		}
		items, next, complete, err := candidates.ListStatusCandidates(ctx, scope.Environment, scope.AppID,
			scope.ChatID, scope.RunKind, scope.DebugRunID, scope.WindowEnd, cursor, limit)
		if err != nil {
			return nil, err
		}
		if len(items) == 0 && !complete || len(items) > limit ||
			(len(items) > 0 && (next.ID == "" || next.ID == cursor.ID)) {
			return nil, fmt.Errorf("Abee TODO status candidate pagination is inconsistent")
		}
		for _, item := range items {
			if item.Environment != scope.Environment || item.AppID != scope.AppID || item.ChatID != scope.ChatID ||
				item.RunKind != scope.RunKind || item.DebugRunID != scope.DebugRunID || item.ID == "" ||
				!item.RecognizedAt.Before(scope.WindowEnd) {
				return nil, fmt.Errorf("Abee TODO status candidate escaped exact scope")
			}
		}
		allItems = append(allItems, items...)
		if complete {
			break
		}
		cursor = next
	}
	facts := make([]AbeeTodoStatusFact, len(allItems))
	work := make(chan int, len(allItems))
	// Current card sources come first; rotate the remaining inventory so a
	// budget smaller than the inventory does not always read its oldest prefix.
	if len(allItems) > 0 {
		offset = offset % len(allItems)
	}
	for _, important := range []bool{true, false} {
		for k := 0; k < len(allItems); k++ {
			i := (k + offset) % len(allItems)
			if priority[allItems[i].SourceMessageID] == important {
				work <- i
			}
		}
	}
	close(work)
	var workers sync.WaitGroup
	for n := 0; n < concurrency && n < len(allItems); n++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for i := range work {
				if ctx.Err() != nil {
					return
				}
				item := allItems[i]
				fact := AbeeTodoStatusFact{ItemID: item.ID, TaskGUID: item.TaskGUID, SourceMessageID: item.SourceMessageID, Summary: item.Summary, SourceURL: item.SourceURL, LocalStatus: item.Status, Status: "unverified", CheckedAt: checkedAt.UTC()}
				switch item.Status {
				case "CANCELLED":
					fact.Status = "cancelled"
				case "CANCEL_PENDING", "DELETING", "DELETE_UNKNOWN":
					fact.Status = "cancel_pending"
				case "FULFILLED":
					fact.Status = "fulfilled"
				case "PENDING":
					fact.Status = "queued"
					fact.AssigneeOpenIDs = item.OwnerIDs()
				case "CREATED", "COMPLETED":
					if strings.TrimSpace(item.TaskGUID) != "" {
						var remote AbeeTodoTaskFact
						readErr := readCtx.Err()
						if readErr == nil {
							readErr = isolateAbeeDailyAttempt(func() error {
								var factErr error
								remote, factErr = ReadAbeeTodoTaskFact(readCtx, getter, item.TaskGUID, checkedAt)
								return factErr
							})
						}
						fact.CheckedAt = time.Now().UTC()
						if readErr != nil {
							fact.ReadFailureClass, fact.ReadFailureCode = dailyTaskReadFailureClass(readErr)
						} else {
							fact.Status = string(remote.Status)
							fact.CompletedAt = remote.CompletedAt
							if remote.AssigneesVerified {
								fact.AssigneeOpenIDs = append([]string(nil), remote.AssigneeOpenIDs...)
							}
						}
					}
				}
				facts[i] = fact
			}
		}()
	}
	workers.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return facts, nil
}

// Classify typed dependency failures only. Never inspect/log remote error text,
// infer missing access from transport failure, or call an unverified state done.
func dailyTaskReadFailureClass(err error) (string, int) {
	switch {
	case errors.Is(err, context.Canceled):
		return "cancelled", 0
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline", 0
	case errors.Is(err, errAbeeDailyDependencyPanic):
		return "dependency_panic", 0
	}
	var rate *larkopenapi.TodoTaskRateLimitError
	if errors.As(err, &rate) {
		return "rate_limited", 0
	}
	var api *larkopenapi.TodoTaskAPIError
	if errors.As(err, &api) {
		return "task_api", api.Code
	}
	return "unverified_read", 0
}
