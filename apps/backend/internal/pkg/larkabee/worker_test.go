package larkabee

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	channeltypes "github.com/larksuite/oapi-sdk-go/v3/channel/types"
	"github.com/prometheus/client_golang/prometheus"
)

type fakeChannel struct {
	channeltypes.Channel
	onMessage  func(context.Context, *channeltypes.NormalizedMessage) error
	policy     channeltypes.PolicyConfig
	sendInput  *channeltypes.SendInput
	startErr   error
	started    chan struct{}
	stopCh     chan struct{}
	stopOnce   sync.Once
	stopCalled bool
	streams    chan *fakeCardStream
	streamErr  error
	updateErr  error
	sent       []*channeltypes.SendInput
	sendErr    error
	sendMu     sync.Mutex
}

type fakeCardStream struct {
	channeltypes.StreamController
	initial *channeltypes.SendInput
	updates chan string
	closed  chan struct{}
	err     error
}

func (s *fakeCardStream) UpdateCard(_ context.Context, card string) error {
	if s.err != nil {
		return s.err
	}
	s.updates <- card
	return nil
}
func (s *fakeCardStream) Close(context.Context) error { close(s.closed); return nil }
func (f *fakeChannel) Stream(_ context.Context, input *channeltypes.SendInput) (channeltypes.StreamController, error) {
	if f.streamErr != nil {
		return nil, f.streamErr
	}
	s := &fakeCardStream{initial: input, updates: make(chan string, 4), closed: make(chan struct{}), err: f.updateErr}
	f.streams <- s
	return s, nil
}

type fakeUserIdentityResolver struct {
	identity UserIdentity
	err      error
	userID   string
}

func (f *fakeUserIdentityResolver) Resolve(_ context.Context, userID string) (UserIdentity, error) {
	f.userID = userID
	return f.identity, f.err
}

func newFakeChannel() *fakeChannel {
	return &fakeChannel{started: make(chan struct{}), stopCh: make(chan struct{}), streams: make(chan *fakeCardStream, 32)}
}

func (f *fakeChannel) OnMessage(handler func(context.Context, *channeltypes.NormalizedMessage) error) {
	f.onMessage = handler
}

func (f *fakeChannel) GetPolicy() channeltypes.PolicyConfig          { return f.policy }
func (f *fakeChannel) UpdatePolicy(policy channeltypes.PolicyConfig) { f.policy = policy }

func (f *fakeChannel) Send(_ context.Context, input *channeltypes.SendInput) (*channeltypes.SendResult, error) {
	f.sendMu.Lock()
	defer f.sendMu.Unlock()
	f.sendInput = input
	f.sent = append(f.sent, input)
	if f.sendErr != nil {
		return nil, f.sendErr
	}
	return &channeltypes.SendResult{MessageID: "reply-1"}, nil
}

func (f *fakeChannel) Start(context.Context) error {
	close(f.started)
	if f.startErr != nil {
		return f.startErr
	}
	<-f.stopCh
	return context.Canceled
}

func (f *fakeChannel) Stop(context.Context) error {
	f.stopCalled = true
	f.stopOnce.Do(func() { close(f.stopCh) })
	return nil
}

func TestWorkerRepliesToOriginalLarkMessage(t *testing.T) {
	channel := newFakeChannel()
	asker := &stubAsker{reply: "REQ-100 本地需求"}
	service := NewService(asker, ServiceConfig{})
	resolver := &fakeUserIdentityResolver{identity: UserIdentity{UserID: "user-1", UserName: "Rock"}}
	worker := NewWorker(channel, service, resolver)

	if channel.onMessage == nil {
		t.Fatal("NewWorker() did not register a message handler")
	}
	err := channel.onMessage(context.Background(), &channeltypes.NormalizedMessage{
		MessageID:      "om_1",
		ChatID:         "oc_1",
		ChatType:       "group",
		UserID:         "ou_lark",
		Content:        "查询需求",
		RawContentType: "text",
	})
	if err != nil {
		t.Fatalf("message handler error = %v", err)
	}
	worker.jobs.Wait()
	stream := <-channel.streams
	if stream.initial.ChatID != "oc_1" || stream.initial.ReplyMessageID != "om_1" || !strings.Contains(<-stream.updates, "REQ-100 本地需求") {
		t.Fatalf("unexpected Lark reply: %#v", stream.initial)
	}
	if resolver.userID != "ou_lark" || asker.input.UserID != "user-1" {
		t.Fatalf("Lark identity was not propagated: resolver=%q ask=%+v", resolver.userID, asker.input)
	}
}

