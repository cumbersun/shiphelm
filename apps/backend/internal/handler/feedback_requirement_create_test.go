package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
)

func TestFeedbackRequirementCreateDoesNotSilentlyCreateWithoutLink(t *testing.T) {
	for _, tc := range []struct {
		name, body, key, user string
		status                int
	}{
		{"anonymous", `{"feedbackId":"feedback-a","title":"需求"}`, "stable", "", 401},
		{"missing stable key", `{"feedbackId":"feedback-a","title":"需求"}`, "", "reader", 400},
		{"oversized key", `{"feedbackId":"feedback-a","title":"需求"}`, strings.Repeat("x", 129), "reader", 400},
		{"duplicate feedback ID", `{"feedbackId":"feedback-a","feedbackId":"feedback-b"}`, "stable", "reader", 400},
		{"empty feedback ID", `{"feedbackId":""}`, "stable", "reader", 400},
		{"null feedback ID", `{"feedbackId":null}`, "stable", "reader", 400},
		{"missing space permission", `{"feedbackId":"feedback-a","title":"需求"}`, "stable", "reader", 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/api/requirements", strings.NewReader(tc.body))
			r.Header.Set("Idempotency-Key", tc.key)
			ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, tc.user)
			ctx = context.WithValue(ctx, ctxkey.ActivityOperationIDKey, "random-middleware-id")
			w := httptest.NewRecorder()
			CreateLifecycleRequirementHandler(&svc.ServiceContext{})(w, r.WithContext(ctx))
			if w.Code != tc.status {
				t.Fatal(w.Code, w.Body.String())
			}
			expectedCode := map[int]string{401: "UNAUTHORIZED", 400: "INVALID_REQUEST", 403: "PERMISSION_DENIED"}[tc.status]
			if !strings.Contains(w.Body.String(), `"code":"`+expectedCode+`"`) {
				t.Fatal(w.Body.String())
			}
		})
	}
}

func TestOrdinaryRequirementCreateKeepsExistingPath(t *testing.T) {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/api/requirements", strings.NewReader(`{"title":"普通需求"}`))
	CreateLifecycleRequirementHandler(&svc.ServiceContext{})(w, r)
	if w.Code != 400 || !strings.Contains(w.Body.String(), "database not configured") {
		t.Fatal(w.Code, w.Body.String())
	}
}
