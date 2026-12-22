package logic

import (
	"context"
	"fmt"
	"strings"
	"time"

	larktask "github.com/larksuite/oapi-sdk-go/v3/service/task/v2"
)

type abeeTodoTaskReader interface {
	GetTodoTask(context.Context, string) (*larktask.Task, error)
}

// ReconcileAbeeTodoUnknownByGUID is a positive-only recovery path. A GUID
// found outside this function (for example by an operator) is not trusted
// until the remote task has the exact local item ID and frozen origin URL.
// Absence, partial responses and mismatches leave the local state unknown.
func ReconcileAbeeTodoUnknownByGUID(ctx context.Context, store abeeTodoLifecycleStore,
	reader abeeTodoTaskReader, id, environment, appID, candidateGUID string) (AbeeTodoAction, error) {
	if store == nil || reader == nil || strings.TrimSpace(id) == "" ||
		strings.TrimSpace(environment) == "" || strings.TrimSpace(appID) == "" ||
		strings.TrimSpace(candidateGUID) == "" {
		return AbeeTodoActionNone, fmt.Errorf("Abee TODO recovery requires exact local and remote identity")
	}
	item, found, err := store.Load(ctx, id, environment, appID)
	if err != nil {
		return AbeeTodoActionNone, err
	}
	if !found || item.ID != id || item.Environment != environment || item.AppID != appID ||
		(item.Status != "CREATE_UNKNOWN" && item.Status != "CANCEL_PENDING") ||
		item.TaskGUID != "" || item.SourceURL == "" || item.CreateToken == "" {
		return AbeeTodoActionNone, fmt.Errorf("Abee TODO item is not an unresolved create in this scope")
	}
	task, err := reader.GetTodoTask(ctx, candidateGUID)
	if err != nil {
		return AbeeTodoActionNone, fmt.Errorf("read candidate Lark TODO: %w", err)
	}
	if task == nil || task.Guid == nil || *task.Guid != candidateGUID ||
		task.Extra == nil || *task.Extra != item.ID ||
		task.Origin == nil || task.Origin.Href == nil || task.Origin.Href.Url == nil ||
		*task.Origin.Href.Url != item.SourceURL {
		return AbeeTodoActionNone, fmt.Errorf("candidate Lark TODO does not match frozen item and origin")
	}
	persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return PersistAbeeTodoEvent(persistCtx, store, item.ID, item.Environment, item.AppID,
		AbeeTodoEvent{Kind: AbeeTodoCreated, TaskGUID: candidateGUID})
}
