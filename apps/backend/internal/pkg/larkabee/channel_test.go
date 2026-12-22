package larkabee

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	lark "github.com/larksuite/oapi-sdk-go/v3"
	"github.com/larksuite/oapi-sdk-go/v3/channel/pipeline"
	channeltypes "github.com/larksuite/oapi-sdk-go/v3/channel/types"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
)

func TestSDKDoesNotMergeDifferentUsersOrResetWithNextMessage(t *testing.T) {
	config := channeltypes.DefaultChannelConfig()
	configureMessageDelivery(&config)
	pipe := pipeline.NewChatPipeline(config.Safety.Batch, false)
	defer pipe.Dispose()
	var received []*channeltypes.NormalizedMessage
	handler := func(_ context.Context, batch *channeltypes.BatchedDispatch) error {
		received = append(received, batch.Message)
		return nil
	}
	for _, message := range []*channeltypes.NormalizedMessage{
		{MessageID: "m1", ChatID: "chat", UserID: "u1", Content: "新对话"},
		{MessageID: "m2", ChatID: "chat", UserID: "u1", Content: "查询需求"},
		{MessageID: "m3", ChatID: "chat", UserID: "u2", Content: "查询我的需求"},
	} {
		pipe.Push(context.Background(), message, handler)
	}
	pipe.FlushNow(context.Background())
	if len(received) != 3 || received[0].Content != "新对话" || received[2].UserID != "u2" {
		t.Fatalf("SDK merged independent turns/users: %+v", received)
	}
}

