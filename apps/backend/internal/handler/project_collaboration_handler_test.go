package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/glebarez/sqlite"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/gorm"
)

type collaborationPoolStub struct {
	businessID string
	queries    *[]repo.ResourcePoolPeopleQuery
}

func (s collaborationPoolStub) ListPeople(_ context.Context, query repo.ResourcePoolPeopleQuery) (repo.ResourcePoolPeopleResult, error) {
	if s.queries != nil {
		*s.queries = append(*s.queries, query)
	}
	role := "PD"
	businessID := s.businessID
	if len(query.BusinessIDs) > 0 {
		businessID = query.BusinessIDs[0]
	}
	return repo.ResourcePoolPeopleResult{List: []repo.ResourcePoolPerson{{UserID: "33333333-3333-4333-8333-333333333333", Name: "PD user", Role: &role, Businesses: []repo.ResourcePoolBusinessRef{{ID: businessID}, {ID: "55555555-5555-4555-8555-555555555555"}}, OwnerBusinesses: []repo.ResourcePoolBusinessRef{{ID: businessID, IsOwner: true}, {ID: "55555555-5555-4555-8555-555555555555", IsOwner: true}}}}}, nil
}
func (s collaborationPoolStub) Options(context.Context, bool) (repo.ResourcePoolOptions, error) {
	return repo.ResourcePoolOptions{}, nil
}

func TestProjectCollaborationHandlerParsesPathsAndBody(t *testing.T) {
	for _, tc := range []struct {
		action string
		vars   map[string]string
		body   string
		want   int
	}{
		{"list", map[string]string{"id": "p"}, "", http.StatusInternalServerError},
		{"add", map[string]string{"id": "p", "businessId": "b"}, "", http.StatusInternalServerError},
		{"role", map[string]string{"id": "p", "businessId": "b", "roleKey": "PD"}, `{"users":[]}`, http.StatusInternalServerError},
		{"role", map[string]string{"id": "p", "businessId": "b", "roleKey": "PD"}, `{}`, http.StatusBadRequest},
	} {
		r := pathvar.WithVars(httptest.NewRequest(http.MethodGet, "/", strings.NewReader(tc.body)), tc.vars)
		w := httptest.NewRecorder()
		ProjectCollaborationHandler(&svc.ServiceContext{}, tc.action)(w, r)
		if w.Code != tc.want {
			t.Errorf("%s: status %d, want %d; body %s", tc.action, w.Code, tc.want, w.Body.String())
		}
	}
}

