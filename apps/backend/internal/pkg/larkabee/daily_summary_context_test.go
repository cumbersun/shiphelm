package larkabee

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	channeltypes "github.com/larksuite/oapi-sdk-go/v3/channel/types"
)

func TestGroupYesterdaySummaryQuestionLoadsOnlyPublishedCard(t *testing.T) {
	var gotDate time.Time
	var gotChat string
	asker := &stubAsker{reply: "ok"}
	w := NewWorker(newFakeChannel(), NewService(asker, ServiceConfig{}), nil)
	w.now = func() time.Time { return time.Date(2026, 9, 30, 10, 0, 0, 0, time.FixedZone("UTC+8", 8*3600)) }
	w.WithDailySummaryLookup(func(_ context.Context, chat string, day time.Time) (string, bool, error) {
		gotChat, gotDate = chat, day
		return `{"card":"昨天已发的群总结"}`, true, nil
	})
	_, err := w.replyFor(context.Background(), &channeltypes.NormalizedMessage{
		MessageID: "om_question", ChatID: "oc_group", ChatType: "group", UserID: "ou_jory", Content: "@Abee 昨天的群总结里提了哪些事项？",
	}, "oc_group\x00ou_jory", nil)
	if err != nil || gotChat != "oc_group" || gotDate.Format("2006-01-02") != "2026-09-29" {
		t.Fatalf("lookup scope = %q %v, err %v", gotChat, gotDate, err)
	}
	if !strings.Contains(asker.input.Prompt, `"content":"{\"card\":\"昨天已发的群总结\"}"`) || !strings.Contains(asker.input.Prompt, `"status":"published"`) {
		t.Fatalf("published card missing: %s", asker.input.Prompt)
	}
	if asker.input.ConversationID != "oc_group\x00ou_jory" {
		t.Fatal("interactive per-user context changed")
	}
}

func TestDailySummaryContextDoesNotLeakIntoUnrelatedOrPrivateChat(t *testing.T) {
	for _, tc := range []struct{ chatType, content string }{
		{"group", "@Abee 我的任务是什么"},
		{"p2p", "昨天的群总结是什么"},
	} {
		asker := &stubAsker{reply: "ok"}
		w := NewWorker(newFakeChannel(), NewService(asker, ServiceConfig{}), nil)
		w.WithDailySummaryLookup(func(context.Context, string, time.Time) (string, bool, error) {
			t.Fatal("unrelated entry queried daily card")
			return "", false, nil
		})
		_, err := w.replyFor(context.Background(), &channeltypes.NormalizedMessage{MessageID: "om", ChatID: "oc", ChatType: tc.chatType, UserID: "ou", Content: tc.content}, "key", nil)
		if err != nil || strings.Contains(asker.input.Prompt, "daily_summary_context") {
			t.Fatalf("prompt=%q err=%v", asker.input.Prompt, err)
		}
	}
}

func TestYesterdaySummaryLookupFailureDoesNotInventCard(t *testing.T) {
	asker := &stubAsker{reply: "ok"}
	w := NewWorker(newFakeChannel(), NewService(asker, ServiceConfig{}), nil)
	w.WithDailySummaryLookup(func(context.Context, string, time.Time) (string, bool, error) {
		return "", false, errors.New("db down")
	})
	_, err := w.replyFor(context.Background(), &channeltypes.NormalizedMessage{MessageID: "om", ChatID: "oc", ChatType: "group", UserID: "ou", Content: "昨日总结是什么"}, "key", nil)
	if err != nil || !strings.Contains(asker.input.Prompt, `"status":"unavailable"`) || strings.Contains(asker.input.Prompt, `"status":"published"`) {
		t.Fatalf("prompt=%q err=%v", asker.input.Prompt, err)
	}
}

func TestYesterdaySummaryUsesMessageDateWhenProcessedAfterMidnight(t *testing.T) {
	var gotDate string
	w := NewWorker(newFakeChannel(), NewService(&stubAsker{reply: "ok"}, ServiceConfig{}), nil)
	w.now = func() time.Time { return time.Date(2026, 10, 1, 0, 1, 0, 0, time.FixedZone("UTC+8", 8*3600)) }
	w.WithDailySummaryLookup(func(_ context.Context, _ string, date time.Time) (string, bool, error) {
		gotDate = date.Format("2006-01-02")
		return "", false, nil
	})
	sent := time.Date(2026, 9, 30, 23, 59, 0, 0, time.FixedZone("UTC+8", 8*3600))
	_, err := w.replyFor(context.Background(), &channeltypes.NormalizedMessage{MessageID: "om", ChatID: "oc", ChatType: "group", UserID: "ou", Content: "昨天日报", CreateTimeMs: sent.UnixMilli()}, "key", nil)
	if err != nil || gotDate != "2026-09-29" {
		t.Fatalf("date=%q err=%v", gotDate, err)
	}
}

func TestYesterdaySummaryOversizedCardIsNotInjected(t *testing.T) {
	asker := &stubAsker{reply: "ok"}
	w := NewWorker(newFakeChannel(), NewService(asker, ServiceConfig{}), nil)
	w.WithDailySummaryLookup(func(context.Context, string, time.Time) (string, bool, error) {
		return strings.Repeat("x", 65537), true, nil
	})
	_, err := w.replyFor(context.Background(), &channeltypes.NormalizedMessage{MessageID: "om", ChatID: "oc", ChatType: "group", UserID: "ou", Content: "昨天日报"}, "key", nil)
	if err != nil || !strings.Contains(asker.input.Prompt, `"status":"unavailable"`) || strings.Contains(asker.input.Prompt, strings.Repeat("x", 100)) {
		t.Fatalf("oversized card leaked, err=%v", err)
	}
}
