package logic

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

func TestDailyOldTopicReplyKeepsBackgroundSeparate(t *testing.T) {
	start := time.Date(2026, 10, 12, 13, 30, 0, 0, abeeDailyZone)
	root := larkopenapi.ChatMessage{MessageID: "root", ChatID: "chat", ThreadID: "topic", CreateTime: millis(start.Add(-time.Hour).UnixMilli())}
	root.Body.Content = `{"text":"REQ-5206 新增字段待复核 https://example.com/req"}`
	reply := larkopenapi.ChatMessage{MessageID: "reply", ChatID: "chat", ThreadID: "topic", RootID: "root", CreateTime: millis(start.Add(time.Minute).UnixMilli())}
	reply.Body.Content = `{"text":"变更为check未通过，还需要再验收"}`
	f := &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "chat"}}, threadItems: map[string][]larkopenapi.ChatMessage{"topic": {root, reply}}}
	got, err := CollectAbeeDailyMessages(context.Background(), f, "chat", start, start.Add(5*time.Minute), []string{"topic"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Messages) != 1 || got.Messages[0].MessageID != "reply" {
		t.Fatalf("new messages=%+v", got.Messages)
	}
	if len(got.ContextMessages) != 1 || got.ContextMessages[0].MessageID != "root" {
		t.Fatalf("background=%+v", got.ContextMessages)
	}
	input := AbeeDailySummaryInput{Environment: "test", ChatID: "chat", LocalDate: "2026-10-12", WindowStart: start, WindowEnd: start.Add(5 * time.Minute), Messages: got.Messages, ContextMessages: got.ContextMessages}
	prompt, err := BuildAbeeDailySummaryPrompt(input)
	if err != nil || !strings.Contains(prompt, "REQ-5206") || !strings.Contains(prompt, "topic_context") {
		t.Fatalf("prompt=%s err=%v", prompt, err)
	}
}

func TestDailyDebugProcessorReadsPersistedOldTopics(t *testing.T) {
	start := time.Date(2026, 10, 12, 13, 30, 0, 0, abeeDailyZone)
	reply := larkopenapi.ChatMessage{MessageID: "reply", ChatID: "chat", ThreadID: "topic", CreateTime: millis(start.Add(time.Minute).UnixMilli())}
	reply.Body.Content = `{"text":"验收改为未通过"}`
	jobs := &dailyProcessorJobsFake{}
	threads := &dailyProcessorThreadsFake{abeeDailyThreadIndexFake: abeeDailyThreadIndexFake{ready: true, known: []string{"topic"}}}
	p := &abeeDailySummaryProcessor{environment: "test", appID: "app", jobs: jobs, threads: threads, history: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "chat"}}, threadItems: map[string][]larkopenapi.ChatMessage{"topic": {reply}}}}
	err := p.processOne(context.Background(), repo.AbeeDailySummaryJob{ID: "job", RunKind: "debug", Environment: "test", AppID: "app", ChatID: "chat", LocalDate: start, WindowStart: start, WindowEnd: start.Add(5 * time.Minute)})
	if err == nil || !strings.Contains(err.Error(), "session issuer") || jobs.noChangeReason == repo.AbeeDailyNoMessages {
		t.Fatalf("err=%v noChange=%s", err, jobs.noChangeReason)
	}
}

type dailyDetailHistoryFake struct {
	abeeDailyHistoryFake
	details     map[string][]larkopenapi.ChatMessage
	detailCalls []string
}

type dailyForwardChatNameFake struct {
	abeeDailyHistoryFake
	chat larkopenapi.ChatSummary
	err  error
}

func (f *dailyForwardChatNameFake) GetChat(_ context.Context, chatID string) (larkopenapi.ChatSummary, error) {
	if chatID != f.chat.ChatID {
		return larkopenapi.ChatSummary{}, fmt.Errorf("unexpected chat")
	}
	return f.chat, f.err
}

