package logic

import (
	"context"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"github.com/google/uuid"
)

// 单条输入不合格时只剔除这一条，日报照常生成；不能因为一条消息让整份日报失败。
func TestSanitizeAbeeDailyInputDropsBadItemsAndKeepsTheReport(t *testing.T) {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, abeeDailyZone)
	end := start.Add(24 * time.Hour)
	msg := func(id, chat, thread, root string, at time.Time) larkopenapi.ChatMessage {
		m := larkopenapi.ChatMessage{MessageID: id, ChatID: chat, ThreadID: thread, RootID: root, CreateTime: millis(at.UnixMilli()), MsgType: "text"}
		m.Sender.ID, m.Sender.SenderType = "ou_1", "user"
		m.Body.Content = `{"text":"` + id + ` 内容"}`
		return m
	}
	good := msg("om_good", "oc_1", "topic", "root_old", start.Add(11*time.Hour))
	foreign := msg("om_foreign", "oc_other", "", "", start.Add(12*time.Hour))
	outside := msg("om_outside", "oc_1", "", "", start.Add(-time.Hour))
	badTime := msg("om_bad_time", "oc_1", "", "", start)
	badTime.CreateTime = "not-a-time"
	// 当天早上进群前发起的话题原帖（旧逻辑把它当成「背景」又按零点校验，整份日报被拒）。
	sameDayRoot := msg("root_same_day", "oc_1", "topic2", "", start.Add(9*time.Hour))
	sameDayReply := msg("om_reply", "oc_1", "topic2", "root_same_day", start.Add(11*time.Hour))
	oldRoot := msg("root_old", "oc_1", "topic", "", start.Add(-48*time.Hour))
	unrelated := msg("root_unrelated", "oc_1", "topic_x", "", start.Add(-48*time.Hour))
	input := AbeeDailySummaryInput{
		Environment: "prod", ChatID: "oc_1", LocalDate: "2026-12-01", WindowStart: start, WindowEnd: end, GroupScope: "unbound",
		Messages:         []larkopenapi.ChatMessage{good, foreign, outside, badTime, sameDayReply},
		ContextMessages:  []larkopenapi.ChatMessage{oldRoot, sameDayRoot, unrelated},
		GroupRequirement: &AbeeDailyGroupRequirement{ID: "req", Title: "不应出现在非需求群"},
		VerifiedReferences: []AbeeDailyReference{
			{SourceMessageID: "om_good", Reference: "REQ-1"},
			{SourceMessageID: "om_foreign", Reference: "REQ-2"},
		},
		CodriveChecks: []AbeeDailyCodriveCheck{
			{SourceMessageID: "om_good", Reference: "REQ-1", Status: "not_found"},
			{SourceMessageID: "om_missing", Reference: "REQ-3", Status: "not_found"},
		},
	}
	if _, err := BuildAbeeDailySummaryPrompt(input); err == nil {
		t.Fatal("precondition: unsanitized input should still trip the strict guard")
	}
	clean, dropped := sanitizeAbeeDailySummaryInput(input)
	prompt, err := BuildAbeeDailySummaryPrompt(clean)
	if err != nil {
		t.Fatalf("sanitized input must build a prompt, got %v (dropped=%v)", err, dropped)
	}
	for _, want := range []string{"om_good", "om_reply", "root_old"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("valid evidence %q was dropped: %s", want, prompt)
		}
	}
	for _, gone := range []string{"om_foreign", "om_outside", "om_bad_time", "root_unrelated", "不应出现在非需求群", "REQ-2", "REQ-3"} {
		if strings.Contains(prompt, gone) {
			t.Fatalf("invalid item %q leaked into prompt", gone)
		}
	}
	// 当天的话题原帖本身就在窗口内，应作为当天消息保留，而不是被丢掉。
	if !strings.Contains(prompt, "root_same_day") {
		t.Fatalf("same-day topic root must stay as day evidence: %s", prompt)
	}
	if len(dropped) == 0 {
		t.Fatal("dropped items must be reported for logging")
	}
	if len(input.Messages) != 5 || len(input.ContextMessages) != 3 {
		t.Fatal("sanitizer must not mutate the caller's slices")
	}
}

// 复现 2026-12-02 生产两个新群连续 4 次失败：10:26 入群，当天 09:00 发起的话题在入群后被回复，
// 原帖被当成背景按零点校验，整份日报报错「invalid topic background」。现在要照常出稿。
func TestAbeeOrdinaryWorkerSameDayTopicRootBeforeJoinDoesNotFailReport(t *testing.T) {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, abeeDailyZone)
	joined := start.Add(10*time.Hour + 26*time.Minute)
	j := repo.AbeeDailySummaryJob{ID: uuid.NewString(), Environment: "test", AppID: "app", ChatID: "oc_new", GroupScope: "unbound", RunKind: "daily", LocalDate: start, WindowStart: start, WindowEnd: start.AddDate(0, 0, 1), MembershipGeneration: 1, MembershipJoinedAt: &joined, AttemptCount: 1}
	root := larkopenapi.ChatMessage{MessageID: "om_root", ChatID: j.ChatID, ThreadID: "topic", CreateTime: millis(start.Add(9 * time.Hour).UnixMilli()), MsgType: "text"}
	root.Sender.ID, root.Sender.SenderType = "ou_author", "user"
	root.Body.Content = `{"text":"对账说明改为周五发布。"}`
	reply := larkopenapi.ChatMessage{MessageID: "om_reply", ChatID: j.ChatID, ThreadID: "topic", RootID: "om_root", CreateTime: millis(start.Add(11 * time.Hour).UnixMilli()), MsgType: "text"}
	reply.Sender.ID, reply.Sender.SenderType = "ou_author", "user"
	reply.Body.Content = `{"text":"今天先核验来源。"}`
	store := &ordinaryDailyProcessorStoreFake{ordinaryCollectionIndexFake: ordinaryCollectionIndexFake{qualified: true}, publication: true}
	asker := &ordinaryDailyAskerFake{reply: `{"decision":"publish","markdown":"**发布调整**：对账说明改为周五发布，今天先核验来源。"}`, snapshot: []map[string]any{{"type": "ai", "content": "done"}}}
	delivery := &dailyTwoPhaseDeliveryFake{}
	history := &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: j.ChatID}}, chatItems: []larkopenapi.ChatMessage{reply}, threadItems: map[string][]larkopenapi.ChatMessage{"topic": {root, reply}}}
	p := &abeeDailySummaryProcessor{environment: "test", appID: "app", jobs: store, ordinary: store, ordinaryMaxAge: 5 * time.Minute, ordinaryAskerForJob: func(repo.AbeeDailySummaryJob) (abeeDailySummaryAsker, error) { return asker, nil }, history: history, deliveries: delivery, deliveryClock: "08:30", todoStatus: &abeeDailyTodoStatusSupport{}}
	if err := p.processOne(context.Background(), j); err != nil {
		t.Fatalf("same-day topic root before join failed the whole report: %v", err)
	}
	if asker.calls == 0 || !strings.Contains(string(delivery.draft.BaseCard), "周五发布") {
		t.Fatal("report was not drafted")
	}
	if !strings.Contains(asker.input.Prompt, "om_root") {
		t.Fatal("same-day topic root must reach the model as day evidence")
	}
}
