package larkabee

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	channeltypes "github.com/larksuite/oapi-sdk-go/v3/channel/types"
)

type askFunc func(context.Context, AskInput) (string, error)

func (f askFunc) Ask(ctx context.Context, input AskInput) (string, error) { return f(ctx, input) }

func receive[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for background work")
		var zero T
		return zero
	}
}

func TestWorkerQueryHasNoImplicitDeadline(t *testing.T) {
	channel := newFakeChannel()
	hasDeadline := make(chan bool, 1)
	worker := NewWorker(channel, NewService(askFunc(func(ctx context.Context, _ AskInput) (string, error) {
		_, limited := ctx.Deadline()
		hasDeadline <- limited
		return "answer", nil
	}), ServiceConfig{}), nil)
	if err := channel.onMessage(context.Background(), &channeltypes.NormalizedMessage{MessageID: "m", ChatID: "c", UserID: "u", Content: "query"}); err != nil {
		t.Fatal(err)
	}
	worker.jobs.Wait()
	if receive(t, hasDeadline) {
		t.Fatal("Lark query still has an implicit deadline")
	}
	if card := receive(t, receive(t, channel.streams).updates); !strings.Contains(card, "answer") {
		t.Fatalf("missing final answer: %s", card)
	}
}

func TestWorkerAcknowledgesPromptlyLoadsQueuesAndDeduplicates(t *testing.T) {
	channel := newFakeChannel()
	started := make(chan AskInput, 8)
	release := make(chan struct{})
	defer close(release)
	asker := askFunc(func(ctx context.Context, input AskInput) (string, error) {
		started <- input
		if strings.HasSuffix(input.Prompt, "first") {
			select {
			case <-release:
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}
		return "answer", nil
	})
	worker := NewWorker(channel, NewService(asker, ServiceConfig{}), nil)
	ctx, cancel := context.WithCancel(context.Background())
	message := &channeltypes.NormalizedMessage{MessageID: "m1", ChatID: "c1", ChatType: "group", UserID: "u1", Content: "first"}
	ack := make(chan error, 1)
	go func() { ack <- channel.onMessage(ctx, message) }()
	if err := receive(t, ack); err != nil {
		t.Fatal(err)
	}
	cancel() // SDK callback lifetime must not cancel accepted work.
	stream := receive(t, channel.streams)
	var card map[string]any
	if err := json.Unmarshal([]byte(stream.initial.Card), &card); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stream.initial.Card, "处理中") || card["config"].(map[string]any)["update_multi"] != true {
		t.Fatalf("invalid loading card: %s", stream.initial.Card)
	}
	first := receive(t, started)
	channel.sendMu.Lock()
	notifiedEarly := len(channel.sent) > 0
	channel.sendMu.Unlock()
	if notifiedEarly {
		t.Fatal("completion notice sent during Loading")
	}
	if first.ConversationID == "" {
		t.Fatal("missing conversation identity")
	}
	if err := channel.onMessage(context.Background(), message); err != nil {
		t.Fatal(err)
	}
	second := *message
	second.MessageID = "m2"
	second.Content = "second"
	if err := channel.onMessage(context.Background(), &second); err != nil {
		t.Fatal(err)
	}
	queued := receive(t, channel.streams)
	if !strings.Contains(queued.initial.Card, "排队") {
		t.Fatalf("missing queued feedback: %s", queued.initial.Card)
	}
	other := second
	other.MessageID = "m3"
	other.UserID = "u2"
	other.Content = "other"
	if err := channel.onMessage(context.Background(), &other); err != nil {
		t.Fatal(err)
	}
	otherInput := receive(t, started)
	if !strings.HasSuffix(otherInput.Prompt, "other") || otherInput.ConversationID == first.ConversationID {
		t.Fatalf("conversation not isolated/serialized: %+v", otherInput)
	}
	release <- struct{}{}
	if next := receive(t, started); !strings.HasSuffix(next.Prompt, "second") || next.ConversationID != first.ConversationID {
		t.Fatalf("unexpected queued input: %+v", next)
	}
	worker.jobs.Wait()
	if err := channel.onMessage(context.Background(), message); err != nil {
		t.Fatal(err)
	}
	worker.jobs.Wait()
	if len(channel.sent) != 0 {
		t.Fatalf("duplicate/missing completion notices: %d", len(channel.sent))
	}
	select {
	case duplicate := <-started:
		t.Fatalf("duplicate executed: %+v", duplicate)
	default:
	}
	if !strings.Contains(receive(t, stream.updates), "answer") {
		t.Fatal("final answer did not replace loading")
	}
	receive(t, stream.closed)
}

func TestWorkerReplacesLoadingOnFailureAndTimeout(t *testing.T) {
	for _, timeout := range []bool{false, true} {
		t.Run(map[bool]string{false: "failure", true: "timeout"}[timeout], func(t *testing.T) {
			channel := newFakeChannel()
			worker := NewWorker(channel, NewService(askFunc(func(ctx context.Context, _ AskInput) (string, error) {
				if timeout {
					// Upstream/caller deadlines still produce the existing safe message.
					return "", context.DeadlineExceeded
				}
				return "", errors.New("private upstream detail")
			}), ServiceConfig{}), nil)
			if err := channel.onMessage(context.Background(), &channeltypes.NormalizedMessage{MessageID: "m", ChatID: "c", UserID: "u", Content: "query"}); err != nil {
				t.Fatal(err)
			}
			worker.jobs.Wait()
			stream := receive(t, channel.streams)
			card := receive(t, stream.updates)
			want := "失败"
			if timeout {
				want = "超时"
			}
			if !strings.Contains(card, want) || strings.Contains(card, "private upstream detail") {
				t.Fatalf("invalid terminal status: %s", card)
			}
			receive(t, stream.closed)
		})
	}
}