func TestWorkerResolvesGroupScopeBeforeAskingAbee(t *testing.T) {
	channel := newFakeChannel()
	asker := &stubAsker{reply: "ok"}
	worker := NewWorker(channel, NewService(asker, ServiceConfig{}),
		&fakeUserIdentityResolver{identity: UserIdentity{UserID: "user-1", UserName: "Jory"}})
	calledChat := ""
	worker.WithGroupScopeLookup(func(_ context.Context, chatID string) (string, error) {
		calledChat = chatID
		return "unbound", nil
	})
	err := channel.onMessage(context.Background(), &channeltypes.NormalizedMessage{
		MessageID: "om_scope", ChatID: "oc_unbound", ChatType: "group", UserID: "ou_jory",
		Content: "@Abee 总结昨天", MentionedBot: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	worker.jobs.Wait()
	if calledChat != "oc_unbound" || !strings.Contains(asker.input.Prompt, `"group_scope":"unbound"`) {
		t.Fatalf("group scope missing: chat=%q prompt=%q", calledChat, asker.input.Prompt)
	}
}

func TestWorkerUsesOnlyUniqueAutoBoundRequirement(t *testing.T) {
	for _, tc := range []struct {
		name string
		rows []GroupRequirement
		want bool
	}{
		{"unique", []GroupRequirement{{ID: "req-id", No: "REQ-5865", Title: "Footer Icon跳转地址更新"}}, true},
		{"missing", nil, false},
		{"ambiguous", []GroupRequirement{{ID: "req-1", No: "REQ-1"}, {ID: "req-2", No: "REQ-2"}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			channel := newFakeChannel()
			asker := &stubAsker{reply: "ok"}
			worker := NewWorker(channel, NewService(asker, ServiceConfig{}),
				&fakeUserIdentityResolver{identity: UserIdentity{UserID: "user-1", UserName: "Jory"}})
			worker.WithGroupScopeLookup(func(context.Context, string) (string, error) { return "auto_requirement", nil })
			worker.WithGroupRequirementLookup(func(_ context.Context, chatID string) ([]GroupRequirement, error) {
				if chatID != "oc_group" {
					t.Fatalf("wrong chat: %s", chatID)
				}
				return tc.rows, nil
			})
			if err := channel.onMessage(context.Background(), &channeltypes.NormalizedMessage{
				MessageID: "om_group", ChatID: "oc_group", ChatType: "group", UserID: "ou_jory",
				Content: "@Abee 本群需求进度如何", MentionedBot: true,
			}); err != nil {
				t.Fatal(err)
			}
			worker.jobs.Wait()
			got := strings.Contains(asker.input.Prompt, `"group_requirement":`)
			if got != tc.want {
				t.Fatalf("injected=%v want=%v prompt=%s", got, tc.want, asker.input.Prompt)
			}
		})
	}
}

func TestWorkerRepliesWithMappingFailureWithoutCallingAbee(t *testing.T) {
	channel := newFakeChannel()
	asker := &stubAsker{reply: "must not be used"}
	resolver := &fakeUserIdentityResolver{err: ErrLarkUserNotMapped}
	worker := NewWorker(channel, NewService(asker, ServiceConfig{}), resolver)
	before := counterValue(t, "aicp_abee_lark_turns_total", "result", "identity_unmapped")

	err := channel.onMessage(context.Background(), &channeltypes.NormalizedMessage{
		MessageID: "om_1",
		ChatID:    "oc_1",
		ChatType:  "group",
		UserID:    "ou_unknown",
		Content:   "查询需求",
	})
	if err != nil {
		t.Fatalf("message handler error = %v", err)
	}
	worker.jobs.Wait()
	if asker.input.Prompt != "" {
		t.Fatalf("mapping failure called Abee: %+v", asker.input)
	}
	if got := counterValue(t, "aicp_abee_lark_turns_total", "result", "identity_unmapped"); got != before+1 {
		t.Fatalf("identity_unmapped turns = %v, want %v", got, before+1)
	}
	if card := <-(<-channel.streams).updates; !strings.Contains(card, "邮箱") {
		t.Fatalf("unexpected mapping failure reply: %s", card)
	}
}

func TestWorkerStopsChannelWhenBackendContextIsCancelled(t *testing.T) {
	channel := newFakeChannel()
	worker := NewWorker(channel, NewService(&stubAsker{reply: "unused"}, ServiceConfig{}), nil)
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() { result <- worker.Run(ctx) }()
	<-channel.started
	cancel()

	if err := <-result; err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if !channel.stopCalled {
		t.Fatal("Run() did not stop Lark channel")
	}
}

func TestWorkerReturnsUnexpectedStartError(t *testing.T) {
	channel := newFakeChannel()
	channel.startErr = errors.New("websocket failed")
	worker := NewWorker(channel, NewService(&stubAsker{reply: "unused"}, ServiceConfig{}), nil)

	err := worker.Run(context.Background())
	if err == nil || !errors.Is(err, channel.startErr) {
		t.Fatalf("Run() error = %v, want websocket failure", err)
	}
}

func counterValue(t *testing.T, name, label, value string) float64 {
	t.Helper()
	families, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatalf("gather metrics: %v", err)
	}
	for _, family := range families {
		if family.GetName() != name {
			continue
		}
		for _, metric := range family.Metric {
			for _, item := range metric.GetLabel() {
				if item.GetName() == label && item.GetValue() == value {
					return metric.GetCounter().GetValue()
				}
			}
		}
	}
	return 0
}
