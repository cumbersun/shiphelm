package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/localconversation"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestExecutionAgentBindingResolver(t *testing.T) {
	for _, linked := range []bool{false, true} {
		db, mock := newAgentFavoriteSQLMock(t)
		extra, source := "{}", "selected"
		if linked {
			extra, source = `{"platformAgentId":"source"}`, "source"
		}
		// Public use does not require permission to manage the Agent.
		mock.ExpectQuery(`SELECT .*FROM "agents".*scope_type`).WithArgs("selected", "PUBLIC", "PRIVATE", "viewer", 1).WillReturnRows(sqlmock.NewRows([]string{"id", "name", "instruction", "extra"}).AddRow("selected", "Selected", "instruction", extra))
		if linked {
			mock.ExpectQuery(`SELECT .*FROM "agents".*scope_type`).WithArgs("source", "PUBLIC", "PRIVATE", "viewer", 1).WillReturnRows(sqlmock.NewRows([]string{"id", "name", "instruction"}).AddRow("source", "Source", "instruction"))
		}
		mock.ExpectQuery(`SELECT .*FROM "agent_skill_bindings".*deleted_at is null and agent_id = \$1 and disabled = false.*ORDER BY sort_order asc, id asc`).WithArgs(source).WillReturnRows(sqlmock.NewRows([]string{"skill_id"}).AddRow("enabled"))
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		got, err := platformInstructionResolver(req, &svc.ServiceContext{DefaultDB: db}, "viewer")(req.Context(), "agent", "selected")
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(got)
		if !strings.Contains(string(raw), `"skill_ids":["enabled"]`) || got.ID != source {
			t.Fatalf("wrong dependency snapshot %s", raw)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestExecutionAgentBindingsPostgreSQL(t *testing.T) {
	dsn := os.Getenv("LOCAL_CONVERSATION_POSTGRES_TEST_DSN")
	if dsn == "" {
		t.Skip("dedicated test PostgreSQL required")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	// Temporary tables only, isolated from application data and removed on close.
	for _, query := range []string{
		`CREATE TEMP TABLE agents(id text primary key, name text, instruction text, extra jsonb, scope_type text, owner_user_id text, deleted_at timestamptz)`,
		`CREATE TEMP TABLE agent_skill_bindings(id text primary key, agent_id text, skill_id text, disabled boolean, sort_order int, deleted_at timestamptz)`,
		`INSERT INTO agents VALUES ('source','Source','instruction','{}','PUBLIC',null,null),('selected','Linked','','{"platformAgentId":"source"}','PRIVATE','viewer',null)`,
		`INSERT INTO agent_skill_bindings VALUES ('1','source','enabled',false,1,null),('2','source','disabled',true,2,null),('3','source','deleted',false,3,now()),('4','selected','stale-local',false,4,null)`,
	} {
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	orm, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/", nil)
	resolve := platformInstructionResolver(req, &svc.ServiceContext{DefaultDB: orm}, "viewer")
	for _, id := range []string{"source", "selected"} {
		snapshot, err := resolve(req.Context(), "agent", id)
		if err != nil || snapshot.ID != "source" || len(snapshot.SkillIDs) != 1 || snapshot.SkillIDs[0] != "enabled" {
			t.Fatalf("snapshot=%+v err=%v", snapshot, err)
		}
	}
	if _, err := db.Exec(`UPDATE agents SET scope_type='PRIVATE',owner_user_id='other' WHERE id='source'`); err != nil {
		t.Fatal(err)
	}
	if _, err := resolve(req.Context(), "agent", "selected"); err == nil {
		t.Fatal("linked Agent bypassed source permissions")
	}
}

func TestExecutionAgentContextPreflight(t *testing.T) {
	for _, outcome := range []string{"ok", "denied", "no package", "unauthenticated"} {
		t.Run(outcome, func(t *testing.T) {
			service := &executionServiceFake{}
			h := NewExecutionHandler(service)
			revoked := false
			h.contextResolver = func(_ *http.Request, user string) localconversation.InstructionResolver {
				if user != "viewer" {
					t.Fatal("wrong user")
				}
				return func(_ context.Context, kind, id string) (localconversation.InstructionSnapshot, error) {
					if kind == "agent" {
						var snapshot localconversation.InstructionSnapshot
						_ = json.Unmarshal([]byte(`{"id":"agent","content":"secret instruction","skill_ids":["dependency"]}`), &snapshot)
						return snapshot, nil
					}
					if outcome == "denied" || revoked {
						return localconversation.InstructionSnapshot{}, errors.New("private")
					}
					if outcome == "no package" {
						return localconversation.InstructionSnapshot{}, nil
					}
					return localconversation.InstructionSnapshot{ID: id, Name: "Dependency", Package: &protocol.SkillRef{SkillID: id, Source: "platform", Version: "1", Digest: strings.Repeat("a", 64), PackageObjectID: "secret-object"}}, nil
				}
			}
			req := pathvar.WithVars(httptest.NewRequest("GET", "/api/execution/agents/agent/context", nil), map[string]string{"agent_id": "agent"})
			if outcome != "unauthenticated" {
				req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "viewer"))
			}
			rec := httptest.NewRecorder()
			h.AgentContext(rec, req)
			if outcome == "ok" {
				if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"id":"dependency"`) || !strings.Contains(rec.Body.String(), `"name":"Dependency"`) {
					t.Fatal(rec.Code, rec.Body)
				}
				if strings.Contains(rec.Body.String(), "secret") || strings.Contains(rec.Body.String(), "download_url") {
					t.Fatal("preflight leaked private execution snapshot")
				}
				// A successful preview is not authorization for a later send.
				revoked = true
				send := httptest.NewRequest("POST", "/api/execution/conversations", strings.NewReader(`{"initial_content":"hello","client_request_id":"00000000-0000-0000-0000-000000000031","agent_id":"agent"}`))
				send = send.WithContext(context.WithValue(send.Context(), ctxkey.UserIDKey, "viewer"))
				failed := httptest.NewRecorder()
				h.CreateConversation(failed, send)
				if failed.Code != 400 || service.gotUser != "" || !strings.Contains(failed.Body.String(), "agent_skill_unavailable") {
					t.Fatal("send trusted stale preflight", failed.Code, failed.Body)
				}
			} else if outcome == "unauthenticated" {
				if rec.Code != 401 {
					t.Fatal(rec.Code)
				}
			} else if rec.Code != 400 {
				t.Fatal("dependency failure accepted", rec.Code, rec.Body)
			}
		})
	}
}
