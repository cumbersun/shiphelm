package logic

import (
	"context"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/repo"
	larktask "github.com/larksuite/oapi-sdk-go/v3/service/task/v2"
	"time"
)

type abeeTodoTasklistReader interface {
	abeeTodoTaskReader
	ListTodoTasklistTasks(context.Context, string, int) ([]*larktask.Task, error)
}

// Positive-only lookup: absence is not permission to repeat a create request.
func ReconcileAbeeTodoUnknownFromTasklist(ctx context.Context, store abeeTodoLifecycleStore, reader abeeTodoTasklistReader, item repo.AbeeTodoItem) (AbeeTodoAction, error) {
	if store == nil || reader == nil || item.ID == "" || item.Environment == "" || item.AppID == "" || item.RecoveryTasklistGUID == "" || item.SourceURL == "" || item.CreateToken == "" || item.TaskGUID != "" || (item.Status != "CREATE_UNKNOWN" && item.Status != "CANCEL_PENDING") {
		return AbeeTodoActionNone, fmt.Errorf("TODO tasklist recovery requires a frozen unresolved intent")
	}
	tasks, err := reader.ListTodoTasklistTasks(ctx, item.RecoveryTasklistGUID, 1000)
	if err != nil {
		return AbeeTodoActionNone, err
	}
	candidate := ""
	for _, task := range tasks {
		if task == nil || task.Extra == nil || *task.Extra != item.ID || task.Origin == nil || task.Origin.Href == nil || task.Origin.Href.Url == nil || *task.Origin.Href.Url != item.SourceURL {
			continue
		}
		if task.Guid == nil || *task.Guid == "" {
			return AbeeTodoActionNone, fmt.Errorf("matching TODO recovery task omitted GUID")
		}
		if candidate != "" && candidate != *task.Guid {
			return AbeeTodoActionNone, fmt.Errorf("multiple remote TODO tasks match one frozen intent")
		}
		candidate = *task.Guid
	}
	if candidate == "" {
		return AbeeTodoActionNone, nil
	}
	// Reload and re-read the candidate; concurrent recall retains cancellation.
	return ReconcileAbeeTodoUnknownByGUID(ctx, store, reader, item.ID, item.Environment, item.AppID, candidate)
}

// A tick shares one complete detail snapshot per pinned tasklist. A failed
// snapshot is cached too, so a batch cannot multiply permission/rate failures.
type abeeTodoTasklistRecoveryStore interface {
	abeeTodoLifecycleStore
	ClaimTasklistUnknownCreates(context.Context, string, string, int, int) ([]repo.AbeeTodoItem, error)
}
type todoTasklistSnapshot struct {
	tasks []*larktask.Task
	err   error
}
type todoTasklistRecoveryCache struct {
	abeeTodoTasklistReader
	snapshots map[string]todoTasklistSnapshot
}

func (c *todoTasklistRecoveryCache) ListTodoTasklistTasks(ctx context.Context, guid string, limit int) ([]*larktask.Task, error) {
	if x, ok := c.snapshots[guid]; ok {
		return x.tasks, x.err
	}
	tasks, err := c.abeeTodoTasklistReader.ListTodoTasklistTasks(ctx, guid, limit)
	c.snapshots[guid] = todoTasklistSnapshot{tasks, err}
	return tasks, err
}
func RunAbeeTodoTasklistRecovery(ctx context.Context, store abeeTodoTasklistRecoveryStore, reader abeeTodoTasklistReader, environment, appID string) (int, error) {
	if store == nil || reader == nil {
		return 0, fmt.Errorf("TODO tasklist recovery dependencies unavailable")
	}
	// A complete list may require up to 1000 paced detail reads. The production
	// recovery lease runs independently of new dispatch and deletion.
	ctx, cancel := context.WithTimeout(ctx, 14*time.Minute)
	defer cancel()
	items, err := store.ClaimTasklistUnknownCreates(ctx, environment, appID, 10, 120)
	if err != nil {
		return 0, err
	}
	cache := &todoTasklistRecoveryCache{abeeTodoTasklistReader: reader, snapshots: map[string]todoTasklistSnapshot{}}
	var failures []error
	for _, item := range items {
		if item.Environment != environment || item.AppID != appID {
			failures = append(failures, fmt.Errorf("TODO recovery item outside exact app scope"))
			continue
		}
		if _, err := ReconcileAbeeTodoUnknownFromTasklist(ctx, store, cache, item); err != nil {
			failures = append(failures, err)
		}
	}
	return len(items), errors.Join(failures...)
}
