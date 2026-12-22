package logic

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

type fakeCollaborationNotificationSender struct {
	key     string
	payload []byte
	err     error
}

func (f *fakeCollaborationNotificationSender) Send(_ context.Context, key string, payload []byte) error {
	f.key = key
	f.payload = append([]byte(nil), payload...)
	return f.err
}

func TestCollaborationNotificationRetryClassification(t *testing.T) {
	t.Parallel()
	if !retryableCollaborationNotifyError(&HTTPStatusError{Status: 503}) || !retryableCollaborationNotifyError(context.DeadlineExceeded) {
		t.Fatal("5xx and timeout must be retryable")
	}
	if retryableCollaborationNotifyError(&HTTPStatusError{Status: 400}) || retryableCollaborationNotifyError(&HTTPStatusError{Status: 401}) {
		t.Fatal("non-429 4xx must be final")
	}
}

func TestCollaborationNotificationRetryPolicy(t *testing.T) {
	t.Parallel()
	max, intervals := collaborationRetryPolicy(2, []string{"10s", "20s"})
	if max != 2 || len(intervals) != 2 || intervals[0] != 10*time.Second || intervals[1] != 20*time.Second {
		t.Fatalf("policy=(%d,%v)", max, intervals)
	}
}

func TestCollaborationNotificationSenderCopiesPayload(t *testing.T) {
	t.Parallel()
	sender := &fakeCollaborationNotificationSender{}
	payload := []byte(`{"requirement":{"title":"frozen"}}`)
	if err := sender.Send(context.Background(), "CollaborationTSGroup", payload); err != nil && !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	payload[0] = 'x'
	if string(sender.payload) != `{"requirement":{"title":"frozen"}}` {
		t.Fatalf("sender did not receive immutable payload: %s", sender.payload)
	}
}

type fakeLarkOpenAPIMessageSender struct {
	receiveID     string
	receiveIDType string
	msgType       string
	content       string
	err           error
}

func (f *fakeLarkOpenAPIMessageSender) SendMessage(_ context.Context, receiveID, receiveIDType, msgType, content string) error {
	f.receiveID = receiveID
	f.receiveIDType = receiveIDType
	f.msgType = msgType
	f.content = content
	return f.err
}

func TestLarkCollaborationSenderUsesChatIDOpenAPI(t *testing.T) {
	t.Parallel()
	client := &fakeLarkOpenAPIMessageSender{}
	sender := larkCollaborationSender{client: client}
	payload := []byte(`{"requirement":{"title":"上线需求","requirementNo":"REQ-1","spaceName":"AICP","expectedGoLive":"2026-09-07","leadBusiness":"产品","boardUrl":"https://example.com/requirements/1"},"tsNotificationForms":["group_message"]}`)

	if err := sender.Send(context.Background(), "oc_chat_123", payload); err != nil {
		t.Fatal(err)
	}
	if client.receiveID != "oc_chat_123" || client.receiveIDType != "chat_id" || client.msgType != "interactive" {
		t.Fatalf("destination=(%q,%q,%q)", client.receiveID, client.receiveIDType, client.msgType)
	}
	var content struct {
		Header struct {
			Title struct {
				Content string `json:"content"`
			} `json:"title"`
		} `json:"header"`
		Elements []struct {
			Text struct {
				Content string `json:"content"`
			} `json:"text"`
		} `json:"elements"`
	}
	if err := json.Unmarshal([]byte(client.content), &content); err != nil {
		t.Fatalf("content must be JSON interactive card: %v", err)
	}
	if content.Header.Title.Content != "业务上线通知，请及时查看" {
		t.Fatalf("title=%q", content.Header.Title.Content)
	}
	if len(content.Elements) != 1 || content.Elements[0].Text.Content != "AICP · 产品 · #REQ-1\n🔗 [需求 上线需求](https://example.com/requirements/1)  已完成" {
		t.Fatalf("elements=%+v", content.Elements)
	}
}
