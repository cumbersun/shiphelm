package handler

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/notifications"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

func TestNotificationActionsBoundedParallelWrites(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	groups := []notifications.Group{}
	req := notificationActionRequest{Action: "read", OperationID: "parallel-read"}
	for i := 0; i < 12; i++ {
		g := notifications.Group{ID: fmt.Sprint(i), Version: "002", UnreadVersion: "002"}.WithState(notifications.State{})
		groups = append(groups, g)
		req.Targets = append(req.Targets, g.Target())
	}
	req.Targets = append(req.Targets, req.Targets[0], notifications.Target{ID: "missing", Version: "002"})
	var active, peak, started atomic.Int32
	gate := make(chan struct{})
	save := func(ctx context.Context, user, id string, previous, next notifications.State) error {
		n := active.Add(1)
		defer active.Add(-1)
		for old := peak.Load(); n > old; old = peak.Load() {
			if peak.CompareAndSwap(old, n) {
				break
			}
		}
		if started.Add(1) == 4 {
			close(gate)
		}
		select {
		case <-gate:
		case <-ctx.Done():
			return ctx.Err()
		}
		if id == "2" {
			return notifications.ErrConflict
		}
		if user != "me" || next.ReadThrough != "002" || previous.Revision != 0 {
			return fmt.Errorf("invalid state")
		}
		return nil
	}
	results, err := applyNotificationActions(ctx, "me", req, groups, map[string]notifications.State{}, save)
	if err != nil {
		t.Fatal("writes did not overlap", err)
	}
	if peak.Load() < 2 || peak.Load() > 4 || started.Load() != 12 {
		t.Fatalf("concurrency=%d calls=%d", peak.Load(), started.Load())
	}
	if len(results) != 13 {
		t.Fatal(len(results))
	}
	for i, r := range results[:12] {
		want := "ok"
		if i == 2 {
			want = "conflict"
		}
		if r.ID != fmt.Sprint(i) || r.Status != want {
			t.Fatalf("result order/status changed: %+v", r)
		}
	}
	if results[12].Status != "unavailable" {
		t.Fatal(results[12])
	}
}

// End-to-end action HTTP with real isolated Mongo and fake SQL/model boundaries.
// This never mutates a real user's read/archive state.
func TestNotificationBatchHTTPPerformance(t *testing.T) {
	if os.Getenv("NOTIFICATIONS_BATCH_PERF") == "" {
		t.Skip("opt-in isolated HTTP benchmark")
	}
	f := newNotificationTargetFixture(t, 240)
	req := notificationActionRequest{Action: "read", OperationID: "batch-perf-operation"}
	for i := 0; i < 200; i++ {
		req.Targets = append(req.Targets, fixtureTarget(i))
	}
	for sample := 0; sample < 3; sample++ {
		if _, err := f.db.Collection(notifications.StatesCollection).DeleteMany(context.Background(), map[string]any{}); err != nil {
			t.Fatal(err)
		}
		f.expectSQL(false)
		status, body, duration := f.request(t, "POST", "/api/notifications/actions", req)
		if status != 200 {
			t.Fatal(status, body)
		}
		results := body["data"].(map[string]any)["results"].([]any)
		if len(results) != 200 {
			t.Fatal(len(results))
		}
		for _, r := range results {
			if r.(map[string]any)["status"] != "ok" {
				t.Fatal(r)
			}
		}
		raw, _ := json.Marshal(body)
		t.Logf("PERF batch200 sample=%d ms=%.3f sha256=%x", sample, float64(duration.Microseconds())/1000, sha256.Sum256(raw))
	}
	if err := f.mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestNotificationActionsStorageFailureAndCancellation(t *testing.T) {
	g := notifications.Group{ID: "one", Version: "002", UnreadVersion: "002"}.WithState(notifications.State{})
	req := notificationActionRequest{Action: "read", OperationID: "failure-operation", Targets: []notifications.Target{g.Target()}}
	offline := errors.New("storage offline")
	got, err := applyNotificationActions(context.Background(), "me", req, []notifications.Group{g}, map[string]notifications.State{}, func(context.Context, string, string, notifications.State, notifications.State) error { return offline })
	if !errors.Is(err, offline) || got != nil {
		t.Fatal("storage failure reported as success", got, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = applyNotificationActions(ctx, "me", req, []notifications.Group{g}, nil, func(context.Context, string, string, notifications.State, notifications.State) error {
		t.Error("cancelled request wrote data")
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
