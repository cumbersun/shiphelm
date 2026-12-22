package logic

import (
	"context"
	"fmt"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"strings"
	"testing"
	"time"
)

func TestDailyRecentContextRetainsUnthreadedFinalDecision(t *testing.T) {
	start := time.Date(2026, 10, 29, 10, 0, 0, 0, abeeDailyZone)
	old := dailyRefMessage("old", "ou_a", `{"text":"对话方案001已经确认不与本次一起发布"}`)
	old.MsgType = "text"
	old.ChatID = "chat"
	old.CreateTime = millis(start.Add(-11 * time.Minute).UnixMilli())
	current := dailyRefMessage("new", "ou_b", `{"text":"刚才说的还有bug，是对话方案001"}`)
	current.ChatID = "chat"
	current.CreateTime = millis(start.Add(time.Minute).UnixMilli())
	reader := &abeeDailyHistoryFake{chatItems: []larkopenapi.ChatMessage{old}}
	job := repo.AbeeDailySummaryJob{ChatID: "chat", RunKind: "debug", WindowStart: start, WindowEnd: start.Add(10 * time.Minute)}
	collection := AbeeDailyCollection{Messages: []larkopenapi.ChatMessage{current}}
	if err := collectAbeeDailyRecentContext(context.Background(), reader, job, &collection); err != nil {
		t.Fatal(err)
	}
	if len(collection.RecentContextMessages) != 1 {
		t.Fatalf("lost prior unthreaded decision: %+v", collection)
	}
	input := AbeeDailySummaryInput{Environment: "test", ChatID: "chat", LocalDate: "2026-10-29", WindowStart: start, WindowEnd: job.WindowEnd, Messages: collection.Messages, RecentContextMessages: collection.RecentContextMessages}
	prompt, err := BuildAbeeDailySummaryPrompt(input)
	if err != nil || !strings.Contains(prompt, "已经确认不与本次一起发布") || !strings.Contains(prompt, "recent_context") {
		t.Fatalf("missing context: %v %s", err, prompt)
	}
	f := dailyFact("release", "plan", "不与本次一起发布")
	f.SourceMessageIDs = []string{"old"}
	f.SyncedMessageID = "old"
	if _, err := renderAbeeDailyFacts([]abeeDailyFact{f}, input); err == nil {
		t.Fatal("old context became a new published fact")
	}
	units, _, texts := abeeDailyAuditIndex(input, []abeeDailyFact{}, abeeDailyEditorSourceIDs(input))
	if len(units) != 1 || len(texts["new"]) != 2 || !strings.Contains(texts["new"][1], "不与本次一起发布") {
		t.Fatalf("review lost prior decision: %+v %+v", units, texts)
	}
	input.RecentContextMessages[0].ChatID = "foreign"
	if _, err := BuildAbeeDailySummaryPrompt(input); err == nil {
		t.Fatal("foreign context accepted")
	}
}

func TestDailyRecentContextDoesNotRepublishQuietWindowsOrPostWindowEdits(t *testing.T) {
	start := time.Date(2026, 10, 29, 10, 0, 0, 0, abeeDailyZone)
	job := repo.AbeeDailySummaryJob{ChatID: "chat", RunKind: "debug", WindowStart: start, WindowEnd: start.Add(10 * time.Minute)}
	c := AbeeDailyCollection{}
	if err := collectAbeeDailyRecentContext(context.Background(), &abeeDailyHistoryFake{}, job, &c); err != nil {
		t.Fatal(err)
	}
	old := dailyRefMessage("old", "ou_a", `{"text":"old"}`)
	old.MsgType = "text"
	old.ChatID = "chat"
	old.CreateTime = millis(start.Add(-time.Minute).UnixMilli())
	old.UpdateTime = millis(job.WindowEnd.Add(time.Minute).UnixMilli())
	c.Messages = []larkopenapi.ChatMessage{{MessageID: "current"}}
	if err := collectAbeeDailyRecentContext(context.Background(), &abeeDailyHistoryFake{chatItems: []larkopenapi.ChatMessage{old}}, job, &c); err != nil || len(c.RecentContextMessages) != 0 {
		t.Fatalf("later edit accepted: %+v %v", c, err)
	}
}

