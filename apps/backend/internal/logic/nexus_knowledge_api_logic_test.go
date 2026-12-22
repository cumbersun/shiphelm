package logic

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/nexus"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

func TestProjectNexusMappingCanBePatchedAndRead(t *testing.T) {
	t.Parallel()

	mappings := &fakeAPIKnowledgeMappingRepo{}
	logic := NewNexusKnowledgeAPILogic(ctxWithPermission(map[string]interface{}{"is_system_admin": true}), &svc.ServiceContext{
		KnowledgeMappingRepo: mappings,
	})

	patched, err := logic.PatchProjectNexusMapping("project-1", &types.PatchProjectNexusMappingReq{
		WikiID:   "wiki-1",
		WikiName: "Engineering",
		Enabled:  true,
	})
	if err != nil {
		t.Fatalf("patch mapping: %v", err)
	}
	if patched.ProjectID != "project-1" || patched.WikiID != "wiki-1" || !patched.Enabled {
		t.Fatalf("unexpected patched mapping: %#v", patched)
	}

	got, err := logic.GetProjectNexusMapping("project-1")
	if err != nil {
		t.Fatalf("get mapping: %v", err)
	}
	if got.ID != patched.ID || got.WikiName != "Engineering" {
		t.Fatalf("unexpected mapping response: %#v", got)
	}
}

func TestProjectNexusMappingReturnsEmptyConfigWhenMissing(t *testing.T) {
	t.Parallel()

	mappings := &fakeAPIKnowledgeMappingRepo{}
	logic := NewNexusKnowledgeAPILogic(context.Background(), &svc.ServiceContext{
		KnowledgeMappingRepo: mappings,
	})

	got, err := logic.GetProjectNexusMapping("project-empty")
	if err != nil {
		t.Fatalf("get missing mapping: %v", err)
	}
	if got.ProjectID != "project-empty" || got.WikiID != "" || got.Enabled {
		t.Fatalf("unexpected empty mapping response: %#v", got)
	}
	if got.RetrievalPolicy == nil || got.MaterialPolicy == nil {
		t.Fatalf("empty mapping should include policy objects: %#v", got)
	}
}

func TestProjectNexusMappingRepairsMissingNexusWiki(t *testing.T) {
	t.Parallel()

	mappings := &fakeAPIKnowledgeMappingRepo{
		record: repo.KnowledgeMappingRecord{
			ID:        "mapping-1",
			ProjectID: "project-1",
			WikiID:    "local-kb-id",
			WikiName:  "项目知识库",
			Enabled:   true,
			UpdatedAt: time.Unix(100, 0),
		},
	}
	var createReqs []nexus.CreateWikiRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/wikis/local-kb-id/documents":
			http.Error(w, `{"code":"wiki-not-found","message":"wiki not found"}`, http.StatusNotFound)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/wikis":
			var req nexus.CreateWikiRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatalf("decode create wiki request: %v", err)
			}
			createReqs = append(createReqs, req)
			_ = json.NewEncoder(w).Encode(nexus.CreateWikiResponse{ID: "wiki-repaired", DisplayName: req.DisplayName, Classification: req.Classification})
		default:
			t.Fatalf("unexpected nexus request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	logic := NewNexusKnowledgeAPILogic(context.Background(), &svc.ServiceContext{
		KnowledgeMappingRepo: mappings,
		NexusClient:          nexus.NewClient(nexus.Config{BaseURL: server.URL, APIKey: "key", APIToken: "token"}),
	})

	got, err := logic.GetProjectNexusMapping("project-1")
	if err != nil {
		t.Fatalf("get repaired mapping: %v", err)
	}
	if got.WikiID != "wiki-repaired" || got.WikiName != "项目知识库" || !got.Enabled {
		t.Fatalf("unexpected repaired mapping: %#v", got)
	}
	if len(createReqs) != 1 || createReqs[0].Classification != "Business" {
		t.Fatalf("expected one Business create request, got %#v", createReqs)
	}
	if mappings.record.WikiID != "wiki-repaired" {
		t.Fatalf("mapping repo was not updated: %#v", mappings.record)
	}
}

