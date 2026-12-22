package larkabee

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	channeltypes "github.com/larksuite/oapi-sdk-go/v3/channel/types"
)

func loadingText(t *testing.T, card string) string {
	t.Helper()
	var value struct {
		Body struct {
			Elements []struct {
				Content string `json:"content"`
			} `json:"elements"`
		} `json:"body"`
	}
	if err := json.Unmarshal([]byte(card), &value); err != nil {
		t.Fatal(err)
	}
	return value.Body.Elements[0].Content
}

func TestWorkerAnimatesLoadingAndStopsBeforeFinalReply(t *testing.T) {
	for _, outcome := range []string{"success", "failure", "timeout", "cancel"} {
		t.Run(outcome, func(t *testing.T) {
			ch := newFakeChannel()
			release := make(chan struct{})
			worker := NewWorker(ch, NewService(askFunc(func(ctx context.Context, _ AskInput) (string, error) {
				select {
				case <-release:
					switch outcome {
					case "failure":
						return "", errors.New("upstream failed")
					case "timeout":
						return "", context.DeadlineExceeded
					default:
						return "final answer", nil
					}
				case <-ctx.Done():
					return "", ctx.Err()
				}
			}), ServiceConfig{}), nil)
			worker.loadingInterval = 10 * time.Millisecond
			ctx, cancel := context.WithCancel(context.Background())
			worker.ctx = ctx
			defer func() { cancel(); worker.jobs.Wait() }()
			if err := ch.onMessage(context.Background(), &channeltypes.NormalizedMessage{MessageID: "m", ChatID: "c", ChatType: "group", UserID: "ou_sender", Content: "query"}); err != nil {
				t.Fatal(err)
			}
			stream := receive(t, ch.streams)
			previous := loadingText(t, stream.initial.Card)
			for i := 0; i < 3; i++ {
				card := receive(t, stream.updates)
				text := loadingText(t, card)
				if text == previous || !strings.Contains(text, "处理中") || strings.Contains(card, "<at") {
					t.Fatalf("invalid loading frame: %s", card)
				}
				previous = text
			}
			if outcome == "cancel" {
				cancel()
			} else {
				close(release)
			}
			want := map[string]string{"success": "final answer", "failure": "失败", "timeout": "超时", "cancel": "服务已停止"}[outcome]
			for {
				card := receive(t, stream.updates)
				if strings.Contains(card, want) {
					break
				}
			}
			worker.jobs.Wait()
			select {
			case card := <-stream.updates:
				t.Fatalf("loading overwrote final answer: %s", card)
			case <-time.After(3 * worker.loadingInterval):
			}
			if len(ch.sent) != 0 {
				t.Fatal("animation created extra messages")
			}
		})
	}
}

type loadingStream struct {
	channeltypes.StreamController
	update func(context.Context, string) error
}

func (s loadingStream) UpdateCard(ctx context.Context, card string) error {
	return s.update(ctx, card)
}

func TestLoadingStopWaitsForInflightUpdate(t *testing.T) {
	worker := NewWorker(newFakeChannel(), NewService(&stubAsker{}, ServiceConfig{}), nil)
	if worker.loadingInterval != 2*time.Second {
		t.Fatal("unexpected production animation interval")
	}
	worker.loadingInterval = time.Millisecond
	started, canceled, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	stop := worker.animateLoading(context.Background(), loadingStream{update: func(ctx context.Context, _ string) error {
		close(started)
		<-ctx.Done()
		close(canceled)
		<-release // Model an update still unwinding after cancellation.
		return ctx.Err()
	}}, "m", &replyProgress{})
	defer func() { close(release); stop() }()
	receive(t, started)
	stopped := make(chan struct{})
	go func() { stop(); close(stopped) }()
	receive(t, canceled)
	select {
	case <-stopped:
		t.Fatal("stop returned while loading update was still in flight")
	default:
	}
}

func TestLoadingUpdateFailureStopsAnimationWithoutFailingFinalReply(t *testing.T) {
	worker := NewWorker(newFakeChannel(), NewService(&stubAsker{}, ServiceConfig{}), nil)
	worker.loadingInterval = time.Millisecond
	updates := make(chan string, 4)
	stream := loadingStream{update: func(_ context.Context, card string) error {
		updates <- card
		if strings.Contains(card, "处理中") {
			return errors.New("rate limited")
		}
		return nil
	}}
	stop := worker.animateLoading(context.Background(), stream, "m", &replyProgress{})
	defer stop()
	receive(t, updates)
	select {
	case <-updates:
		t.Fatal("animation retried after update failure")
	case <-time.After(10 * time.Millisecond):
	}
	stop()
	worker.finishReply(&channeltypes.NormalizedMessage{ChatType: "p2p", UserID: "ou_sender"}, stream, "answer")
	if !strings.Contains(receive(t, updates), "answer") {
		t.Fatal("missing final answer after animation failure")
	}
}

func TestLoadingFramesCycleIconsAndDots(t *testing.T) {
	for frame := 0; frame < 12; frame++ {
		text := loadingFrame(frame)
		icons := [...]string{"◐", "◓", "◑", "◒"}
		if !strings.HasPrefix(text, icons[frame%4]) || !strings.HasSuffix(text, "请稍候"+strings.Repeat(".", frame%3+1)) {
			t.Fatalf("invalid frame %d: %s", frame, text)
		}
	}
	if loadingFrame(12) != loadingFrame(0) {
		t.Fatal("animation did not repeat")
	}
}
