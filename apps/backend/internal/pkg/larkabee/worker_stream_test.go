package larkabee

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	channeltypes "github.com/larksuite/oapi-sdk-go/v3/channel/types"
)

type streamingAskFunc func(context.Context, AskInput, func(string)) (string, error)

func (f streamingAskFunc) Ask(context.Context, AskInput) (string, error) {
	return "legacy path must not run", nil
}
func (f streamingAskFunc) AskStream(ctx context.Context, in AskInput, publish func(string)) (string, error) {
	return f(ctx, in, publish)
}

func TestWorkerStreamsCoalescesAndFinalizesSameCard(t *testing.T) {
	for _, interrupted := range []bool{false, true} {
		t.Run(fmt.Sprint(interrupted), func(t *testing.T) {
			ch := newFakeChannel()
			advance, finish := make(chan struct{}), make(chan struct{})
			published := make(chan struct{})
			worker := NewWorker(ch, NewService(streamingAskFunc(func(ctx context.Context, in AskInput, publish func(string)) (string, error) {
				if !strings.Contains(in.Prompt, "page_context") || in.ConversationID == "" {
					return "", errors.New("missing context")
				}
				publish("first")
				select {
				case <-advance:
				case <-ctx.Done():
					return "", ctx.Err()
				}
				for i := 0; i < 100; i++ {
					publish(fmt.Sprintf("draft %d", i))
				}
				close(published)
				select {
				case <-finish:
				case <-ctx.Done():
					return "", ctx.Err()
				}
				if interrupted {
					return "draft 99", errors.New("private upstream error")
				}
				return "final answer\n" + taskTable, nil
			}), ServiceConfig{}), nil)
			worker.loadingInterval = 10 * time.Millisecond
			ctx, cancel := context.WithCancel(context.Background())
			worker.ctx = ctx
			defer func() { cancel(); worker.jobs.Wait() }()
			if err := ch.onMessage(context.Background(), &channeltypes.NormalizedMessage{MessageID: "m", ChatID: "c", UserID: "ou_sender", ChatType: "group", Content: "query"}); err != nil {
				t.Fatal(err)
			}
			stream := receive(t, ch.streams)
			card := receive(t, stream.updates)
			if !strings.Contains(card, "first") || strings.Contains(card, "ou_sender") {
				t.Fatalf("not a streaming draft: %s", card)
			}
			close(advance)
			receive(t, published) // Publishing 100 chunks must not block on Lark updates.
			card = receive(t, stream.updates)
			if !strings.Contains(card, "draft 99") {
				t.Fatalf("latest draft not coalesced: %s", card)
			}
			select {
			case card := <-stream.updates:
				t.Fatalf("unchanged draft/loading update: %s", card)
			case <-time.After(3 * worker.loadingInterval):
			}
			close(finish)
			worker.jobs.Wait()
			card = receive(t, stream.updates)
			want := "final answer"
			if interrupted {
				want = "输出中断"
				if !strings.Contains(card, "draft 99") {
					t.Fatal("partial answer discarded")
				}
			}
			if !strings.Contains(card, want) || !strings.Contains(card, "ou_sender") || strings.Contains(card, "private upstream") {
				t.Fatalf("bad final: %s", card)
			}
			if len(stream.updates) != 0 || len(ch.sent) != 0 {
				t.Fatal("extra updates/messages after final")
			}
		})
	}
}

func TestServiceStreamingResetUsesExistingResetPath(t *testing.T) {
	asker := &stubAsker{reply: "reset"}
	service := NewService(asker, ServiceConfig{})
	reply, err := service.ReplyForStream(context.Background(), Message{Content: "新对话"}, func(string) { t.Fatal("reset emitted draft") })
	if err != nil || reply != "reset" || !asker.input.Reset {
		t.Fatalf("reply=%q err=%v input=%+v", reply, err, asker.input)
	}
}

func TestSlowLarkUpdateDoesNotBlockStreamPublisher(t *testing.T) {
	worker := NewWorker(newFakeChannel(), NewService(&stubAsker{}, ServiceConfig{}), nil)
	worker.loadingInterval = time.Millisecond
	progress := &replyProgress{}
	progress.publish("first")
	started := make(chan struct{})
	stop := worker.animateLoading(context.Background(), loadingStream{update: func(ctx context.Context, _ string) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	}}, "m", progress)
	defer stop()
	receive(t, started)
	published := make(chan struct{})
	go func() {
		for i := 0; i < 1000; i++ {
			progress.publish(fmt.Sprint(i))
		}
		close(published)
	}()
	receive(t, published)
	if text, _ := progress.snapshot(); text != "999" {
		t.Fatalf("lost latest text: %q", text)
	}
}
