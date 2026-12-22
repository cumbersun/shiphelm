package handler

import (
	"context"
	"encoding/json"
	"errors"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"github.com/lib/pq"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/agentcredential"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

func TestBugReadManagementRejectsUnconfiguredToken(t *testing.T) {
	for _, tc := range []struct {
		name string
		s    *svc.ServiceContext
	}{
		{name: "missing context"},
		{name: "missing config", s: &svc.ServiceContext{}},
		{name: "whitespace config", s: &svc.ServiceContext{Config: config.Config{AgentMCP: config.AgentMCPConf{BugReadToken: " \t\n "}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, method := range []string{"POST", "GET", "DELETE"} {
				for _, key := range []string{"", "bug-read-token", "arbitrary-key", " \t "} {
					req := httptest.NewRequest(method, "/api/agent/bug-read-credentials", strings.NewReader(`{}`))
					req.Header.Set("X-Bug-Read-Token", key)
					rec := httptest.NewRecorder()
					BugReadCredentialManagementHandler(tc.s)(rec, req)
					if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "BUG_READ_MANAGEMENT_UNAUTHORIZED") {
						t.Errorf("%s %q: expected unauthorized, got %d %s", method, key, rec.Code, rec.Body.String())
					}
					if rec.Header().Get("Cache-Control") != "no-store" || req.Header.Get("X-Bug-Read-Token") != "[redacted]" {
						t.Fatal("unauthorized response must preserve cache and log protection")
					}
				}
			}
		})
	}
}

func TestBugReadManagementHeaderAndHotConfig(t *testing.T) {
	s := &svc.ServiceContext{}
	for _, method := range []string{"POST", "GET", "DELETE"} {
		for _, key := range []string{"", "wrong"} {
			req := httptest.NewRequest(method, "/api/agent/bug-read-credentials", strings.NewReader(`{}`))
			req.Header.Set("X-Bug-Read-Token", key)
			rec := httptest.NewRecorder()
			BugReadCredentialManagementHandler(s)(rec, req)
			if rec.Code != 401 {
				t.Fatalf("%s %q: %d", method, key, rec.Code)
			}
		}
	}
	handler := BugReadCredentialManagementHandler(s)
	s.SetLiveConfig(&config.Config{AgentMCP: config.AgentMCPConf{BugReadToken: "rotated"}})
	req := httptest.NewRequest("POST", "/api/agent/bug-read-credentials", strings.NewReader(`{}`))
	req.Header.Set("X-Bug-Read-Token", "bug-read-token")
	rec := httptest.NewRecorder()
	handler(rec, req)
	if rec.Code != 401 {
		t.Fatalf("old key still accepted: %d", rec.Code)
	}
	req = httptest.NewRequest("POST", "/api/agent/bug-read-credentials", strings.NewReader(`{}`))
	req.Header.Set("X-Bug-Read-Token", "rotated")
	rec = httptest.NewRecorder()
	handler(rec, req)
	if rec.Code != 400 {
		t.Fatalf("new key should reach validation: %d", rec.Code)
	}
	for _, token := range []string{"", " \t "} {
		s.SetLiveConfig(&config.Config{AgentMCP: config.AgentMCPConf{BugReadToken: token}})
		for _, key := range []string{"rotated", "bug-read-token"} {
			req = httptest.NewRequest("POST", "/api/agent/bug-read-credentials", strings.NewReader(`{}`))
			req.Header.Set("X-Bug-Read-Token", key)
			rec = httptest.NewRecorder()
			handler(rec, req)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("cleared config still accepts %q: %d", key, rec.Code)
			}
		}
	}
}

