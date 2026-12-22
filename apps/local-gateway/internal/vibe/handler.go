package vibe

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/gorilla/websocket"
)

// Handler wires the Vibe Live HTTP + WebSocket endpoints onto the gateway mux.
type Handler struct {
	store    *Store
	poller   *QuotaPoller
	secret   string
	upgrader websocket.Upgrader
}

// NewHandler builds the Vibe Live handler. secret is the Bearer shared secret
// (empty = auth disabled, dev only).
func NewHandler(store *Store, secret string) *Handler {
	return &Handler{
		store:  store,
		poller: NewQuotaPoller(store),
		secret: secret,
		// Token (not Origin) is the real auth for the loopback WS, so accept any origin.
		upgrader: websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }},
	}
}

// Register attaches all /api/vibe/* routes (Go 1.22 method+path patterns).
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/vibe/hook", h.handleHook) // loopback CLI hook, no bearer
	mux.HandleFunc("GET /api/vibe/snapshot", h.bearer(h.handleSnapshot))
	mux.HandleFunc("POST /api/vibe/approvals/{id}/decide", h.bearer(h.handleDecide))
	mux.HandleFunc("POST /api/vibe/auto-approve", h.bearer(h.handleAutoApprove))
	mux.HandleFunc("POST /api/vibe/poller", h.bearer(h.handlePoller))
	mux.HandleFunc("GET /api/vibe/ws", h.handleWS) // token via ?token= or Authorization
}

// bearer wraps a handler requiring "Authorization: Bearer <secret>".
func (h *Handler) bearer(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if h.secret == "" || h.tokenFromHeader(r) == h.secret {
			next(w, r)
			return
		}
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
	}
}

func (h *Handler) tokenFromHeader(r *http.Request) string {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if strings.HasPrefix(strings.ToLower(auth), "bearer ") {
		return strings.TrimSpace(auth[len("bearer "):])
	}
	return ""
}

func (h *Handler) handleHook(w http.ResponseWriter, r *http.Request) {
	var p HookPayload
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad json"})
		return
	}
	resp := h.store.HandleHook(p) // blocks for pre_tool_use until decided/timeout
	if resp == nil {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) handleSnapshot(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, h.store.Snapshot())
}

func (h *Handler) handleDecide(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Decision string `json:"decision"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	d := Decision(body.Decision)
	if d != DecisionAllow && d != DecisionDeny && d != DecisionAlways {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad decision"})
		return
	}
	if !h.store.Resolve(id, d, "user") {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not_found_or_resolved"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *Handler) handleAutoApprove(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled bool `json:"enabled"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	h.store.SetAutoApprove(body.Enabled)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true, "enabled": body.Enabled})
}

func (h *Handler) handlePoller(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled bool `json:"enabled"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	h.poller.SetEnabled(body.Enabled)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