func TestCollaborationBusinessManagementPermission(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:collaboration-permission?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		`CREATE TABLE projects (id TEXT PRIMARY KEY, business_id TEXT, lead_business_id TEXT, deleted_at DATETIME)`,
		`CREATE TABLE project_business (project_id TEXT, business_id TEXT, created_at DATETIME, PRIMARY KEY(project_id,business_id))`,
		`INSERT INTO projects (id) VALUES ('11111111-1111-4111-8111-111111111111')`,
		`CREATE TABLE users (id TEXT PRIMARY KEY, username TEXT, avatar_url TEXT)`,
		`CREATE TABLE spaces (id TEXT PRIMARY KEY, name TEXT)`,
		`CREATE TABLE space_business (space_id TEXT, business_id TEXT, deleted_at DATETIME)`,
		`CREATE TABLE business (id TEXT PRIMARY KEY, name TEXT, status TEXT, deleted_at DATETIME, parent_id TEXT)`,
		`CREATE TABLE resource_pool_business_owners (user_id TEXT, business_id TEXT, PRIMARY KEY(user_id,business_id))`,
		`CREATE TABLE project_collaboration_businesses (project_id TEXT, business_id TEXT, business_name_snapshot TEXT NOT NULL DEFAULT '', roles TEXT NOT NULL DEFAULT '[]', created_at DATETIME, updated_at DATETIME, PRIMARY KEY(project_id,business_id))`,
		`CREATE TABLE project_members (project_id TEXT, user_id TEXT, role_id TEXT, member_type TEXT, deleted_at DATETIME)`,
		`CREATE TABLE roles (id TEXT, role_key TEXT, deleted_at DATETIME)`,
		`INSERT INTO roles VALUES ('pmo','PMO',NULL), ('pd','PD',NULL)`,
		`INSERT INTO project_members VALUES ('11111111-1111-4111-8111-111111111111','pmo-user','pmo','OWNER',NULL), ('11111111-1111-4111-8111-111111111111','pd-user','pd','OWNER',NULL), ('other-project','other-pmo','pmo','OWNER',NULL), ('11111111-1111-4111-8111-111111111111','participant-pmo','pmo','PARTICIPANT',NULL)`,
		`INSERT INTO business VALUES ('22222222-2222-4222-8222-222222222222','业务线','ACTIVE',NULL,NULL)`,
	} {
		if err := db.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	projectID := "11111111-1111-4111-8111-111111111111"
	businessID := "22222222-2222-4222-8222-222222222222"
	projectRepo := newFakeProjectRepository()
	projectRepo.seedProject(repo.ProjectRecord{ID: projectID, SpaceID: "s"})
	s := &svc.ServiceContext{DefaultDB: db, ProjectRepo: projectRepo, ResourcePoolPeopleRepo: collaborationPoolStub{businessID: businessID}}
	for _, tc := range []struct {
		name, user     string
		admin, allowed bool
	}{
		{"super admin", "admin", true, true}, {"project PMO", "pmo-user", false, true}, {"project PD", "pd-user", false, false}, {"other project PMO", "other-pmo", false, false}, {"participant PMO", "participant-pmo", false, false}, {"ordinary user", "other", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			call := func(action, method string) *httptest.ResponseRecorder {
				ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, tc.user)
				ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": tc.admin, "authorized_space_ids": []string{"s"}, "is_owner": true, "owner_authorized_business_ids": []string{businessID}})
				r := httptest.NewRequest(method, "/", nil).WithContext(ctx)
				r = pathvar.WithVars(r, map[string]string{"id": projectID, "businessId": businessID})
				w := httptest.NewRecorder()
				ProjectCollaborationHandler(s, action)(w, r)
				return w
			}
			list := call("list", http.MethodGet)
			var body struct {
				Data struct {
					CanManage bool `json:"canManageBusinesses"`
				} `json:"data"`
			}
			if err := json.Unmarshal(list.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if list.Code != http.StatusOK || body.Data.CanManage != tc.allowed {
				t.Fatalf("list: %d %s", list.Code, list.Body.String())
			}
			for _, request := range []struct{ action, method string }{{"add", http.MethodPost}, {"delete", http.MethodDelete}} {
				got := call(request.action, request.method)
				want := http.StatusForbidden
				if tc.allowed {
					want = http.StatusOK
				}
				if got.Code != want {
					t.Fatalf("%s: got %d want %d: %s", request.action, got.Code, want, got.Body.String())
				}
			}
		})
	}
}

