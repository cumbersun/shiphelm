package handler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

func TestFeedbackFieldValidationHTTPResponse(t *testing.T) {
	w := httptest.NewRecorder()
	r := feedbackActionHTTP(`{}`, "stable", "reader")
	writeFeedbackMutationError(w, r, &logic.FeedbackFieldValidationError{Fields: map[string]string{"issueProcessing.rootCause": "请填写问题根因"}})
	if w.Code != 400 || !strings.Contains(w.Body.String(), `"errorCode":"FIELD_VALIDATION_ERROR"`) || !strings.Contains(w.Body.String(), `"fieldErrors":{"issueProcessing.rootCause":"请填写问题根因"}`) {
		t.Fatal(w.Code, w.Body.String())
	}
}

func feedbackActionHTTP(body, key, user string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/api/feedbacks/feedback-a/actions", strings.NewReader(body))
	r = pathvar.WithVars(r, map[string]string{"id": "feedback-a"})
	r.Header.Set("Idempotency-Key", key)
	ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, user)
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{"space-a"}})
	ctx = context.WithValue(ctx, ctxkey.ActivityOperationIDKey, "middleware-generated-id")
	return r.WithContext(ctx)
}
func TestFeedbackActionHTTPRejectsInvalidBodiesAndMissingStableKey(t *testing.T) {
	valid := `{"action":"return_processing","expectedVersion":2}`
	for _, tc := range []struct {
		name, body, key, user string
		status                int
	}{
		{"anonymous", valid, "stable", "", 401},
		{"no stable key", valid, "", "reader", 400},
		{"duplicate version", `{"action":"return_processing","expectedVersion":2,"expectedVersion":3}`, "stable", "reader", 400},
		{"cross node field", `{"action":"return_processing","expectedVersion":2,"fields":{"issueProcessing":{"rootCause":"wrong module"}}}`, "stable", "reader", 400},
		{"spoof stage", `{"action":"return_processing","expectedVersion":2,"targetStage":"closed"}`, "stable", "reader", 400},
		{"trailing JSON", valid + ` {}`, "stable", "reader", 400},
		{"negative version", `{"action":"return_processing","expectedVersion":-1}`, "stable", "reader", 400},
		{"missing version", `{"action":"return_processing"}`, "stable", "reader", 400},
		{"removed upgrade", `{"action":"escalate","expectedVersion":2}`, "stable", "reader", 400},
		{"contradictory result", `{"action":"return_processing","expectedVersion":2,"fields":{"confirmation":{"passed":true}}}`, "stable", "reader", 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			ExecuteFeedbackActionHandler(&svc.ServiceContext{})(w, feedbackActionHTTP(tc.body, tc.key, tc.user))
			if w.Code != tc.status {
				t.Fatal(w.Code, w.Body.String())
			}
		})
	}
}

func TestFeedbackAssociationCreateSpaceDenialReturnsAccurateForbidden(t *testing.T) {
	for _, err := range []error{logic.ErrPermSpaceCreate, fmt.Errorf("create requirement: %w", logic.ErrPermSpaceCreate)} {
		w := httptest.NewRecorder()
		r := feedbackActionHTTP(`{}`, "stable", "reader")
		writeFeedbackMutationError(w, r, err)
		if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), logic.ErrPermSpaceCreate.Error()) || !strings.Contains(w.Body.String(), `"code":"PERMISSION_DENIED"`) {
			t.Fatal("space membership denial became generic 500", w.Code, w.Body.String())
		}
	}
}