func TestDailyForwardSourceNameMetadataFallback(t *testing.T) {
	message := larkopenapi.ChatMessage{ChatID: "foreign", UpperMessageID: "forward"}
	f := &dailyForwardChatNameFake{chat: larkopenapi.ChatSummary{ChatID: "foreign", Name: "原话题群"}}
	if got := abeeDailyForwardSourceNames(context.Background(), f, "local", []larkopenapi.ChatMessage{message})["foreign"]; got != "原话题群" {
		t.Fatalf("source name=%q", got)
	}
	f.err = fmt.Errorf("no access")
	if got := abeeDailyForwardSourceNames(context.Background(), f, "local", []larkopenapi.ChatMessage{message})["foreign"]; got != "" {
		t.Fatalf("inaccessible source name=%q", got)
	}
}

func (f *dailyDetailHistoryFake) GetMessageContents(_ context.Context, id string) ([]larkopenapi.ChatMessage, error) {
	f.detailCalls = append(f.detailCalls, id)
	if m, ok := f.details[id]; ok {
		return m, nil
	}
	return nil, fmt.Errorf("access denied")
}

func TestDailyForwardReadsOnlyDestinationEnvelope(t *testing.T) {
	start := time.Date(2026, 10, 12, 14, 0, 0, 0, abeeDailyZone)
	parent := larkopenapi.ChatMessage{MessageID: "forward", ChatID: "local", MsgType: "merge_forward", CreateTime: millis(start.Add(time.Minute).UnixMilli())}
	child := larkopenapi.ChatMessage{MessageID: "child", ChatID: "foreign", UpperMessageID: "forward", MsgType: "text", CreateTime: millis(start.Add(-24 * time.Hour).UnixMilli())}
	child.Body.Content = `{"text":"旧数据需纠正 https://example.com/req"}`
	f := &dailyDetailHistoryFake{abeeDailyHistoryFake: abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "local"}, {ChatID: "foreign", Name: "研发沟通群"}}, chatItems: []larkopenapi.ChatMessage{parent}}, details: map[string][]larkopenapi.ChatMessage{"forward": {parent, child}}}
	got, err := CollectAbeeDailyMessages(context.Background(), f, "local", start, start.Add(5*time.Minute), nil)
	if err != nil || len(got.ContextMessages) != 1 || len(f.detailCalls) != 1 || f.detailCalls[0] != "forward" {
		t.Fatalf("result=%+v calls=%v err=%v", got, f.detailCalls, err)
	}
	names := abeeDailyForwardSourceNames(context.Background(), f, "local", got.ContextMessages)
	prompt, err := BuildAbeeDailySummaryPrompt(AbeeDailySummaryInput{Environment: "test", ChatID: "local", LocalDate: "2026-10-12", WindowStart: start, WindowEnd: start.Add(5 * time.Minute), Messages: got.Messages, ContextMessages: got.ContextMessages, ForwardSourceNames: names})
	if err != nil || !strings.Contains(prompt, "旧数据需纠正") || !strings.Contains(prompt, "upper_message_id") || !strings.Contains(prompt, `"source_chat_name":"研发沟通群"`) || !strings.Contains(prompt, `"from_other_chat":true`) || strings.Contains(prompt, `"source_chat_id"`) {
		t.Fatalf("prompt=%s err=%v", prompt, err)
	}
	f.chats = []larkopenapi.ChatSummary{{ChatID: "local"}}
	names = abeeDailyForwardSourceNames(context.Background(), f, "local", got.ContextMessages)
	prompt, err = BuildAbeeDailySummaryPrompt(AbeeDailySummaryInput{Environment: "test", ChatID: "local", LocalDate: "2026-10-12", WindowStart: start, WindowEnd: start.Add(5 * time.Minute), Messages: got.Messages, ContextMessages: got.ContextMessages, ForwardSourceNames: names})
	if err != nil || strings.Contains(prompt, `"source_chat_name"`) || !strings.Contains(prompt, `"from_other_chat":true`) {
		t.Fatalf("unknown source must remain unnamed: prompt=%s err=%v", prompt, err)
	}
	delete(f.details, "forward")
	got, err = CollectAbeeDailyMessages(context.Background(), f, "local", start, start.Add(5*time.Minute), nil)
	if err != nil || len(got.Messages) != 1 || len(got.Warnings) != 1 || len(got.ContextMessages) != 0 {
		t.Fatalf("unavailable forward should retain local evidence: %+v err=%v", got, err)
	}
}

