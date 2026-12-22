package logic

import (
	"context"
	"fmt"
	"sync"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
)

type abeeTodoQueryReader interface {
	ListQueryCandidates(context.Context, repo.AbeeTodoQueryFilter) ([]repo.AbeeTodoItem, repo.AbeeTodoStatusCursor, bool, error)
}
type AbeeTodoQueryItem struct {
	ID                      string            `json:"id"`
	Summary                 string            `json:"summary"`
	ChatID                  string            `json:"chat_id"`
	AssigneeOpenID          string            `json:"assignee_open_id"`
	DueDate                 string            `json:"due_date"`
	DueAt                   *time.Time        `json:"due_at,omitempty"`
	CreateAfter             time.Time         `json:"create_after"`
	LocalStatus             string            `json:"local_status"`
	Status                  string            `json:"status"`
	CheckedAt               time.Time         `json:"checked_at"`
	CompletedAt             *time.Time        `json:"completed_at,omitempty"`
	TaskCreatedAt           *time.Time        `json:"task_created_at,omitempty"`
	SourceURL               string            `json:"source_url,omitempty"`
	RunKind                 string            `json:"run_kind"`
	OriginalAssigneeOpenIDs []string          `json:"original_assignee_open_ids,omitempty"`
	OriginalAssigneeOpenID  string            `json:"original_assignee_open_id"`
	AssigneeOpenIDs         []string          `json:"assignee_open_ids,omitempty"`
	AssigneesVerified       bool              `json:"assignees_verified"`
	AssigneeNames           map[string]string `json:"assignee_names,omitempty"`
	OriginalDueDate         string            `json:"original_due_date"`
	OriginalDueAt           *time.Time        `json:"original_due_at,omitempty"`
	DeadlineVerified        bool              `json:"deadline_verified"`
}
type abeeTodoQueryPage struct {
	Items           []AbeeTodoQueryItem       `json:"items"`
	Next            repo.AbeeTodoStatusCursor `json:"-"`
	UnverifiedCount int                       `json:"unverified_count"`
	HasMore         bool                      `json:"has_more"`
}

// readAbeeTodoQueryPage is read-only. Scope must have been constructed from
// authenticated Lark context and must be revalidated before returning a reply.
// It never completes, deletes, retries or updates the local task lifecycle.
func readAbeeTodoQueryPage(ctx context.Context, scope abeeTodoQueryScope, reader abeeTodoQueryReader, getter abeeTodoTaskGetter,
	after repo.AbeeTodoStatusCursor, limit int, now time.Time) (abeeTodoQueryPage, error) {
	empty := abeeTodoQueryPage{}
	if scope.environment == "" || scope.appID == "" || scope.actor == "" || scope.messageID == "" || scope.cutoff.IsZero() || now.IsZero() ||
		reader == nil || getter == nil || limit < 1 || limit > 20 {
		return empty, fmt.Errorf("Abee TODO query requires authenticated bounded scope")
	}
	rows, next, more, err := reader.ListQueryCandidates(ctx, repo.AbeeTodoQueryFilter{Environment: scope.environment, AppID: scope.appID, Groups: scope.groups,
		AssigneeOpenID: scope.assignee, Cutoff: scope.cutoff, After: after, Limit: limit, IncludeDebug: scope.environment == "test", NewestFirst: scope.newestFirst})
	if err != nil {
		return empty, err
	}
	if len(rows) > limit || more && len(rows) == 0 {
		return empty, fmt.Errorf("Abee TODO query returned inconsistent page")
	}
	generations := map[string]int{}
	for _, g := range scope.groups {
		generations[g.ChatID] = g.Generation
	}
	// Validate the entire page before a single remote read or any data leaves.
	for _, row := range rows {
		if row.ID == "" || row.Environment != scope.environment || row.AppID != scope.appID || generations[row.ChatID] != row.MembershipGeneration || row.MembershipGeneration < 1 ||
			scope.assignee != "" && !row.HasOwner(scope.assignee) && !abeeTodoHasRemoteTask(row) || !row.RecognizedAt.Before(scope.cutoff) ||
			(row.RunKind != "daily" && row.RunKind != "debug") || row.RunKind == "debug" && scope.environment != "test" {
			return empty, fmt.Errorf("Abee TODO query candidate escaped authorized scope")
		}
	}
	out := abeeTodoQueryPage{Items: []AbeeTodoQueryItem{}, Next: next, HasMore: more}
	facts := readAbeeTodoQueryFacts(ctx, rows, getter, now)
	for index, row := range rows {
		if err := ctx.Err(); err != nil {
			return empty, err
		}
		item := AbeeTodoQueryItem{ID: row.ID, Summary: row.Summary, ChatID: row.ChatID, AssigneeOpenID: row.AssigneeOpenID, DueDate: row.DueDate, DueAt: row.DueAt, CreateAfter: row.CreateAfter.In(abeeDailyZone),
			OriginalAssigneeOpenID: row.AssigneeOpenID, OriginalAssigneeOpenIDs: row.OwnerIDs(), AssigneeOpenIDs: row.OwnerIDs(), OriginalDueDate: row.DueDate, OriginalDueAt: row.DueAt,
			AssigneesVerified: !abeeTodoHasRemoteTask(row), DeadlineVerified: !abeeTodoHasRemoteTask(row),
			LocalStatus: row.Status, Status: "unverified", CheckedAt: now.In(abeeDailyZone), SourceURL: row.SourceURL, RunKind: row.RunKind}
		switch row.Status {
		case "FULFILLED":
			item.Status = "fulfilled"
		case "PENDING":
			item.Status = "queued"
		case "PRECHECKING":
			item.Status = "checking"
		case "PRECHECK_BLOCKED":
			item.Status = "needs_recheck"
		case "CREATING":
			item.Status = "creating"
		case "CREATE_UNKNOWN":
			item.Status = "create_unknown"
		case "CANCELLED":
			item.Status = "cancelled"
		case "CANCEL_PENDING", "DELETING", "DELETE_UNKNOWN":
			item.Status = "cancel_pending"
		case "CREATED", "COMPLETED":
			if row.TaskGUID != "" {
				fact, err := facts[index].fact, facts[index].err
				item.CheckedAt = time.Now().In(abeeDailyZone)
				if err == nil {
					if !fact.CreatedAt.IsZero() {
						created := fact.CreatedAt.In(abeeDailyZone)
						item.TaskCreatedAt = &created
					}
					item.Status = string(fact.Status)
					if !fact.CompletedAt.IsZero() {
						completed := fact.CompletedAt.In(abeeDailyZone)
						item.CompletedAt = &completed
					}
					item.AssigneesVerified = fact.AssigneesVerified
					item.AssigneeOpenIDs = fact.AssigneeOpenIDs
					item.AssigneeOpenID = ""
					if len(fact.AssigneeOpenIDs) == 1 {
						item.AssigneeOpenID = fact.AssigneeOpenIDs[0]
					}
					item.DueDate, item.DueAt, item.DeadlineVerified = fact.DueDate, fact.DueAt, fact.DeadlineVerified
					if scope.assignee != "" {
						if !fact.AssigneesVerified {
							out.UnverifiedCount++
							continue
						}
						assigned := false
						for _, id := range fact.AssigneeOpenIDs {
							if id == scope.assignee {
								assigned = true
								break
							}
						}
						if !assigned {
							continue
						}
					}

				}
			}
		}
		if abeeTodoHasRemoteTask(row) && item.Status == "unverified" {
			item.AssigneeOpenID = ""
			item.DueDate = ""
			item.DueAt = nil
			if scope.assignee != "" {
				out.UnverifiedCount++
				continue
			}
		}
		if !scope.createdSince.IsZero() {
			if !abeeTodoHasRemoteTask(row) {
				continue
			}
			if item.TaskCreatedAt == nil {
				out.UnverifiedCount++
				continue
			}
			if item.TaskCreatedAt.Before(scope.createdSince) {
				continue
			}
		}
		out.Items = append(out.Items, item)
	}
	return out, nil
}

