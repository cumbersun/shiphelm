package handler

import (
	"context"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestListAgentsSystemAdminVisibility(t *testing.T) {
	for _, tc := range []struct {
		name          string
		system, space bool
		owner         string
	}{
		{"system admin", true, false, "other-user"}, {"ordinary user", false, false, "viewer"}, {"space admin", false, true, "viewer"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock := newAgentFavoriteSQLMock(t)
			rows := sqlmock.NewRows([]string{"id", "scope_type", "owner_user_id", "extra"}).AddRow("a1", "PRIVATE", tc.owner, "{}")
			if tc.system {
				mock.ExpectQuery(`SELECT .*FROM "agents" WHERE deleted_at is null AND scope_type = \$1 AND "agents"\."deleted_at" IS NULL ORDER BY updated_at desc`).WithArgs("PRIVATE").WillReturnRows(rows)
			} else {
				mock.ExpectQuery(`SELECT .*FROM "agents" WHERE deleted_at is null AND scope_type = \$1 AND owner_user_id = \$2 AND "agents"\."deleted_at" IS NULL ORDER BY updated_at desc`).WithArgs("PRIVATE", "viewer").WillReturnRows(rows)
			}
			mock.ExpectQuery(`SELECT agent_id, user_id FROM "agent_favorites"`).WithArgs("a1").WillReturnRows(sqlmock.NewRows([]string{"agent_id", "user_id"}))
			mock.ExpectQuery(`SELECT .*FROM "agent_skill_bindings"`).WithArgs("a1").WillReturnRows(sqlmock.NewRows([]string{"agent_id", "skill_id"}))
			req := httptest.NewRequest(http.MethodGet, "/api/agents", nil)
			ctx := context.WithValue(req.Context(), ctxkey.UserIDKey, "viewer")
			ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": tc.system, "is_space_admin": tc.space})
			rr := httptest.NewRecorder()
			ListAgentsHandler(&svc.ServiceContext{DefaultDB: db})(rr, req.WithContext(ctx))
			if rr.Code != 200 || !strings.Contains(rr.Body.String(), `"owner":"`+tc.owner+`"`) {
				t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
			}
			expected := `"isOwned":true`
			if tc.system {
				expected = `"isOwned":false`
			}
			if !strings.Contains(rr.Body.String(), expected) {
				t.Fatalf("missing %s: %s", expected, rr.Body.String())
			}
		})
	}
}

func TestListAgentsHidesOtherUsersReferences(t *testing.T) {
	for _, tc := range []struct {
		name, owner, extra string
		visible, linked    bool
	}{
		{"other original", "other", "{}", true, false},
		{"other reference", "other", `{"platformAgentId":"source"}`, false, true},
		{"own reference", "viewer", `{"platformAgentId":"source"}`, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock := newAgentFavoriteSQLMock(t)
			mock.ExpectQuery(`SELECT .*FROM "agents"`).WithArgs("PRIVATE").WillReturnRows(sqlmock.NewRows([]string{"id", "scope_type", "owner_user_id", "extra"}).AddRow("a1", "PRIVATE", tc.owner, tc.extra))
			if tc.visible {
				mock.ExpectQuery(`SELECT agent_id, user_id FROM "agent_favorites"`).WithArgs("a1").WillReturnRows(sqlmock.NewRows([]string{"agent_id", "user_id"}))
				skillAgentID := "a1"
				if tc.linked {
					mock.ExpectQuery(`SELECT .*FROM "agents"`).WithArgs("source").WillReturnRows(sqlmock.NewRows([]string{"id", "name", "scope_type", "extra"}).AddRow("source", "Source Agent", "PUBLIC", "{}"))
					skillAgentID = "source"
				}
				mock.ExpectQuery(`SELECT .*FROM "agent_skill_bindings"`).WithArgs(skillAgentID).WillReturnRows(sqlmock.NewRows([]string{"agent_id", "skill_id"}))
			}
			req := httptest.NewRequest(http.MethodGet, "/api/agents", nil)
			ctx := context.WithValue(req.Context(), ctxkey.UserIDKey, "viewer")
			ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
			rr := httptest.NewRecorder()
			ListAgentsHandler(&svc.ServiceContext{DefaultDB: db})(rr, req.WithContext(ctx))
			if rr.Code != 200 {
				t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
			}
			if strings.Contains(rr.Body.String(), `"id":"a1"`) != tc.visible {
				t.Fatalf("visibility mismatch: %s", rr.Body.String())
			}
			if tc.visible && tc.linked && !strings.Contains(rr.Body.String(), `"readOnly":true`) {
				t.Fatalf("own reference must remain read-only: %s", rr.Body.String())
			}
		})
	}
}
