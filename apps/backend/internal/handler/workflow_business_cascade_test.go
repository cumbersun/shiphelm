package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestWorkflowBusinessLinesReturnsSelectableParentAndChild(t *testing.T) {
	db, mock := newWorkflowSQLMock(t)
	mock.ExpectQuery(`SELECT b\.id, b\.name, b\.parent_id`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "parent_id"}).
			AddRow("parent-1", "产品研发", nil).
			AddRow("child-1", "前端研发", "parent-1"))
	req := workflowRequest(http.MethodGet, "/api/workflows/business-lines", "", "user-1")
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true}))
	recorder := httptest.NewRecorder()
	ListWorkflowBusinessLinesHandler(&svc.ServiceContext{DefaultDB: db})(recorder, req)
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `"id":"parent-1","name":"产品研发","children":[{"id":"child-1","name":"前端研发"}]`) {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestWorkflowBusinessLinesReturnsAuthorizedChildAsTopLevel(t *testing.T) {
	db, mock := newWorkflowSQLMock(t)
	mock.ExpectQuery(`SELECT b\.id, b\.name, b\.parent_id.*b\.id IN`).
		WithArgs("child-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "parent_id"}).
			AddRow("child-1", "前端研发", "parent-1"))
	req := workflowRequest(http.MethodGet, "/api/workflows/business-lines", "", "user-1")
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{"child-1"}}))
	recorder := httptest.NewRecorder()
	ListWorkflowBusinessLinesHandler(&svc.ServiceContext{DefaultDB: db})(recorder, req)
	body := recorder.Body.String()
	if recorder.Code != http.StatusOK || !strings.Contains(body, `"id":"child-1","name":"前端研发"`) || strings.Contains(body, `"children"`) {
		t.Fatalf("status=%d body=%s", recorder.Code, body)
	}
}

func TestWorkflowBusinessLineSelectionAcceptsActiveChild(t *testing.T) {
	db, mock := newWorkflowSQLMock(t)
	mock.ExpectQuery(`SELECT count\(\*\) FROM public\.business AS b WHERE .*b\.parent_id IS NULL OR EXISTS`).
		WithArgs("child-1").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	req := workflowRequest(http.MethodPost, "/api/workflows", "", "user-1")
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true}))
	if err := validateWorkflowBusinessLineSelection(db, req, "child-1"); err != nil {
		t.Fatalf("active child should be selectable: %v", err)
	}
}

func TestWorkflowBusinessLineSelectionRejectsChildOfAuthorizedParent(t *testing.T) {
	db, mock := newWorkflowSQLMock(t)
	mock.ExpectQuery(`SELECT count\(\*\) FROM public\.business AS b WHERE .*b\.id IN`).
		WithArgs("child-1", "parent-1").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	req := workflowRequest(http.MethodPost, "/api/workflows", "", "user-1")
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{"parent-1"}}))
	if err := validateWorkflowBusinessLineSelection(db, req, "child-1"); err == nil {
		t.Fatal("child of an authorized parent must not be selectable")
	}
}

func TestWorkflowOrganizationScopeIsVisibleWithoutBusinessAuthorization(t *testing.T) {
	req := workflowRequest(http.MethodGet, "/api/workflows", "", "user-1")
	query, args := workflowVisibilitySQL(req, "user-1")
	if !strings.Contains(query, "w.scope_type = ?") || len(args) != 2 || args[1] != workflowScopeOrganization {
		t.Fatalf("organization scope must be visible to all users: query=%s args=%v", query, args)
	}
}