type abeeTodoQueryFactResult struct {
	fact AbeeTodoTaskFact
	err  error
}

// Read at most four independent facts concurrently. The page budget leaves
// room for identity/membership revalidation and names inside the MCP deadline.
// Validate every row before calling this helper; results retain candidate order.
func readAbeeTodoQueryFacts(ctx context.Context, rows []repo.AbeeTodoItem, getter abeeTodoTaskGetter, now time.Time) []abeeTodoQueryFactResult {
	results := make([]abeeTodoQueryFactResult, len(rows))
	for i := range results {
		results[i].err = context.DeadlineExceeded
	}
	readCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	jobs := make(chan int)
	var workers sync.WaitGroup
	for i := 0; i < 4 && i < len(rows); i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for index := range jobs {
				fact, err := readAbeeTodoQueryTaskFact(readCtx, getter, rows[index].TaskGUID, now)
				results[index] = abeeTodoQueryFactResult{fact: fact, err: err}
			}
		}()
	}
queue:
	for i, row := range rows {
		if !abeeTodoHasRemoteTask(row) {
			continue
		}
		select {
		case jobs <- i:
		case <-readCtx.Done():
			break queue
		}
	}
	close(jobs)
	workers.Wait()
	return results
}

// Query failures are local to each fact. Parent cancellation still stops the
// page, while a slow or panicking third-party read leaves the item unverified.
func readAbeeTodoQueryTaskFact(ctx context.Context, getter abeeTodoTaskGetter, guid string, now time.Time) (fact AbeeTodoTaskFact, err error) {
	defer func() {
		if recover() != nil {
			fact = AbeeTodoTaskFact{}
			err = fmt.Errorf("Lark TODO query read failed")
		}
	}()
	if err := ctx.Err(); err != nil {
		return fact, err
	}
	readCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return ReadAbeeTodoTaskFact(readCtx, getter, guid, now)
}

// Only remotely created rows can have a current assignee different from the
// source obligation. They remain candidates until the live Task is checked.
func abeeTodoHasRemoteTask(row repo.AbeeTodoItem) bool {
	return (row.Status == "CREATED" || row.Status == "COMPLETED") && row.TaskGUID != ""
}
