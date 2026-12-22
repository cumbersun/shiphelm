//go:build integration

package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/middleware"
	"gateai_aicp/apps/backend/internal/pkg/agentcredential"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	_ "github.com/lib/pq"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Only creates and removes its own random schema. Never seed or reset public.
func TestBugReadPostgresCredentialLifecycle(t *testing.T) {
	dsn := os.Getenv("REQ8592_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("REQ8592_TEST_POSTGRES_DSN is not set")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	schema := "req8592_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE SCHEMA "` + schema + `"`)
	defer func() { _, _ = db.Exec(`DROP SCHEMA "` + schema + `" CASCADE`) }()
	exec(`SET search_path TO "` + schema + `"`)
	exec(`CREATE TABLE users(id uuid PRIMARY KEY, user_key text, username text, deleted_at timestamptz)`)
	migration, err := os.ReadFile("../../sql/migrations/add_agent_api_credentials.sql")
	if err != nil {
		t.Fatal(err)
	}
	exec(string(migration))
	exec(`ALTER TABLE agent_api_credentials ADD COLUMN credential_type text NOT NULL DEFAULT 'personal'`)
	exec(`CREATE UNIQUE INDEX dated_name ON agent_api_credentials(user_id,lower(btrim(name))) WHERE deleted_at IS NULL AND expires_at IS NOT NULL`)
	userID := uuid.NewString()
	exec(`INSERT INTO users(id,user_key,username) VALUES($1,'qa','qa')`, userID)
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	s := &svc.ServiceContext{DefaultDB: gdb, Config: config.Config{AgentMCP: config.AgentMCPConf{BugReadToken: "test-management-key"}}}
	call := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("X-Bug-Read-Token", "test-management-key")
		if method == "DELETE" {
			req = pathvar.WithVars(req, map[string]string{"id": path[strings.LastIndex(path, "/")+1:]})
		}
		rec := httptest.NewRecorder()
		BugReadCredentialManagementHandler(s)(rec, req)
		return rec
	}
	created := call("POST", "/api/agent/bug-read-credentials", fmt.Sprintf(`{"user_id":%q,"name":"QA"}`, userID))
	if created.Code != 201 {
		t.Fatalf("create: %d %s", created.Code, created.Body.String())
	}
	var envelope struct {
		Data types.AgentAPICredentialSecretResponse `json:"data"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	id, secret := envelope.Data.Credential.ID, envelope.Data.Secret
	var hash string
	var issuer sql.NullString
	var expires time.Time
	if err := db.QueryRow(`SELECT secret_hash,created_by,expires_at FROM agent_api_credentials WHERE id=$1`, id).Scan(&hash, &issuer, &expires); err != nil {
		t.Fatal(err)
	}
	if hash != agentcredential.HashSecret(secret) || issuer.Valid || time.Until(expires) < 89*24*time.Hour {
		t.Fatal("stored credential contract differs")
	}
	if duplicate := call("POST", "/api/agent/bug-read-credentials", fmt.Sprintf(`{"user_id":%q,"name":"qa"}`, userID)); duplicate.Code != 409 {
		t.Fatalf("duplicate %d", duplicate.Code)
	}
	personalReq := func(method, body string) *http.Request {
		req := httptest.NewRequest(method, "/api/agent/api-credentials/"+id, strings.NewReader(body))
		req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, userID))
		return pathvar.WithVars(req, map[string]string{"id": id})
	}
	for _, handler := range []http.HandlerFunc{RenameAgentAPICredentialHandler(s), DisableAgentAPICredentialHandler(s), EnableAgentAPICredentialHandler(s), RotateAgentAPICredentialHandler(s), DeleteAgentAPICredentialHandler(s)} {
		rec := httptest.NewRecorder()
		handler(rec, personalReq("POST", `{"name":"Renamed"}`))
		if rec.Code != 404 {
			t.Fatalf("personal mutation: %d %s", rec.Code, rec.Body.String())
		}
	}
	list := httptest.NewRecorder()
	ListAgentAPICredentialsHandler(s)(list, personalReq("GET", ""))
	if list.Code != 200 || !strings.Contains(list.Body.String(), `"items":[]`) {
		t.Fatalf("personal list: %s", list.Body.String())
	}
	managementList := call("GET", "/api/agent/bug-read-credentials", "")
	if managementList.Code != 200 || !strings.Contains(managementList.Body.String(), id) || strings.Contains(managementList.Body.String(), secret) {
		t.Fatal("management metadata contract")
	}
	auth := func() int {
		req := httptest.NewRequest("GET", "/api/agent/session", nil)
		req.Header.Set("Authorization", "Bearer "+secret)
		rec := httptest.NewRecorder()
		middleware.NewAgentMCPUserAuthMiddleware(s)(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })(rec, req)
		return rec.Code
	}
	if auth() != 204 {
		t.Fatal("new token rejected")
	}
	exec(`UPDATE agent_api_credentials SET expires_at=NOW()-interval '1 second' WHERE id=$1`, id)
	if auth() != 401 {
		t.Fatal("expired token accepted")
	}
	exec(`UPDATE agent_api_credentials SET expires_at=NOW()+interval '1 day' WHERE id=$1`, id)
	for i := 0; i < 2; i++ {
		if revoked := call("DELETE", "/api/agent/bug-read-credentials/"+id, ""); revoked.Code != 200 {
			t.Fatalf("revoke: %d %s", revoked.Code, revoked.Body.String())
		}
	}
	if auth() != 401 {
		t.Fatal("revoked token accepted")
	}
}
