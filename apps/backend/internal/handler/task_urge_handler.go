package handler

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/logic/taskurge"
	"gateai_aicp/apps/backend/internal/logic/workbench"
	"gateai_aicp/apps/backend/internal/notifications"
	"gateai_aicp/apps/backend/internal/pkg/larknotify"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/rest/httpx"
)

func CreateTaskUrgeHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path workItemPath
		if err := httpx.ParsePath(r, &path); err != nil || !isNonNilUUID(path.ID) {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid work item id")
			return
		}
		operatorID, _ := r.Context().Value(ctxkey.UserIDKey).(string)
		operatorID = strings.TrimSpace(operatorID)
		if operatorID == "" {
			writeLifecycleError(r, w, http.StatusUnauthorized, "未登录")
			return
		}
		if svcCtx.DefaultDB == nil {
			writeLifecycleError(r, w, http.StatusServiceUnavailable, "催办暂不可用")
			return
		}
		item, err := logic.NewWorkItemService(r.Context(), svcCtx).Get(path.ID)
		if err != nil {
			if err.Error() == "work item not found" {
				writeLifecycleError(r, w, http.StatusNotFound, "任务不存在")
				return
			}
			writeLifecycleInternalError(r, w, err)
			return
		}
		task, operatorName, recipient, err := loadTaskUrgeContext(r.Context(), svcCtx, item, operatorID)
		if err != nil {
			writeLifecycleInternalError(r, w, err)
			return
		}
		conf := svcCtx.Conf()
		var messenger taskurge.Messenger
		if svcCtx.LarkOpenAPIClient != nil {
			messenger = svcCtx.LarkOpenAPIClient
		}
		service := taskurge.Service{
			Store:     taskurge.GormStore{DB: svcCtx.DefaultDB},
			Messenger: messenger,
			BaseURL:   conf.LarkNotify.BoardBaseURL,
		}
		record, err := service.Create(r.Context(), taskurge.CreateInput{
			Task: task, OperatorUserID: operatorID, OperatorName: operatorName, Recipient: recipient,
		})
		if err != nil {
			if errors.Is(err, taskurge.ErrCompleted) {
				writeLifecycleError(r, w, http.StatusConflict, "任务已完成")
				return
			}
			if errors.Is(err, taskurge.ErrNoAssignee) {
				writeLifecycleError(r, w, http.StatusBadRequest, "任务没有负责人")
				return
			}
			writeLifecycleInternalError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusCreated, map[string]any{
			"id": record.ID, "deliveryStatus": record.DeliveryStatus,
		})
	}
}

func ListRequirementTaskUrgesHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var path struct {
			ID string `path:"id"`
		}
		if err := httpx.ParsePath(r, &path); err != nil || !isNonNilUUID(path.ID) {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid requirement id")
			return
		}
		if svcCtx.DefaultDB == nil {
			writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"workItemIds": []string{}})
			return
		}
		ids, err := taskurge.GormStore{DB: svcCtx.DefaultDB}.UrgedWorkItemIDs(r.Context(), path.ID)
		if err != nil {
			writeLifecycleInternalError(r, w, err)
			return
		}
		if ids == nil {
			ids = []string{}
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]any{"workItemIds": ids})
	}
}

func loadTaskUrgeContext(ctx context.Context, svcCtx *svc.ServiceContext, item *types.WorkItemResponse, operatorID string) (taskurge.Task, string, taskurge.Recipient, error) {
	task := taskurge.Task{
		ID: item.Id, RequirementID: item.RequirementId, Title: item.Title, Status: item.Status, AssigneeUserID: item.AssigneeUserId, NodeCode: strings.TrimSpace(item.NodeCode),
	}
	if item.PlannedEndAt != nil && strings.TrimSpace(*item.PlannedEndAt) != "" {
		if due, err := types.ParseTimeISO(*item.PlannedEndAt); err == nil {
			task.PlannedEndAt = &due
		}
	}
	operatorName := ""
	if operator, err := svcCtx.UsersModel.FindOne(ctx, operatorID); err == nil && operator != nil {
		operatorName = operator.Username
	}
	var recipient taskurge.Recipient
	if assignee, err := svcCtx.UsersModel.FindOne(ctx, item.AssigneeUserId); err == nil && assignee != nil {
		recipient.ID, recipient.IDType = larknotify.ExtractUserLarkReceiveIdentity(assignee)
		recipient.Username = assignee.Username
	}
	requirement, err := svcCtx.RequirementsModel.FindOne(ctx, item.RequirementId)
	if err != nil || requirement == nil {
		return task, operatorName, recipient, nil
	}
	task.RequirementNo = requirement.RequirementNo
	task.RequirementTitle = requirement.Title
	if requirement.ProjectId.Valid {
		if spaceID, spaceErr := svcCtx.ProjectsModel.GetSpaceIDByProjectID(ctx, requirement.ProjectId.String); spaceErr == nil {
			task.SpaceID = spaceID
		}
	}
	return task, operatorName, recipient, nil
}

