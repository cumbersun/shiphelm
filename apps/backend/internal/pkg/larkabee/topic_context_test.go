package larkabee

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	channeltypes "github.com/larksuite/oapi-sdk-go/v3/channel/types"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
)

type topicHistoryFake struct {
	root, replies []larkopenapi.ChatMessage
	err           error
	threads       []string
}

func (f *topicHistoryFake) GetMessageContents(context.Context, string) ([]larkopenapi.ChatMessage, error) {
	return f.root, f.err
}
func (f *topicHistoryFake) ListThreadMessages(_ context.Context, id string) ([]larkopenapi.ChatMessage, error) {
	f.threads = append(f.threads, id)
	return f.replies, f.err
}
func topicFixtureMessage(id, text string) larkopenapi.ChatMessage {
	m := larkopenapi.ChatMessage{MessageID: id, ChatID: "oc_group", ThreadID: "omt_topic", MsgType: "text", CreateTime: "1794927600000"}
	m.Body.Content = fmt.Sprintf(`{"text":%q}`, text)
	m.Sender.ID = "ou_author"
	m.Sender.SenderType = "user"
	return m
}
func topicFixtureTrigger() *channeltypes.NormalizedMessage {
	id, chat, thread, root, parent, created := "om_trigger", "oc_group", "omt_topic", "om_root", "om_reply", "1794927700000"
	return &channeltypes.NormalizedMessage{MessageID: id, ChatID: chat, ChatType: "group", UserID: "ou_user", Content: "总结这个话题的结论", MentionedBot: true, CreateTimeMs: 1794927700000, RawEvent: &larkim.P2MessageReceiveV1{Event: &larkim.P2MessageReceiveV1Data{Message: &larkim.EventMessage{MessageId: &id, ChatId: &chat, ThreadId: &thread, RootId: &root, ParentId: &parent, CreateTime: &created}}}}
}
func topicFixtureWorker(history *topicHistoryFake) (*Worker, *stubAsker) {
	a := &stubAsker{reply: "话题结论"}
	w := NewWorker(newFakeChannel(), NewService(a, ServiceConfig{}), &fakeUserIdentityResolver{identity: UserIdentity{UserID: "platform-user", UserName: "本人"}})
	w.WithTopicHistory(history).WithSessionIssuer(SessionIssuerFunc(func(context.Context, UserIdentity) (string, error) { return "original-delegated-token", nil }))
	return w, a
}
func TestTopicTriggerLoadsAllMessagesAndKeepsOriginalIdentity(t *testing.T) {
	h := &topicHistoryFake{root: []larkopenapi.ChatMessage{topicFixtureMessage("om_root", "根帖：价格只截断，不补零")}}
	for i := 0; i < 55; i++ {
		h.replies = append(h.replies, topicFixtureMessage(fmt.Sprintf("om_%02d", i), fmt.Sprintf("结论%d", i)))
	}
	h.replies = append(h.replies, h.replies[0], topicFixtureMessage("om_trigger", "不应重复注入本轮指令"))
	w, a := topicFixtureWorker(h)
	_, err := w.replyFor(context.Background(), topicFixtureTrigger(), "oc_group\x00ou_user", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{`"topic_context"`, `"complete":true`, "价格只截断，不补零", "结论54"} {
		if !strings.Contains(a.input.Prompt, text) {
			t.Fatalf("missing %q", text)
		}
	}
	if len(h.threads) != 1 || h.threads[0] != "omt_topic" {
		t.Fatal("wrong topic lookup", h.threads)
	}
	if strings.Contains(a.input.Prompt, "不应重复注入本轮指令") || a.input.SessionToken != "original-delegated-token" || a.input.UserID != "platform-user" {
		t.Fatal("source or delegated identity changed")
	}
	if a.input.ConversationID == "oc_group\x00ou_user" {
		t.Fatal("topic must not reuse another topic's conversation or confirmation")
	}
}

// 话题本身不可读（接口故障）或原帖属于别的群时仍整轮拒绝；单条坏消息、原帖撤回、话题过长
// 只降级为「不完整话题」，不能让这个话题此后每次 @Abee 都失败（2026-12-02 审查发现的粘住隐患）。
func TestTopicTriggerDegradesStickyTopicProblemsInsteadOfFailingForever(t *testing.T) {
	for _, kind := range []string{"reply-chat", "reply-topic", "missing-root", "deleted-root", "too-large"} {
		t.Run(kind, func(t *testing.T) {
			h := &topicHistoryFake{root: []larkopenapi.ChatMessage{topicFixtureMessage("om_root", "原帖")}, replies: []larkopenapi.ChatMessage{topicFixtureMessage("om_bad", "异常回复"), topicFixtureMessage("om_reply", "最新结论")}}
			h.replies[1].CreateTime = "1794927650000"
			switch kind {
			case "reply-chat":
				h.replies[0].ChatID = "oc_other"
			case "reply-topic":
				h.replies[0].ThreadID = "omt_other"
			case "missing-root":
				h.root = nil
			case "deleted-root":
				h.root[0].Deleted = true
			case "too-large":
				h.replies[0].Body.Content = fmt.Sprintf(`{"text":%q}`, strings.Repeat("资料", 70000))
			}
			w, a := topicFixtureWorker(h)
			reply, err := w.replyFor(context.Background(), topicFixtureTrigger(), "oc_group\x00ou_user", nil)
			if err != nil || strings.Contains(reply, "暂时未能完整读取当前话题") || a.input.Prompt == "" {
				t.Fatalf("sticky topic problem still failed the turn: reply=%q err=%v", reply, err)
			}
			for _, want := range []string{`"complete":false`, `"omitted_count":`, "最新结论", "不完整"} {
				if !strings.Contains(a.input.Prompt, want) {
					t.Fatalf("degraded topic missing %q", want)
				}
			}
			if kind != "missing-root" && kind != "deleted-root" && strings.Contains(a.input.Prompt, "异常回复") || strings.Contains(a.input.Prompt, "资料资料资料") {
				t.Fatal("invalid or oversized item reached the model")
			}
			if strings.Contains(a.input.Prompt, `"text":"原帖"`) && kind == "deleted-root" {
				t.Fatal("deleted root reached the model")
			}
		})
	}
}

func TestTopicTriggerRejectsIncompleteOrCrossScopeHistoryBeforeModel(t *testing.T) {
	for _, kind := range []string{"upstream", "root-chat"} {
		t.Run(kind, func(t *testing.T) {
			h := &topicHistoryFake{root: []larkopenapi.ChatMessage{topicFixtureMessage("om_root", "原帖")}, replies: []larkopenapi.ChatMessage{topicFixtureMessage("om_reply", "结论")}}
			switch kind {
			case "upstream":
				h.err = errors.New("private upstream error")
			case "root-chat":
				h.root[0].ChatID = "oc_other"
			case "reply-chat":
				h.replies[0].ChatID = "oc_other"
			case "reply-topic":
				h.replies[0].ThreadID = "omt_other"
			case "missing-root":
				h.root = nil
			case "too-large":
				h.replies[0].Body.Content = fmt.Sprintf(`{"text":%q}`, strings.Repeat("资料", 70000))
			}
			w, a := topicFixtureWorker(h)
			reply, err := w.replyFor(context.Background(), topicFixtureTrigger(), "oc_group\x00ou_user", nil)
			if err != nil || !strings.Contains(reply, "当前话题") || a.input.Prompt != "" || strings.Contains(reply, "private upstream") {
				t.Fatal("incomplete source reached model", reply, err)
			}
		})
	}
}
func TestTopicTriggerExcludesDeletedFutureAndNeighbourMessages(t *testing.T) {
	deleted := topicFixtureMessage("om_deleted", "撤回内容")
	deleted.Deleted = true
	future := topicFixtureMessage("om_future", "后续新指令")
	future.CreateTime = fmt.Sprint(time.UnixMilli(1794927700000).Add(time.Second).UnixMilli())
	h := &topicHistoryFake{root: []larkopenapi.ChatMessage{topicFixtureMessage("om_root", "保留根帖")}, replies: []larkopenapi.ChatMessage{deleted, future, topicFixtureMessage("om_reply", "保留结论")}}
	w, a := topicFixtureWorker(h)
	_, err := w.replyFor(context.Background(), topicFixtureTrigger(), "oc_group\x00ou_user", nil)
	if err != nil || !strings.Contains(a.input.Prompt, "保留结论") || strings.Contains(a.input.Prompt, "撤回内容") || strings.Contains(a.input.Prompt, "后续新指令") {
		t.Fatal("invalid topic snapshot", err)
	}
}
func TestTopicContextIsNotCollectedWithoutExplicitAgentMention(t *testing.T) {
	for _, kind := range []string{"no-mention", "private-chat", "no-topic"} {
		t.Run(kind, func(t *testing.T) {
			h := &topicHistoryFake{}
			w, _ := topicFixtureWorker(h)
			m := topicFixtureTrigger()
			switch kind {
			case "no-mention":
				m.MentionedBot = false
			case "private-chat":
				m.ChatType = "p2p"
			case "no-topic":
				m.RawEvent = nil
			}
			_, _ = w.replyFor(context.Background(), m, "oc_group\x00ou_user", nil)
			if len(h.threads) > 0 {
				t.Fatal("collected without topic @Agent trigger")
			}
		})
	}
}

func TestTopicUsesOriginalHTTPReaderPaginationAndRejectsPartialPages(t *testing.T) {
	for _, failSecond := range []bool{false, true} {
		t.Run(fmt.Sprint(failSecond), func(t *testing.T) {
			pages := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.URL.Path == "/open-apis/auth/v3/tenant_access_token/internal" {
					fmt.Fprint(w, `{"code":0,"tenant_access_token":"fixture-topic-token","expire":7200}`)
					return
				}
				if r.Header.Get("Authorization") != "Bearer fixture-topic-token" {
					t.Error("original app token missing")
				}
				if r.URL.Path == "/open-apis/im/v1/messages/om_root" {
					_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"items": []larkopenapi.ChatMessage{topicFixtureMessage("om_root", "根帖结论")}}})
					return
				}
				if r.URL.Path != "/open-apis/im/v1/messages" || r.URL.Query().Get("container_id_type") != "thread" || r.URL.Query().Get("container_id") != "omt_topic" || r.URL.Query().Get("start_time") != "" {
					t.Error("reader widened topic to a chat/time query")
				}
				pages++
				if pages == 1 {
					_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"items": []larkopenapi.ChatMessage{topicFixtureMessage("om_first", "第一页")}, "has_more": true, "page_token": "page-two"}})
					return
				}
				if pages != 2 || r.URL.Query().Get("page_token") != "page-two" {
					t.Error("cursor not preserved")
				}
				if failSecond {
					fmt.Fprint(w, `{"code":99991672,"msg":"fixture unavailable"}`)
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"items": []larkopenapi.ChatMessage{topicFixtureMessage("om_final", "最后一页结论")}, "has_more": false}})
			}))
			defer server.Close()
			w, a := topicFixtureWorker(&topicHistoryFake{})
			w.WithTopicHistory(larkopenapi.NewClient(larkopenapi.Config{Enabled: true, BaseURL: server.URL, AppID: "fixture-app", AppSecret: "fixture-secret"}))
			reply, err := w.replyFor(context.Background(), topicFixtureTrigger(), "oc_group\x00ou_user", nil)
			if err != nil || pages != 2 {
				t.Fatal("complete reader not used", pages, err)
			}
			if failSecond {
				if a.input.Prompt != "" || !strings.Contains(reply, "当前话题") {
					t.Fatal("partial pages reached model")
				}
			} else if !strings.Contains(a.input.Prompt, "最后一页结论") {
				t.Fatal("last page missing")
			}
		})
	}
}

