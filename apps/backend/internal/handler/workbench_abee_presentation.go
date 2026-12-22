package handler

import (
	"context"
	"strings"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
)

// Resolve all visible progress handlers in one query. Empty historical handler
// IDs fall back to the current assignee for display only, without writes.
func hydrateActivityProgressHandlers(ctx context.Context, svcCtx *svc.ServiceContext, items []logic.ActivityMentionInboxItem, hydration map[string]activityMentionHydration) error {
	ids := make([]string, 0)
	handlerByItem := make(map[string][]string)
	for _, item := range items {
		object, visible := hydration[activityMentionObjectKey(item.ObjectType, item.ObjectID)]
		if !visible || (item.TaskProgress == nil && item.BugProgress == nil) {
			continue
		}
		var handlers []string
		if item.BugProgress != nil {
			handlers = uniqueWorkbenchIDs(item.BugProgress.NextHandlerUserIDs)
		} else if id := strings.TrimSpace(item.TaskProgress.NextHandlerUserID); id != "" {
			handlers = []string{id}
		}
		if len(handlers) == 0 && object.AssigneeUserID != "" {
			handlers = []string{object.AssigneeUserID}
		}
		ids = append(ids, handlers...)
		handlerByItem[item.ID] = handlers
	}
	if len(ids) == 0 || svcCtx == nil || svcCtx.UsersModel == nil {
		return nil
	}
	users, err := svcCtx.UsersModel.FindByIDs(ctx, uniqueWorkbenchIDs(ids))
	if err != nil {
		return err
	}
	names := make(map[string]string, len(users))
	for _, user := range users {
		if user != nil {
			names[user.Id] = user.Username
		}
	}
	for i := range items {
		var handlerNames []string
		for _, id := range handlerByItem[items[i].ID] {
			if name := names[id]; name != "" {
				handlerNames = append(handlerNames, name)
			}
		}
		if items[i].BugProgress != nil {
			items[i].BugProgressHandlerName = strings.Join(handlerNames, "、")
		} else {
			items[i].TaskProgressHandlerName = strings.Join(handlerNames, "、")
		}
	}
	return nil
}