// Lark's chat list omits thread replies. A root had no thread_id at its first
// collection; the first reply arrives in a later window with no webhook index.
func TestDailyRecentRootDiscoversFirstReplyWithoutWebhookIndex(t *testing.T) {
	start := time.Date(2026, 10, 29, 10, 40, 0, 0, abeeDailyZone)
	root := dailyRefMessage("root", "ou_pmo", `{"text":"旧排期11.25提测"}`)
	root.ChatID = "chat"
	root.MsgType = "post"
	root.ThreadID = "new-thread"
	root.CreateTime = millis(start.Add(-11 * time.Minute).UnixMilli())
	reply := dailyRefMessage("reply", "ou_pmo", `{"text":"排期更新：11.18提测，12.2测试完成"}`)
	reply.ChatID = "chat"
	reply.MsgType = "post"
	reply.ThreadID = "new-thread"
	reply.RootID = "root"
	reply.CreateTime = millis(start.Add(4 * time.Minute).UnixMilli())
	reader := &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "chat"}}, chatWindowItems: func(from, to time.Time) []larkopenapi.ChatMessage {
		if !start.Add(-11*time.Minute).Before(from) && start.Add(-11*time.Minute).Before(to) {
			return []larkopenapi.ChatMessage{root}
		}
		return nil
	}, threadItems: map[string][]larkopenapi.ChatMessage{"new-thread": {root, reply}}}
	index := &abeeDailyThreadIndexFake{ready: true}
	got, err := CollectAbeeDailyJobMessages(context.Background(), reader, index, repo.AbeeDailySummaryJob{Environment: "test", AppID: "app", ChatID: "chat", RunKind: "debug", WindowStart: start, WindowEnd: start.Add(10 * time.Minute)})
	if err != nil || len(got.Messages) != 1 || got.Messages[0].MessageID != "reply" || len(index.remembered) != 1 || index.remembered[0] != "new-thread" {
		t.Fatalf("first reply missed: %+v indexed=%v err=%v", got, index.remembered, err)
	}

	joined := start.Add(-time.Hour)
	ordinary := &ordinaryCollectionIndexFake{qualified: true}
	got, err = CollectAbeeOrdinaryDailyJobMessages(context.Background(), reader, ordinary, repo.AbeeDailySummaryJob{Environment: "test", AppID: "app", ChatID: "chat", GroupScope: "unbound", RunKind: "debug", DebugRunID: "test-window", MembershipGeneration: 1, MembershipJoinedAt: &joined, WindowStart: start, WindowEnd: start.Add(10 * time.Minute)}, 5*time.Minute)
	if err != nil || len(got.Messages) != 1 || got.Messages[0].MessageID != "reply" || len(ordinary.newIDs) != 1 || ordinary.newIDs[0] != "new-thread" {
		t.Fatalf("ordinary first reply missed: %+v index=%v err=%v", got, ordinary.newIDs, err)
	}
}

