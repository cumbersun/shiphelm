package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/pkg/agentcredential"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

const testCredentialID = "11111111-1111-4111-8111-111111111111"

func decodeErrorCode(t *testing.T, body string) string {
	t.Helper()
	var payload struct {
		Code    any    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			Code string `json:"code"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatalf("decode error body: %v body=%s", err, body)
	}
	if payload.Data.Code != "" {
		return payload.Data.Code
	}
	if code, ok := payload.Code.(string); ok {
		return code
	}
	return body
}

func personalCreateRequest(t *testing.T, body string) *http.Request {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/agent/api-credentials", strings.NewReader(body))
	return req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
}

// 创建路径的事务骨架：锁属主行 → 数已有个人凭证 → 插入。
func expectPersonalCreate(mock sqlmock.Sqlmock, existing int, insertErr error) {
	mock.ExpectBegin()
	mock.ExpectExec(`(?is)select id from users where \(?id = \$1 for update`).
		WithArgs("user-1").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`(?is)select count\(\*\) from .*agent_api_credentials.* where \(?user_id = \$1 and deleted_at is null and expires_at is not null.*NOT \(scopes @>`).
		WithArgs("user-1").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(existing))
	insert := mock.ExpectExec(`(?is)insert into agent_api_credentials`)
	if insertErr != nil {
		insert.WillReturnError(insertErr)
		mock.ExpectRollback()
		return
	}
	insert.WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()
}

func TestCreatePersonalCredentialUsesServerCalculatedExpiry(t *testing.T) {
	gormDB, mock, cleanup := newAgentCredentialHandlerMockDB(t)
	defer cleanup()
	expectPersonalCreate(mock, 2, nil)

	before := time.Now().UTC()
	rec := httptest.NewRecorder()
	CreateAgentAPICredentialHandler(&svc.ServiceContext{DefaultDB: gormDB}).
		ServeHTTP(rec, personalCreateRequest(t, `{"name":"My Codex","scopes":["codrive:write"],"expires_in_days":180}`))

	if rec.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var response struct {
		Data struct {
			Credential struct {
				ExpiresAt      *time.Time `json:"expires_at"`
				AllowedClients []string   `json:"allowed_clients"`
				Scopes         []string   `json:"scopes"`
			} `json:"credential"`
			Secret string `json:"secret"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode: %v body=%s", err, rec.Body.String())
	}
	if response.Data.Credential.ExpiresAt == nil {
		t.Fatal("expires_at must be calculated by the server")
	}
	want := before.AddDate(0, 0, 180)
	if delta := response.Data.Credential.ExpiresAt.Sub(want); delta < -time.Minute || delta > time.Minute {
		t.Fatalf("expires_at=%v want≈%v", response.Data.Credential.ExpiresAt, want)
	}
	if len(response.Data.Credential.AllowedClients) != 0 {
		t.Fatalf("personal credentials must not restrict clients, got %v", response.Data.Credential.AllowedClients)
	}
	if !strings.HasPrefix(response.Data.Secret, "amcp_") {
		t.Fatalf("secret=%q", response.Data.Secret)
	}
}

func TestCreatePersonalCredentialDefaultsToNinetyDays(t *testing.T) {
	gormDB, mock, cleanup := newAgentCredentialHandlerMockDB(t)
	defer cleanup()
	expectPersonalCreate(mock, 0, nil)

	before := time.Now().UTC()
	rec := httptest.NewRecorder()
	CreateAgentAPICredentialHandler(&svc.ServiceContext{DefaultDB: gormDB}).
		ServeHTTP(rec, personalCreateRequest(t, `{"name":"Default expiry"}`))

	if rec.Code != http.StatusCreated {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var response struct {
		Data struct {
			Credential struct {
				ExpiresAt *time.Time `json:"expires_at"`
			} `json:"credential"`
		} `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &response)
	if response.Data.Credential.ExpiresAt == nil {
		t.Fatal("missing expires_at")
	}
	if delta := response.Data.Credential.ExpiresAt.Sub(before.AddDate(0, 0, 90)); delta < -time.Minute || delta > time.Minute {
		t.Fatalf("default expiry should be 90 days, got %v", response.Data.Credential.ExpiresAt)
	}
}

func TestCreatePersonalCredentialRejectsUnsupportedExpiry(t *testing.T) {
	gormDB, _, cleanup := newAgentCredentialHandlerMockDB(t)
	defer cleanup()

	rec := httptest.NewRecorder()
	CreateAgentAPICredentialHandler(&svc.ServiceContext{DefaultDB: gormDB}).
		ServeHTTP(rec, personalCreateRequest(t, `{"name":"bad expiry","expires_in_days":45}`))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

// 旧前端还会发 allowed_clients / expires_at：必须照常创建成功，字段一律忽略，
// 否则 backend 先上、frontend 后上的那段时间里旧页面会整体创建失败。
func TestCreatePersonalCredentialIgnoresLegacyFields(t *testing.T) {
	gormDB, mock, cleanup := newAgentCredentialHandlerMockDB(t)
	defer cleanup()
	expectPersonalCreate(mock, 1, nil)

	legacyExpiry := time.Now().UTC().AddDate(1, 0, 0).Format(time.RFC3339)
	rec := httptest.NewRecorder()
	CreateAgentAPICredentialHandler(&svc.ServiceContext{DefaultDB: gormDB}).
		ServeHTTP(rec, personalCreateRequest(t, `{"name":"legacy","scopes":["codrive:read"],"allowed_clients":["cursor"],"expires_at":"`+legacyExpiry+`"}`))

	if rec.Code != http.StatusCreated {
		t.Fatalf("legacy request must still succeed, status=%d body=%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), `"cursor"`) {
		t.Fatalf("allowed_clients must be ignored, body=%s", rec.Body.String())
	}
}

func TestCreatePersonalCredentialValidatesName(t *testing.T) {
	cases := []struct{ name, body string }{
		{"empty", `{"name":"   "}`},
		{"too long", `{"name":"` + strings.Repeat("a", 51) + `"}`},
		{"illegal char", `{"name":"my/codex"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gormDB, _, cleanup := newAgentCredentialHandlerMockDB(t)
			defer cleanup()
			rec := httptest.NewRecorder()
			CreateAgentAPICredentialHandler(&svc.ServiceContext{DefaultDB: gormDB}).
				ServeHTTP(rec, personalCreateRequest(t, tc.body))
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestCreatePersonalCredentialRejectsWhenLimitReached(t *testing.T) {
	gormDB, mock, cleanup := newAgentCredentialHandlerMockDB(t)
	defer cleanup()
	mock.ExpectBegin()
	mock.ExpectExec(`(?is)select id from users where \(?id = \$1 for update`).
		WithArgs("user-1").
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`(?is)select count\(\*\) from .*agent_api_credentials.*`).
		WithArgs("user-1").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(5))
	mock.ExpectRollback()

	rec := httptest.NewRecorder()
	CreateAgentAPICredentialHandler(&svc.ServiceContext{DefaultDB: gormDB}).
		ServeHTTP(rec, personalCreateRequest(t, `{"name":"sixth"}`))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if code := decodeErrorCode(t, rec.Body.String()); code != "CREDENTIAL_LIMIT_REACHED" {
		t.Fatalf("code=%s body=%s", code, rec.Body.String())
	}
}

func TestCreatePersonalCredentialMapsUniqueViolation(t *testing.T) {
	gormDB, mock, cleanup := newAgentCredentialHandlerMockDB(t)
	defer cleanup()
	expectPersonalCreate(mock, 1, errors.New(`ERROR: duplicate key value violates unique constraint "uniq_agent_api_credentials_personal_name" (SQLSTATE 23505)`))

	rec := httptest.NewRecorder()
	CreateAgentAPICredentialHandler(&svc.ServiceContext{DefaultDB: gormDB}).
		ServeHTTP(rec, personalCreateRequest(t, `{"name":"My Codex"}`))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if code := decodeErrorCode(t, rec.Body.String()); code != "CREDENTIAL_NAME_DUPLICATED" {
		t.Fatalf("code=%s body=%s", code, rec.Body.String())
	}
}

// 口径调整后列表返回该用户全部凭证：老的永久凭证也要能看到、能管理。
func TestListAgentAPICredentialsReturnsEveryCredential(t *testing.T) {
	gormDB, mock, cleanup := newAgentCredentialHandlerMockDB(t)
	defer cleanup()
	now := time.Now().UTC()
	mock.ExpectQuery(`(?is)select .* from .*agent_api_credentials.* where .*user_id = \$1.*deleted_at is null`).
		WithArgs("user-1", 100).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "user_id", "name", "secret_prefix", "scopes", "allowed_clients", "status", "expires_at", "last_used_at", "created_by", "revoked_at", "created_at", "updated_at", "deleted_at",
		}).AddRow(testCredentialID, "user-1", "My Codex", "amcp_abc", []byte(`["codrive:read"]`), []byte(`[]`), agentcredential.CredentialStatusActive, nil, nil, "user-1", nil, now, now, nil))

	req := httptest.NewRequest(http.MethodGet, "/api/agent/api-credentials", nil)
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
	rec := httptest.NewRecorder()
	ListAgentAPICredentialsHandler(&svc.ServiceContext{DefaultDB: gormDB}).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"My Codex"`) {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func mutationRequest(t *testing.T, method, path, body string) *http.Request {
	t.Helper()
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(method, path, nil)
	} else {
		req = httptest.NewRequest(method, path, strings.NewReader(body))
	}
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
	return pathvar.WithVars(req, map[string]string{"id": testCredentialID})
}

func TestRenamePersonalCredential(t *testing.T) {
	gormDB, mock, cleanup := newAgentCredentialHandlerMockDB(t)
	defer cleanup()
	now := time.Now().UTC()
	mock.ExpectBegin()
	mock.ExpectExec(`(?is)update "agent_api_credentials" set .*where \(?id = \$\d+ and user_id = \$\d+ and deleted_at is null`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	mock.ExpectQuery(`(?is)select .* from .*agent_api_credentials.*`).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "user_id", "name", "secret_prefix", "scopes", "allowed_clients", "status", "expires_at", "last_used_at", "created_by", "revoked_at", "created_at", "updated_at", "deleted_at",
		}).AddRow(testCredentialID, "user-1", "Renamed", "amcp_abc", []byte(`["codrive:read"]`), []byte(`[]`), agentcredential.CredentialStatusActive, nil, nil, "user-1", nil, now, now, nil))

	rec := httptest.NewRecorder()
	RenameAgentAPICredentialHandler(&svc.ServiceContext{DefaultDB: gormDB}).
		ServeHTTP(rec, mutationRequest(t, http.MethodPatch, "/api/agent/api-credentials/"+testCredentialID+"/name", `{"name":"Renamed"}`))

	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"Renamed"`) {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestRenameMissingCredentialIsNotFound(t *testing.T) {
	gormDB, mock, cleanup := newAgentCredentialHandlerMockDB(t)
	defer cleanup()
	mock.ExpectBegin()
	mock.ExpectExec(`(?is)update "agent_api_credentials" set`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()

	rec := httptest.NewRecorder()
	RenameAgentAPICredentialHandler(&svc.ServiceContext{DefaultDB: gormDB}).
		ServeHTTP(rec, mutationRequest(t, http.MethodPatch, "/api/agent/api-credentials/"+testCredentialID+"/name", `{"name":"Renamed"}`))

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestEnablePersonalCredentialRejectsExpired(t *testing.T) {
	gormDB, mock, cleanup := newAgentCredentialHandlerMockDB(t)
	defer cleanup()
	expired := time.Now().UTC().Add(-time.Hour)
	mock.ExpectQuery(`(?is)select .*expires_at.* from .*agent_api_credentials.* where \(?id = \$1 and user_id = \$2 and deleted_at is null`).
		WithArgs(testCredentialID, "user-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "status", "expires_at"}).AddRow(testCredentialID, agentcredential.CredentialStatusDisabled, expired))

	rec := httptest.NewRecorder()
	EnableAgentAPICredentialHandler(&svc.ServiceContext{DefaultDB: gormDB}).
		ServeHTTP(rec, mutationRequest(t, http.MethodPost, "/api/agent/api-credentials/"+testCredentialID+"/enable", ""))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if code := decodeErrorCode(t, rec.Body.String()); code != "CREDENTIAL_EXPIRED" {
		t.Fatalf("code=%s body=%s", code, rec.Body.String())
	}
}

func TestEnablePersonalCredentialActivates(t *testing.T) {
	gormDB, mock, cleanup := newAgentCredentialHandlerMockDB(t)
	defer cleanup()
	now := time.Now().UTC()
	future := now.AddDate(0, 0, 30)
	mock.ExpectQuery(`(?is)select .*expires_at.* from .*agent_api_credentials.* where \(?id = \$1 and user_id = \$2 and deleted_at is null`).
		WithArgs(testCredentialID, "user-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "status", "expires_at"}).AddRow(testCredentialID, agentcredential.CredentialStatusDisabled, future))
	mock.ExpectBegin()
	mock.ExpectExec(`(?is)update "agent_api_credentials" set`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	mock.ExpectQuery(`(?is)select .* from .*agent_api_credentials.*`).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "user_id", "name", "secret_prefix", "scopes", "allowed_clients", "status", "expires_at", "last_used_at", "created_by", "revoked_at", "created_at", "updated_at", "deleted_at",
		}).AddRow(testCredentialID, "user-1", "My Codex", "amcp_abc", []byte(`["codrive:read"]`), []byte(`[]`), agentcredential.CredentialStatusActive, future, nil, "user-1", nil, now, now, nil))

	rec := httptest.NewRecorder()
	EnableAgentAPICredentialHandler(&svc.ServiceContext{DefaultDB: gormDB}).
		ServeHTTP(rec, mutationRequest(t, http.MethodPost, "/api/agent/api-credentials/"+testCredentialID+"/enable", ""))

	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"active"`) {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}
