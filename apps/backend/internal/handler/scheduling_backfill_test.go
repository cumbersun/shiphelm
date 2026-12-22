package handler

import (
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/backend/internal/svc"
)

func TestSchedulingBackfillRequiresAdministrator(t *testing.T) {
	for _, method := range []string{"POST", "GET"} {
		w := httptest.NewRecorder()
		schedulingBackfillHandler(&svc.ServiceContext{})(w, httptest.NewRequest(method, "/api/admin/requirements/scheduling-backfill-jobs", nil))
		if w.Code != 401 && w.Code != 403 {
			t.Fatalf("%s: %d", method, w.Code)
		}
	}
}
