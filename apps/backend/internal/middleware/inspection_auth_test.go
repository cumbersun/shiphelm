package middleware

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/inspectionauth"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/testutil/inspectionstore"
)

type inspectionUsersFake struct {
	model.UsersModel
	row       *model.Users
	err       error
	requested string
}

func TestInspectionAuthRejectsInvalidIdentityBeforeAnyBypass(t *testing.T) {
	token, hash, err := inspectionauth.GenerateToken()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name                       string
		enabled, credentialEnabled bool
		status                     string
		deleted                    bool
		dbErr                      error
		missingDB                  bool
		headerUser                 string
		bearer                     string
		want                       int
	}{
		{name: "unknown", enabled: true, credentialEnabled: true, status: "ACTIVE", bearer: "insp_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", want: 401},
		{name: "malformed", enabled: true, credentialEnabled: true, bearer: "insp_bad", want: 401},
		{name: "disabled globally", credentialEnabled: true, want: 401},
		{name: "disabled credential", enabled: true, want: 401},
		{name: "missing user", enabled: true, credentialEnabled: true, dbErr: model.ErrNotFound, want: 401},
		{name: "inactive user", enabled: true, credentialEnabled: true, status: "INACTIVE", want: 401},
		{name: "deleted user", enabled: true, credentialEnabled: true, status: "ACTIVE", deleted: true, want: 401},
		{name: "db failure", enabled: true, credentialEnabled: true, dbErr: errors.New("database offline"), want: 503},
		{name: "db missing", enabled: true, credentialEnabled: true, missingDB: true, want: 503},
		{name: "spoofed user", enabled: true, credentialEnabled: true, status: "ACTIVE", headerUser: "another-user", want: 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			users := &inspectionUsersFake{row: &model.Users{Id: "11111111-1111-4111-8111-111111111111", Status: tc.status, DeletedAt: sql.NullTime{Valid: tc.deleted}}, err: tc.dbErr}
			s := &svc.ServiceContext{Config: config.Config{
				Auth:           config.AuthConfig{DisableMiddleware: true, HookUserId: "must-not-fall-back"},
				InspectionAuth: inspectionauth.Config{Enabled: tc.enabled},
			}}
			s.InspectionCredentials, _, _ = inspectionstore.New(inspectionauth.Credential{ID: "api", UserID: users.row.Id, TokenHash: hash, Enabled: tc.credentialEnabled})
			if !tc.missingDB {
				s.UsersModel = users
			}
			r := httptest.NewRequest("GET", "/api/user/me", nil)
			bearer := tc.bearer
			if bearer == "" {
				bearer = token
			}
			r.Header.Set("Authorization", "Bearer "+bearer)
			r.Header.Set("X-User-Id", tc.headerUser)
			r.AddCookie(&http.Cookie{Name: "aicp_token", Value: "valid-cookie"})
			w := httptest.NewRecorder()
			NewAuthMiddleware(s)(func(http.ResponseWriter, *http.Request) { t.Fatal("rejected credential reached handler") })(w, r)
			if w.Code != tc.want {
				t.Fatalf("status=%d want=%d body=%s", w.Code, tc.want, w.Body.String())
			}
		})
	}
}

func TestInspectionAuthRedactsCredentialBeforeOuterHTTPErrorLogging(t *testing.T) {
	r := httptest.NewRequest("GET", "/api/user/me", nil)
	r.Header.Set("Authorization", "Bearer insp_do-not-log-this")
	w := httptest.NewRecorder()
	NewAuthMiddleware(&svc.ServiceContext{})(func(http.ResponseWriter, *http.Request) { t.Fatal("unexpected handler call") })(w, r)
	// go-zero logs the original request headers after our middleware returns.
	if strings.Contains(r.Header.Get("Authorization"), "insp_") {
		t.Fatal("outer HTTP logger can see the inspection secret")
	}
}

func (f *inspectionUsersFake) FindOne(_ context.Context, id string) (*model.Users, error) {
	f.requested = id
	return f.row, f.err
}

func TestInspectionAuthUsesConfiguredUserWithoutPlatformSession(t *testing.T) {
	token, hash, err := inspectionauth.GenerateToken()
	if err != nil {
		t.Fatal(err)
	}
	users := &inspectionUsersFake{row: &model.Users{Id: "11111111-1111-4111-8111-111111111111", UserKey: "inspection:api", Status: "ACTIVE"}}
	s := &svc.ServiceContext{
		Config:     config.Config{InspectionAuth: inspectionauth.Config{Enabled: true}},
		AuthCenter: fakeAuthCenter{verifyErr: errors.New("SSO must not be used")},
	}
	s.InspectionCredentials, _, _ = inspectionstore.New(inspectionauth.Credential{ID: "api", UserID: users.row.Id, TokenHash: hash, Enabled: true})
	s.UsersModel = users
	for _, method := range []string{"GET", "POST", "PUT", "PATCH", "DELETE"} {
		t.Run(method, func(t *testing.T) {
			h := NewAuthMiddleware(s)(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer "+token {
					t.Fatal("downstream request lost credential")
				}
				if r.Context().Value(ctxkey.UserIDKey) != users.row.Id {
					t.Fatal("wrong user")
				}
				if r.Context().Value(ctxkey.AgentMCPAuthKey) != nil || r.Context().Value(ctxkey.SessionIDKey) != nil {
					t.Fatal("unexpected MCP/session identity")
				}
				w.WriteHeader(http.StatusNoContent)
			})
			r := httptest.NewRequest(method, "/api/projects/example", nil)
			r.Header.Set("Authorization", "Bearer "+token)
			r.AddCookie(&http.Cookie{Name: "aicp_token", Value: "stale-cookie"})
			w := httptest.NewRecorder()
			h(w, r)
			if w.Code != http.StatusNoContent || users.requested != users.row.Id {
				t.Fatalf("status=%d user=%q body=%s", w.Code, users.requested, w.Body.String())
			}
			if w.Header().Get("Set-Cookie") != "" {
				t.Fatal("must not create/refresh a login session")
			}
		})
	}
}