func TestBugReadCredentialCreateContract(t *testing.T) {
	db, mock, cleanup := newAgentCredentialHandlerMockDB(t)
	defer cleanup()
	userID := "22222222-2222-4222-8222-222222222222"
	mock.ExpectQuery(`(?is)select count\(\*\) from "users" where id = \$1 AND deleted_at IS NULL`).WithArgs(userID).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectExec(`(?is)insert into agent_api_credentials`).WithArgs(sqlmock.AnyArg(), userID, "QA", sqlmock.AnyArg(), sqlmock.AnyArg(), `["codrive:bug:read"]`, "[]", "active", sqlmock.AnyArg(), "personal", sqlmock.AnyArg(), sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(1, 1))
	req := httptest.NewRequest("POST", "/api/agent/bug-read-credentials", strings.NewReader(`{"user_id":"`+userID+`","name":"QA","expires_in_days":30}`))
	req.Header.Set("X-Bug-Read-Token", "test-management-key")
	rec := httptest.NewRecorder()
	BugReadCredentialManagementHandler(&svc.ServiceContext{DefaultDB: db, Config: config.Config{AgentMCP: config.AgentMCPConf{BugReadToken: "test-management-key"}}})(rec, req)
	if rec.Code != 201 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Data types.AgentAPICredentialSecretResponse `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Data.Credential.Scopes) != 1 || body.Data.Credential.Scopes[0] != "codrive:bug:read" || body.Data.Credential.CreatedBy != "" {
		t.Fatalf("wrong identity/scope: %+v", body.Data.Credential)
	}
	if body.Data.Credential.ExpiresAt == nil || time.Until(*body.Data.Credential.ExpiresAt) < 29*24*time.Hour {
		t.Fatal("missing expiry")
	}
	if agentcredential.ParseCredentialID(body.Data.Secret) != body.Data.Credential.ID {
		t.Fatal("invalid secret")
	}
	if rec.Header().Get("Cache-Control") != "no-store" || strings.Contains(rec.Body.String(), "secret_hash") {
		t.Fatal("secret exposure contract")
	}
}

func TestBugReadCredentialRejectsScopeAndPermanentExpiry(t *testing.T) {
	for _, body := range []string{
		`{"user_id":"22222222-2222-4222-8222-222222222222","name":"QA","scopes":["codrive:write"]}`,
		`{"user_id":"22222222-2222-4222-8222-222222222222","name":"QA","expires_in_days":-1}`,
		`{"user_id":"not-uuid","name":"QA"}`,
	} {
		req := httptest.NewRequest("POST", "/api/agent/bug-read-credentials", strings.NewReader(body))
		req.Header.Set("X-Bug-Read-Token", "test-management-key")
		rec := httptest.NewRecorder()
		BugReadCredentialManagementHandler(&svc.ServiceContext{Config: config.Config{AgentMCP: config.AgentMCPConf{BugReadToken: "test-management-key"}}})(rec, req)
		if rec.Code != 400 {
			t.Fatalf("%s: %d", body, rec.Code)
		}
	}
}

func TestBugReadCredentialRevokeIsScopedAndIdempotent(t *testing.T) {
	for _, existing := range []bool{true, false} {
		db, mock, cleanup := newAgentCredentialHandlerMockDB(t)
		rows := sqlmock.NewRows([]string{"user_id"})
		if existing {
			rows.AddRow("recipient")
		}
		mock.ExpectQuery(`(?is)UPDATE agent_api_credentials.*scopes @>.*RETURNING user_id`).WillReturnRows(rows)
		if !existing {
			mock.ExpectQuery(`(?is)select user_id.*scopes @>.*status`).WillReturnRows(sqlmock.NewRows([]string{"user_id"}).AddRow("recipient"))
		}
		req := httptest.NewRequest("DELETE", "/api/agent/bug-read-credentials/"+testCredentialID, nil)
		req.Header.Set("X-Bug-Read-Token", "test-management-key")
		req = pathvar.WithVars(req, map[string]string{"id": testCredentialID})
		rec := httptest.NewRecorder()
		BugReadCredentialManagementHandler(&svc.ServiceContext{DefaultDB: db, Config: config.Config{AgentMCP: config.AgentMCPConf{BugReadToken: "test-management-key"}}})(rec, req)
		if rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
		cleanup()
	}
}

func TestBugReadManagementRedactsHeaderFromOuterLogs(t *testing.T) {
	req := httptest.NewRequest("GET", "/api/agent/bug-read-credentials", nil)
	req.Header.Set("X-Bug-Read-Token", "private-management-key")
	rec := httptest.NewRecorder()
	BugReadCredentialManagementHandler(&svc.ServiceContext{})(rec, req)
	if req.Header.Get("X-Bug-Read-Token") == "private-management-key" {
		t.Fatal("outer HTTP error logs can capture management key")
	}
}

func TestBugReadPersonalManagementCannotRestoreOrMutate(t *testing.T) {
	for _, tc := range []struct {
		name        string
		makeHandler func(*svc.ServiceContext) http.HandlerFunc
	}{
		{"rename", RenameAgentAPICredentialHandler}, {"disable", DisableAgentAPICredentialHandler}, {"enable", EnableAgentAPICredentialHandler}, {"rotate", RotateAgentAPICredentialHandler}, {"delete", DeleteAgentAPICredentialHandler},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock, cleanup := newAgentCredentialHandlerMockDB(t)
			defer cleanup()
			if tc.name == "enable" {
				mock.ExpectQuery(`(?is)SELECT .* FROM agent_api_credentials.*NOT \(scopes @>`).WillReturnRows(sqlmock.NewRows([]string{"id", "status", "expires_at"}))
			} else {
				mock.ExpectBegin()
				mock.ExpectExec(`(?is)UPDATE "agent_api_credentials".*NOT \(scopes @>`).WillReturnResult(sqlmock.NewResult(0, 0))
				mock.ExpectCommit()
			}
			req := httptest.NewRequest("POST", "/api/agent/api-credentials/"+testCredentialID, strings.NewReader(`{"name":"NewName"}`))
			req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
			req = pathvar.WithVars(req, map[string]string{"id": testCredentialID})
			rec := httptest.NewRecorder()
			tc.makeHandler(&svc.ServiceContext{DefaultDB: db})(rec, req)
			if rec.Code != 404 {
				t.Fatalf("%d %s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestBugReadPersonalCreateRejectsPrivilegedScope(t *testing.T) {
	db, _, cleanup := newAgentCredentialHandlerMockDB(t)
	defer cleanup()
	rec := httptest.NewRecorder()
	CreateAgentAPICredentialHandler(&svc.ServiceContext{DefaultDB: db})(rec, personalCreateRequest(t, `{"name":"QA","scopes":["codrive:bug:read"]}`))
	if rec.Code != 400 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}

func TestBugReadManagementListMetadataOnly(t *testing.T) {
	db, mock, cleanup := newAgentCredentialHandlerMockDB(t)
	defer cleanup()
	mock.ExpectQuery(`(?is)select count.*scopes @>.*deleted_at IS NULL`).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(101))
	mock.ExpectQuery(`(?is)select id,user_id,name,secret_prefix,scopes,allowed_clients,status,expires_at,last_used_at,created_by,revoked_at,created_at,updated_at.*scopes @>.*ORDER BY created_at DESC, id DESC LIMIT \$1 OFFSET \$2`).WithArgs(50, 50).WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "name", "scopes"}).AddRow(testCredentialID, "recipient", "QA", []byte(`["codrive:bug:read"]`)))
	req := httptest.NewRequest("GET", "/api/agent/bug-read-credentials?page=2", nil)
	req.Header.Set("X-Bug-Read-Token", "test-management-key")
	rec := httptest.NewRecorder()
	BugReadCredentialManagementHandler(&svc.ServiceContext{DefaultDB: db, Config: config.Config{AgentMCP: config.AgentMCPConf{BugReadToken: "test-management-key"}}})(rec, req)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	for _, want := range []string{`"total":101`, `"has_more":true`, `"user_id":"recipient"`, `"scopes":["codrive:bug:read"]`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("missing %s in %s", want, rec.Body.String())
		}
	}
	if strings.Contains(rec.Body.String(), `"secret":`) || strings.Contains(rec.Body.String(), "secret_hash") {
		t.Fatal("secret exposed")
	}
}

func TestBugReadCreateStorageFailuresAndDuplicate(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		count                int
		lookupErr, insertErr error
		want                 int
	}{
		{name: "user missing", want: 400},
		{name: "user lookup unavailable", lookupErr: errors.New("lookup failed"), want: 503},
		{name: "insert unavailable", count: 1, insertErr: errors.New("insert failed"), want: 503},
		{name: "duplicate name", count: 1, insertErr: &pq.Error{Code: "23505"}, want: 409},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock, cleanup := newAgentCredentialHandlerMockDB(t)
			defer cleanup()
			query := mock.ExpectQuery(`(?is)select count.*users`)
			if tc.lookupErr != nil {
				query.WillReturnError(tc.lookupErr)
			} else {
				query.WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(tc.count))
			}
			if tc.count == 1 {
				mock.ExpectExec(`(?is)insert into agent_api_credentials`).WillReturnError(tc.insertErr)
			}
			req := httptest.NewRequest("POST", "/api/agent/bug-read-credentials", strings.NewReader(`{"user_id":"22222222-2222-4222-8222-222222222222","name":"QA"}`))
			req.Header.Set("X-Bug-Read-Token", "test-management-key")
			rec := httptest.NewRecorder()
			BugReadCredentialManagementHandler(&svc.ServiceContext{DefaultDB: db, Config: config.Config{AgentMCP: config.AgentMCPConf{BugReadToken: "test-management-key"}}})(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("got %d want %d: %s", rec.Code, tc.want, rec.Body.String())
			}
			if strings.Contains(rec.Body.String(), `"secret":`) {
				t.Fatal("failure exposed secret")
			}
		})
	}
}
