package handler

import (
	"gateai_aicp/apps/backend/internal/productacceptance"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAcceptanceHTTPErrorCodes(t *testing.T) {
	for _, tt := range []struct {
		err    error
		status int
	}{{productacceptance.ErrConflict, 409}, {productacceptance.ErrForbidden, 403}, {productacceptance.ErrInvalidState, 422}, {productacceptance.ErrMissingResultConfirmation, 422}, {productacceptance.ErrInvalidInput, 400}} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPut, "/api/missions/acceptance/result", nil)
		writeMissionError(r, w, tt.err)
		if w.Code != tt.status {
			t.Fatalf("%v: got %d want %d", tt.err, w.Code, tt.status)
		}
	}
}