type inspectionMemberRoles struct{}

func (inspectionMemberRoles) IsSystemAdmin(context.Context, string) (bool, error) { return false, nil }
func (inspectionMemberRoles) IsSpaceAdmin(context.Context, string, string) (bool, error) {
	return false, nil
}
func (inspectionMemberRoles) IsSpaceOwner(context.Context, string, string) (bool, error) {
	return false, nil
}
func (inspectionMemberRoles) ListSpaceAdminSpaceIDs(context.Context, string) ([]string, error) {
	return nil, nil
}

type inspectionMemberGroups struct{ model.UserGroupMembersModel }

func (inspectionMemberGroups) FindUserGroupIDsBySpace(context.Context, string, string) ([]string, error) {
	return nil, nil
}
func (inspectionMemberGroups) FindUserGroupIDs(context.Context, string) ([]string, error) {
	return nil, nil
}

type inspectionMemberScope struct{ repo.BusinessScopeRepo }

func (inspectionMemberScope) GetBusinessIDsByUserID(context.Context, string) ([]string, error) {
	return nil, nil
}
func (inspectionMemberScope) GetSpaceIDsByBusinessIDs(context.Context, []string) ([]string, error) {
	return nil, nil
}
func (inspectionMemberScope) GetDefaultSpaceIDs(context.Context) ([]string, error) { return nil, nil }

type inspectionPlatformSession struct {
	fakeAuthCenter
	userID string
}

func (s inspectionPlatformSession) VerifyToken(context.Context, string) (string, string, string, error) {
	return "ordinary-user", "session", s.userID, nil
}

func TestInspectionAuthPreservesRealPermissionMiddlewareResults(t *testing.T) {
	token, hash, err := inspectionauth.GenerateToken()
	if err != nil {
		t.Fatal(err)
	}
	const uid = "11111111-1111-4111-8111-111111111111"
	s := &svc.ServiceContext{Config: config.Config{InspectionAuth: inspectionauth.Config{Enabled: true}},
		AuthCenter: inspectionPlatformSession{userID: uid}, RoleAssignmentsModel: inspectionMemberRoles{}, BusinessScopeRepo: inspectionMemberScope{},
	}
	s.InspectionCredentials, _, _ = inspectionstore.New(inspectionauth.Credential{ID: "api", UserID: uid, TokenHash: hash, Enabled: true})
	s.UsersModel = &inspectionUsersFake{row: &model.Users{Id: uid, Status: "ACTIVE"}}
	s.UserGroupMembersModel = inspectionMemberGroups{}
	for _, tc := range []struct {
		path string
		want int
	}{
		{"/api/agents", 204},
		{"/api/unconfigured-business-operation", 403},
	} {
		for _, bearer := range []string{"platform-session", token} {
			r := httptest.NewRequest("GET", tc.path+"?spaceId=22222222-2222-4222-8222-222222222222", nil)
			r.Header.Set("Authorization", "Bearer "+bearer)
			w := httptest.NewRecorder()
			next := func(w http.ResponseWriter, r *http.Request) {
				data, _ := r.Context().Value(ctxkey.PermissionDataKey).(map[string]interface{})
				if data["is_system_admin"] != false || data["is_space_admin"] != false {
					t.Fatal("ordinary member unexpectedly elevated")
				}
				w.WriteHeader(204)
			}
			NewAuthMiddleware(s)(NewPermissionMiddleware(s)(next))(w, r)
			if w.Code != tc.want {
				t.Fatalf("path=%s status=%d want=%d body=%s", tc.path, w.Code, tc.want, w.Body.String())
			}
		}
	}
}

func TestInspectionAuthStorageFailuresReturn503(t *testing.T) {
	token, hash, _ := inspectionauth.GenerateToken()
	for _, failure := range []string{"redis read", "mongo read", "redis fill", "missing service"} {
		t.Run(failure, func(t *testing.T) {
			service, repo, cache := inspectionstore.New(inspectionauth.Credential{ID: "credential", TokenHash: hash, Enabled: true})
			problem := errors.New("dependency offline")
			switch failure {
			case "redis read":
				cache.ReadErr = problem
			case "mongo read":
				repo.Err = problem
			case "redis fill":
				cache.WriteErr = problem
			case "missing service":
				service = nil
			}
			s := &svc.ServiceContext{InspectionCredentials: service, Config: config.Config{InspectionAuth: inspectionauth.Config{Enabled: true}}}
			r := httptest.NewRequest("GET", "/api/user/me", nil)
			r.Header.Set("Authorization", "Bearer "+token)
			w := httptest.NewRecorder()
			NewAuthMiddleware(s)(func(http.ResponseWriter, *http.Request) { t.Fatal("unverified token passed") })(w, r)
			if w.Code != 503 {
				t.Fatalf("status=%d", w.Code)
			}
		})
	}
}
