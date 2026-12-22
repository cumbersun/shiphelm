package larkabee

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/larksuite/oapi-sdk-go/v3/channel/normalize"
	channeltypes "github.com/larksuite/oapi-sdk-go/v3/channel/types"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
)

func observerTimeEvent(t *testing.T, messageTime, eventTime string) *channeltypes.NormalizedMessage {
	t.Helper()
	var event larkim.P2MessageReceiveV1
	if err := json.Unmarshal([]byte(fmt.Sprintf(`{"schema":"2.0","header":{"create_time":%q},"event":{"sender":{"sender_id":{"open_id":"ou_author"}},"message":{"message_id":"om_reply","chat_id":"oc_group","chat_type":"group","create_time":%q,"message_type":"text","content":"{\"text\":\"我来负责交接说明\"}"}}}`, eventTime, messageTime)), &event); err != nil {
		t.Fatal(err)
	}
	return normalize.ParseMessage(&event)
}

func TestSilentObserverUsesMessageCreationTimeAcrossWindowBoundaries(t *testing.T) {
	for _, edge := range []string{"2026-11-05T07:00:00+08:00", "2026-11-06T00:00:00+08:00"} {
		t.Run(edge, func(t *testing.T) {
			boundary, err := time.Parse(time.RFC3339, edge)
			if err != nil {
				t.Fatal(err)
			}
			created, delivered := boundary.Add(-100*time.Millisecond).UnixMilli(), boundary.Add(200*time.Millisecond).UnixMilli()
			message := observerTimeEvent(t, fmt.Sprint(created), fmt.Sprint(delivered))
			if message.CreateTimeMs != delivered {
				t.Fatalf("SDK timestamp semantics changed: got=%d event=%d", message.CreateTimeMs, delivered)
			}
			channel := newFakeChannel()
			var observed *channeltypes.NormalizedMessage
			NewWorker(channel, nil, nil).WithSilentObserver(func(_ context.Context, m *channeltypes.NormalizedMessage) error {
				observed = m
				return nil
			})
			if err := channel.onMessage(context.Background(), message); err != nil {
				t.Fatal(err)
			}
			if observed == nil || observed.CreateTimeMs != created || observed.ChatID != "oc_group" || observed.MessageID != "om_reply" || observed.UserID != "ou_author" {
				t.Fatalf("message indexed in event window instead of creation window: got=%+v want_time=%d", observed, created)
			}
			if message.CreateTimeMs != delivered {
				t.Fatal("passive observation changed the SDK event used by interactive delivery")
			}
		})
	}
}

func TestSilentObserverDoesNotGuessMissingOrForeignMessageTime(t *testing.T) {
	for _, value := range []string{"", "bad", "0", "-1", "foreign_message", "foreign_chat"} {
		t.Run(value, func(t *testing.T) {
			message := observerTimeEvent(t, "1793831400000", "1793831400200")
			event := message.RawEvent.(*larkim.P2MessageReceiveV1)
			switch value {
			case "foreign_message":
				message.MessageID = "om_other"
			case "foreign_chat":
				message.ChatID = "oc_other"
			default:
				event.Event.Message.CreateTime = &value
			}
			channel := newFakeChannel()
			called := false
			NewWorker(channel, nil, nil).WithSilentObserver(func(context.Context, *channeltypes.NormalizedMessage) error { called = true; return nil })
			if err := channel.onMessage(context.Background(), message); err == nil || called {
				t.Fatalf("invalid message timestamp accepted: called=%t err=%v", called, err)
			}
		})
	}
}