func TestDailyRecentContextSecondPrecisionEdgesStayInTheirOwnWindow(t *testing.T) {
	start := time.Date(2026, 11, 2, 11, 30, 0, 0, abeeDailyZone)
	joined := start.Add(-20*time.Minute + 569*time.Millisecond)
	message := func(id string, at time.Time) larkopenapi.ChatMessage {
		m := dailyRefMessage(id, "ou_a", `{"text":"source"}`)
		m.ChatID, m.MsgType, m.CreateTime = "chat", "text", millis(at.UnixMilli())
		return m
	}
	edge := message("edge", start.Add(755*time.Millisecond))
	edge.ThreadID = "future-thread"
	old := message("old", start.Add(-time.Minute))
	left := message("pre-join", joined.Truncate(time.Second))
	job := repo.AbeeDailySummaryJob{ChatID: "chat", RunKind: "debug", MembershipJoinedAt: &joined, WindowStart: start, WindowEnd: start.Add(10 * time.Minute)}
	c := AbeeDailyCollection{Messages: []larkopenapi.ChatMessage{edge}}
	reader := &abeeDailyHistoryFake{chatItems: []larkopenapi.ChatMessage{left, old, edge}}
	if err := collectAbeeDailyRecentContext(context.Background(), reader, job, &c); err != nil {
		t.Fatalf("second-level API edges blocked recent collection: %v", err)
	}
	if len(c.RecentContextMessages) != 1 || c.RecentContextMessages[0].MessageID != "old" || len(c.ThreadIDs) != 0 || len(c.Messages) != 1 || c.Messages[0].MessageID != "edge" {
		t.Fatalf("edge leaked into context/topic discovery or current source lost: %+v", c)
	}
	input := AbeeDailySummaryInput{ChatID: job.ChatID, WindowStart: start, WindowEnd: job.WindowEnd, RecentContextMessages: c.RecentContextMessages}
	if _, err := abeeDailyRecentPromptEvidence(input); err != nil {
		t.Fatalf("bounded recent context no longer satisfies prompt contract: %v", err)
	}
	for _, ordinary := range []bool{false, true} {
		t.Run(fmt.Sprintf("collection ordinary=%t", ordinary), func(t *testing.T) {
			reader := &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "chat"}}, chatWindowItems: func(from, to time.Time) []larkopenapi.ChatMessage {
				if to.Equal(start) {
					return []larkopenapi.ChatMessage{left, old, edge}
				}
				return []larkopenapi.ChatMessage{edge}
			}}
			j := job
			j.Environment, j.AppID = "test", "app"
			var got AbeeDailyCollection
			var err error
			if ordinary {
				j.GroupScope, j.DebugRunID, j.MembershipGeneration = "unbound", "test-window", 1
				got, err = CollectAbeeOrdinaryDailyJobMessages(context.Background(), reader, &ordinaryCollectionIndexFake{qualified: true}, j, 5*time.Minute)
			} else {
				got, err = CollectAbeeDailyJobMessages(context.Background(), reader, &abeeDailyThreadIndexFake{ready: true}, j)
			}
			if err != nil || len(got.Messages) != 1 || got.Messages[0].MessageID != "edge" || len(got.RecentContextMessages) != 1 || got.RecentContextMessages[0].MessageID != "old" {
				t.Fatalf("final collection mixed current source with rounded background: %+v %v", got, err)
			}
		})
	}
	for _, tc := range []struct {
		name string
		edit func(*larkopenapi.ChatMessage)
	}{
		{"foreign chat", func(m *larkopenapi.ChatMessage) { m.ChatID = "foreign" }},
		{"empty chat", func(m *larkopenapi.ChatMessage) { m.ChatID = "" }},
		{"empty identity", func(m *larkopenapi.ChatMessage) { m.MessageID = "" }},
		{"invalid time", func(m *larkopenapi.ChatMessage) { m.CreateTime = "invalid" }},
		{"far future", func(m *larkopenapi.ChatMessage) { m.CreateTime = millis(start.Add(time.Second).UnixMilli()) }},
		{"before rounded start", func(m *larkopenapi.ChatMessage) {
			m.CreateTime = millis(joined.Truncate(time.Second).Add(-time.Millisecond).UnixMilli())
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := edge
			tc.edit(&bad)
			if err := collectAbeeDailyRecentContext(context.Background(), &abeeDailyHistoryFake{chatItems: []larkopenapi.ChatMessage{bad}}, job, &AbeeDailyCollection{}); err == nil {
				t.Fatal("invalid recent source was treated as a harmless API edge")
			}
		})
	}
}
