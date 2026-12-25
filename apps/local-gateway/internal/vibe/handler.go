package vibe

import (
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"strings"

	"gateai_aicp/apps/local-gateway/internal/config"
	"github.com/gorilla/websocket"
)

// Handler wires the Vibe Live HTTP + WebSocket endpoints onto the gateway mux.
type Handler struct {
	store          *Store
	poller         *QuotaPoller
	secret         string
	allowedOrigins map[string]struct{}
	upgrader       websocket.Upgrader
}

// NewHandler builds the Vibe Live handler with strict fail-closed Bearer auth.
// An empty secret rejects every request (401 Unauthorized); no dev bypass exists.
func NewHandler(store *Store, secret string) *Handler {
	return NewHandlerWithOrigins(store, secret, nil)
}

// NewHandlerWithOrigins builds the Vibe Live handler with strict fail-closed Bearer auth
// and exact Origin enforcement for browser WebSocket upgrades.
func NewHandlerWithOrigins(store *Store, secret string, allowedOrigins []string) *Handler {
	originSet := make(map[string]struct{}, len(allowedOrigins))
	for _, raw := range allowedOrigins {
		if norm, err := config.NormalizeOrigin(raw); err == nil {
			originSet[norm] = struct{}{}
		}
	}
	h := &Handler{
		store:          store,
		poller:         NewQuotaPoller(store),
		secret:         strings.TrimSpace(secret),
		allowedOrigins: originSet,
	}
	h.upgrader = websocket.Upgrader{
		CheckOrigin: func(r *http.Request) bool {
			origin := strings.TrimSpace(r.Header.Get("Origin"))
			if origin == "" {
				// Native non-browser loopback client; Bearer/token auth is still strictly enforced.
				return true
			}
			_, ok := h.allowedOrigins[origin]
			return ok
		},
	}
	return h
}

// Register attaches all /api/vibe/* routes (Go 1.22 method+path patterns).
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/vibe/hook", h.bearer(h.handleHook))
	mux.HandleFunc("GET /api/vibe/snapshot", h.bearer(h.handleSnapshot))
	mux.HandleFunc("POST /api/vibe/approvals/{id}/decide", h.bearer(h.handleDecide))
	mux.HandleFunc("POST /api/vibe/auto-approve", h.bearer(h.handleAutoApprove))
	mux.HandleFunc("POST /api/vibe/poller", h.bearer(h.handlePoller))
	mux.HandleFunc("GET /api/vibe/ws", h.handleWS) // token via ?token= or Authorization
}

// bearer wraps a handler requiring "Authorization: Bearer <secret>".
// Fail-closed: empty secret always rejects with 401 Unauthorized.
func (h *Handler) bearer(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if h.secret == "" || !h.tokenMatches(h.tokenFromHeader(r)) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		next(w, r)
	}
}

func (h *Handler) tokenMatches(candidate string) bool {
	if h.secret == "" || candidate == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(candidate), []byte(h.secret)) == 1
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
