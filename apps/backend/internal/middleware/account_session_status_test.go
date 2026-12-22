package middleware

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
)

type sessionStatusUsers struct {
	model.UsersModel
	row      *model.Users
	fallback bool
}

func (f *sessionStatusUsers) FindOne(context.Context, string) (*model.Users, error) {
	if f.fallback {
		return nil, model.ErrNotFound
	}
	return f.row, nil
}
func (f *sessionStatusUsers) FindOneByUserKey(context.Context, string) (*model.Users, error) {
	return f.row, nil
}

func TestAccountStatusCheckedOnEveryPlatformSessionRequest(t *testing.T) {
	for _, fallback := range []bool{false, true} {
		for _, credential := range []string{"cookie", "bearer"} {
			for _, entry := range []string{"web", "agent"} {
				t.Run(entry+credential+map[bool]string{false: "ByID", true: "BySSO"}[fallback], func(t *testing.T) {
					user := &model.Users{Id: "user", Status: "ACTIVE"}
					users := &sessionStatusUsers{row: user, fallback: fallback}
					s := &svc.ServiceContext{AuthCenter: inspectionPlatformSession{userID: "user"}}
					s.UsersModel = users
					middleware := NewAuthMiddleware(s)
					if entry == "agent" {
						middleware = NewAgentMCPUserAuthMiddleware(s)
					}
					for _, tc := range []struct {
						name, status string
						deleted      bool
						want         int
					}{
						{"active", "ACTIVE", false, 204},
						{"disabled", "INACTIVE", false, 401},
						{"other disabled status", "DISABLED", false, 401},
						{"empty status", "", false, 401},
						{"soft deleted", "ACTIVE", true, 401},
						{"re-enabled same token", "ACTIVE", false, 204},
					} {
						user.Status = tc.status
						user.DeletedAt = sql.NullTime{Valid: tc.deleted}
						r := httptest.NewRequest("GET", "/api/user/me", nil)
						if credential == "cookie" {
							r.AddCookie(&http.Cookie{Name: "aicp_token", Value: "same-existing-session"})
						} else {
							r.Header.Set("Authorization", "Bearer same-existing-session")
						}
						w := httptest.NewRecorder()
						called := false
						middleware(func(w http.ResponseWriter, r *http.Request) { called = true; w.WriteHeader(204) })(w, r)
						if w.Code != tc.want || called != (tc.want == 204) {
							t.Fatalf("%s: status=%d called=%v", tc.name, w.Code, called)
						}
					}
				})
			}
		}
	}
}
