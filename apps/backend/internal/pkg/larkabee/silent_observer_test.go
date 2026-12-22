package larkabee

import (
	"context"
	"errors"
	"testing"

	channeltypes "github.com/larksuite/oapi-sdk-go/v3/channel/types"
)

func TestSilentObserverReceivesUnmentionedGroupMessageWithoutReply(t *testing.T) {
	channel := newFakeChannel()
	called := 0
	worker := NewWorker(channel, nil, nil).WithSilentObserver(func(_ context.Context, msg *channeltypes.NormalizedMessage) error {
		called++
		if msg.MessageID != "om_silent" {
			t.Fatalf("message=%s", msg.MessageID)
		}
		return nil
	})
	if channel.GetPolicy().RequireMention == nil || *channel.GetPolicy().RequireMention {
		t.Fatal("silent observer needs unmentioned messages delivered by SDK")
	}
	err := channel.onMessage(context.Background(), &channeltypes.NormalizedMessage{MessageID: "om_silent", ChatID: "oc_1", ChatType: "group", UserID: "ou_1", Content: "进展", MentionedBot: false})
	if err != nil || called != 1 || worker.total != 0 || len(channel.sent) != 0 {
		t.Fatalf("err=%v called=%d queued=%d sent=%d", err, called, worker.total, len(channel.sent))
	}
}

func TestSilentObserverFailureDoesNotCreateAbeeReply(t *testing.T) {
	channel := newFakeChannel()
	want := errors.New("index unavailable")
	worker := NewWorker(channel, nil, nil).WithSilentObserver(func(context.Context, *channeltypes.NormalizedMessage) error { return want })
	err := channel.onMessage(context.Background(), &channeltypes.NormalizedMessage{MessageID: "om_silent", ChatID: "oc_1", ChatType: "group", UserID: "ou_1", Content: "进展"})
	if !errors.Is(err, want) || worker.total != 0 || len(channel.sent) != 0 {
		t.Fatalf("err=%v queued=%d sent=%d", err, worker.total, len(channel.sent))
	}
}

func TestSilentObserverReceivesMentionAllWithoutTreatingItAsAbeeMention(t *testing.T) {
	channel := newFakeChannel()
	called := 0
	worker := NewWorker(channel, nil, nil).WithSilentObserver(func(context.Context, *channeltypes.NormalizedMessage) error { called++; return nil })
	if channel.GetPolicy().RespondToMentionAll == nil || !*channel.GetPolicy().RespondToMentionAll {
		t.Fatal("SDK policy would discard @all before passive observation")
	}
	err := channel.onMessage(context.Background(), &channeltypes.NormalizedMessage{MessageID: "om_all", ChatID: "oc_1", ChatType: "group", UserID: "ou_1", Content: "@all 进展", MentionAll: true})
	if err != nil || called != 1 || worker.total != 0 {
		t.Fatalf("err=%v called=%d queued=%d", err, called, worker.total)
	}
}

func TestSilentObserverPreservesMentionedAbeeReply(t *testing.T) {
	channel := newFakeChannel()
	called := 0
	worker := NewWorker(channel, NewService(askFunc(func(context.Context, AskInput) (string, error) { return "answer", nil }), ServiceConfig{}), nil).
		WithSilentObserver(func(context.Context, *channeltypes.NormalizedMessage) error { called++; return nil })
	err := channel.onMessage(context.Background(), &channeltypes.NormalizedMessage{MessageID: "om_mention", ChatID: "oc_1", ChatType: "group", UserID: "ou_1", Content: "@Abee 进展", MentionedBot: true})
	if err != nil {
		t.Fatal(err)
	}
	worker.jobs.Wait()
	if called != 1 || len(channel.streams) != 1 {
		t.Fatalf("observed=%d reply streams=%d", called, len(channel.streams))
	}
}
