package logic

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

func TestExcludeAbeeDailySelfMessages(t *testing.T) {
	daily := larkopenapi.ChatMessage{MessageID: "om_daily", MsgType: "interactive"}
	daily.Sender.ID, daily.Sender.SenderType = "cli_abee", "app"
	daily.Body.Content = `{"title":"讨论总结 · 10-11 13:10–10-11 13:15","elements":[]}`
	botReply := larkopenapi.ChatMessage{MessageID: "om_reply", MsgType: "interactive"}
	botReply.Sender.ID, botReply.Sender.SenderType = "cli_abee", "app"
	botReply.Body.Content = `{"elements":[{"tag":"div"}]}`
	otherApp := larkopenapi.ChatMessage{MessageID: "om_other_app"}
	otherApp.Sender.ID, otherApp.Sender.SenderType = "cli_other", "app"
	user := larkopenapi.ChatMessage{MessageID: "om_user"}
	user.Sender.ID, user.Sender.SenderType = "ou_user", "user"
	got := ExcludeAbeeDailySelfMessages([]larkopenapi.ChatMessage{daily, botReply, otherApp, user}, "cli_abee")
	if len(got) != 3 || got[0].MessageID != "om_reply" || got[1].MessageID != "om_other_app" || got[2].MessageID != "om_user" {
		t.Fatalf("unexpected messages after excluding only Abee's daily card: %+v", got)
	}
}

func TestExcludeAbeeDailySelfMessagesRecognizesSentAndOldCardTitles(t *testing.T) {
	for _, content := range []string{
		`{"header":{"title":{"content":"讨论总结 · 10-11 13:10–10-11 13:15"}},"elements":[]}`,
		`{"title":"昨日讨论总结 · 10-09","elements":[]}`,
	} {
		card := larkopenapi.ChatMessage{MessageID: "om_daily", MsgType: "interactive"}
		card.Sender.ID, card.Sender.SenderType = "cli_abee", "app"
		card.Body.Content = content
		if got := ExcludeAbeeDailySelfMessages([]larkopenapi.ChatMessage{card}, "cli_abee"); len(got) != 0 {
			t.Fatalf("daily card remained in source messages: %+v", got)
		}
	}
}

type abeeDailyThreadIndexFake struct {
	known      []string
	windowIDs  []string
	recalled   []string
	remembered []string
	writeErr   error
	ready      bool
	marked     bool
	cursor     time.Time
}

func (f *abeeDailyThreadIndexFake) BackfillCursor(context.Context, string, string, string) (time.Time, error) {
	return f.cursor, nil
}

func (f *abeeDailyThreadIndexFake) KnownThreadIDs(context.Context, string, string, string) ([]string, error) {
	return f.known, nil
}

func (f *abeeDailyThreadIndexFake) RecalledMessageIDs(context.Context, string, string, string, time.Time, time.Time) ([]string, error) {
	return f.recalled, nil
}

func (f *abeeDailyThreadIndexFake) Remember(_ context.Context, _, _, _ string, ids []string) error {
	f.remembered = append([]string(nil), ids...)
	return f.writeErr
}

func (f *abeeDailyThreadIndexFake) CoverageReady(context.Context, string, string, string, time.Time) (bool, error) {
	return f.ready, nil
}

func (f *abeeDailyThreadIndexFake) MarkCovered(_ context.Context, _, _, _ string, _, end time.Time) error {
	f.marked = true
	f.cursor = end
	return nil
}

type abeeDailyHistoryFake struct {
	chats           []larkopenapi.ChatSummary
	chatItems       []larkopenapi.ChatMessage
	threadItems     map[string][]larkopenapi.ChatMessage
	threadError     error
	chatReads       int
	chatWindowItems func(time.Time, time.Time) []larkopenapi.ChatMessage
}

func (f *abeeDailyHistoryFake) ListChats(context.Context) ([]larkopenapi.ChatSummary, error) {
	return f.chats, nil
}