func TestCollaborationRoleManagementUsesBusinessPMO(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:collaboration-role-auth?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`CREATE TABLE users (id TEXT PRIMARY KEY, username TEXT, avatar_url TEXT)`,
		`CREATE TABLE spaces (id TEXT PRIMARY KEY, name TEXT)`,
		`CREATE TABLE space_business (space_id TEXT, business_id TEXT, deleted_at DATETIME)`,
		`CREATE TABLE business (id TEXT PRIMARY KEY, name TEXT, status TEXT, deleted_at DATETIME, parent_id TEXT)`,
		`CREATE TABLE resource_pool_business_owners (user_id TEXT, business_id TEXT, PRIMARY KEY(user_id,business_id))`,
		`CREATE TABLE project_collaboration_businesses (project_id TEXT, business_id TEXT, business_name_snapshot TEXT NOT NULL DEFAULT '', roles TEXT NOT NULL DEFAULT '[]', created_at DATETIME, updated_at DATETIME, PRIMARY KEY(project_id,business_id))`,
		`CREATE TABLE project_members (project_id TEXT, user_id TEXT, role_id TEXT, member_type TEXT, deleted_at DATETIME)`,
		`CREATE TABLE roles (id TEXT, role_key TEXT, deleted_at DATETIME)`,
		`INSERT INTO roles VALUES ('pmo','PMO',NULL)`,
		`INSERT INTO project_members VALUES ('11111111-1111-4111-8111-111111111111','project-pmo','pmo','OWNER',NULL)`,
	} {
		if err := db.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	projectID := "11111111-1111-4111-8111-111111111111"
	businessID := "22222222-2222-4222-8222-222222222222"
	otherID := "55555555-5555-4555-8555-555555555555"
	pmoID := "33333333-3333-4333-8333-333333333333"
	projectRepo := newFakeProjectRepository()
	projectRepo.seedProject(repo.ProjectRecord{ID: projectID, SpaceID: "s"})
	s := &svc.ServiceContext{DefaultDB: db, ProjectRepo: projectRepo, ResourcePoolPeopleRepo: collaborationPoolStub{businessID: businessID}}
	r := repo.NewProjectCollaborationRepository(db)
	if err := r.AddBusiness(context.Background(), projectID, businessID, []repo.CollaborationRole{{RoleKey: "PMO", Users: []string{pmoID}}, {RoleKey: "PD"}}); err != nil {
		t.Fatal(err)
	}
	if err := r.AddBusiness(context.Background(), projectID, otherID, []repo.CollaborationRole{{RoleKey: "PD"}}); err != nil {
		t.Fatal(err)
	}
	call := func(user, business, action, method, role, body string, admin bool) *httptest.ResponseRecorder {
		ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, user)
		ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": admin, "authorized_space_ids": []string{"s"}, "is_owner": true, "owner_authorized_business_ids": []string{businessID}})
		req := httptest.NewRequest(method, "/", strings.NewReader(body)).WithContext(ctx)
		req = pathvar.WithVars(req, map[string]string{"id": projectID, "businessId": business, "roleKey": role})
		w := httptest.NewRecorder()
		ProjectCollaborationHandler(s, action)(w, req)
		return w
	}
	assertEditAccess := func(user string, expected bool) {
		t.Helper()
		result := call(user, businessID, "list", http.MethodGet, "", "", false)
		var response struct {
			Data struct {
				CanManage  bool `json:"canManageBusinesses"`
				Businesses []struct {
					BusinessID string `json:"businessId"`
					CanEdit    bool   `json:"canEdit"`
				} `json:"businesses"`
			} `json:"data"`
		}
		if err := json.Unmarshal(result.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		if result.Code != http.StatusOK || response.Data.CanManage {
			t.Fatalf("business PMO management permissions: %d %s", result.Code, result.Body.String())
		}
		for _, line := range response.Data.Businesses {
			if line.BusinessID == businessID {
				if line.CanEdit != expected {
					t.Fatalf("edit permission: %s", result.Body.String())
				}
				return
			}
		}
		t.Fatalf("business missing: %s", result.Body.String())
	}
	assertEditAccess(pmoID, true)
	for _, tc := range []struct {
		user, business string
		admin, allow   bool
	}{
		{pmoID, businessID, false, true}, {pmoID, otherID, false, false}, {"other", businessID, false, false}, {"project-pmo", otherID, false, true}, {"admin", otherID, true, true},
	} {
		got := call(tc.user, tc.business, "role", http.MethodPut, "FE", `{"users":[]}`, tc.admin)
		want := http.StatusForbidden
		if tc.allow {
			want = http.StatusOK
		}
		if got.Code != want {
			t.Fatalf("role user=%s business=%s: %d %s", tc.user, tc.business, got.Code, got.Body.String())
		}
	}
	got := call(pmoID, businessID, "delete-role", http.MethodDelete, "PMO", "", false)
	if got.Code != http.StatusOK {
		t.Fatalf("delete PMO: %d %s", got.Code, got.Body.String())
	}
	assertEditAccess(pmoID, false)
	got = call(pmoID, businessID, "role", http.MethodPut, "QC", `{"users":[]}`, false)
	if got.Code != http.StatusForbidden {
		t.Fatalf("former PMO retained access: %d %s", got.Code, got.Body.String())
	}
	got = call("project-pmo", businessID, "role", http.MethodPut, "QC", `{"users":[]}`, false)
	if got.Code != http.StatusOK {
		t.Fatalf("project PMO lost access: %d %s", got.Code, got.Body.String())
	}
}