func TestListNexusWikisReturnsConfiguredWikiOptions(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Fatalf("method = %s, want GET", r.Method)
		}
		if r.URL.Path != "/api/v1/wikis" {
			t.Fatalf("path = %q, want /api/v1/wikis", r.URL.Path)
		}
		if r.URL.Query().Get("type") != "business" {
			t.Fatalf("type query = %q, want business", r.URL.Query().Get("type"))
		}
		_ = json.NewEncoder(w).Encode(nexus.ListWikisResponse{
			Items: []nexus.Wiki{
				{ID: "wiki-1", Name: "Engineering", Description: "Engineering docs"},
				{ID: "wiki-2", Name: "Product"},
			},
		})
	}))
	defer server.Close()

	logic := NewNexusKnowledgeAPILogic(context.Background(), &svc.ServiceContext{
		NexusClient: nexus.NewClient(nexus.Config{
			BaseURL:  server.URL,
			APIKey:   "key",
			APIToken: "token",
		}),
	})

	got, err := logic.ListNexusWikis("business")
	if err != nil {
		t.Fatalf("list nexus wikis: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2: %#v", len(got), got)
	}
	if got[0].ID != "wiki-1" || got[0].Name != "Engineering" || got[0].Description != "Engineering docs" {
		t.Fatalf("unexpected first wiki: %#v", got[0])
	}
}

func TestListNexusWikisRequiresConfiguredClient(t *testing.T) {
	t.Parallel()

	_, err := NewNexusKnowledgeAPILogic(context.Background(), &svc.ServiceContext{}).ListNexusWikis("business")
	if !errors.Is(err, ErrNexusClientMissing) {
		t.Fatalf("error = %v, want ErrNexusClientMissing", err)
	}
}

func TestCreateNexusWikiDefaultsClassificationToBusiness(t *testing.T) {
	t.Parallel()

	var gotBody nexus.CreateWikiRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Fatalf("method = %s, want POST", r.Method)
		}
		if r.URL.Path != "/api/v1/wikis" {
			t.Fatalf("path = %q, want /api/v1/wikis", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Fatalf("decode create body: %v", err)
		}
		_ = json.NewEncoder(w).Encode(nexus.CreateWikiResponse{
			ID:          "wiki-new",
			DisplayName: "默认知识库",
		})
	}))
	defer server.Close()

	logic := NewNexusKnowledgeAPILogic(context.Background(), &svc.ServiceContext{
		NexusClient: nexus.NewClient(nexus.Config{
			BaseURL:  server.URL,
			APIKey:   "key",
			APIToken: "token",
		}),
	})

	got, err := logic.CreateNexusWiki(&types.CreateNexusWikiReq{DisplayName: "默认知识库"})
	if err != nil {
		t.Fatalf("create nexus wiki: %v", err)
	}
	if gotBody.Classification != "Business" {
		t.Fatalf("classification = %q, want Business", gotBody.Classification)
	}
	if got.Classification != "Business" {
		t.Fatalf("response classification = %q, want Business", got.Classification)
	}
}

func TestCreateNexusWikiRejectsNonBusinessClassification(t *testing.T) {
	t.Parallel()

	logic := NewNexusKnowledgeAPILogic(context.Background(), &svc.ServiceContext{
		NexusClient: nexus.NewClient(nexus.Config{
			BaseURL:  "http://127.0.0.1:1",
			APIKey:   "key",
			APIToken: "token",
		}),
	})

	_, err := logic.CreateNexusWiki(&types.CreateNexusWikiReq{DisplayName: "共享知识库", Classification: "Shared"})
	if !errors.Is(err, ErrNexusClassificationUnsupported) {
		t.Fatalf("error = %v, want ErrNexusClassificationUnsupported", err)
	}
}

func TestDeleteNexusWikiDeletesRemoteAndVisibility(t *testing.T) {
	t.Parallel()

	var deletedRemote bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete || r.URL.Path != "/api/v1/wikis/wiki-1" {
			t.Fatalf("unexpected nexus request: %s %s", r.Method, r.URL.Path)
		}
		deletedRemote = true
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	mappings := &fakeAPIKnowledgeMappingRepo{}
	logic := NewNexusKnowledgeAPILogic(context.Background(), &svc.ServiceContext{
		NexusClient:          nexus.NewClient(nexus.Config{BaseURL: server.URL, APIKey: "key", APIToken: "token"}),
		KnowledgeMappingRepo: mappings,
	})

	if err := logic.DeleteNexusWiki("wiki-1"); err != nil {
		t.Fatalf("delete nexus wiki: %v", err)
	}
	if !deletedRemote {
		t.Fatalf("expected remote wiki to be deleted")
	}
	if mappings.deletedWikiID != "wiki-1" {
		t.Fatalf("expected wiki mapping cleanup, got %q", mappings.deletedWikiID)
	}
}