func TestLoadingAndFinalCardUseSDKReplyAndPatchContract(t *testing.T) {
	var calls []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(r.URL.Path, "/auth/") {
			fmt.Fprint(w, `{"code":0,"tenant_access_token":"test-token","expire":7200}`)
			return
		}
		calls = append(calls, r.Method+" "+r.URL.Path)
		var body struct {
			MsgType string `json:"msg_type"`
			Content string `json:"content"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		var card map[string]any
		if err := json.Unmarshal([]byte(body.Content), &card); err != nil {
			t.Error(err)
			return
		}
		config, _ := card["config"].(map[string]any)
		if card["schema"] != "2.0" || card["body"] == nil {
			t.Errorf("missing Card 2.0 root: %+v", card)
		}
		if config["update_multi"] != true {
			t.Errorf("shared card update disabled: %s", body.Content)
		}
		switch r.Method {
		case http.MethodPost:
			if body.MsgType != "interactive" || !strings.Contains(body.Content, "处理中") {
				t.Errorf("invalid initial reply: %+v", body)
			}
			fmt.Fprint(w, `{"code":0,"data":{"message_id":"reply-1","chat_id":"chat-1"}}`)
		case http.MethodPatch:
			elements := card["body"].(map[string]any)["elements"].([]any)
			if elements[len(elements)-1].(map[string]any)["content"] != `<at id="ou_questioner"></at>` {
				t.Error("missing final card mention")
			}
			if !strings.Contains(body.Content, "最终结果") {
				t.Errorf("invalid final reply: %+v", body)
			}
			fmt.Fprint(w, `{"code":0,"data":{}}`)
		default:
			t.Errorf("unexpected method %s", r.Method)
		}
	}))
	defer server.Close()
	bot, err := NewLarkChannel(LarkChannelConfig{AppID: "card-contract", AppSecret: "fake", OpenBaseURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	stream, err := bot.Stream(context.Background(), &channeltypes.SendInput{ChatID: "chat-1", ReplyMessageID: "source-1", Card: replyCard("处理中")})
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close(context.Background())
	worker := NewWorker(bot, NewService(&stubAsker{}, ServiceConfig{}), nil)
	worker.finishReply(&channeltypes.NormalizedMessage{ChatID: "chat-1", MessageID: "source-1", UserID: "ou_questioner", ChatType: "group"}, stream, "最终结果\n"+taskTable)
	if got := strings.Join(calls, ","); got != "POST /open-apis/im/v1/messages/source-1/reply,PATCH /open-apis/im/v1/messages/reply-1" {
		t.Fatalf("not editing the same bot reply: %s", got)
	}
}

func TestNewLarkWSClientHasEventDispatcher(t *testing.T) {
	client := newLarkWSClient("app-id", "app-secret", lark.LarkBaseUrl)
	if client.EventHandler() == nil {
		t.Fatal("websocket client has no event dispatcher; message handlers cannot be registered")
	}
}

func TestHandleAbeeRecallEventValidatesAndMapsRecallCoordinates(t *testing.T) {
	called := false
	messageID, chatID, recallTime := "om_recalled", "oc_group", "1790720400000"
	event := &larkim.P2MessageRecalledV1{Event: &larkim.P2MessageRecalledV1Data{MessageId: &messageID, ChatId: &chatID, RecallTime: &recallTime}}
	if err := handleAbeeRecallEvent(context.Background(), event, func(_ context.Context, gotChat, gotMessage string, at time.Time) error {
		called = true
		if gotChat != chatID || gotMessage != messageID || at.UnixMilli() != 1790720400000 {
			t.Fatalf("chat=%s msg=%s at=%v", gotChat, gotMessage, at)
		}
		return nil
	}); err != nil || !called {
		t.Fatalf("called=%v err=%v", called, err)
	}
	if err := handleAbeeRecallEvent(context.Background(), &larkim.P2MessageRecalledV1{}, func(context.Context, string, string, time.Time) error {
		t.Fatal("called observer on invalid payload")
		return nil
	}); err == nil {
		t.Fatal("expected invalid recall payload error")
	}
}

func TestSDKStreamingDraftAndFinalUseSameCard(t *testing.T) {
	var patches []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(r.URL.Path, "/auth/") {
			fmt.Fprint(w, `{"code":0,"tenant_access_token":"fake","expire":7200}`)
			return
		}
		var body struct {
			Content string `json:"content"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		if r.Method == http.MethodPost {
			fmt.Fprint(w, `{"code":0,"data":{"message_id":"reply","chat_id":"chat"}}`)
			return
		}
		if r.Method != http.MethodPatch || r.URL.Path != "/open-apis/im/v1/messages/reply" {
			t.Errorf("wrong update %s %s", r.Method, r.URL.Path)
		}
		var card struct {
			Body struct {
				Elements []map[string]any `json:"elements"`
			} `json:"body"`
		}
		if err := json.Unmarshal([]byte(body.Content), &card); err != nil {
			t.Error(err)
			return
		}
		last := card.Body.Elements[len(card.Body.Elements)-1]["content"].(string)
		patches = append(patches, last)
		fmt.Fprint(w, `{"code":0,"data":{}}`)
	}))
	defer server.Close()
	bot, err := NewLarkChannel(LarkChannelConfig{AppID: "draft-contract", AppSecret: "fake", OpenBaseURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	stream, err := bot.Stream(context.Background(), &channeltypes.SendInput{ChatID: "chat", ReplyMessageID: "source", Card: replyCard(loadingFrame(0))})
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close(context.Background())
	if err := stream.UpdateCard(context.Background(), draftReplyCard("半段正文\n```unclosed")); err != nil {
		t.Fatal(err)
	}
	worker := NewWorker(bot, NewService(&stubAsker{}, ServiceConfig{}), nil)
	worker.finishReply(&channeltypes.NormalizedMessage{ChatID: "chat", MessageID: "source", ChatType: "group", UserID: "ou_sender"}, stream, "完整正文")
	if len(patches) != 2 || patches[0] != "生成中…" || patches[1] != `<at id="ou_sender"></at>` {
		t.Fatalf("incorrect draft/final contract: %q", patches)
	}
}

func TestFinalFallbackUsesSDKPostWithTrailingMention(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(r.URL.Path, "/auth/") {
			fmt.Fprint(w, `{"code":0,"tenant_access_token":"test-token","expire":7200}`)
			return
		}
		calls++
		if r.Method != http.MethodPost || r.URL.Path != "/open-apis/im/v1/messages/source-1/reply" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		var body struct {
			MsgType string `json:"msg_type"`
			Content string `json:"content"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		var post struct {
			ZhCN struct {
				Content [][]map[string]string `json:"content"`
			} `json:"zh_cn"`
		}
		if err := json.Unmarshal([]byte(body.Content), &post); err != nil {
			t.Error(err)
			return
		}
		rows := post.ZhCN.Content
		if body.MsgType != "post" || len(rows) != 2 || rows[0][0]["text"] != "answer" || rows[1][0]["tag"] != "at" || rows[1][0]["user_id"] != "ou_sender" {
			t.Errorf("invalid final fallback: %+v", body)
		}
		fmt.Fprint(w, `{"code":0,"data":{"message_id":"reply-1","chat_id":"chat-1"}}`)
	}))
	defer server.Close()
	bot, err := NewLarkChannel(LarkChannelConfig{AppID: "post-contract", AppSecret: "fake", OpenBaseURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	worker := NewWorker(bot, NewService(&stubAsker{}, ServiceConfig{}), nil)
	worker.finishReply(&channeltypes.NormalizedMessage{ChatID: "chat-1", MessageID: "source-1", UserID: "ou_sender", ChatType: "group"}, nil, "answer")
	if calls != 1 {
		t.Fatalf("expected only the final answer, got %d requests", calls)
	}
}