func (f *abeeDailyHistoryFake) ListChatMessages(_ context.Context, _ string, start, end time.Time) ([]larkopenapi.ChatMessage, error) {
	f.chatReads++
	if f.chatWindowItems != nil {
		return f.chatWindowItems(start, end), nil
	}
	return f.chatItems, nil
}

func (f *abeeDailyHistoryFake) ListThreadMessages(_ context.Context, threadID string) ([]larkopenapi.ChatMessage, error) {
	if f.threadError != nil {
		return nil, f.threadError
	}
	return f.threadItems[threadID], nil
}

func TestCollectAbeeDailyMessagesRequiresCurrentMembership(t *testing.T) {
	f := &abeeDailyHistoryFake{}
	start := time.Date(2026, 9, 29, 0, 0, 0, 0, abeeDailyZone)
	got, err := CollectAbeeDailyMessages(context.Background(), f, "oc_target", start, start.Add(24*time.Hour), nil)
	if !errors.Is(err, ErrAbeeNotInChat) || len(got.Messages) != 0 || f.chatReads != 0 {
		t.Fatalf("collection=%+v err=%v chatReads=%d", got, err, f.chatReads)
	}
}

func TestCollectAbeeDailyMessagesIncludesKnownOldThreadUpdates(t *testing.T) {
	start := time.Date(2026, 9, 29, 0, 0, 0, 0, abeeDailyZone)
	inDay := start.Add(time.Hour).UnixMilli()
	old := start.Add(-24 * time.Hour).UnixMilli()
	f := &abeeDailyHistoryFake{
		chats: []larkopenapi.ChatSummary{{ChatID: "oc_target"}},
		chatItems: []larkopenapi.ChatMessage{
			{MessageID: "om_root", ThreadID: "omt_new", CreateTime: millis(inDay)},
		},
		threadItems: map[string][]larkopenapi.ChatMessage{
			"omt_new": {{MessageID: "om_root", CreateTime: millis(inDay)}},
			"omt_old": {{MessageID: "om_old_reply", CreateTime: millis(old), UpdateTime: millis(inDay), Updated: true}},
		},
	}
	got, err := CollectAbeeDailyMessages(context.Background(), f, "oc_target", start, start.Add(24*time.Hour), []string{"omt_old"})
	if err != nil || len(got.Messages) != 2 || len(got.ThreadIDs) != 2 {
		t.Fatalf("collection=%+v err=%v", got, err)
	}
}

func TestCollectAbeeDailyMessagesRejectsFutureEditOfDayMessage(t *testing.T) {
	start := time.Date(2026, 9, 29, 0, 0, 0, 0, abeeDailyZone)
	f := &abeeDailyHistoryFake{
		chats: []larkopenapi.ChatSummary{{ChatID: "oc_target"}},
		chatItems: []larkopenapi.ChatMessage{{
			MessageID: "om_changed_later", ChatID: "oc_target",
			CreateTime: millis(start.Add(time.Hour).UnixMilli()),
			UpdateTime: millis(start.Add(25 * time.Hour).UnixMilli()),
			Updated:    true,
		}},
	}
	got, err := CollectAbeeDailyMessages(context.Background(), f, "oc_target", start, start.Add(24*time.Hour), nil)
	if err == nil || len(got.Messages) != 0 {
		t.Fatalf("post-window current content cannot stand for day snapshot: %+v, %v", got, err)
	}
}

