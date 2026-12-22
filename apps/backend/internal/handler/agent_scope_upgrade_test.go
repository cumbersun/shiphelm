package handler

import (
	"context"
	"errors"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAgentScopeUpgrade(t *testing.T) {
	for _, tc := range []struct {
		name, role, scope, extra string
		fail                     bool
		status                   int
	}{
		{"system", "is_system_admin", "PUBLIC", "{}", false, 200},
		{"super", "is_super_admin", "PUBLIC", "{}", false, 200},
		{"owner", "", "PUBLIC", "{}", false, 403},
		{"space", "is_space_admin", "PUBLIC", "{}", false, 403},
		{"invalid", "is_system_admin", "OTHER", "{}", false, 400},
		{"write failure", "is_system_admin", "PUBLIC", "{}", true, 500},
		{"linked", "is_system_admin", "PUBLIC", `{"platformAgentId":"source"}`, false, 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock := newAgentFavoriteSQLMock(t)
			rows := func(scope string) *sqlmock.Rows {
				return sqlmock.NewRows([]string{"id", "scope_type", "owner_user_id", "version", "extra"}).AddRow("a1", scope, "u1", "1.0.0", tc.extra)
			}
			mock.ExpectQuery(`SELECT .*FROM "agents"`).WillReturnRows(rows("PRIVATE"))
			if tc.status == 200 || tc.fail {
				mock.ExpectBegin()
				mock.ExpectQuery(`SELECT .*FROM "agents".*FOR UPDATE`).WillReturnRows(rows("PRIVATE"))
				update := mock.ExpectExec(`UPDATE "agents" SET "extra"=\$1,"scope_type"=\$2,"updated_at"=\$3 WHERE id = \$4`).WithArgs(sqlmock.AnyArg(), "PUBLIC", sqlmock.AnyArg(), "a1")
				if tc.fail {
					update.WillReturnError(errors.New("write failed"))
					mock.ExpectRollback()
				} else {
					update.WillReturnResult(sqlmock.NewResult(0, 1))
					mock.ExpectCommit()
					mock.ExpectQuery(`SELECT .*FROM "agents"`).WillReturnRows(rows("PUBLIC"))
				}
			}
			req := httptest.NewRequest(http.MethodPatch, "/api/agents/a1", strings.NewReader(`{"scopeType":"`+tc.scope+`"}`))
			req = pathvar.WithVars(req, map[string]string{"id": "a1"})
			ctx := context.WithValue(req.Context(), ctxkey.UserIDKey, "u1")
			ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{tc.role: true})
			rr := httptest.NewRecorder()
			PatchAgentHandler(&svc.ServiceContext{DefaultDB: db})(rr, req.WithContext(ctx))
			if rr.Code != tc.status {
				t.Fatalf("status=%d want=%d body=%s", rr.Code, tc.status, rr.Body.String())
			}
			if tc.status == 200 && (!strings.Contains(rr.Body.String(), `"scopeType":"PUBLIC"`) || !strings.Contains(rr.Body.String(), `"owner":"u1"`)) {
				t.Fatal(rr.Body.String())
			}
		})
	}
}