func TestDailyForwardRejectsUnrelatedChildrenAndSupportsNested(t *testing.T) {
	parent := larkopenapi.ChatMessage{MessageID: "f", ChatID: "local", MsgType: "merge_forward"}
	nested := larkopenapi.ChatMessage{MessageID: "n", UpperMessageID: "f", MsgType: "merge_forward"}
	child := larkopenapi.ChatMessage{MessageID: "c", UpperMessageID: "n", MsgType: "text"}
	if got, err := abeeDailyForwardChildren(parent, []larkopenapi.ChatMessage{child, nested, parent}); err != nil || len(got) != 2 {
		t.Fatalf("nested=%+v err=%v", got, err)
	}
	child.UpperMessageID = "unrelated"
	if _, err := abeeDailyForwardChildren(parent, []larkopenapi.ChatMessage{parent, child}); err == nil {
		t.Fatal("unrelated foreign content accepted")
	}
}

func TestDailyFirstReplyToPreviouslyUnthreadedTopicUsesEventIndex(t *testing.T) {
	start := time.Date(2026, 10, 12, 14, 0, 0, 0, abeeDailyZone)
	reply := larkopenapi.ChatMessage{MessageID: "new-reply", ChatID: "local", ThreadID: "new-topic", CreateTime: millis(start.Add(time.Minute).UnixMilli())}
	f := &dailyDetailHistoryFake{abeeDailyHistoryFake: abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "local"}}}, details: map[string][]larkopenapi.ChatMessage{"new-reply": {reply}}}
	idx := &abeeDailyThreadIndexFake{ready: true, windowIDs: []string{"new-reply"}}
	got, err := CollectAbeeDailyJobMessages(context.Background(), f, idx, repo.AbeeDailySummaryJob{Environment: "test", AppID: "app", ChatID: "local", WindowStart: start, WindowEnd: start.Add(5 * time.Minute)})
	if err != nil || len(got.Messages) != 1 || got.Messages[0].MessageID != "new-reply" || len(idx.remembered) != 1 || idx.remembered[0] != "new-topic" {
		t.Fatalf("got=%+v indexed=%v err=%v", got, idx.remembered, err)
	}
}

func TestDailyOldTopicWithoutNewReplyRemainsEmpty(t *testing.T) {
	start := time.Date(2026, 10, 12, 0, 0, 0, 0, abeeDailyZone)
	old := larkopenapi.ChatMessage{MessageID: "old", ChatID: "chat", ThreadID: "topic", CreateTime: millis(start.Add(-time.Hour).UnixMilli())}
	f := &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "chat"}}, threadItems: map[string][]larkopenapi.ChatMessage{"topic": {old}}}
	got, err := CollectAbeeDailyMessages(context.Background(), f, "chat", start, start.Add(24*time.Hour), []string{"topic"})
	if err != nil || len(got.Messages) != 0 || len(got.ContextMessages) != 0 {
		t.Fatalf("empty window reused history: %+v %v", got, err)
	}
}

func TestDailyBackgroundLinksSurviveAndUnknownLinksDoNot(t *testing.T) {
	m := larkopenapi.ChatMessage{MessageID: "old"}
	m.Body.Content = `{"text":"https://example.com/req"}`
	got, err := parseAbeeDailyMarkdown(`{"decision":"publish","markdown":"[原需求](https://example.com/req)，[捏造](https://invalid.example/req)"}`, AbeeDailySummaryInput{ContextMessages: []larkopenapi.ChatMessage{m}}, nil)
	if err != nil || !strings.Contains(got.CardBody, "[原需求](https://example.com/req)") || strings.Contains(got.CardBody, "https://invalid.example") {
		t.Fatalf("body=%s err=%v", got.CardBody, err)
	}
}
