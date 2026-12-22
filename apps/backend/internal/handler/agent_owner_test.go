package handler

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
)

type agentOwnerUsersStub struct {
	model.UsersModel
	t   *testing.T
	err error
}

func (s agentOwnerUsersStub) FindByIDs(_ context.Context, ids []string) ([]*model.Users, error) {
	if !reflect.DeepEqual(ids, []string{"creator"}) {
		s.t.Fatalf("unexpected owner lookup: %v", ids)
	}
	return []*model.Users{{Username: "Original Creator", AvatarURL: sql.NullString{String: "https://example.com/avatar.png", Valid: true}}}, s.err
}

func TestPlatformAgentListPreservesCreator(t *testing.T) {
	for _, tc := range []struct {
		name, owner, want string
		err               error
	}{
		{"creator", "creator", "Original Creator", nil},
		{"lookup failure", "creator", "creator", errors.New("users unavailable")},
		{"system agent", "", "Gate Codrive", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock := newAgentFavoriteSQLMock(t)
			mock.ExpectQuery(`SELECT .*FROM "agents"`).WithArgs("PUBLIC").WillReturnRows(sqlmock.NewRows([]string{"id", "scope_type", "owner_user_id", "extra"}).AddRow("a1", "PUBLIC", tc.owner, "{}"))
			mock.ExpectQuery(`SELECT agent_id, user_id FROM "agent_favorites"`).WithArgs("a1").WillReturnRows(sqlmock.NewRows([]string{"agent_id", "user_id"}))
			mock.ExpectQuery(`SELECT .*FROM "agent_skill_bindings"`).WithArgs("a1").WillReturnRows(sqlmock.NewRows([]string{"agent_id", "skill_id"}))
			req := httptest.NewRequest(http.MethodGet, "/api/platform-agents", nil)
			req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "admin"))
			rr := httptest.NewRecorder()
			ListPlatformAgentsHandler(&svc.ServiceContext{DefaultDB: db, ModelStores: svc.ModelStores{UsersModel: agentOwnerUsersStub{t: t, err: tc.err}}})(rr, req)
			if rr.Code != 200 || !strings.Contains(rr.Body.String(), `"owner":"`+tc.want+`"`) {
				t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
			}
			if tc.owner != "" && tc.err == nil && !strings.Contains(rr.Body.String(), `"ownerAvatarUrl":"https://example.com/avatar.png"`) {
				t.Fatalf("missing creator avatar: %s", rr.Body.String())
			}
		})
	}
}