func appendTaskUrgeMentions(ctx context.Context, svcCtx *svc.ServiceContext, response *workbench.MentionsResponse, userID string) {
	if svcCtx == nil || svcCtx.DefaultDB == nil || response == nil {
		return
	}
	items, err := taskurge.GormStore{DB: svcCtx.DefaultDB}.ListForRecipient(ctx, userID, time.Now().UTC().Add(-7*24*time.Hour))
	if err != nil {
		logx.WithContext(ctx).Errorf("task urges unavailable: %v", err)
		return
	}
	// Both inbox entry points share personal state after the first center action.
	groups := make([]notifications.Group, 0, len(items))
	for _, item := range items {
		groups = append(groups, notifications.Group{ID: taskUrgeNotificationPrefix + item.ID})
	}
	states := map[string]notifications.State{}
	if svcCtx.MongoDB != nil {
		states, err = (notifications.Store{DB: svcCtx.MongoDB}).States(ctx, userID, groups)
		if err != nil {
			logx.WithContext(ctx).Errorf("task urge states unavailable: %v", err)
			return
		}
	}
	for _, item := range items {
		if state, ok := states[taskUrgeNotificationPrefix+item.ID]; ok {
			version := notifications.Version(item.CreatedAt, 0, item.ID)
			item.Read = !(notifications.Group{UnreadVersion: version}).WithState(state).Unread
		}
		response.List = append(response.List, workbench.MentionDTO{
			ID:               item.ID,
			ObjectType:       "task",
			ObjectID:         item.WorkItemID,
			ObjectTitle:      item.TaskTitle,
			RequirementID:    item.RequirementID,
			RequirementTitle: item.RequirementTitle,
			RequirementNo:    item.RequirementNo,
			Author:           workbench.MentionAuthorDTO{ID: item.OperatorID, Name: item.OperatorName, AvatarURL: item.OperatorAvatar},
			Type:             "task_urge",
			Content:          strings.TrimSpace(item.OperatorName) + " 催了你一下，请尽快完成任务 " + item.TaskTitle,
			At:               item.CreatedAt.UTC().Format(time.RFC3339Nano),
			Read:             item.Read,
			ContextLabel:     item.RequirementTitle,
			SpaceID:          item.SpaceID,
			TaskCompleted:    strings.EqualFold(item.TaskStatus, "completed"),
			NodeCode:         item.NodeCode,
		})
	}
}

// The old Feishu/workbench link still marks by raw urge UUID. Store the same
// personal read state as the center, preserving archive and manual-unread semantics.
func markTaskUrgeRead(ctx context.Context, svcCtx *svc.ServiceContext, userID, id string) (bool, error) {
	if svcCtx == nil || svcCtx.DefaultDB == nil {
		return false, nil
	}
	found, err := (taskurge.GormStore{DB: svcCtx.DefaultDB}).MarkRead(ctx, id, userID, time.Now().UTC())
	if err != nil || !found || svcCtx.MongoDB == nil {
		return found, err
	}
	var row struct{ CreatedAt time.Time }
	if err := svcCtx.DefaultDB.WithContext(ctx).Raw("SELECT created_at FROM task_urges WHERE id=? AND recipient_user_id=?", id, userID).Scan(&row).Error; err != nil {
		return false, err
	}
	version := notifications.Version(row.CreatedAt, 0, id)
	group := notifications.Group{ID: taskUrgeNotificationPrefix + id, Version: version, UnreadVersion: version}
	store := notifications.Store{DB: svcCtx.MongoDB}
	for attempt := 0; attempt < 3; attempt++ {
		states, err := store.States(ctx, userID, []notifications.Group{group})
		if err != nil {
			return false, err
		}
		previous := states[group.ID]
		next, err := notifications.Apply(previous, group, notifications.Target{ID: group.ID, Version: version, Revision: previous.Revision}, "read", uuid.NewString())
		if err == nil {
			err = store.Save(ctx, userID, group.ID, previous, next)
		}
		if errors.Is(err, notifications.ErrConflict) {
			continue
		}
		return err == nil, err
	}
	return false, notifications.ErrConflict
}
