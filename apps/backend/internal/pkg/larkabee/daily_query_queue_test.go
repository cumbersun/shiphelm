package larkabee

import (
	"context"
	"errors"
	"strings"
	"testing"

	channeltypes "github.com/larksuite/oapi-sdk-go/v3/channel/types"
)

type dailyQueueFake struct {
	handled                    bool
	err                        error
	calls                      int
	text, message, chat, actor string
}

func (f *dailyQueueFake) Accept(_ context.Context, message, chat, actor, text string) (bool, error) {
	f.calls++
	f.message, f.chat, f.actor, f.text = message, chat, actor, text
	return f.handled, f.err
}
func (*dailyQueueFake) Run(ctx context.Context) { <-ctx.Done() }

func TestWorkerPersistsDailyQueryBeforeLLMQueue(t *testing.T) {
	for _, unavailable := range []bool{false, true} {
		t.Run(map[bool]string{false: "accepted", true: "store unavailable"}[unavailable], func(t *testing.T) {
			c := newFakeChannel()
			asked := false
			q := &dailyQueueFake{handled: true}
			if unavailable {
				q.err = errors.New("private cache failure")
			}
			w := NewWorker(c, NewService(askFunc(func(context.Context, AskInput) (string, error) { asked = true; return "model", nil }), ServiceConfig{}), nil).WithDailyQueryQueue(q)
			m := &channeltypes.NormalizedMessage{MessageID: "om_q", ChatID: "oc_q", UserID: "ou_q", ChatType: "group", Content: "@_user_1 最近10条群内总结记录列出来给我。", RawContentType: "text", Mentions: []channeltypes.Mention{{Key: "@_user_1", IsBot: true}}}
			_ = c.onMessage(context.Background(), m)
			w.jobs.Wait()
			if q.calls != 1 || q.message != m.MessageID || q.chat != m.ChatID || q.actor != m.UserID || strings.Contains(q.text, "@_user_1") || asked {
				t.Fatalf("durable read bypass missing: calls=%d asked=%t", q.calls, asked)
			}
			if unavailable && (len(c.sent) != 1 || !strings.Contains(c.sent[0].Markdown, "未确认") || strings.Contains(c.sent[0].Markdown, "private")) {
				t.Fatal("ambiguous persistence must not claim accepted or expose details")
			}
		})
	}
}