func TestCollectAbeeDailyMessagesIsolatesPostWindowEdit(t *testing.T) {
	start := time.Date(2026, 10, 28, 14, 0, 0, 0, abeeDailyZone)
	changed := larkopenapi.ChatMessage{MessageID: "om_changed_later", ChatID: "oc_target", ThreadID: "omt_changed",
		CreateTime: millis(start.Add(time.Minute).UnixMilli()),
		UpdateTime: millis(start.Add(6 * time.Minute).UnixMilli()), Updated: true}
	unchanged := larkopenapi.ChatMessage{MessageID: "om_other_discussion", ChatID: "oc_target",
		CreateTime: millis(start.Add(2 * time.Minute).UnixMilli())}
	f := &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_target"}},
		chatItems: []larkopenapi.ChatMessage{changed, unchanged}}
	got, err := collectAbeeDailyMessagesWithEditIsolation(context.Background(), f, "oc_target", start, start.Add(5*time.Minute), nil)
	if err != nil || len(got.Messages) != 1 || got.Messages[0].MessageID != unchanged.MessageID || len(got.Warnings) != 1 || len(got.ContextMessages) != 0 {
		t.Fatalf("other discussion must survive without inventing the edited message's old content: %+v err=%v", got, err)
	}
	f.chatItems = nil
	f.threadItems = map[string][]larkopenapi.ChatMessage{"omt_changed": {changed}}
	got, err = collectAbeeDailyMessagesWithEditIsolation(context.Background(), f, "oc_target", start.Add(5*time.Minute), start.Add(10*time.Minute), []string{"omt_changed"})
	if err != nil || len(got.Messages) != 1 || got.Messages[0].MessageID != changed.MessageID || len(got.Warnings) != 0 {
		t.Fatalf("update-window must collect the current edited version: %+v err=%v", got, err)
	}
}

func TestCollectAbeeDailyMessagesDiscardsPartialThreadRead(t *testing.T) {
	start := time.Date(2026, 9, 29, 0, 0, 0, 0, abeeDailyZone)
	f := &abeeDailyHistoryFake{
		chats:       []larkopenapi.ChatSummary{{ChatID: "oc_target"}},
		chatItems:   []larkopenapi.ChatMessage{{MessageID: "om_1", CreateTime: millis(start.Add(time.Minute).UnixMilli())}},
		threadError: errors.New("next page failed"),
	}
	got, err := CollectAbeeDailyMessages(context.Background(), f, "oc_target", start, start.Add(24*time.Hour), []string{"omt_old"})
	if err == nil || len(got.Messages) != 0 {
		t.Fatalf("partial collection must be discarded: %+v, %v", got, err)
	}
}

func TestCollectAbeeDailyJobMessagesPersistsNewThreadIndex(t *testing.T) {
	start := time.Date(2026, 9, 29, 0, 0, 0, 0, abeeDailyZone)
	job := repo.AbeeDailySummaryJob{Environment: "test", AppID: "app-1", ChatID: "oc_target", WindowStart: start, WindowEnd: start.Add(24 * time.Hour)}
	f := &abeeDailyHistoryFake{
		chats:       []larkopenapi.ChatSummary{{ChatID: "oc_target"}},
		chatItems:   []larkopenapi.ChatMessage{{MessageID: "om_1", ThreadID: "omt_new", CreateTime: millis(start.Add(time.Hour).UnixMilli())}},
		threadItems: map[string][]larkopenapi.ChatMessage{"omt_old": {}, "omt_new": {}},
	}
	index := &abeeDailyThreadIndexFake{known: []string{"omt_old"}, recalled: []string{"om_recalled"}, ready: true}
	got, err := CollectAbeeDailyJobMessages(context.Background(), f, index, job)
	if err != nil || len(got.Messages) != 1 || len(got.RecalledMessageIDs) != 1 || got.RecalledMessageIDs[0] != "om_recalled" || len(index.remembered) != 2 || index.remembered[0] != "omt_new" || index.remembered[1] != "omt_old" || !index.marked {
		t.Fatalf("collection=%+v remembered=%v err=%v", got, index.remembered, err)
	}
	index.ready = false
	index.marked = false
	got, err = CollectAbeeDailyJobMessages(context.Background(), f, index, job)
	if !errors.Is(err, ErrAbeeThreadCoverageUnknown) || len(got.Messages) != 0 || index.marked {
		t.Fatalf("unknown old-thread coverage must fail closed: %+v err=%v", got, err)
	}
	index.ready = true
	index.writeErr = errors.New("database unavailable")
	got, err = CollectAbeeDailyJobMessages(context.Background(), f, index, job)
	if err == nil || len(got.Messages) != 0 {
		t.Fatalf("failed index save must discard collection: %+v err=%v", got, err)
	}
}

