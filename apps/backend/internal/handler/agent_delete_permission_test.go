package handler

import (
	"context"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDeleteAgentPermissionAndSoftDelete(t *testing.T) {
	for _, tc := range []struct {
		name, scope, owner     string
		system, space, allowed bool
	}{
		{"own private", "PRIVATE", "u1", false, false, true},
		{"own public", "PUBLIC", "u1", false, false, false},
		{"other public", "PUBLIC", "u2", false, false, false},
		{"space admin other", "PUBLIC", "u2", false, true, false},
		{"system private", "PRIVATE", "u2", true, false, true},
		{"system public", "PUBLIC", "u2", true, false, true},
		{"ownerless public", "PUBLIC", "", false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock := newAgentFavoriteSQLMock(t)
			mock.ExpectQuery(`SELECT .*FROM "agents"`).WillReturnRows(sqlmock.NewRows([]string{"id", "scope_type", "owner_user_id"}).AddRow("a1", tc.scope, tc.owner))
			if tc.allowed {
				mock.ExpectBegin()
				mock.ExpectExec(`UPDATE "agents" SET "deleted_at"=.+WHERE id = .+AND "agents"\."deleted_at" IS NULL`).WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectCommit()
			}
			req := httptest.NewRequest(http.MethodDelete, "/api/agents/a1", nil)
			req = pathvar.WithVars(req, map[string]string{"id": "a1"})
			ctx := context.WithValue(req.Context(), ctxkey.UserIDKey, "u1")
			ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": tc.system, "is_space_admin": tc.space})
			rr := httptest.NewRecorder()
			DeleteAgentHandler(&svc.ServiceContext{DefaultDB: db})(rr, req.WithContext(ctx))
			expected := 403
			if tc.allowed {
				expected = 200
			}
			if rr.Code != expected {
				t.Fatalf("status=%d want=%d body=%s", rr.Code, expected, rr.Body.String())
			}
		})
	}
}