type topicResourcesFake struct{ ids []string }

func (f *topicResourcesFake) GetMessageResource(_ context.Context, id string, _ LarkAttachment) (UploadFile, error) {
	f.ids = append(f.ids, id)
	return UploadFile{Name: "topic-image.png", Data: []byte("fixture-image")}, nil
}
func TestTopicAttachmentsKeepSourceMessageAndOriginalTurnLimit(t *testing.T) {
	h := &topicHistoryFake{root: []larkopenapi.ChatMessage{topicFixtureMessage("om_root", "根帖")}}
	for i := 0; i < 7; i++ {
		m := topicFixtureMessage(fmt.Sprintf("om_image_%d", i), "")
		m.MsgType = "image"
		m.Body.Content = `{"image_key":"img_fixture"}`
		h.replies = append(h.replies, m)
	}
	w, _ := topicFixtureWorker(h)
	resources := &topicResourcesFake{}
	w.WithResourceLookup(resources)
	topic, groups, e := w.topicContext(context.Background(), topicFixtureTrigger())
	if e != nil || !topic.Complete {
		t.Fatal(e)
	}
	files, failed, issues := w.downloadTopicAttachments(context.Background(), groups, 0, map[string]bool{})
	if len(files) != maxAttachmentsPerMessage || failed != 2 || len(issues) == 0 || len(resources.ids) != maxAttachmentsPerMessage {
		t.Fatal("original per-turn attachment limit lost")
	}
	for i, id := range resources.ids {
		if id != fmt.Sprintf("om_image_%d", i) {
			t.Fatal("resource fetched under wrong source message", id)
		}
	}
}

func TestTopicUnmentionedMessagesDoNotInvokeAgent(t *testing.T) {
	h := &topicHistoryFake{}
	w, a := topicFixtureWorker(h)
	w.WithSilentObserver(func(context.Context, *channeltypes.NormalizedMessage) error { return nil })
	m := topicFixtureTrigger()
	m.MentionedBot = false
	if e := w.handleMessage(context.Background(), m); e != nil {
		t.Fatal(e)
	}
	w.jobs.Wait()
	if a.input.Prompt != "" || len(h.threads) > 0 {
		t.Fatal("wrong/no bot mention triggered agent")
	}
}