func TestBackfillAbeeDailyThreadsResumesAfterBudget(t *testing.T) {
	start := time.Date(2026, 9, 27, 0, 0, 0, 0, abeeDailyZone)
	job := repo.AbeeDailySummaryJob{Environment: "test", AppID: "app-1", ChatID: "oc_target", WindowStart: start.Add(48 * time.Hour)}
	f := &abeeDailyHistoryFake{
		chats: []larkopenapi.ChatSummary{{ChatID: "oc_target"}},
		chatWindowItems: func(windowStart, _ time.Time) []larkopenapi.ChatMessage {
			return []larkopenapi.ChatMessage{{MessageID: "om_1", ThreadID: "omt_1", CreateTime: millis(windowStart.Add(time.Minute).UnixMilli())}}
		},
	}
	index := &abeeDailyThreadIndexFake{cursor: start}
	complete, err := BackfillAbeeDailyThreads(context.Background(), f, index, job, 1)
	if complete || !errors.Is(err, ErrAbeeBackfillBudgetExceeded) || !index.cursor.Equal(start.Add(24*time.Hour)) || f.chatReads != 1 {
		t.Fatalf("first backfill complete=%v cursor=%v reads=%d err=%v", complete, index.cursor, f.chatReads, err)
	}
	complete, err = BackfillAbeeDailyThreads(context.Background(), f, index, job, 1)
	if !complete || err != nil || !index.cursor.Equal(job.WindowStart) || f.chatReads != 2 {
		t.Fatalf("resumed backfill complete=%v cursor=%v reads=%d err=%v", complete, index.cursor, f.chatReads, err)
	}
}

func TestBackfillAbeeDailyThreadsIncludesFirstDayBeforeAutoBinding(t *testing.T) {
	day := time.Date(2026, 10, 12, 0, 0, 0, 0, abeeDailyZone)
	job := repo.AbeeDailySummaryJob{Environment: "test", AppID: "app-1", ChatID: "oc_target", WindowStart: day.Add(16*time.Hour + 40*time.Minute)}
	f := &abeeDailyHistoryFake{
		chats: []larkopenapi.ChatSummary{{ChatID: "oc_target"}},
		chatWindowItems: func(start, end time.Time) []larkopenapi.ChatMessage {
			if !start.Equal(day) || !end.Equal(job.WindowStart) {
				t.Fatalf("first-day history window=[%v,%v), want [%v,%v)", start, end, day, job.WindowStart)
			}
			return []larkopenapi.ChatMessage{{MessageID: "om_prejoin", ThreadID: "omt_prejoin", CreateTime: millis(day.Add(9 * time.Hour).UnixMilli())}}
		},
	}
	index := &abeeDailyThreadIndexFake{cursor: day}
	complete, err := BackfillAbeeDailyThreads(context.Background(), f, index, job, 1)
	if err != nil || !complete || f.chatReads != 1 || !index.cursor.Equal(job.WindowStart) || len(index.remembered) != 1 || index.remembered[0] != "omt_prejoin" {
		t.Fatalf("first-day backfill complete=%v cursor=%v remembered=%v reads=%d err=%v", complete, index.cursor, index.remembered, f.chatReads, err)
	}
}

func TestBackfillAbeeDailyThreadsRejectsEarlierDay(t *testing.T) {
	day := time.Date(2026, 10, 12, 0, 0, 0, 0, abeeDailyZone)
	job := repo.AbeeDailySummaryJob{Environment: "test", AppID: "app-1", ChatID: "oc_target", WindowStart: day.Add(-time.Minute)}
	f := &abeeDailyHistoryFake{}
	index := &abeeDailyThreadIndexFake{cursor: day}
	complete, err := BackfillAbeeDailyThreads(context.Background(), f, index, job, 1)
	if complete || !errors.Is(err, ErrAbeeBackfillBeforeEligibleDay) || f.chatReads != 0 || index.marked {
		t.Fatalf("pre-eligible backfill complete=%v reads=%d marked=%v err=%v", complete, f.chatReads, index.marked, err)
	}
}

