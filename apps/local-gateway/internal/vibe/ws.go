package vibe

import (
	"net/http"
	"time"

	"github.com/gorilla/websocket"
)

const (
	wsWriteWait  = 10 * time.Second
	wsPongWait   = 60 * time.Second
	wsPingPeriod = 30 * time.Second
)

// handleWS upgrades to WebSocket, sends the full snapshot, then streams incremental events.
// Auth: ?token=<secret> (browsers can't set headers on WS) or Authorization: Bearer.
// Fail-closed: empty secret always rejects with 401 Unauthorized.
func (h *Handler) handleWS(w http.ResponseWriter, r *http.Request) {
	if h.secret == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	token := r.URL.Query().Get("token")
	if token == "" {
		token = h.tokenFromHeader(r)
	}
	if !h.tokenMatches(token) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}

	conn, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	events, unsubscribe := h.store.Subscribe()
	defer unsubscribe()

	// Drain the snapshot first.
	if err := writeEvent(conn, Event{Kind: "snapshot", Snapshot: ptrSnapshot(h.store.Snapshot())}); err != nil {
		return
	}

	// Read pump: detect close + handle pongs; we ignore client payloads.
	conn.SetReadDeadline(time.Now().Add(wsPongWait))
	conn.SetPongHandler(func(string) error {
		conn.SetReadDeadline(time.Now().Add(wsPongWait))
		return nil
	})
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()

	ping := time.NewTicker(wsPingPeriod)
	defer ping.Stop()

	for {
		select {
		case <-closed:
			return
		case ev, ok := <-events:
			if !ok {
				return
			}
			if err := writeEvent(conn, ev); err != nil {
				return
			}
		case <-ping.C:
			conn.SetWriteDeadline(time.Now().Add(wsWriteWait))
			if err := conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

func writeEvent(conn *websocket.Conn, ev Event) error {
	conn.SetWriteDeadline(time.Now().Add(wsWriteWait))
	return conn.WriteJSON(ev)
}

func ptrSnapshot(s Snapshot) *Snapshot { return &s }
