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
	"github.com/zeromicro/go-zero/rest/pathvar"
)

func TestPatchAgentRollsBackConfigWhenSkillUpdateFails(t *testing.T) {
	for _, failure := range []string{"delete", "insert"} {
		t.Run(failure, func(t *testing.T) {
			db, mock := newAgentFavoriteSQLMock(t)
			mock.ExpectQuery(`SELECT .*FROM "agents"`).WillReturnRows(sqlmock.NewRows([]string{"id", "scope_type", "owner_user_id", "version", "extra"}).AddRow("a1", "PRIVATE", "u1", "1.0.0", "{}"))
			mock.ExpectBegin()
			mock.ExpectQuery(`SELECT .*FROM "agent_skill_bindings"`).WillReturnRows(sqlmock.NewRows([]string{"skill_id", "disabled"}))
			mock.ExpectQuery(`SELECT .*FROM "agents".*FOR UPDATE`).WillReturnRows(sqlmock.NewRows([]string{"id", "version", "extra"}).AddRow("a1", "1.0.0", "{}"))
			mock.ExpectExec(`UPDATE "agents"`).WillReturnResult(sqlmock.NewResult(0, 1))
			body := `{"instruction":"new","skillIds":[]}`
			if failure == "delete" {
				mock.ExpectExec(`UPDATE "agent_skill_bindings"`).WillReturnError(errors.New("binding update failed"))
			} else {
				body = `{"instruction":"new","skillIds":["s1"]}`
				mock.ExpectExec(`UPDATE "agent_skill_bindings"`).WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectQuery(`SELECT .*FROM "skills"`).WillReturnRows(sqlmock.NewRows([]string{"id", "skill_key"}).AddRow("s1", "architect"))
				mock.ExpectExec(`INSERT INTO "agent_skill_bindings"`).WillReturnError(errors.New("binding update failed"))
			}
			mock.ExpectRollback()
			req := httptest.NewRequest(http.MethodPatch, "/api/agents/a1", strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req = pathvar.WithVars(req, map[string]string{"id": "a1"})
			req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "u1"))
			recorder := httptest.NewRecorder()
			PatchAgentHandler(&svc.ServiceContext{DefaultDB: db})(recorder, req)
			if recorder.Code != 500 || !strings.Contains(recorder.Body.String(), "binding update failed") {
				t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
			}
		})
	}
}

func TestPatchAgentCommitsConfigAndSkillsTogether(t *testing.T) {
	db, mock := newAgentFavoriteSQLMock(t)
	rows := func(instruction, extra string) *sqlmock.Rows {
		return sqlmock.NewRows([]string{"id", "scope_type", "owner_user_id", "version", "extra", "instruction"}).AddRow("a1", "PRIVATE", "u1", "1.0.0", extra, instruction)
	}
	mock.ExpectQuery(`SELECT .*FROM "agents"`).WillReturnRows(rows("old", "{}"))
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .*FROM "agent_skill_bindings"`).WillReturnRows(sqlmock.NewRows([]string{"skill_id", "disabled"}).AddRow("s1", true))
	mock.ExpectQuery(`SELECT .*FROM "agents".*FOR UPDATE`).WillReturnRows(rows("old", "{}"))
	mock.ExpectExec(`UPDATE "agents".*"version"=`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE "agent_skill_bindings"`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`SELECT .*FROM "skills"`).WillReturnRows(sqlmock.NewRows([]string{"id", "skill_key"}).AddRow("s1", "architect"))
	mock.ExpectExec(`INSERT INTO "agent_skill_bindings"`).WithArgs(true, sqlmock.AnyArg(), "a1", "s1", "architect", 1, nil).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	mock.ExpectQuery(`SELECT .*FROM "agents"`).WillReturnRows(sqlmock.NewRows([]string{"id", "scope_type", "owner_user_id", "version", "extra", "instruction"}).AddRow("a1", "PRIVATE", "u1", "2.0.0", `{"change_logs":[{"version":"2.0.0","note":"更新 Agent 配置及关联 Skills","createdAt":1}]}`, "new"))
	req := httptest.NewRequest(http.MethodPatch, "/api/agents/a1", strings.NewReader(`{"instruction":"new","skillIds":["s1"],"version":"2.0.0"}`))
	req.Header.Set("Content-Type", "application/json")
	req = pathvar.WithVars(req, map[string]string{"id": "a1"})
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "u1"))
	recorder := httptest.NewRecorder()
	PatchAgentHandler(&svc.ServiceContext{DefaultDB: db})(recorder, req)
	if recorder.Code != 200 || !strings.Contains(recorder.Body.String(), `"instruction":"new"`) || !strings.Contains(recorder.Body.String(), `"version":"2.0.0"`) || !strings.Contains(recorder.Body.String(), `"changeLogs"`) {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestPatchAgentInstructionChangeReturnsIncrementedVersion(t *testing.T) {
	db, mock := newAgentFavoriteSQLMock(t)
	rows := func(version, instruction, extra string) *sqlmock.Rows {
		return sqlmock.NewRows([]string{"id", "scope_type", "owner_user_id", "version", "instruction", "extra"}).AddRow("a1", "PRIVATE", "u1", version, instruction, extra)
	}
	mock.ExpectQuery(`SELECT .*FROM "agents"`).WillReturnRows(rows("1.2.3", "old", "{}"))
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .*FROM "agents".*FOR UPDATE`).WillReturnRows(rows("1.2.3", "old", "{}"))
	mock.ExpectExec(`UPDATE "agents" SET "extra"=\$1,"instruction"=\$2,"version"=\$3,"updated_at"=\$4 WHERE id = \$5`).WithArgs(incrementedVersionHistoryArgument{}, "new", "1.2.4", sqlmock.AnyArg(), "a1").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	mock.ExpectQuery(`SELECT .*FROM "agents"`).WillReturnRows(rows("1.2.4", "new", `{"change_logs":[{"version":"1.2.4","note":"更新 Agent 配置","createdAt":1}]}`))
	req := httptest.NewRequest(http.MethodPatch, "/api/agents/a1", strings.NewReader(`{"instruction":"new"}`))
	req.Header.Set("Content-Type", "application/json")
	req = pathvar.WithVars(req, map[string]string{"id": "a1"})
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "u1"))
	recorder := httptest.NewRecorder()
	PatchAgentHandler(&svc.ServiceContext{DefaultDB: db})(recorder, req)
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `"version":"1.2.4"`) || !strings.Contains(recorder.Body.String(), `"changeLogs":[{"version":"1.2.4"`) {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}