func millis(value int64) string { return strconv.FormatInt(value, 10) }

func (f *abeeDailyThreadIndexFake) WindowMessageIDs(context.Context, string, string, string, time.Time, time.Time) ([]string, error) {
	return f.windowIDs, nil
}

func (f *abeeDailyHistoryFake) GetMessageContents(_ context.Context, id string) ([]larkopenapi.ChatMessage, error) {
	var out []larkopenapi.ChatMessage
	seen := map[string]bool{}
	all := append([]larkopenapi.ChatMessage(nil), f.chatItems...)
	for _, rows := range f.threadItems {
		all = append(all, rows...)
	}
	for _, m := range all {
		if m.MessageID == id && !seen[id] {
			out = append(out, m)
			seen[id] = true
		}
	}
	return out, nil
}

func TestCollectAbeeDailyMessagesKeepsNewerCopyOfOneMessage(t *testing.T) {
	start := time.Date(2026, 12, 2, 0, 0, 0, 0, abeeDailyZone)
	at := func(h int) string { return millis(start.Add(time.Duration(h) * time.Hour).UnixMilli()) }
	body := func(text string) larkopenapi.ChatMessage {
		m := larkopenapi.ChatMessage{MessageID: "om_one", ChatID: "oc_target", ThreadID: "omt_one", CreateTime: at(1), UpdateTime: at(2)}
		m.Body.Content = text
		return m
	}
	for name, tc := range map[string]struct {
		change  func(*larkopenapi.ChatMessage)
		want    string
		deleted bool
		field   string
	}{
		"later edit wins":         {change: func(m *larkopenapi.ChatMessage) { m.UpdateTime = at(3) }, want: "thread"},
		"older copy is ignored":   {change: func(m *larkopenapi.ChatMessage) { m.UpdateTime = at(1) }, want: "chat"},
		"same time keeps first":   {change: func(*larkopenapi.ChatMessage) {}, want: "chat"},
		"recall wins":             {change: func(m *larkopenapi.ChatMessage) { m.Deleted = true }, want: "thread", deleted: true},
		"other sender fails":      {change: func(m *larkopenapi.ChatMessage) { m.Sender.ID = "ou_other" }, field: "sender_id"},
		"other thread fails":      {change: func(m *larkopenapi.ChatMessage) { m.ThreadID = "omt_other" }, field: "thread_id"},
		"other create time fails": {change: func(m *larkopenapi.ChatMessage) { m.CreateTime = at(2) }, field: "create_time"},
	} {
		t.Run(name, func(t *testing.T) {
			first, second := body("chat"), body("thread")
			first.Sender.ID, second.Sender.ID = "ou_one", "ou_one"
			tc.change(&second)
			f := &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_target"}}, chatItems: []larkopenapi.ChatMessage{first},
				threadItems: map[string][]larkopenapi.ChatMessage{"omt_one": {second}}}
			got, err := collectAbeeDailyMessagesWithEditIsolation(context.Background(), f, "oc_target", start, start.Add(24*time.Hour), nil)
			if tc.field != "" {
				if err == nil || !strings.Contains(err.Error(), tc.field) || strings.Contains(err.Error(), "ou_other") {
					t.Fatalf("identity conflict must name its field only: %v", err)
				}
			} else if err != nil || len(got.Messages) != 1 || got.Messages[0].Body.Content != tc.want || got.Messages[0].Deleted != tc.deleted {
				t.Fatalf("got=%+v err=%v", got.Messages, err)
			}
			if _, err := CollectAbeeDailyMessages(context.Background(), f, "oc_target", start, start.Add(24*time.Hour), nil); err == nil {
				t.Fatal("strict callers must still reject a changed message")
			}
		})
	}
}
