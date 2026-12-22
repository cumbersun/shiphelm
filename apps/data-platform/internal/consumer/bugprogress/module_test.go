package bugprogressconsumer

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/data-platform/internal/config"
	"gateai_aicp/apps/data-platform/internal/platform/messagequeue"
	"gateai_aicp/apps/data-platform/internal/platform/observability"
	"gateai_aicp/apps/data-platform/internal/platform/scanlock"
	bugv1 "gateai_aicp/packages/data-platform-contract/bugprogress/v1"
)

type fakeService struct {
	Engine
	err       error
	persisted bool
}

func (s *fakeService) IngestEvent(_ context.Context, _ bugv1.Event, trace string) error {
	if trace != "trace" {
		return errors.New("trace lost")
	}
	s.persisted = s.err == nil
	return s.err
}

type fakeProducer struct {
	messagequeue.Producer
	err      error
	messages []messagequeue.Message
}

func (p *fakeProducer) Send(_ context.Context, m messagequeue.Message) error {
	p.messages = append(p.messages, m)
	return p.err
}
func TestBugConsumerPersistenceAndDLQBeforeACK(t *testing.T) {
	e := bugv1.Event{EventID: "event", EventType: bugv1.EventTypeTriggered, SchemaVersion: 1, BugID: "bug", WorkspaceID: "space", WorkItemType: "bug", ProgressRevision: 1, ChangedFields: []string{"status"}, OldAssigneeUserIDs: []string{}, NewAssigneeUserIDs: []string{}, OccurredAt: time.Now(), TriggerCause: bugv1.CauseCreated}
	raw, _ := json.Marshal(e)
	for _, tt := range []struct {
		name          string
		raw           []byte
		dbErr, dlqErr error
		wantACK       bool
		outcome       string
	}{
		{"stored", raw, nil, nil, true, "accepted"}, {"db failure", raw, errors.New("db down"), nil, false, "persist_failed"}, {"old task event", []byte(`{"workItemType":"task"}`), nil, nil, true, "dlq"}, {"dlq failure", []byte(`{}`), nil, errors.New("broker down"), false, "dlq_failed"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := &fakeService{err: tt.dbErr}
			p := &fakeProducer{err: tt.dlqErr}
			metrics := observability.NewMetrics()
			m := &Module{service: s, producer: p, config: config.DefaultConfig().Modules.BugProgress, observer: metrics}
			acked, rejected := false, false
			d := messagequeue.NewDeliveryWithMetadata("bug-topic", []byte("bug"), tt.raw, []messagequeue.Header{{Key: "traceparent", Value: []byte("trace")}}, func() error {
				if !s.persisted && len(p.messages) == 0 {
					t.Fatal("acked before durable boundary")
				}
				acked = true
				return nil
			}, func(err error) error { rejected = true; return err })
			_ = m.consumeDelivery(t.Context(), d)
			if acked != tt.wantACK || rejected == tt.wantACK {
				t.Fatalf("ack=%v reject=%v", acked, rejected)
			}
			if len(p.messages) > 0 && p.messages[0].Topic != "gateai-aicp-bug-progress-dlq" {
				t.Fatal("wrong DLQ")
			}
			w := httptest.NewRecorder()
			metrics.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
			if !strings.Contains(w.Body.String(), `codrive_data_platform_bug_progress_deliveries_total{outcome="`+tt.outcome+`"} 1`) {
				t.Fatalf("missing delivery outcome: %s", w.Body.String())
			}
		})
	}
}

func TestBugDeliveryMetricsDoNotCountFailedACKAsDelivered(t *testing.T) {
	metrics := observability.NewMetrics()
	m := &Module{producer: &fakeProducer{}, config: config.DefaultConfig().Modules.BugProgress, observer: metrics}
	ackErr := errors.New("ack unavailable")
	d := messagequeue.NewDeliveryWithMetadata("bug-topic", nil, []byte(`{}`), nil, func() error { return ackErr }, func(err error) error { return err })
	if err := m.consumeDelivery(t.Context(), d); !errors.Is(err, ackErr) {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	metrics.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
	if !strings.Contains(w.Body.String(), `bug_progress_deliveries_total{outcome="ack_failed"} 1`) || strings.Contains(w.Body.String(), `bug_progress_deliveries_total{outcome="dlq"}`) {
		t.Fatalf("failed ACK was counted as delivered: %s", w.Body.String())
	}
}

type fakeLease struct {
	renewErr error
	released bool
}

func (l *fakeLease) Renew(context.Context, time.Duration) error { return l.renewErr }
func (l *fakeLease) Release(context.Context) error              { l.released = true; return nil }

type fakeLock struct {
	lease    *fakeLease
	acquired bool
}

func (l fakeLock) TryAcquire(context.Context, time.Duration) (scanlock.Lease, bool, error) {
	return l.lease, l.acquired, nil
}
func TestBugScanLeaseLossCancelsWork(t *testing.T) {
	l := &fakeLease{renewErr: scanlock.ErrLeaseLost}
	called := false
	err := scanWithLease(t.Context(), fakeLock{l, true}, time.Millisecond, func(ctx context.Context) error { called = true; <-ctx.Done(); return ctx.Err() })
	if !called || !l.released || !errors.Is(err, scanlock.ErrLeaseLost) {
		t.Fatalf("called=%v released=%v err=%v", called, l.released, err)
	}
	called = false
	if err = scanWithLease(t.Context(), fakeLock{l, false}, time.Millisecond, func(context.Context) error { called = true; return nil }); err != nil || called {
		t.Fatal("scan ran without lock")
	}
}
func TestBugScanFiveMinuteWindows(t *testing.T) {
	now := time.Date(2026, 10, 22, 0, 4, 59, 0, time.UTC)
	if d := nextScanDelay(now); d != time.Second {
		t.Fatal(d)
	}
	if d := nextScanDelay(now.Add(time.Second)); d != 5*time.Minute {
		t.Fatal(d)
	}
}
