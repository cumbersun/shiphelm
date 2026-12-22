package larkabee

import (
	"context"
	"encoding/json"
	"errors"
	channeltypes "github.com/larksuite/oapi-sdk-go/v3/channel/types"
	"testing"
)

func reactionPayload(removed bool) map[string]any {
	typ := "im.message.reaction.created_v1"
	if removed {
		typ = "im.message.reaction.deleted_v1"
	}
	return map[string]any{"schema": "2.0", "header": map[string]any{"event_id": "evt_1", "event_type": typ, "app_id": "cli_dev"}, "event": map[string]any{"message_id": "om_original", "operator_type": "user", "user_id": map[string]any{"open_id": "ou_B", "user_id": "different_namespace"}, "action_time": "1792567393490", "reaction_type": map[string]any{"emoji_type": "UNKNOWN_CUSTOM"}}}
}

func TestReactionDispatcherPreservesActorEvidenceForAddAndRemove(t *testing.T) {
	for _, removed := range []bool{false, true} {
		count := 0
		dispatcher := newLarkEventDispatcher(LarkChannelConfig{AppID: "cli_dev", ReactionObserver: func(ctx context.Context, e ReactionEvent) error {
			count++
			if e.EventID != "evt_1" || e.AppID != "cli_dev" || e.MessageID != "om_original" || e.OperatorID != "ou_B" || e.OperatorType != "user" || e.EmojiType != "UNKNOWN_CUSTOM" || e.ActionTime.UnixMilli() != 1792567393490 || e.Removed != removed {
				t.Fatalf("reaction evidence lost: %+v", e)
			}
			return nil
		}})
		b, _ := json.Marshal(reactionPayload(removed))
		if _, err := dispatcher.Do(context.Background(), b); err != nil || count != 1 {
			t.Fatalf("count=%d err=%v", count, err)
		}
	}
}

func TestReactionDispatcherRejectsUntrustedOrIncompleteCoordinates(t *testing.T) {
	for _, field := range []string{"app_id", "event_id", "message_id", "open_id", "action_time", "reaction_type", "operator_type"} {
		t.Run(field, func(t *testing.T) {
			payload := reactionPayload(false)
			header := payload["header"].(map[string]any)
			event := payload["event"].(map[string]any)
			switch field {
			case "app_id":
				header[field] = "cli_other"
			case "event_id":
				delete(header, field)
			case "open_id":
				delete(event["user_id"].(map[string]any), field)
			case "action_time":
				event[field] = "not-ms"
			case "operator_type":
				event[field] = "unknown"
			default:
				delete(event, field)
			}
			dispatcher := newLarkEventDispatcher(LarkChannelConfig{AppID: "cli_dev", ReactionObserver: func(context.Context, ReactionEvent) error { t.Error("invalid payload reached observer"); return nil }})
			b, _ := json.Marshal(payload)
			if _, err := dispatcher.Do(context.Background(), b); err == nil {
				t.Fatal("invalid coordinates accepted")
			}
		})
	}
}

func TestReactionDispatcherKeepsAppActorsDistinctAndPropagatesObserverFailure(t *testing.T) {
	failure := errors.New("durable enqueue failed")
	payload := reactionPayload(true)
	event := payload["event"].(map[string]any)
	event["operator_type"] = "app"
	event["app_id"] = "cli_actor"
	delete(event, "user_id")
	dispatcher := newLarkEventDispatcher(LarkChannelConfig{AppID: "cli_dev", ReactionObserver: func(_ context.Context, e ReactionEvent) error {
		if e.OperatorType != "app" || e.OperatorID != "cli_actor" {
			t.Fatalf("app actor misidentified: %+v", e)
		}
		return failure
	}})
	b, _ := json.Marshal(payload)
	if _, err := dispatcher.Do(context.Background(), b); !errors.Is(err, failure) {
		t.Fatalf("observer failure lost: %v", err)
	}
}

func TestRuntimePassesReactionObserverWithoutEnablingTaskWrites(t *testing.T) {
	var got LarkChannelConfig
	_, err := newRuntime(RuntimeConfig{Enabled: true, AppID: "cli_dev", AppSecret: "fake", BoardBaseURL: "https://codrive.example", Limen: ServerClientConfig{BaseURL: "https://limen.example", AssistantID: "assistant"}, ReactionObserver: func(context.Context, ReactionEvent) error { return nil }}, nil, &fakeUserIdentityResolver{}, func(c LarkChannelConfig) (channeltypes.Channel, error) { got = c; return newFakeChannel(), nil })
	if err != nil || got.ReactionObserver == nil {
		t.Fatalf("observer not wired: %v", err)
	}
}

func TestReactionDispatcherAcknowledgesDisabledCollector(t *testing.T) {
	for _, removed := range []bool{false, true} {
		b, _ := json.Marshal(reactionPayload(removed))
		if _, err := newLarkEventDispatcher(LarkChannelConfig{AppID: "cli_dev"}).Do(context.Background(), b); err != nil {
			t.Fatalf("disabled collector must not retry valid subscribed notifications: %v", err)
		}
	}
	b, _ := json.Marshal(map[string]any{"schema": "2.0", "header": map[string]any{"event_id": "recall", "event_type": "im.message.recalled_v1", "app_id": "cli_dev"}, "event": map[string]any{"message_id": "om_source", "chat_id": "oc_group", "recall_time": "1792570000000"}})
	if _, err := newLarkEventDispatcher(LarkChannelConfig{AppID: "cli_dev"}).Do(context.Background(), b); err != nil {
		t.Fatalf("disabled source observers must not retry recall: %v", err)
	}
}
