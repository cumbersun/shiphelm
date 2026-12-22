package competitormonitor

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/pkg/larkcallback"
)

func (s *Service) ReportHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if s == nil || s.DB == nil || s.Config == nil || !s.Config().Enabled {
		lifecyclehttp.WriteError(w, r, 503, "competitor monitor unavailable")
		return
	}
	token := s.Config().ServiceToken
	given := r.Header.Get("X-Service-Token")
	if token == "" || given == "" || subtle.ConstantTimeCompare([]byte(token), []byte(given)) != 1 {
		lifecyclehttp.WriteErrorWithStringCode(w, r, 401, "SERVICE_UNAUTHORIZED", "invalid service credential")
		return
	}
	raw, e := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxBody))
	if e != nil {
		lifecyclehttp.WriteErrorWithStringCode(w, r, 413, "PAYLOAD_TOO_LARGE", "report exceeds limit")
		return
	}
	var size struct {
		Items []json.RawMessage `json:"items"`
	}
	if json.Unmarshal(raw, &size) == nil && len(size.Items) > 200 {
		lifecyclehttp.WriteErrorWithStringCode(w, r, 413, "PAYLOAD_TOO_LARGE", "too many items")
		return
	}
	saved, duplicate, e := s.Accept(r.Context(), raw)
	if e != nil {
		status, code, message := 503, "DEPENDENCY_UNAVAILABLE", "report storage unavailable"
		switch {
		case errors.Is(e, ErrInvalid):
			status, code, message = 422, "SCHEMA_INVALID", "invalid report or mapping"
		case errors.Is(e, ErrForbidden):
			status, code, message = 403, "MONITOR_FORBIDDEN", "monitor is not authorized"
		case errors.Is(e, ErrConflict):
			status, code, message = 409, "IDEMPOTENCY_CONFLICT", "run has different saved content"
		}
		lifecyclehttp.WriteErrorWithStringCode(w, r, status, code, message)
		return
	}
	status := 202
	if duplicate {
		status = 200
	}
	lifecyclehttp.WriteSuccess(w, r, status, map[string]any{"report_id": saved.ID, "run_id": saved.RunID, "status": "accepted"})
}
func callbackJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func callbackToast(w http.ResponseWriter, kind, text string) {
	callbackJSON(w, 200, map[string]any{"toast": map[string]string{"type": kind, "content": text}})
}
func (s *Service) CallbackHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(405)
		return
	}
	if s == nil || s.DB == nil || s.Config == nil || !s.Config().Enabled {
		callbackJSON(w, 503, map[string]string{"message": "disabled"})
		return
	}
	cfg := s.Config()
	raw, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if e != nil {
		callbackJSON(w, 400, map[string]string{"message": "invalid body"})
		return
	}
	timestamp, nonce, signature := r.Header.Get("X-Lark-Request-Timestamp"), r.Header.Get("X-Lark-Request-Nonce"), r.Header.Get("X-Lark-Signature")
	stamp, e := strconv.ParseInt(timestamp, 10, 64)
	age := time.Now().Unix() - stamp
	if e != nil || age > 300 || age < -300 || nonce == "" || cfg.EncryptKey == "" || cfg.VerificationToken == "" || cfg.AppID == "" || !larkcallback.VerifySignature(cfg.EncryptKey, timestamp, nonce, raw, signature) {
		callbackJSON(w, 401, map[string]string{"message": "invalid callback authentication"})
		return
	}
	var encrypted struct {
		Encrypt string `json:"encrypt"`
	}
	if json.Unmarshal(raw, &encrypted) != nil {
		callbackJSON(w, 400, map[string]string{"message": "invalid body"})
		return
	}
	if encrypted.Encrypt != "" {
		raw, e = larkcallback.Decrypt(cfg.EncryptKey, encrypted.Encrypt)
		if e != nil {
			callbackJSON(w, 401, map[string]string{"message": "invalid encryption"})
			return
		}
	}
	var env struct {
		Type      string `json:"type"`
		Token     string `json:"token"`
		Challenge string `json:"challenge"`
		Header    struct {
			Type  string `json:"event_type"`
			AppID string `json:"app_id"`
			Token string `json:"token"`
		} `json:"header"`
		Event struct {
			Context struct {
				Chat    string `json:"open_chat_id"`
				Message string `json:"open_message_id"`
			} `json:"context"`
			Action struct {
				Value struct {
					Action     string `json:"action"`
					DeliveryID string `json:"delivery_id"`
					ItemID     string `json:"item_id"`
				} `json:"value"`
			} `json:"action"`
		} `json:"event"`
	}
	if json.Unmarshal(raw, &env) != nil {
		callbackJSON(w, 400, map[string]string{"message": "invalid payload"})
		return
	}
	token := env.Header.Token
	if token == "" {
		token = env.Token
	}
	if subtle.ConstantTimeCompare([]byte(cfg.VerificationToken), []byte(token)) != 1 {
		callbackJSON(w, 401, map[string]string{"message": "invalid verification token"})
		return
	}
	if env.Type == "url_verification" {
		callbackJSON(w, 200, map[string]string{"challenge": env.Challenge})
		return
	}
	if env.Header.Type != "card.action.trigger" || (env.Event.Action.Value.Action != "competitor_monitor.show_detail" && env.Event.Action.Value.Action != "competitor_monitor.requirement_entry_unavailable") {
		callbackJSON(w, 200, map[string]any{})
		return
	}
	if env.Header.AppID != cfg.AppID {
		callbackJSON(w, 401, map[string]string{"message": "invalid application context"})
		return
	}
	if env.Event.Action.Value.Action == "competitor_monitor.requirement_entry_unavailable" {
		callbackToast(w, "info", "创建需求单入口尚未接入，请在 Codrive 中创建需求")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	action := env.Event.Action.Value
	e = s.QueueDetail(ctx, action.DeliveryID, action.ItemID, env.Event.Context.Chat, env.Event.Context.Message)
	if errors.Is(e, ErrForbidden) {
		callbackToast(w, "error", "卡片来源不匹配或消息已过期，请在原群卡片查看")
		return
	}
	if e != nil {
		callbackJSON(w, 503, map[string]string{"message": "detail queue unavailable"})
		return
	}
	callbackToast(w, "info", "详情正在发送或已在当前话题中")
}
