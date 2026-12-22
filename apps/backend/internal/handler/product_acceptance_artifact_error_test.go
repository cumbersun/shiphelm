package handler

import (
	"fmt"
	"gateai_aicp/apps/backend/internal/logic"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAcceptanceArtifactAliasReturnsForbidden(t *testing.T) {
	for _, cause := range []error{logic.ErrMissionPermissionDenied, logic.ErrArtifactVisibilityDenied, logic.ErrArtifactOwnerNotFound} {
		t.Run(cause.Error(), func(t *testing.T) {
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodPatch, "/internal/v1/tasks/t/artifacts/a", nil)
			writeArtifactAPIError(r, w, fmt.Errorf("artifact access: %w", cause))
			if w.Code != http.StatusForbidden {
				t.Fatalf("permission denial was not preserved: %d %s", w.Code, w.Body.String())
			}

		})
	}
}