func TestDeleteNexusWikiReturnsDeleteScopeError(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete || r.URL.Path != "/api/v1/wikis/wiki-1" {
			t.Fatalf("unexpected nexus request: %s %s", r.Method, r.URL.Path)
		}
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"code":"scope-denied","message":"missing scope: wiki:delete"}`))
	}))
	defer server.Close()

	logic := NewNexusKnowledgeAPILogic(context.Background(), &svc.ServiceContext{
		NexusClient: nexus.NewClient(nexus.Config{BaseURL: server.URL, APIKey: "key", APIToken: "token"}),
	})

	err := logic.DeleteNexusWiki("wiki-1")
	if !errors.Is(err, ErrNexusWikiDeleteScopeMissing) {
		t.Fatalf("error = %v, want ErrNexusWikiDeleteScopeMissing", err)
	}
}

func TestBuildNexusBusinessLineGrantUsersUsesBusinessMembers(t *testing.T) {
	t.Parallel()

	got, err := buildNexusBusinessLineGrantUsers(context.Background(), &fakeKnowledgeBaseIdentityRepo{
		businessEmails: map[string][]string{
			"biz-1": {"alice@gate.me", "bob@gate.me"},
			"biz-2": {"bob@gate.me", "carol@gate.me"},
		},
	}, []string{"biz-1", "biz-2", "biz-1"}, "Read")
	if err != nil {
		t.Fatalf("build business line grant users: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("users len = %d, want 3: %#v", len(got), got)
	}
	want := map[string]string{
		"alice@gate.me": "Read",
		"bob@gate.me":   "Read",
		"carol@gate.me": "Read",
	}
	for _, user := range got {
		if want[user.Identity] != user.Permission {
			t.Fatalf("unexpected grant user: %#v, all=%#v", user, got)
		}
		delete(want, user.Identity)
	}
	if len(want) != 0 {
		t.Fatalf("missing grant users: %#v", want)
	}
}

func TestResolveNexusGrantRequestUsesLocalUserKeyEmail(t *testing.T) {
	t.Parallel()

	got, err := resolveNexusGrantRequest(context.Background(), &fakeNexusUserLookup{
		byID: map[string]*model.Users{
			"u-1": {Id: "u-1", UserKey: "HanMeiMei", Username: "韩梅梅"},
		},
	}, &types.GrantNexusWikiUsersReq{
		Users: []types.GrantNexusWikiUserPermission{{Identity: "u-1", Permission: "Write"}},
	})
	if err != nil {
		t.Fatalf("resolve grant request: %v", err)
	}
	if len(got.Users) != 1 || got.Users[0].Identity != "hanmeimei@gate.me" || got.Users[0].Permission != "Write" {
		t.Fatalf("unexpected grant body: %#v", got)
	}
}

func TestSearchLocalNexusUsersReturnsLocalUsers(t *testing.T) {
	t.Parallel()

	got, err := searchLocalNexusUsers(context.Background(), &fakeNexusUserLookup{
		directory: []*model.UserDirectoryRow{
			{Users: model.Users{Id: "u-1", UserKey: "HanMeiMei", Username: "韩梅梅"}},
		},
	}, "han", 20)
	if err != nil {
		t.Fatalf("search local nexus users: %v", err)
	}
	if len(got.Items) != 1 {
		t.Fatalf("items len = %d, want 1: %#v", len(got.Items), got.Items)
	}
	if got.Items[0].ID != "u-1" || got.Items[0].Name != "韩梅梅" || got.Items[0].Identity != "HanMeiMei" || got.Items[0].Email != "hanmeimei@gate.me" {
		t.Fatalf("unexpected local user: %#v", got.Items[0])
	}
}

func TestNexusWikiPermissionUserVisibilityFiltersAPITokenPrincipal(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		user nexus.WikiUser
		want bool
	}{
		{
			name: "normal email identity",
			user: nexus.WikiUser{Identity: "hanmeimei@gate.me", Email: "hanmeimei@gate.me"},
			want: true,
		},
		{
			name: "api token identity",
			user: nexus.WikiUser{Identity: "api:ak_Hd6JfLIV4clXNnLuDS6_vfTK"},
			want: false,
		},
		{
			name: "api token display name",
			user: nexus.WikiUser{Identity: "api-token-user", DisplayName: "api:ak_Hd6JfLIV4clXNnLuDS6_vfTK"},
			want: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := shouldDisplayNexusWikiPermissionUser(tc.user); got != tc.want {
				t.Fatalf("visible = %v, want %v", got, tc.want)
			}
		})
	}
}

type fakeAPIKnowledgeMappingRepo struct {
	record                  repo.KnowledgeMappingRecord
	err                     error
	deletedStandaloneWikiID string
	deletedWikiID           string
}

func (f *fakeAPIKnowledgeMappingRepo) GetForTask(ctx context.Context, projectID string, skillIDs []string) (repo.KnowledgeMappingRecord, error) {
	if f.err != nil {
		return repo.KnowledgeMappingRecord{}, f.err
	}
	return f.record, nil
}

func (f *fakeAPIKnowledgeMappingRepo) GetProjectDefault(ctx context.Context, projectID string) (repo.KnowledgeMappingRecord, error) {
	if f.err != nil {
		return repo.KnowledgeMappingRecord{}, f.err
	}
	if f.record.ID == "" {
		return repo.KnowledgeMappingRecord{}, repo.ErrKnowledgeMappingNotFound
	}
	return f.record, nil
}

func (f *fakeAPIKnowledgeMappingRepo) UpsertProjectDefault(ctx context.Context, rec repo.KnowledgeMappingRecord) (repo.KnowledgeMappingRecord, error) {
	if f.err != nil {
		return repo.KnowledgeMappingRecord{}, f.err
	}
	rec.ID = "mapping-1"
	rec.UpdatedAt = time.Unix(100, 0)
	f.record = rec
	return rec, nil
}

func (f *fakeAPIKnowledgeMappingRepo) ListEnabledMappings(ctx context.Context) ([]repo.KnowledgeMappingRecord, error) {
	return nil, nil
}

func (f *fakeAPIKnowledgeMappingRepo) UpsertStandaloneWikiVisibility(ctx context.Context, wikiID string, businessIDs []string) error {
	return nil
}

func (f *fakeAPIKnowledgeMappingRepo) DeleteStandaloneWikiVisibility(ctx context.Context, wikiID string) error {
	f.deletedStandaloneWikiID = wikiID
	return nil
}

func (f *fakeAPIKnowledgeMappingRepo) DeleteWikiMappings(ctx context.Context, wikiID string) error {
	f.deletedWikiID = wikiID
	return nil
}

type fakeNexusUserLookup struct {
	byID      map[string]*model.Users
	byUserKey map[string]*model.Users
	directory []*model.UserDirectoryRow
}

type fakeKnowledgeBaseIdentityRepo struct {
	businessEmails map[string][]string
}

func (f *fakeKnowledgeBaseIdentityRepo) ListUserEmails(context.Context, []string) ([]string, error) {
	return []string{}, nil
}

func (f *fakeKnowledgeBaseIdentityRepo) ListBusinessUserEmails(_ context.Context, businessID string) ([]string, error) {
	return append([]string{}, f.businessEmails[businessID]...), nil
}

func (f *fakeKnowledgeBaseIdentityRepo) GetUserEmailsByUserID(context.Context, []string) (map[string]string, error) {
	return map[string]string{}, nil
}

func (f *fakeNexusUserLookup) FindOne(_ context.Context, id string) (*model.Users, error) {
	if f != nil && f.byID != nil {
		if row, ok := f.byID[id]; ok {
			return row, nil
		}
	}
	return nil, model.ErrNotFound
}

func (f *fakeNexusUserLookup) FindOneByUserKey(_ context.Context, userKey string) (*model.Users, error) {
	if f != nil && f.byUserKey != nil {
		if row, ok := f.byUserKey[userKey]; ok {
			return row, nil
		}
	}
	return nil, model.ErrNotFound
}

func (f *fakeNexusUserLookup) FindByIDs(ctx context.Context, ids []string) ([]*model.Users, error) {
	rows := make([]*model.Users, 0, len(ids))
	for _, id := range ids {
		row, err := f.FindOne(ctx, id)
		if err == nil && row != nil {
			rows = append(rows, row)
		}
	}
	return rows, nil
}

func (f *fakeNexusUserLookup) FindDirectoryUsers(context.Context, model.DirectoryUsersParams) ([]*model.UserDirectoryRow, error) {
	if f == nil || f.directory == nil {
		return []*model.UserDirectoryRow{}, nil
	}
	return f.directory, nil
}