func TestWorkerFallsBackToNormalReplyOnCardFailure(t *testing.T) {
	for _, creationFails := range []bool{true, false} {
		channel := newFakeChannel()
		if creationFails {
			channel.streamErr = errors.New("create failed")
		} else {
			channel.updateErr = errors.New("update failed")
		}
		worker := NewWorker(channel, NewService(&stubAsker{reply: "final answer"}, ServiceConfig{}), nil)
		if err := channel.onMessage(context.Background(), &channeltypes.NormalizedMessage{MessageID: "m", ChatID: "c", UserID: "u", Content: "query"}); err != nil {
			t.Fatal(err)
		}
		worker.jobs.Wait()
		if channel.sendInput == nil || channel.sendInput.Markdown != "final answer" || channel.sendInput.ReplyMessageID != "m" {
			t.Fatalf("missing fallback: %+v", channel.sendInput)
		}
	}
}

func TestWorkerShutdownCancelsActiveAndQueuedMessages(t *testing.T) {
	channel := newFakeChannel()
	started := make(chan struct{}, 2)
	worker := NewWorker(channel, NewService(askFunc(func(ctx context.Context, _ AskInput) (string, error) {
		started <- struct{}{}
		<-ctx.Done()
		return "", ctx.Err()
	}), ServiceConfig{}), nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- worker.Run(ctx) }()
	receive(t, channel.started)
	message := &channeltypes.NormalizedMessage{MessageID: "m1", ChatID: "c", UserID: "u", Content: "query"}
	if err := channel.onMessage(context.Background(), message); err != nil {
		t.Fatal(err)
	}
	receive(t, started)
	first := receive(t, channel.streams)
	message.MessageID = "m2"
	if err := channel.onMessage(context.Background(), message); err != nil {
		t.Fatal(err)
	}
	second := receive(t, channel.streams)
	cancel()
	if err := receive(t, result); err != nil {
		t.Fatal(err)
	}
	for _, stream := range []*fakeCardStream{first, second} {
		if card := receive(t, stream.updates); !strings.Contains(card, "服务已停止") {
			t.Fatalf("loading not finalized: %s", card)
		}
		receive(t, stream.closed)
	}
	select {
	case <-started:
		t.Fatal("queued request executed during shutdown")
	default:
	}
	if err := channel.onMessage(context.Background(), message); err == nil {
		t.Fatal("stopped worker accepted work")
	}
}

func TestWorkerBoundsQueueAndAllowsRetryOfUnacceptedMessage(t *testing.T) {
	channel := newFakeChannel()
	release := make(chan struct{})
	worker := NewWorker(channel, NewService(askFunc(func(ctx context.Context, _ AskInput) (string, error) {
		select {
		case <-release:
		case <-ctx.Done():
			return "", ctx.Err()
		}
		return "answer", nil
	}), ServiceConfig{}), nil)
	// Always release background requests, including when an assertion fails.
	defer func() { close(release); worker.jobs.Wait() }()
	message := &channeltypes.NormalizedMessage{ChatID: "c", UserID: "u", Content: "query"}
	for i := 0; i < 8; i++ {
		message.MessageID = string(rune('a' + i))
		if err := channel.onMessage(context.Background(), message); err != nil {
			t.Fatal(err)
		}
	}
	message.MessageID = "overflow"
	if err := channel.onMessage(context.Background(), message); err == nil {
		t.Fatal("queue is unbounded")
	}
	worker.mu.Lock()
	_, seen := worker.seen[message.MessageID]
	worker.mu.Unlock()
	if seen {
		t.Fatal("unaccepted message was deduplicated and cannot be retried")
	}
}

func TestDedupDoesNotEvictRunningMessageUnderCachePressure(t *testing.T) {
	channel := newFakeChannel()
	release := make(chan struct{})
	worker := NewWorker(channel, NewService(askFunc(func(context.Context, AskInput) (string, error) { <-release; return "answer", nil }), ServiceConfig{}), nil)
	defer func() { close(release); worker.jobs.Wait() }()
	message := &channeltypes.NormalizedMessage{MessageID: "active", ChatID: "c", UserID: "u", Content: "query"}
	if err := channel.onMessage(context.Background(), message); err != nil {
		t.Fatal(err)
	}
	worker.mu.Lock()
	for i := 0; i < 4095; i++ {
		worker.seen[fmt.Sprintf("done-%d", i)] = seenMessage{at: time.Now()}
	}
	worker.mu.Unlock()
	other := *message
	other.MessageID = "other"
	other.UserID = "other-user"
	if err := channel.onMessage(context.Background(), &other); err != nil {
		t.Fatal(err)
	}
	if err := channel.onMessage(context.Background(), message); err != nil {
		t.Fatal(err)
	}
	worker.mu.Lock()
	total := worker.total
	worker.mu.Unlock()
	if total != 2 {
		t.Fatalf("running message executed twice: pending=%d", total)
	}
}
