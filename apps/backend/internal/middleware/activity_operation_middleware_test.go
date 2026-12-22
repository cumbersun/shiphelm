package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
)

func TestActivityOperationMiddlewareReusesIdempotencyKey(t *testing.T) {
	t.Parallel()
	var got string
	handler := NewActivityOperationMiddleware()(func(_ http.ResponseWriter, r *http.Request) {
		id, _ := r.Context().Value(ctxkey.ActivityOperationIDKey).(string)
		got = id
	})

	req := httptest.NewRequest(http.MethodPatch, "/api/bugs/bug-1/status", nil)
	req.Header.Set("Idempotency-Key", "client-retry-1")
	handler(httptest.NewRecorder(), req)
	if got != "client-retry-1" {
		t.Fatalf("operation id = %q", got)
	}
}

func TestActivityOperationMiddlewarePrefersIdempotencyKeyOverOperationHeader(t *testing.T) {
	t.Parallel()
	var got string
	handler := NewActivityOperationMiddleware()(func(_ http.ResponseWriter, r *http.Request) {
		id, _ := r.Context().Value(ctxkey.ActivityOperationIDKey).(string)
		got = id
	})

	req := httptest.NewRequest(http.MethodPost, "/api/requirements", nil)
	req.Header.Set("Idempotency-Key", "idem-1")
	req.Header.Set("X-Operation-Id", "op-2")
	handler(httptest.NewRecorder(), req)
	if got != "idem-1" {
		t.Fatalf("operation id = %q", got)
	}
}

func TestActivityOperationMiddlewareMintsWhenHeaderMissing(t *testing.T) {
	t.Parallel()
	var first, second string
	handler := NewActivityOperationMiddleware()(func(_ http.ResponseWriter, r *http.Request) {
		id, _ := r.Context().Value(ctxkey.ActivityOperationIDKey).(string)
		if first == "" {
			first = id
			return
		}
		second = id
	})

	handler(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/bugs", nil))
	handler(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/bugs", nil))
	if first == "" || second == "" || first == second {
		t.Fatalf("expected a new id per request, first=%q second=%q", first, second)
	}
}
