// HTTP exposes browser consent separately from desktop credential endpoints.
// @owner Codrive
package cosignalauth

import (
	"encoding/json"
	"net/http"
	"strings"
)

type HTTP struct {
	Service *Service
	UserID  func(*http.Request) string
}

func respond(w http.ResponseWriter, status int, body interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
func failure(w http.ResponseWriter, status int, code string) {
	respond(w, status, map[string]string{"error": code})
}
func (h HTTP) Authorize(w http.ResponseWriter, r *http.Request) {
	if h.UserID(r) == "" {
		failure(w, 401, "unauthorized")
		return
	}
	q := r.URL.Query()
	if q.Get("response_type") != "code" {
		failure(w, 400, "unsupported_response_type")
		return
	}
	pending, err := h.Service.Begin(r.Context(), h.UserID(r), AuthorizeRequest{ClientID: q.Get("client_id"), RedirectURI: q.Get("redirect_uri"), State: q.Get("state"), Challenge: q.Get("code_challenge"), ChallengeMethod: q.Get("code_challenge_method"), Scope: q.Get("scope")})
	if err != nil {
		failure(w, 400, "invalid_request")
		return
	}
	respond(w, 200, pending)
}
func (h HTTP) Consent(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Origin") != h.Service.Client.Issuer {
		failure(w, 403, "invalid_origin")
		return
	}
	if h.UserID(r) == "" {
		failure(w, 401, "unauthorized")
		return
	}
	var req struct {
		RequestID string `json:"request_id"`
		Allow     bool   `json:"allow"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&req); err != nil {
		failure(w, 400, "invalid_request")
		return
	}
	redirect, err := h.Service.Consent(r.Context(), h.UserID(r), req.RequestID, req.Allow)
	if err != nil {
		failure(w, 400, "invalid_request")
		return
	}
	respond(w, 200, map[string]string{"redirect_uri": redirect})
}
func (h HTTP) Token(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if err := r.ParseForm(); err != nil {
		failure(w, 400, "invalid_request")
		return
	}
	var tokens Tokens
	var err error
	switch r.PostForm.Get("grant_type") {
	case "authorization_code":
		tokens, err = h.Service.Exchange(r.Context(), r.PostForm.Get("client_id"), r.PostForm.Get("code"), r.PostForm.Get("code_verifier"), r.PostForm.Get("redirect_uri"))
	case "refresh_token":
		tokens, err = h.Service.Refresh(r.Context(), r.PostForm.Get("client_id"), r.PostForm.Get("refresh_token"))
	default:
		failure(w, 400, "unsupported_grant_type")
		return
	}
	if err != nil {
		failure(w, 400, "invalid_grant")
		return
	}
	respond(w, 200, tokens)
}
func (h HTTP) UserInfo(w http.ResponseWriter, r *http.Request) {
	value := r.Header.Get("Authorization")
	if !strings.HasPrefix(value, "Bearer ") {
		failure(w, 401, "invalid_token")
		return
	}
	identity, err := h.Service.UserInfo(r.Context(), strings.TrimPrefix(value, "Bearer "))
	if err != nil {
		failure(w, 401, "invalid_token")
		return
	}
	respond(w, 200, identity)
}
func (h HTTP) Revoke(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if err := r.ParseForm(); err != nil {
		failure(w, 400, "invalid_request")
		return
	}
	if r.PostForm.Get("client_id") != h.Service.Client.ID {
		failure(w, 400, "invalid_client")
		return
	}
	if err := h.Service.Revoke(r.Context(), r.PostForm.Get("token")); err != nil {
		failure(w, 503, "temporarily_unavailable")
		return
	}
	respond(w, 200, map[string]interface{}{})
}
