package providersetup

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"gateai_aicp/packages/local-conversation-contract/protocol"
	"github.com/google/uuid"
)

type Grant struct {
	UserID    string `json:"user_id"`
	GatewayID string `json:"gateway_id"`
	Provider  string `json:"provider"`
	Origin    string `json:"origin"`
}
type HTTPConfig struct {
	UserID       string
	GatewayID    string
	Origins      []string
	VerifyTicket func(context.Context, string, string, string) (Grant, error)
	Valid        func() bool
	Now          func() time.Time
}
type setupSession struct {
	Grant
	ExpiresAt time.Time
}
type HTTPHandler struct {
	manager  *Manager
	config   HTTPConfig
	origins  map[string]bool
	mu       sync.Mutex
	sessions map[[32]byte]setupSession
}

func NewHTTPHandler(manager *Manager, config HTTPConfig) *HTTPHandler {
	if config.Now == nil {
		config.Now = time.Now
	}
	origins := map[string]bool{}
	if valid, err := protocol.NormalizeConversationOrigins(config.Origins); err == nil {
		for _, origin := range valid {
			origins[origin] = true
		}
	}
	return &HTTPHandler{manager: manager, config: config, origins: origins, sessions: map[[32]byte]setupSession{}}
}

func setupReply(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"code": status, "data": data})
}
func setupFailure(w http.ResponseWriter, status int, code string) {
	setupReply(w, status, map[string]string{"error_code": code})
}
func setupBody(w http.ResponseWriter, r *http.Request, value any) bool {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		setupFailure(w, 415, "invalid_content_type")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if dec.Decode(value) != nil || dec.Decode(new(any)) != io.EOF {
		setupFailure(w, 400, "invalid_payload")
		return false
	}
	return true
}
func loopbackAddress(address string) bool {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
func loopbackHost(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && ip.IsLoopback()
}

func (h *HTTPHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	origin := r.Header.Get("Origin")
	if !loopbackAddress(r.RemoteAddr) || !loopbackHost(r.Host) || !h.origins[origin] || r.URL.RawQuery != "" {
		setupFailure(w, 403, "forbidden_origin")
		return
	}
	w.Header().Set("Access-Control-Allow-Origin", origin)
	w.Header().Set("Vary", "Origin")
	w.Header().Set("Access-Control-Allow-Private-Network", "true")
	if r.Method == http.MethodOptions {
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		w.WriteHeader(204)
		return
	}
	if h.config.Valid != nil && !h.config.Valid() {
		h.mu.Lock()
		clear(h.sessions)
		h.mu.Unlock()
		setupFailure(w, 401, "binding_mismatch")
		return
	}
	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, "Bearer ") || len(auth) > 256 {
		setupFailure(w, 401, "setup_session_expired")
		return
	}
	token := strings.TrimPrefix(auth, "Bearer ")
	route := strings.TrimPrefix(r.URL.Path, "/api/execution/v1/provider-setup/")
	if route == "session" && r.Method == http.MethodPost {
		h.exchange(w, r, token, origin)
		return
	}
	h.mu.Lock()
	session, ok := h.sessions[sha256.Sum256([]byte(token))]
	if ok && !h.config.Now().Before(session.ExpiresAt) {
		delete(h.sessions, sha256.Sum256([]byte(token)))
		ok = false
	}
	h.mu.Unlock()
	if !ok || session.Origin != origin {
		setupFailure(w, 401, "setup_session_expired")
		return
	}
	parts := strings.Split(route, "/")
	if len(parts) >= 2 && parts[0] == "providers" {
		if parts[1] != session.Provider {
			setupFailure(w, 403, "provider_mismatch")
			return
		}
		if len(parts) == 2 && r.Method == http.MethodGet {
			snapshot, err := h.manager.Snapshot(session.Provider)
			h.respond(w, 200, snapshot, err)
			return
		}
		if len(parts) == 3 && parts[2] == "jobs" && r.Method == http.MethodPost {
			var input struct {
				Action    string `json:"action"`
				RequestID string `json:"client_request_id"`
			}
			if !setupBody(w, r, &input) {
				return
			}
			job, err := h.manager.Start(session.Provider, input.Action, input.RequestID)
			h.respond(w, 202, job, err)
			return
		}
	}
	if len(parts) >= 2 && parts[0] == "jobs" {
		job, err := h.manager.Job(parts[1])
		if err != nil {
			h.respond(w, 200, nil, err)
			return
		}
		if job.Provider != session.Provider {
			setupFailure(w, 403, "provider_mismatch")
			return
		}
		if len(parts) == 2 && r.Method == http.MethodGet {
			setupReply(w, 200, job)
			return
		}
		if len(parts) == 3 && parts[2] == "cancel" && r.Method == http.MethodPost {
			var input struct {
				RequestID string `json:"client_request_id"`
			}
			if !setupBody(w, r, &input) {
				return
			}
			if _, err = uuid.Parse(input.RequestID); err != nil {
				setupFailure(w, 400, "invalid_request")
				return
			}
			job, err = h.manager.Cancel(job.ID)
			h.respond(w, 202, job, err)
			return
		}
	}
	setupFailure(w, 404, "not_found")
}
func (h *HTTPHandler) respond(w http.ResponseWriter, status int, data any, err error) {
	if err == nil {
		setupReply(w, status, data)
		return
	}
	code := ErrorCode(err)
	status = 409
	switch code {
	case "job_not_found":
		status = 404
	case "unsupported_provider", "invalid_request":
		status = 400
	case "platform_offline", "setup_failed", "local_store_unhealthy":
		status = 503
	}
	setupFailure(w, status, code)
}
func (h *HTTPHandler) exchange(w http.ResponseWriter, r *http.Request, ticket, origin string) {
	var input struct {
		Provider string `json:"provider"`
	}
	if !setupBody(w, r, &input) {
		return
	}
	if _, err := h.manager.Snapshot(input.Provider); err != nil {
		h.respond(w, 200, nil, err)
		return
	}
	if h.config.VerifyTicket == nil {
		setupFailure(w, 503, "setup_unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	grant, err := h.config.VerifyTicket(ctx, ticket, input.Provider, origin)
	if err != nil || grant.UserID != h.config.UserID || grant.GatewayID != h.config.GatewayID || grant.Provider != input.Provider || grant.Origin != origin {
		setupFailure(w, 401, "invalid_setup_ticket")
		return
	}
	plain := make([]byte, 32)
	if _, err = rand.Read(plain); err != nil {
		setupFailure(w, 503, "setup_unavailable")
		return
	}
	token := base64.RawURLEncoding.EncodeToString(plain)
	expires := h.config.Now().Add(15 * time.Minute)
	h.mu.Lock()
	for key, value := range h.sessions {
		if !h.config.Now().Before(value.ExpiresAt) {
			delete(h.sessions, key)
		}
	}
	if len(h.sessions) >= 128 {
		h.mu.Unlock()
		setupFailure(w, 429, "too_many_sessions")
		return
	}
	h.sessions[sha256.Sum256([]byte(token))] = setupSession{Grant: grant, ExpiresAt: expires}
	h.mu.Unlock()
	setupReply(w, 200, map[string]any{"token": token, "expires_at": expires, "actions": []string{"prepare", "login", "check"}})
}
