package handler

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/svc"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

func TestProjectStakeholderAnalysisRejectsInvalidRequests(t *testing.T) {
	for _, tc := range []struct {
		name, projectID, body, message string
	}{
		{"missing project ID", "", "{}", "invalid project id"},
		{"malformed draft", "project", `{"businesses":`, "invalid analysis draft"},
		{"oversized draft", "project", `{"businesses":"` + strings.Repeat("x", 256<<10) + `"}`, "invalid analysis draft"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/projects/project/stakeholder-analysis/apply", strings.NewReader(tc.body))
			req = pathvar.WithVars(req, map[string]string{"id": tc.projectID})
			rec := httptest.NewRecorder()
			ProjectStakeholderAnalysisHandler(&svc.ServiceContext{}, "apply")(rec, req)
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), tc.message) {
				t.Fatalf("response = %d %s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestProjectStakeholderApplyReportsDatabaseState(t *testing.T) {
	for _, tc := range []struct{ name, code, message string }{
		{"read-only", "25006", "当前环境的项目数据库处于只读模式，无法保存协作成员。"},
		{"aborted transaction", "25P02", "项目数据库事务已中止，本次保存未生效。"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/projects/project/stakeholder-analysis/apply", nil)
			rec := httptest.NewRecorder()
			cause := fmt.Errorf("save collaboration: %w", &pgconn.PgError{Code: tc.code, Message: "driver detail"})
			writeProjectStakeholderApplyError(req, rec, http.StatusBadRequest, cause)
			if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), tc.message) ||
				strings.Contains(rec.Body.String(), "driver detail") {
				t.Fatalf("response = %d %s", rec.Code, rec.Body.String())
			}
		})
	}
}