func TestProjectCollaborationHTTPReadAndDeleteRole(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:collaboration-http?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		`CREATE TABLE projects (id TEXT PRIMARY KEY, business_id TEXT, lead_business_id TEXT, deleted_at DATETIME)`,
		`CREATE TABLE project_business (project_id TEXT, business_id TEXT, created_at DATETIME, PRIMARY KEY(project_id,business_id))`,
		`CREATE TABLE users (id TEXT PRIMARY KEY, username TEXT, avatar_url TEXT)`,
		`CREATE TABLE spaces (id TEXT PRIMARY KEY, name TEXT)`,
		`CREATE TABLE business (id TEXT PRIMARY KEY, name TEXT, status TEXT, deleted_at DATETIME, parent_id TEXT)`,
		`CREATE TABLE resource_pool_business_owners (user_id TEXT, business_id TEXT, PRIMARY KEY(user_id,business_id))`,
		`CREATE TABLE space_business (space_id TEXT, business_id TEXT, deleted_at DATETIME)`,
		`CREATE TABLE project_collaboration_businesses (project_id TEXT, business_id TEXT, business_name_snapshot TEXT NOT NULL DEFAULT '', roles TEXT NOT NULL DEFAULT '[]', created_at DATETIME, updated_at DATETIME, PRIMARY KEY(project_id,business_id))`,
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	projectID := "11111111-1111-4111-8111-111111111111"
	businessID := "22222222-2222-4222-8222-222222222222"
	projectRepo := newFakeProjectRepository()
	projectRepo.seedProject(repo.ProjectRecord{ID: projectID, SpaceID: "s"})
	s := &svc.ServiceContext{DefaultDB: db}
	s.ProjectRepo = projectRepo
	queries := []repo.ResourcePoolPeopleQuery{}
	s.ResourcePoolPeopleRepo = collaborationPoolStub{businessID: businessID, queries: &queries}
	for _, sql := range []string{
		`INSERT INTO projects (id) VALUES ('11111111-1111-4111-8111-111111111111')`,
		`INSERT INTO spaces VALUES ('s','项目空间'), ('other','其他空间')`,
		`INSERT INTO business VALUES ('22222222-2222-4222-8222-222222222222','可选业务线','ACTIVE',NULL,NULL), ('77777777-7777-4777-8777-777777777777','新增业务线','ACTIVE',NULL,'22222222-2222-4222-8222-222222222222'), ('44444444-4444-4444-8444-444444444444','停用业务线','INACTIVE',NULL,NULL), ('55555555-5555-4555-8555-555555555555','其他空间','ACTIVE',NULL,'77777777-7777-4777-8777-777777777777'), ('88888888-8888-4888-8888-888888888888','未绑定空间','ACTIVE',NULL,NULL), ('66666666-6666-4666-8666-666666666666','已删除业务线','ACTIVE','2026-01-01',NULL)`,
		`INSERT INTO space_business VALUES ('s','22222222-2222-4222-8222-222222222222',NULL), ('s','77777777-7777-4777-8777-777777777777',NULL), ('s','44444444-4444-4444-8444-444444444444',NULL), ('other','55555555-5555-4555-8555-555555555555',NULL), ('s','66666666-6666-4666-8666-666666666666',NULL)`,
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := repo.NewProjectCollaborationRepository(db).AddBusiness(context.Background(), projectID, businessID, []repo.CollaborationRole{{RoleKey: "PD"}}); err != nil {
		t.Fatal(err)
	}
	request := func(action, method, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/", strings.NewReader(body))
		r = r.WithContext(context.WithValue(r.Context(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true}))
		r = pathvar.WithVars(r, map[string]string{"id": projectID, "businessId": businessID, "roleKey": "PD"})
		w := httptest.NewRecorder()
		ProjectCollaborationHandler(s, action)(w, r)
		return w
	}
	got := request("list", http.MethodGet, "")
	if got.Code != http.StatusOK {
		t.Fatalf("GET: %d %s", got.Code, got.Body.String())
	}
	var payload struct {
		Data struct {
			AvailableBusinesses []struct {
				ID    string `json:"id"`
				Name  string `json:"name"`
				Path  string `json:"path"`
				Level int    `json:"level"`
			} `json:"availableBusinesses"`
			Businesses []struct {
				BusinessID string `json:"businessId"`
				CanEdit    bool   `json:"canEdit"`
				Roles      []struct {
					RoleKey string   `json:"roleKey"`
					Users   []string `json:"users"`
				} `json:"roles"`
			} `json:"businesses"`
			CanManage bool `json:"canManageBusinesses"`
		} `json:"data"`
	}
	if err := json.Unmarshal(got.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Data.Businesses) != 1 || len(payload.Data.Businesses[0].Roles) != 1 || !payload.Data.CanManage || !payload.Data.Businesses[0].CanEdit {
		t.Fatalf("invalid response: %s", got.Body.String())
	}
	if len(payload.Data.AvailableBusinesses) != 4 {
		t.Fatalf("unexpected selectable businesses: %s", got.Body.String())
	}
	for _, item := range payload.Data.AvailableBusinesses {
		if item.ID == "55555555-5555-4555-8555-555555555555" && (item.Path != "可选业务线/新增业务线/其他空间" || item.Level != 3) {
			t.Fatalf("incorrect business hierarchy: %+v", item)
		}
	}
	add := func(id string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/", nil)
		r = r.WithContext(context.WithValue(r.Context(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true}))
		r = pathvar.WithVars(r, map[string]string{"id": projectID, "businessId": id})
		w := httptest.NewRecorder()
		ProjectCollaborationHandler(s, "add")(w, r)
		return w
	}
	if result := add("77777777-7777-4777-8777-777777777777"); result.Code != http.StatusOK {
		t.Fatalf("add eligible: %d %s", result.Code, result.Body.String())
	}
	if result := add("55555555-5555-4555-8555-555555555555"); result.Code != http.StatusOK {
		t.Fatalf("add cross-space: %d %s", result.Code, result.Body.String())
	}
	if result := add("88888888-8888-4888-8888-888888888888"); result.Code != http.StatusOK {
		t.Fatalf("add unbound business: %d %s", result.Code, result.Body.String())
	}
	links, err := repo.NewBusinessLinkRepository(db).GetProjectBusinessIDs(context.Background(), projectID)
	if err != nil || len(links) != 3 {
		t.Fatalf("sidebar links after member additions: %v, %v", links, err)
	}
	for _, query := range queries {
		if query.SpaceID != "" {
			t.Fatalf("resource pool query scoped to project space: %+v", query)
		}
	}
	lines, err := repo.NewProjectCollaborationRepository(db).List(context.Background(), projectID)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, line := range lines {
		if line.BusinessID == "55555555-5555-4555-8555-555555555555" && len(line.Roles) == 1 && len(line.Roles[0].Users) == 1 && line.Roles[0].Users[0] == "33333333-3333-4333-8333-333333333333" {
			found = true
		}
	}
	if !found {
		t.Fatalf("cross-space owner not imported: %+v", lines)
	}
	crossRequest := httptest.NewRequest(http.MethodGet, "/", nil)
	crossRequest = crossRequest.WithContext(context.WithValue(crossRequest.Context(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true}))
	crossRequest = pathvar.WithVars(crossRequest, map[string]string{"id": projectID, "businessId": "55555555-5555-4555-8555-555555555555"})
	crossResult := httptest.NewRecorder()
	ProjectCollaborationHandler(s, "candidates")(crossResult, crossRequest)
	if crossResult.Code != http.StatusOK || !strings.Contains(crossResult.Body.String(), "PD user") {
		t.Fatalf("cross-space candidates: %d %s", crossResult.Code, crossResult.Body.String())
	}
	if result := add("44444444-4444-4444-8444-444444444444"); result.Code != http.StatusBadRequest {
		t.Fatalf("add inactive: %d %s", result.Code, result.Body.String())
	}
	got = request("candidates", http.MethodGet, "")
	if got.Code != http.StatusOK || !strings.Contains(got.Body.String(), "PD user") {
		t.Fatalf("candidates: %d %s", got.Code, got.Body.String())
	}
	if queries[len(queries)-1].SpaceID != "" {
		t.Fatalf("candidates filtered by project space: %+v", queries[len(queries)-1])
	}
	got = request("role", http.MethodPut, `{"users":["44444444-4444-4444-8444-444444444444"]}`)
	if got.Code != http.StatusBadRequest {
		t.Fatalf("invalid candidate accepted: %d %s", got.Code, got.Body.String())
	}
	got = request("role", http.MethodPut, `{"users":["33333333-3333-4333-8333-333333333333"]}`)
	if got.Code != http.StatusOK {
		t.Fatalf("PUT: %d %s", got.Code, got.Body.String())
	}
	got = request("list", http.MethodGet, "")
	if err := json.Unmarshal(got.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Data.Businesses[0].Roles[0].Users) != 1 || payload.Data.Businesses[0].Roles[0].Users[0] != "33333333-3333-4333-8333-333333333333" {
		t.Fatalf("role members not persisted: %s", got.Body.String())
	}
	got = request("delete-role", http.MethodDelete, "")
	if got.Code != http.StatusOK {
		t.Fatalf("DELETE: %d %s", got.Code, got.Body.String())
	}
}
