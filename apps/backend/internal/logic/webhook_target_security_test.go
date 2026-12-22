package logic

import (
	"context"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/pkg/webhook"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/zeromicro/go-zero/core/logx"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWebhookRejectsInvalidURLBeforePersisting(t *testing.T) {
	for _, url := range []string{"file:///tmp/hook", "https://", "http://localhost/", "http://127.0.0.1/", "http://10.0.0.1/", "https://example.com:65536/", "http://user:secret@example.com/"} {
		fake := &fakeWebhookRepo{}
		s := newWebhookTestServiceContext(fake)
		enabled := true
		s.Config.Webhook.UserSubscriptions.Enabled = &enabled
		l := NewWebhookLogic(context.WithValue(context.Background(), ctxkey.UserIDKey, "test-user"), s)
		_, err := l.CreateMyWebhook(types.CreateUserWebhookReq{Name: "test", URL: url})
		if !errors.Is(err, webhook.ErrUnsafeTarget) || fake.created.URL != "" {
			t.Fatalf("unsafe target persisted: err=%v", err)
		}
	}
}
func TestWebhookSendingBlocksUnsafeExistingSubscription(t *testing.T) {
	reached := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reached = true; w.WriteHeader(204) }))
	defer server.Close()
	l := NewWebhookLogic(context.Background(), newWebhookTestServiceContext(&fakeWebhookRepo{}))
	capture := &securityLogCapture{Logger: l.Logger}
	l.Logger = capture
	result := l.sendWebhook(repo.WebhookSubscriptionRecord{URL: server.URL}, "event", "test", "trace", "delivery", []byte(`{}`))
	if reached || result.Accepted || result.Retryable || !strings.Contains(result.ErrorMessage, "loopback_blocked") {
		t.Fatalf("unsafe stored target was sent or retried: %+v", result)
	}
	logs := strings.Join(capture.lines, "\n")
	if !strings.Contains(logs, "loopback_blocked") || !strings.Contains(logs, server.URL) || !strings.Contains(logs, "delivery_id=delivery") {
		t.Fatalf("missing send diagnostics: %s", logs)
	}
}

type securityLogCapture struct {
	logx.Logger
	lines []string
}

func (c *securityLogCapture) Errorf(format string, args ...any) {
	c.lines = append(c.lines, fmt.Sprintf(format, args...))
}
func TestWebhookSaveValidationLogsSafeReason(t *testing.T) {
	s := newWebhookTestServiceContext(&fakeWebhookRepo{})
	enabled := true
	s.Config.Webhook.UserSubscriptions.Enabled = &enabled
	l := NewWebhookLogic(context.WithValue(context.Background(), ctxkey.UserIDKey, "test-user"), s)
	capture := &securityLogCapture{Logger: l.Logger}
	l.Logger = capture
	_, err := l.CreateMyWebhook(types.CreateUserWebhookReq{Name: "test", URL: "https://user:secret-value@example.com/api/hook?token=secret-query"})
	logs := strings.Join(capture.lines, "\n")
	if err == nil || !strings.Contains(logs, "credentials_in_url") || !strings.Contains(logs, "create_user") || !strings.Contains(logs, "callback_url=") || !strings.Contains(logs, "example.com") || strings.Contains(logs, "secret-") {
		t.Fatalf("missing or unsafe validation log: %s", logs)
	}
}
