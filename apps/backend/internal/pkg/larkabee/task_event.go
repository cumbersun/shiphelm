package larkabee

import (
	"context"
	"errors"
	"strings"

	larktask "github.com/larksuite/oapi-sdk-go/v3/service/task/v1"
)

// TaskUpdateEvent is an invalidation signal only. Consumers must read the task
// by GUID and verify its Abee source before changing any persisted status.
type TaskUpdateEvent struct {
	EventID    string
	AppID      string
	TaskID     string
	ObjectType int
}

type TaskUpdateObserver func(context.Context, TaskUpdateEvent) error

func handleAbeeTaskUpdateEvent(ctx context.Context, config LarkChannelConfig, event *larktask.P2TaskUpdatedV1) error {
	if config.TaskUpdateObserver == nil {
		return nil
	}
	if event == nil || event.Event == nil || event.EventV2Base == nil || event.EventV2Base.Header == nil {
		return errors.New("Lark task update event is missing payload")
	}
	header := event.EventV2Base.Header
	taskID := ""
	if event.Event.TaskId != nil {
		taskID = strings.TrimSpace(*event.Event.TaskId)
	}
	if header.EventID == "" || config.AppID == "" || header.AppID != config.AppID || taskID == "" || event.Event.ObjType == nil {
		return errors.New("Lark task update event has invalid identity")
	}
	objType := *event.Event.ObjType
	// Lark Task v1 uses 5 for completed and 6 for completion cancelled.
	if objType != 5 && objType != 6 {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return config.TaskUpdateObserver(ctx, TaskUpdateEvent{EventID: header.EventID, AppID: config.AppID, TaskID: taskID, ObjectType: objType})
}
