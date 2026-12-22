package larkabee

import (
	"context"
	"encoding/json"
	channeltypes "github.com/larksuite/oapi-sdk-go/v3/channel/types"
	"testing"

	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher/callback"
)

func TestSharedDispatcherRoutesCardActionsWithoutChangingRecallHandling(t *testing.T) {
	calls := 0
	h := newLarkEventDispatcher(LarkChannelConfig{AppID: "app", CardActionObserver: func(context.Context, *callback.CardActionTriggerEvent) (*callback.CardActionTriggerResponse, error) {
		calls++
		return &callback.CardActionTriggerResponse{Toast: &callback.Toast{Type: "info", Content: "queued"}}, nil
	}})
	body, _ := json.Marshal(map[string]any{"schema": "2.0", "header": map[string]any{"event_type": "card.action.trigger", "app_id": "app"}, "event": map[string]any{"action": map[string]any{"value": map[string]any{"action": "competitor_monitor.show_detail"}}}})
	if _, err := h.Do(context.Background(), body); err != nil || calls != 1 {
		t.Fatal("card observer not dispatched", calls, err)
	}
	if _, err := newLarkEventDispatcher(LarkChannelConfig{AppID: "app"}).Do(context.Background(), body); err != nil {
		t.Fatal("disabled observer broke dispatcher", err)
	}
}

func TestRuntimePassesCardObserverToExistingChannel(t *testing.T) {
	var got LarkChannelConfig
	observer := CardActionObserver(func(context.Context, *callback.CardActionTriggerEvent) (*callback.CardActionTriggerResponse, error) {
		return &callback.CardActionTriggerResponse{}, nil
	})
	_, err := newRuntime(RuntimeConfig{Enabled: true, AppID: "app", AppSecret: "fake", BoardBaseURL: "https://codrive.example", Limen: ServerClientConfig{BaseURL: "https://limen.example", AssistantID: "assistant"}, CardActionObserver: observer}, nil, &fakeUserIdentityResolver{}, func(c LarkChannelConfig) (channeltypes.Channel, error) { got = c; return newFakeChannel(), nil })
	if err != nil || got.CardActionObserver == nil {
		t.Fatal("card observer lost while constructing shared runtime", err)
	}
}
