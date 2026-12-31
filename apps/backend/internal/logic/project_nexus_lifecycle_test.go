package logic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/nexus"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

type nexusLifecycleProjectRepo struct {
	repo.ProjectRepository
	mu       sync.Mutex
	nextSeq  int
	projects map[string]repo.ProjectRecord
	members  map[string][]repo.ProjectMemberRecord
	deleted  []string
}

func newNexusLifecycleProjectRepo() *nexusLifecycleProjectRepo {
	return &nexusLifecycleProjectRepo{
		projects: make(map[string]repo.ProjectRecord),
		members:  make(map[string][]repo.ProjectMemberRecord),
	}
}

func (r *nexusLifecycleProjectRepo) Create(_ context.Context, input repo.CreateProjectInput) (repo.ProjectRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.nextSeq++
	now := time.Unix(1775000000+int64(r.nextSeq), 0).UTC()
	id := fmt.Sprintf("proj-%d", r.nextSeq)
	projectNo := int64(r.nextSeq)
	extraBytes, _ := json.Marshal(input.ExtraPayload)
	rec := repo.ProjectRecord{
		ID:             id,
		ProjectKey:     input.ProjectKey,
		ProjectNo:      &projectNo,
		Name:           input.Name,
		Description:    input.Description,
		SpaceID:        input.SpaceID,
		BusinessID:     input.BusinessID,
		LeadBusinessID: input.LeadBusinessID,
		ProjectType:    input.ProjectType,
		ProjectLevel:   input.ProjectLevel,
		Priority:       input.Priority,
		Status:         input.Status,
		HealthStatus:   input.HealthStatus,
		OwnerUserID:    input.OwnerUserID,
		Extra:          extraBytes,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	r.projects[id] = rec
	for i, m := range input.Members {
		r.members[id] = append(r.members[id], repo.ProjectMemberRecord{
			ID:         fmt.Sprintf("mem-%d-%d", r.nextSeq, i+1),
			ProjectID:  id,
			UserID:     m.UserID,
			MemberType: m.MemberType,
			RoleKey:    m.RoleKey,
			JoinedAt:   now,
			UpdatedAt:  now,
		})
	}
	return rec, nil
}

func (r *nexusLifecycleProjectRepo) Get(_ context.Context, id string) (repo.ProjectRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, ok := r.projects[id]
	if !ok {
		return repo.ProjectRecord{}, repo.ErrProjectNotFound
	}
	return rec, nil
}

func (r *nexusLifecycleProjectRepo) ListMembers(_ context.Context, projectID string, _, _ int, _ string) ([]repo.ProjectMemberRecord, int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rows := append([]repo.ProjectMemberRecord(nil), r.members[projectID]...)
	return rows, int64(len(rows)), nil
}

func (r *nexusLifecycleProjectRepo) Delete(_ context.Context, id, _ string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.projects[id]; !ok {
		return repo.ErrProjectNotFound
	}
	delete(r.projects, id)
	r.deleted = append(r.deleted, id)
	return nil
}

type nexusLifecycleMappingRepo struct {
	repo.KnowledgeMappingRepository
	mu          sync.Mutex
	records     map[string]repo.KnowledgeMappingRecord
	upsertCalls int
	upsertErr   error
}

func newNexusLifecycleMappingRepo() *nexusLifecycleMappingRepo {
	return &nexusLifecycleMappingRepo{
		records: make(map[string]repo.KnowledgeMappingRecord),
	}
}

func (r *nexusLifecycleMappingRepo) GetProjectDefault(_ context.Context, projectID string) (repo.KnowledgeMappingRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, ok := r.records[projectID]
	if !ok {
		return repo.KnowledgeMappingRecord{}, repo.ErrKnowledgeMappingNotFound
	}
	return rec, nil
}

func (r *nexusLifecycleMappingRepo) UpsertProjectDefault(_ context.Context, rec repo.KnowledgeMappingRecord) (repo.KnowledgeMappingRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.upsertCalls++
	if r.upsertErr != nil {
		return repo.KnowledgeMappingRecord{}, r.upsertErr
	}
	rec.ID = "map-" + rec.ProjectID
	r.records[rec.ProjectID] = rec
	return rec, nil
}

func (r *nexusLifecycleMappingRepo) DeleteWikiMappings(_ context.Context, wikiID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for pid, rec := range r.records {
		if rec.WikiID == wikiID {
			delete(r.records, pid)
		}
	}
	return nil
}

type nexusLifecycleIdentityRepo struct {
	repo.KnowledgeBasePermissionIdentityRepository
	userEmails     map[string]string
	businessEmails map[string][]string
	listUserCalls  int
}

func (r *nexusLifecycleIdentityRepo) ListUserEmails(_ context.Context, userIDs []string) ([]string, error) {
	r.listUserCalls++
	out := make([]string, 0, len(userIDs))
	for _, id := range userIDs {
		if email, ok := r.userEmails[id]; ok {
			out = append(out, email)
		}
	}
	return out, nil
}

func (r *nexusLifecycleIdentityRepo) ListBusinessUserEmails(_ context.Context, businessID string) ([]string, error) {
	return append([]string(nil), r.businessEmails[businessID]...), nil
}

func newAdminProjectCreateCtx() context.Context {
	return projectCreateTestCtx(map[string]interface{}{"is_system_admin": true})
}

func TestCreateAndDeleteProjectWithoutNexusConfigured(t *testing.T) {
	projectRepo := newNexusLifecycleProjectRepo()
	mappingRepo := newNexusLifecycleMappingRepo()
	identityRepo := &nexusLifecycleIdentityRepo{
		userEmails: map[string]string{projectCreateTestUserID: "admin@example.com"},
	}

	svcCtx := &svc.ServiceContext{
		ProjectRepo:               projectRepo,
		KnowledgeMappingRepo:      mappingRepo,
		KnowledgeBaseIdentityRepo: identityRepo,
		NexusClient:               nil,
	}

	callbacks := make([]func(*LifecycleAPILogic), 0)
	logicSvc := NewLifecycleAPILogic(newAdminProjectCreateCtx(), svcCtx)
	logicSvc.afterRollback = &callbacks

	created, err := logicSvc.CreateProject(&types.CreateLifecycleProjectRequest{
		Name:        "MVP 自托管项目",
		Description: "未配置 Nexus 时可正常创建",
		SpaceID:     "space-oss",
		ProjectType: "construction",
	})
	if err != nil {
		t.Fatalf("CreateProject without Nexus failed: %v", err)
	}
	if created == nil || created.ID == "" {
		t.Fatalf("expected created project with ID, got %+v", created)
	}
	if created.Name != "MVP 自托管项目" || created.SpaceID != "space-oss" {
		t.Fatalf("unexpected created project metadata: %+v", created)
	}
	if created.WikiID != "" || created.NexusWikiID != "" {
		t.Fatalf("expected empty wiki IDs when Nexus is unconfigured, got wikiId=%q nexusWikiId=%q", created.WikiID, created.NexusWikiID)
	}
	rawJSON, err := json.Marshal(created)
	if err != nil {
		t.Fatalf("marshal create response: %v", err)
	}
	if strings.Contains(string(rawJSON), `"wikiId"`) || strings.Contains(string(rawJSON), `"nexusWikiId"`) {
		t.Fatalf("expected wikiId and nexusWikiId to be omitted in JSON, got %s", string(rawJSON))
	}
	if mappingRepo.upsertCalls != 0 {
		t.Fatalf("expected 0 mapping upserts when Nexus is unconfigured, got %d", mappingRepo.upsertCalls)
	}
	if identityRepo.listUserCalls != 0 {
		t.Fatalf("expected 0 identity lookups when Nexus is unconfigured, got %d", identityRepo.listUserCalls)
	}
	if len(callbacks) != 0 {
		t.Fatalf("expected 0 rollback callbacks when Nexus is unconfigured, got %d", len(callbacks))
	}

	// 删除无 Wiki 映射的项目应正常成功
	if _, err := logicSvc.DeleteProject(created.ID); err != nil {
		t.Fatalf("DeleteProject without Nexus failed: %v", err)
	}
	if len(projectRepo.deleted) != 1 || projectRepo.deleted[0] != created.ID {
		t.Fatalf("expected project %s to be deleted, got %+v", created.ID, projectRepo.deleted)
	}

	// 即使存在历史 mapping，NexusClient == nil 时删除项目也不应失败
	createdWithMapping, err := logicSvc.CreateProject(&types.CreateLifecycleProjectRequest{
		Name:        "遗留映射项目",
		SpaceID:     "space-oss",
		ProjectType: "construction",
	})
	if err != nil {
		t.Fatalf("CreateProject second project failed: %v", err)
	}
	mappingRepo.records[createdWithMapping.ID] = repo.KnowledgeMappingRecord{
		ProjectID: createdWithMapping.ID,
		WikiID:    "legacy-wiki-1",
		WikiName:  "遗留映射项目",
		Enabled:   true,
	}
	if _, err := logicSvc.DeleteProject(createdWithMapping.ID); err != nil {
		t.Fatalf("DeleteProject with legacy mapping and nil NexusClient failed: %v", err)
	}
}

func TestEnsureProjectNexusWikiStillErrorsWhenNexusUnconfigured(t *testing.T) {
	projectRepo := newNexusLifecycleProjectRepo()
	mappingRepo := newNexusLifecycleMappingRepo()
	svcCtx := &svc.ServiceContext{
		ProjectRepo:          projectRepo,
		KnowledgeMappingRepo: mappingRepo,
		NexusClient:          nil,
	}

	logicSvc := NewLifecycleAPILogic(newAdminProjectCreateCtx(), svcCtx)
	created, err := logicSvc.CreateProject(&types.CreateLifecycleProjectRequest{
		Name:        "无 Nexus 项目",
		SpaceID:     "space-oss",
		ProjectType: "construction",
	})
	if err != nil {
		t.Fatalf("CreateProject failed: %v", err)
	}

	_, err = logicSvc.EnsureProjectNexusWiki(created.ID)
	if err == nil || !strings.Contains(err.Error(), "nexus not configured") {
		t.Fatalf("EnsureProjectNexusWiki error = %v, want 'nexus not configured'", err)
	}
	if mappingRepo.upsertCalls != 0 {
		t.Fatalf("expected 0 mapping upserts, got %d", mappingRepo.upsertCalls)
	}
}

func TestCreateProjectWithNexusConfiguredSuccessAndRollback(t *testing.T) {
	t.Run("success creates wiki mapping and grants writers", func(t *testing.T) {
		var createdWikiCount int
		var grantedReqs []nexus.GrantWikiUserPermissionsRequest
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodPost && r.URL.Path == "/api/v1/wikis":
				createdWikiCount++
				var req nexus.CreateWikiRequest
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Fatalf("decode create wiki: %v", err)
				}
				_ = json.NewEncoder(w).Encode(nexus.CreateWikiResponse{
					ID:          "wiki-created-1",
					DisplayName: req.DisplayName,
				})
			case r.Method == http.MethodPost && r.URL.Path == "/api/v1/wikis/wiki-created-1/permissions/users":
				var req nexus.GrantWikiUserPermissionsRequest
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Fatalf("decode grant permissions: %v", err)
				}
				grantedReqs = append(grantedReqs, req)
				w.WriteHeader(http.StatusNoContent)
			default:
				t.Fatalf("unexpected nexus request: %s %s", r.Method, r.URL.Path)
			}
		}))
		defer server.Close()

		projectRepo := newNexusLifecycleProjectRepo()
		mappingRepo := newNexusLifecycleMappingRepo()
		identityRepo := &nexusLifecycleIdentityRepo{
			userEmails: map[string]string{projectCreateTestUserID: "owner@example.com"},
		}
		svcCtx := &svc.ServiceContext{
			ProjectRepo:               projectRepo,
			KnowledgeMappingRepo:      mappingRepo,
			KnowledgeBaseIdentityRepo: identityRepo,
			NexusClient:               nexus.NewClient(nexus.Config{BaseURL: server.URL}),
		}

		callbacks := make([]func(*LifecycleAPILogic), 0)
		logicSvc := NewLifecycleAPILogic(newAdminProjectCreateCtx(), svcCtx)
		logicSvc.afterRollback = &callbacks

		created, err := logicSvc.CreateProject(&types.CreateLifecycleProjectRequest{
			Name:        "已配置 Nexus 项目",
			SpaceID:     "space-pro",
			ProjectType: "construction",
			OwnerUserID: types.StringOrSlice{projectCreateTestUserID},
		})
		if err != nil {
			t.Fatalf("CreateProject with Nexus failed: %v", err)
		}
		if created.WikiID != "wiki-created-1" || created.NexusWikiID != "wiki-created-1" {
			t.Fatalf("unexpected wiki IDs: wikiId=%q nexusWikiId=%q", created.WikiID, created.NexusWikiID)
		}
		if createdWikiCount != 1 {
			t.Fatalf("expected 1 wiki creation call, got %d", createdWikiCount)
		}
		if mappingRepo.upsertCalls != 1 {
			t.Fatalf("expected 1 mapping upsert, got %d", mappingRepo.upsertCalls)
		}
		if len(grantedReqs) != 1 || len(grantedReqs[0].Users) != 1 || grantedReqs[0].Users[0].Identity != "owner@example.com" {
			t.Fatalf("unexpected grant requests: %+v", grantedReqs)
		}
		if len(callbacks) != 1 {
			t.Fatalf("expected 1 rollback callback registered, got %d", len(callbacks))
		}
	})

	t.Run("wiki creation failure propagates error without mapping", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"message":"nexus unavailable"}`))
		}))
		defer server.Close()

		projectRepo := newNexusLifecycleProjectRepo()
		mappingRepo := newNexusLifecycleMappingRepo()
		svcCtx := &svc.ServiceContext{
			ProjectRepo:          projectRepo,
			KnowledgeMappingRepo: mappingRepo,
			NexusClient:          nexus.NewClient(nexus.Config{BaseURL: server.URL}),
		}

		logicSvc := NewLifecycleAPILogic(newAdminProjectCreateCtx(), svcCtx)
		if _, err := logicSvc.CreateProject(&types.CreateLifecycleProjectRequest{
			Name:        "创建失败项目",
			SpaceID:     "space-pro",
			ProjectType: "construction",
		}); err == nil {
			t.Fatal("expected error when Nexus CreateWiki fails")
		}
		if mappingRepo.upsertCalls != 0 {
			t.Fatalf("expected 0 mapping upserts on wiki create failure, got %d", mappingRepo.upsertCalls)
		}
	})

	t.Run("mapping failure registers rollback that deletes created wiki", func(t *testing.T) {
		deletedWiki := make(chan string, 1)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodPost && r.URL.Path == "/api/v1/wikis":
				_ = json.NewEncoder(w).Encode(nexus.CreateWikiResponse{ID: "wiki-rollback-1", DisplayName: "回滚项目"})
			case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/wikis/wiki-rollback-1":
				deletedWiki <- r.URL.Path
				w.WriteHeader(http.StatusNoContent)
			default:
				t.Fatalf("unexpected nexus request: %s %s", r.Method, r.URL.Path)
			}
		}))
		defer server.Close()

		projectRepo := newNexusLifecycleProjectRepo()
		mappingRepo := newNexusLifecycleMappingRepo()
		mappingRepo.upsertErr = errors.New("db write failed")
		svcCtx := &svc.ServiceContext{
			ProjectRepo:          projectRepo,
			KnowledgeMappingRepo: mappingRepo,
			NexusClient:          nexus.NewClient(nexus.Config{BaseURL: server.URL}),
		}

		callbacks := make([]func(*LifecycleAPILogic), 0)
		logicSvc := NewLifecycleAPILogic(newAdminProjectCreateCtx(), svcCtx)
		logicSvc.afterRollback = &callbacks

		if _, err := logicSvc.CreateProject(&types.CreateLifecycleProjectRequest{
			Name:        "回滚项目",
			SpaceID:     "space-pro",
			ProjectType: "construction",
		}); err == nil || !strings.Contains(err.Error(), "db write failed") {
			t.Fatalf("expected db write failed error, got %v", err)
		}
		if len(callbacks) != 1 {
			t.Fatalf("expected 1 rollback callback, got %d", len(callbacks))
		}
		callbacks[0](logicSvc)
		select {
		case path := <-deletedWiki:
			if path != "/api/v1/wikis/wiki-rollback-1" {
				t.Fatalf("unexpected rollback delete path: %q", path)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for rollback wiki deletion")
		}
	})
}

func TestManualEnsureProjectNexusWikiAfterEnablingNexusLater(t *testing.T) {
	projectRepo := newNexusLifecycleProjectRepo()
	mappingRepo := newNexusLifecycleMappingRepo()
	identityRepo := &nexusLifecycleIdentityRepo{
		userEmails: map[string]string{projectCreateTestUserID: "owner@example.com"},
	}

	// 1. 初始未配置 Nexus：创建两个项目均成功，且不创建映射
	svcCtx := &svc.ServiceContext{
		ProjectRepo:               projectRepo,
		KnowledgeMappingRepo:      mappingRepo,
		KnowledgeBaseIdentityRepo: identityRepo,
		NexusClient:               nil,
	}
	logicSvc := NewLifecycleAPILogic(newAdminProjectCreateCtx(), svcCtx)

	proj1, err := logicSvc.CreateProject(&types.CreateLifecycleProjectRequest{
		Name:        "历史无 Wiki 项目 A",
		SpaceID:     "space-oss",
		ProjectType: "construction",
		OwnerUserID: types.StringOrSlice{projectCreateTestUserID},
	})
	if err != nil {
		t.Fatalf("CreateProject A without Nexus failed: %v", err)
	}
	proj2, err := logicSvc.CreateProject(&types.CreateLifecycleProjectRequest{
		Name:        "历史无 Wiki 项目 B",
		SpaceID:     "space-oss",
		ProjectType: "construction",
		OwnerUserID: types.StringOrSlice{projectCreateTestUserID},
	})
	if err != nil {
		t.Fatalf("CreateProject B without Nexus failed: %v", err)
	}

	// 2. 后续启用 Nexus：仅对项目 A 手动补建，应创建映射并授权；项目 B 不被自动批量补建
	var createCalls int
	var grantCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/wikis":
			createCalls++
			var req nexus.CreateWikiRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			_ = json.NewEncoder(w).Encode(nexus.CreateWikiResponse{
				ID:          "wiki-backfill-a",
				DisplayName: req.DisplayName,
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/wikis/wiki-backfill-a/permissions/users":
			grantCalls++
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Fatalf("unexpected nexus request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	svcCtx.NexusClient = nexus.NewClient(nexus.Config{BaseURL: server.URL})

	ensured1, err := logicSvc.EnsureProjectNexusWiki(proj1.ID)
	if err != nil {
		t.Fatalf("first EnsureProjectNexusWiki failed: %v", err)
	}
	if !ensured1.Created || ensured1.WikiID != "wiki-backfill-a" {
		t.Fatalf("unexpected first ensure response: %+v", ensured1)
	}
	if createCalls != 1 || grantCalls != 1 {
		t.Fatalf("expected createCalls=1 grantCalls=1, got create=%d grant=%d", createCalls, grantCalls)
	}

	// 3. 再次调用 EnsureProjectNexusWiki 应保持幂等（不重复建 Wiki，仍修复/同步写权限）
	ensured2, err := logicSvc.EnsureProjectNexusWiki(proj1.ID)
	if err != nil {
		t.Fatalf("second EnsureProjectNexusWiki failed: %v", err)
	}
	if ensured2.Created || ensured2.WikiID != "wiki-backfill-a" {
		t.Fatalf("unexpected second ensure response: %+v", ensured2)
	}
	if createCalls != 1 || grantCalls != 2 {
		t.Fatalf("expected idempotent createCalls=1 grantCalls=2, got create=%d grant=%d", createCalls, grantCalls)
	}

	// 项目 B 仍无映射（不会自动批量补建）
	if _, err := mappingRepo.GetProjectDefault(context.Background(), proj2.ID); !errors.Is(err, repo.ErrKnowledgeMappingNotFound) {
		t.Fatalf("expected project B to remain without mapping, got err=%v", err)
	}
}
