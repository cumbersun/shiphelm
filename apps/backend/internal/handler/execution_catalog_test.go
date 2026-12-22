package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestExecutionCatalogPostgres(t *testing.T) {
	dsn := os.Getenv("LOCAL_CONVERSATION_POSTGRES_TEST_DSN")
	if dsn == "" {
		t.Skip("dedicated test PostgreSQL required")
	}
	conn, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetMaxOpenConns(1)
	for _, q := range []string{
		`CREATE TEMP TABLE skills(id text, skill_key text, name text, display_name text, category text, description text, version text, status text, visibility text, timeout_seconds int, applicable_audience_scenarios text, usage_flow text, created_at timestamptz, deleted_at timestamptz, created_by text)`,
		`CREATE TEMP TABLE skill_versions(skill_id text, package_object_id text, version_no int)`,
		`CREATE TEMP TABLE storage_objects(id text, object_key text, status text, size_bytes bigint, deleted_at timestamptz)`,
		`CREATE TEMP TABLE agents(id text, name text, description text, instruction text, extra jsonb, scope_type text, owner_user_id text, deleted_at timestamptz, updated_at timestamptz)`,
		`CREATE TEMP TABLE agent_skill_bindings(id text, agent_id text, skill_id text, disabled boolean, deleted_at timestamptz)`,
		`INSERT INTO skills(id,name,status,visibility,created_by) VALUES ('good','Good','ACTIVE','PUBLIC','other'),('own','Own','ACTIVE','PRIVATE','viewer'),('private','Private','ACTIVE','PRIVATE','other'),('inactive','Inactive','INACTIVE','PUBLIC','other'),('missing','Missing','ACTIVE','PUBLIC','other'),('deleted','Deleted','ACTIVE','PUBLIC','other'),('oversize','Oversize','ACTIVE','PUBLIC','other'),('draft','Draft','ACTIVE','PUBLIC','other'),('empty','Empty','ACTIVE','PUBLIC','other')`,
		`INSERT INTO storage_objects VALUES ('ok','ok.zip','ACTIVE',100,null),('gone','gone.zip','ACTIVE',100,now()),('large','large.zip','ACTIVE',30000000,null),('draft','draft.zip','DRAFT',100,null),('empty','empty.zip','ACTIVE',0,null)`,
		`INSERT INTO skill_versions VALUES ('good','ok',1),('own','ok',1),('private','ok',1),('inactive','ok',1),('deleted','ok',1),('deleted','gone',2),('oversize','large',1),('draft','draft',1),('empty','empty',1)`,
		`INSERT INTO agents VALUES ('good','Good agent','','instructions','{}','PUBLIC',null,null,now()),('bad','Bad agent','','instructions','{}','PUBLIC',null,null,now()),('missing','Missing dependency','','instructions','{}','PUBLIC',null,null,now()),('empty','Empty agent','','','{}','PUBLIC',null,null,now()),('private','Private agent','','instructions','{}','PRIVATE','other',null,now()),('linked','Linked','','','{"platformAgentId":"good"}','PRIVATE','viewer',null,now()),('broken','Broken','','','{"platformAgentId":"private"}','PRIVATE','viewer',null,now())`,
		`INSERT INTO agent_skill_bindings VALUES ('1','good','good',false,null),('2','good','private',true,null),('3','bad','private',false,null),('4','missing','missing',false,null)`,
	} {
		if _, err := conn.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	// No storage client: any attempt to read a ZIP would fail.
	for _, tc := range []struct {
		kind string
		want map[string]bool
	}{{"skills", map[string]bool{"good": true, "own": true}}, {"agents", map[string]bool{"good": true, "linked": true}}} {
		req := httptest.NewRequest("GET", "/", nil)
		req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "viewer"))
		rec := httptest.NewRecorder()
		ExecutionCatalogHandler(&svc.ServiceContext{DefaultDB: db}, tc.kind)(rec, req)
		var body struct {
			Data struct {
				List []struct {
					ID string `json:"id"`
				} `json:"list"`
			} `json:"data"`
		}
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &body) != nil {
			t.Fatal(rec.Code, rec.Body)
		}
		if len(body.Data.List) != len(tc.want) {
			t.Fatal(tc.kind, rec.Body)
		}
		for _, item := range body.Data.List {
			if !tc.want[item.ID] {
				t.Fatal(tc.kind, item.ID)
			}
		}
	}
}

func TestExecutionCatalogFailsClosed(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/", nil)
	ExecutionCatalogHandler(&svc.ServiceContext{}, "skills")(rec, req)
	if rec.Code != 401 {
		t.Fatal(rec.Code)
	}
	db, mock := newAgentFavoriteSQLMock(t)
	mock.ExpectQuery("SELECT.*skills").WillReturnError(errors.New("offline"))
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "viewer"))
	rec = httptest.NewRecorder()
	ExecutionCatalogHandler(&svc.ServiceContext{DefaultDB: db}, "agents")(rec, req)
	if rec.Code != 503 || strings.Contains(rec.Body.String(), "offline") {
		t.Fatal(rec.Code, rec.Body)
	}
}
