package handler

import (
	"gateai_aicp/apps/backend/internal/svc"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWorkflowListRejectsInvalidPaging(t *testing.T) {
	for _, query := range []string{"page=0", "page=-1", "page=abc", "pageSize=101", "pageSize=0", "sortBy=name%3BDROP%20TABLE%20workflows", "sortOrder=invalid", "view=other", "scopeType=BUSINESS_LINE"} {
		t.Run(query, func(t *testing.T) {
			db, _ := newWorkflowSQLMock(t)
			rec := httptest.NewRecorder()
			ListWorkflowsHandler(&svc.ServiceContext{DefaultDB: db})(rec, workflowRequest(http.MethodGet, "/api/workflows?"+query, "", "user-1"))
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
			}
		})
	}
}
