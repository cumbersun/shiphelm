// Package browserws exposes durable Run subscriptions and explicit Stop.
package browserws

import (
	"context"
	"gateai_aicp/apps/local-gateway/internal/conversation/store"
	"github.com/gorilla/websocket"
	"net"
	"net/http"
	"net/url"
	"time"
)

type Handler struct {
	store   *store.Store
	origins map[string]bool
	Stopper interface {
		Stop(context.Context, string, string) error
	}
}

func New(db *store.Store, origins []string) *Handler {
	allowed := map[string]bool{}
	for _, origin := range origins {
		u, err := url.Parse(origin)
		if err != nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
			continue
		}
		ip := net.ParseIP(u.Hostname())
		if u.Scheme == "https" || (u.Scheme == "http" && (u.Hostname() == "localhost" || (ip != nil && ip.IsLoopback()))) {
			allowed[origin] = true
		}
	}
	return &Handler{store: db, origins: allowed}
}

type request struct {
	Type      string `json:"type"`
	RequestID string `json:"request_id"`
	Payload   struct {
		RunID    string `json:"run_id"`
		AfterSeq int64  `json:"after_seq"`
	} `json:"payload"`
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(host)
	if err != nil || ip == nil || !ip.IsLoopback() || r.URL.RawQuery != "" || !h.origins[r.Header.Get("Origin")] {
		http.Error(w, "forbidden origin or address", 403)
		return
	}
	if r.Method == http.MethodOptions {
		w.Header().Set("Access-Control-Allow-Origin", r.Header.Get("Origin"))
		w.Header().Set("Access-Control-Allow-Private-Network", "true")
		w.Header().Set("Access-Control-Allow-Methods", "GET")
		w.Header().Set("Vary", "Origin")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return h.origins[r.Header.Get("Origin")] }}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetReadLimit(16 << 10)
	write := func(kind, id string, payload any) error {
		conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		return conn.WriteJSON(map[string]any{"type": kind, "request_id": id, "payload": payload})
	}
	fail := func(code string) { _ = write("error", "", map[string]any{"code": code}) }
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	var sub request
	if conn.ReadJSON(&sub) != nil || (sub.Type != "run.subscribe" && sub.Type != "run.stop") || sub.Payload.RunID == "" || sub.Payload.AfterSeq < 0 {
		fail("invalid_subscription")
		return
	}
	stop := func(command request) {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer stopCancel()
		run, err := h.store.Run(stopCtx, command.Payload.RunID)
		if err != nil {
			_ = write("error", command.RequestID, map[string]string{"code": "run_not_found"})
			return
		}
		isTerminal := func(state string) bool {
			return state == store.StateCompleted || state == store.StateFailed || state == store.StateStopped || state == store.StateInterrupted
		}
		if !isTerminal(run.LocalState) {
			if h.Stopper == nil {
				_ = write("error", command.RequestID, map[string]string{"code": "stop_failed"})
				return
			}
			err = h.Stopper.Stop(stopCtx, run.RunID, "browser")
			// Completion may race with the click. Return the real local state.
			if latest, readErr := h.store.Run(stopCtx, run.RunID); readErr == nil {
				run = latest
			}
			if err != nil && !isTerminal(run.LocalState) {
				_ = write("error", command.RequestID, map[string]string{"code": "stop_failed"})
				return
			}
		}
		_ = write("run.stop_ack", command.RequestID, map[string]string{"run_id": run.RunID, "local_state": run.LocalState})
	}
	// A dedicated control connection is independent of event history gaps and
	// platform persistence. The same loopback, Origin and local Run checks apply.
	if sub.Type == "run.stop" {
		stop(sub)
		return
	}
	runID := sub.Payload.RunID
	// Cancellation belongs to the browser subscription only, never the Supervisor.
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	conn.SetReadDeadline(time.Time{})
	commands := make(chan request, 8)
	go func() {
		defer cancel()
		for {
			var command request
			if err := conn.ReadJSON(&command); err != nil {
				return
			}
			select {
			case commands <- command:
			case <-ctx.Done():
				return
			}
		}
	}()
	after := sub.Payload.AfterSeq
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		run, err := h.store.Run(ctx, runID)
		if err == nil {
			events, err := h.store.PendingOutbox(ctx, runID, after, 100)
			if err != nil {
				fail("store_unavailable")
				return
			}
			if (len(events) > 0 && events[0].Seq != after+1) || (len(events) == 0 && run.LastAckedSeq > after) {
				_ = write("history_gap", sub.RequestID, map[string]any{"run_id": runID, "after_seq": after})
				return
			}
			for _, event := range events {
				if event.Seq != after+1 {
					fail("event_sequence_gap")
					return
				}
				if write("run.event", sub.RequestID, map[string]any{"run_id": runID, "seq": event.Seq, "event_type": event.EventType, "name": event.Name, "data": event.Data, "emitted_at": event.EmittedAt}) != nil {
					return
				}
				after = event.Seq
			}
		} else if err != store.ErrRunNotFound {
			fail("store_unavailable")
			return
		}
		select {
		case command := <-commands:
			if command.Type != "run.stop" || command.Payload.RunID != runID || h.Stopper == nil {
				_ = write("error", command.RequestID, map[string]string{"code": "invalid_control"})
				continue
			}
			stop(command)
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
