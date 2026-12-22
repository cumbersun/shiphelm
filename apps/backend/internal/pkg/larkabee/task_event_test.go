package larkabee

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	channeltypes "github.com/larksuite/oapi-sdk-go/v3/channel/types"
)

func taskUpdatedPayload(taskID string, objType int) map[string]any {
	return map[string]any{
		"schema": "2.0",
		"header": map[string]any{"event_id": "evt_task_1", "event_type": "task.task.updated_v1", "app_id": "cli_dev"},
		"event":  map[string]any{"task_id": taskID, "obj_type": objType},
	}
}

func TestTaskUpdatedDispatcherPreservesCompletionAndReopenEvidence(t *testing.T) {
	for _, objType := range []int{5, 6} {
		count := 0
		d := newLarkEventDispatcher(LarkChannelConfig{AppID: "cli_dev", TaskUpdateObserver: func(_ context.Context, e TaskUpdateEvent) error {
			count++
			if e.EventID != "evt_task_1" || e.AppID != "cli_dev" || e.TaskID != "task-guid" || e.ObjectType != objType {
				t.Fatalf("task update evidence lost: %+v", e)
			}
			return nil
		}})
		b, _ := json.Marshal(taskUpdatedPayload("task-guid", objType))
		if _, err := d.Do(context.Background(), b); err != nil || count != 1 {
			t.Fatalf("obj_type=%d count=%d err=%v", objType, count, err)
		}
	}
}

func TestTaskUpdatedDispatcherRejectsInvalidIdentityAndStatusType(t *testing.T) {
	for _, tc := range []struct {
		name        string
		mutate      func(map[string]any)
		wantErr     bool
		wantObserve bool
	}{
		{name: "wrong-app", mutate: func(p map[string]any) { p["header"].(map[string]any)["app_id"] = "cli_other" }, wantErr: true},
		{name: "missing-event-id", mutate: func(p map[string]any) { delete(p["header"].(map[string]any), "event_id") }, wantErr: true},
		{name: "missing-task-id", mutate: func(p map[string]any) { delete(p["event"].(map[string]any), "task_id") }, wantErr: true},
		{name: "unrelated-task-update", mutate: func(p map[string]any) { p["event"].(map[string]any)["obj_type"] = 7 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := taskUpdatedPayload("task-guid", 5)
			tc.mutate(p)
			called := false
			d := newLarkEventDispatcher(LarkChannelConfig{AppID: "cli_dev", TaskUpdateObserver: func(context.Context, TaskUpdateEvent) error {
				called = true
				return nil
			}})
			b, _ := json.Marshal(p)
			_, err := d.Do(context.Background(), b)
			if (err != nil) != tc.wantErr || called != tc.wantObserve {
				t.Fatalf("err=%v called=%v", err, called)
			}
		})
	}
}

func TestTaskUpdatedDispatcherAcknowledgesWhenFeatureDisabledAndPropagatesQueueFailure(t *testing.T) {
	b, _ := json.Marshal(taskUpdatedPayload("task-guid", 5))
	if _, err := newLarkEventDispatcher(LarkChannelConfig{AppID: "cli_dev"}).Do(context.Background(), b); err != nil {
		t.Fatalf("disabled consumer must acknowledge known event: %v", err)
	}
	want := errors.New("durable queue unavailable")
	d := newLarkEventDispatcher(LarkChannelConfig{AppID: "cli_dev", TaskUpdateObserver: func(context.Context, TaskUpdateEvent) error { return want }})
	if _, err := d.Do(context.Background(), b); !errors.Is(err, want) {
		t.Fatalf("queue failure lost: %v", err)
	}
}

func TestRuntimePassesTaskUpdateObserverToLarkChannel(t *testing.T) {
	var got LarkChannelConfig
	observer := TaskUpdateObserver(func(context.Context, TaskUpdateEvent) error { return nil })
	_, err := newRuntime(RuntimeConfig{Enabled: true, AppID: "cli_dev", AppSecret: "fake", BoardBaseURL: "https://codrive.example", Limen: ServerClientConfig{BaseURL: "https://limen.example", AssistantID: "assistant"}, TaskUpdateObserver: observer}, nil, &fakeUserIdentityResolver{}, func(c LarkChannelConfig) (channeltypes.Channel, error) {
		got = c
		return newFakeChannel(), nil
	})
	if err != nil || got.TaskUpdateObserver == nil {
		t.Fatalf("task update observer not wired: %v", err)
	}
}
