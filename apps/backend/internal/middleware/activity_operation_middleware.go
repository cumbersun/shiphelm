package middleware

import (
	"context"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest"
)

const (
	activityIdempotencyHeader = "Idempotency-Key"
	activityOperationIDHeader = "X-Operation-Id"
	activityOperationIDMaxLen = 128
)

// NewActivityOperationMiddleware binds one operation ID per HTTP request.
// A client-supplied Idempotency-Key / X-Operation-Id is reused on retry;
// otherwise the middleware mints a UUID so every enqueue in this request shares it.
func NewActivityOperationMiddleware() rest.Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			operationID := activityOperationIDFromHeaders(r.Header)
			if operationID == "" {
				operationID = uuid.NewString()
			}
			ctx := context.WithValue(r.Context(), ctxkey.ActivityOperationIDKey, operationID)
			next(w, r.WithContext(ctx))
		}
	}
}

func activityOperationIDFromHeaders(header http.Header) string {
	if header == nil {
		return ""
	}
	for _, name := range []string{activityIdempotencyHeader, activityOperationIDHeader} {
		if id := normalizeActivityOperationIDHeader(header.Get(name)); id != "" {
			return id
		}
	}
	return ""
}

func normalizeActivityOperationIDHeader(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > activityOperationIDMaxLen {
		return ""
	}
	return value
}
