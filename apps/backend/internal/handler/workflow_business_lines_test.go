package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/rest"
)

func TestWorkflowBusinessLinesRouteIsRegistered(t *testing.T) {
	server := rest.MustNewServer(rest.RestConf{})
	RegisterOuterRoutes(server, &svc.ServiceContext{ModelStores: svc.ModelStores{AuditRulesModel: emptyAuditRulesModel{}}})
	if !hasRegisteredRoute(server.Routes(), http.MethodGet, "/api/workflows/business-lines") {
		t.Fatal("workflow business lines route is missing")
	}
}

func TestListWorkflowBusinessLinesForAdmin(t *testing.T) {
	db, mock := newWorkflowSQLMock(t)
	mock.ExpectQuery(`SELECT b\.id, b\.name, b\.parent_id\s+FROM public\.business b`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "parent_id"}).AddRow("business-1", "产品研发", nil))
	req := workflowRequest(http.MethodGet, "/api/workflows/business-lines", "", "user-1")
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true}))
	recorder := httptest.NewRecorder()
	ListWorkflowBusinessLinesHandler(&svc.ServiceContext{DefaultDB: db})(recorder, req)
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `"id":"business-1"`) || !strings.Contains(recorder.Body.String(), `"name":"产品研发"`) {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestListWorkflowBusinessLinesUsesInheritedBusinessIDs(t *testing.T) {
	db, mock := newWorkflowSQLMock(t)
	mock.ExpectQuery(`SELECT b\.id, b\.name, b\.parent_id\s+FROM public\.business b.*b\.id IN`).
		WithArgs("parent-1", "child-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "parent_id"}).
			AddRow("parent-1", "产品研发", nil).
			AddRow("child-1", "前端研发", "parent-1"))
	req := workflowRequest(http.MethodGet, "/api/workflows/business-lines", "", "user-1")
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{"parent-1", "child-1"}}))
	recorder := httptest.NewRecorder()
	ListWorkflowBusinessLinesHandler(&svc.ServiceContext{DefaultDB: db})(recorder, req)
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `"id":"parent-1","name":"产品研发","children":[{"id":"child-1","name":"前端研发"}]`) {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestListWorkflowBusinessLinesReportsDatabaseError(t *testing.T) {
	db, mock := newWorkflowSQLMock(t)
	mock.ExpectQuery(`SELECT b\.id, b\.name, b\.parent_id\s+FROM public\.business b`).WillReturnError(errors.New("database unavailable"))
	req := workflowRequest(http.MethodGet, "/api/workflows/business-lines", "", "user-1")
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true}))
	recorder := httptest.NewRecorder()
	ListWorkflowBusinessLinesHandler(&svc.ServiceContext{DefaultDB: db})(recorder, req)
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestListWorkflowBusinessLinesWithoutAccessReturnsEmpty(t *testing.T) {
	db, _ := newWorkflowSQLMock(t)
	recorder := httptest.NewRecorder()
	ListWorkflowBusinessLinesHandler(&svc.ServiceContext{DefaultDB: db})(recorder, workflowRequest(http.MethodGet, "/api/workflows/business-lines", "", "user-1"))
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `"list":[]`) {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestListWorkflowBusinessLinesRequiresUser(t *testing.T) {
	db, _ := newWorkflowSQLMock(t)
	recorder := httptest.NewRecorder()
	ListWorkflowBusinessLinesHandler(&svc.ServiceContext{DefaultDB: db})(recorder, workflowRequest(http.MethodGet, "/api/workflows/business-lines", "", ""))
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}
