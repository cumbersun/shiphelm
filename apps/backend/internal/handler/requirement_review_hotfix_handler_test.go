package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/zeromicro/go-zero/rest/pathvar"
)

func TestQualityReselectHandlerRequiresArtifactAndAcceptsGuardContract(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, body string
		status     int
	}{
		{"missing artifact", `{"cycleId":"cycle"}`, http.StatusBadRequest},
		{"valid shape reaches logic", `{"cycleId":"cycle","roundId":"round","expectedArtifactId":"old","expectedChecksum":"old-hash","artifactId":"new"}`, http.StatusServiceUnavailable},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/api/quality-review-work-items/quality-1/reselect", strings.NewReader(test.body))
			request = pathvar.WithVars(request, map[string]string{"workItemId": "quality-1"})
			response := httptest.NewRecorder()
			ReselectRequirementQualityReviewHandler(nil)(response, request)
			if response.Code != test.status {
				t.Fatalf("status=%d, want %d: %s", response.Code, test.status, response.Body.String())
			}
		})
	}
}

func TestCollaborationManualConfirmHandlerRequiresSourceGuardAndAcceptsContract(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, body string
		status     int
	}{
		{"missing source guard", `{"cycleId":"cycle","decisions":{}}`, http.StatusBadRequest},
		{"valid shape reaches logic", `{"cycleId":"cycle","sourceArtifactId":"prd","sourceArtifactChecksum":"sum","sourceContentHash":"hash","decisions":{}}`, http.StatusServiceUnavailable},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/api/collaboration-assessment-work-items/collab-1/confirm-manually", strings.NewReader(test.body))
			request = pathvar.WithVars(request, map[string]string{"workItemId": "collab-1"})
			response := httptest.NewRecorder()
			ConfirmFailedCollaborationManuallyHandler(nil)(response, request)
			if response.Code != test.status {
				t.Fatalf("status=%d, want %d: %s", response.Code, test.status, response.Body.String())
			}
		})
	}
}
