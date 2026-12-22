package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

func TestPutAgentSkillsPersistsEnabledState(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		disabled   bool
	}{
		{"disable", `{"skillIds":["s1"],"disabledSkillIds":["s1"]}`, true},
		{"enable", `{"skillIds":["s1"],"disabledSkillIds":[]}`, false},
		{"legacy preserves disabled", `{"skillIds":["s1"]}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock := newAgentFavoriteSQLMock(t)
			mock.ExpectQuery(`SELECT .*FROM "agents"`).WillReturnRows(sqlmock.NewRows([]string{"id", "scope_type", "owner_user_id"}).AddRow("a1", "PRIVATE", "u1"))
			mock.ExpectBegin()
			mock.ExpectQuery(`SELECT .*FROM "agent_skill_bindings"`).WillReturnRows(sqlmock.NewRows([]string{"skill_id", "disabled"}).AddRow("s1", true))
			mock.ExpectQuery(`SELECT .*FROM "agents".*FOR UPDATE`).WillReturnRows(sqlmock.NewRows([]string{"id", "version", "extra"}).AddRow("a1", "1.0.0", "{}"))
			if tc.name == "enable" {
				mock.ExpectExec(`UPDATE "agents"`).WillReturnResult(sqlmock.NewResult(0, 1))
			}
			mock.ExpectExec(`UPDATE "agent_skill_bindings"`).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectQuery(`SELECT .*FROM "skills"`).WillReturnRows(sqlmock.NewRows([]string{"id", "skill_key"}).AddRow("s1", "architect"))
			mock.ExpectExec(`INSERT INTO "agent_skill_bindings"`).WithArgs(tc.disabled, sqlmock.AnyArg(), "a1", "s1", "architect", 1, nil).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectCommit()
			req := httptest.NewRequest(http.MethodPut, "/api/agents/a1/skills", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			req = pathvar.WithVars(req, map[string]string{"id": "a1"})
			req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "u1"))
			recorder := httptest.NewRecorder()
			PutAgentSkillsHandler(&svc.ServiceContext{DefaultDB: db})(recorder, req)
			if recorder.Code != 200 {
				t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestListAgentSkillsIncludesDisabledBindings(t *testing.T) {
	db, mock := newAgentFavoriteSQLMock(t)
	mock.ExpectQuery(`SELECT .*FROM "agents"`).WillReturnRows(sqlmock.NewRows([]string{"id", "scope_type", "owner_user_id"}).AddRow("a1", "PRIVATE", "u1"))
	mock.ExpectQuery(`SELECT .*FROM "agent_skill_bindings"`).WillReturnRows(sqlmock.NewRows([]string{"agent_id", "skill_id", "disabled"}).AddRow("a1", "s1", true))
	mock.ExpectQuery(`SELECT .*FROM "skills"`).WillReturnRows(sqlmock.NewRows([]string{"id", "skill_key", "name"}).AddRow("s1", "architect", "Architect"))
	req := httptest.NewRequest(http.MethodGet, "/api/agents/a1/skills", nil)
	req = pathvar.WithVars(req, map[string]string{"id": "a1"})
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "u1"))
	recorder := httptest.NewRecorder()
	ListAgentSkillsHandler(&svc.ServiceContext{DefaultDB: db})(recorder, req)
	var result struct {
		Data listAgentSkillsResp `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if recorder.Code != 200 || len(result.Data.List) != 1 || result.Data.List[0].Enabled || result.Data.List[0].SkillID != "s1" {
		t.Fatalf("response=%s", recorder.Body.String())
	}
}
