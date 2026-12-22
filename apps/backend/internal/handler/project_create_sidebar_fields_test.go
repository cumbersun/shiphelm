package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/pkg/nexus"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
)

func TestCreateProjectAllowsEmptyLeadBusinessID(t *testing.T) {
	t.Parallel()
	svcCtx, projectRepo, _, _, _ := newProjectCreateSidebarTestContext(t)

	req := httptest.NewRequest(http.MethodPost, "/api/projects", bytes.NewBufferString(`{
		"name":"侧栏字段项目",
		"spaceId":"22222222-2222-4222-8222-222222222221",
		"projectType":"improvement"
	}`))
	req.Header.Set("Content-Type", "application/json")
	req = asProjectCreateSystemAdmin(req)
	rec := httptest.NewRecorder()
	CreateProjectHandler(svcCtx).ServeHTTP(rec, req)

	assertLifecycleStatus(t, rec, http.StatusCreated)
	var resp struct {
		Data map[string]any `json:"data"`
	}
	decodeLifecycleBody(t, rec, &resp)
	if lead, _ := resp.Data["leadBusinessId"].(string); strings.TrimSpace(lead) != "" {
		t.Fatalf("expected empty leadBusinessId, got %#v", resp.Data["leadBusinessId"])
	}
	created, err := projectRepo.Get(context.Background(), "11111111-1111-4111-8111-111111111112")
	if err != nil {
		t.Fatalf("get created project: %v", err)
	}
	if strings.TrimSpace(created.LeadBusinessID) != "" {
		t.Fatalf("expected persisted empty leadBusinessId, got %q", created.LeadBusinessID)
	}
}

func TestCreateProjectDefaultsProjectLevelToA(t *testing.T) {
	t.Parallel()
	svcCtx, projectRepo, _, _, _ := newProjectCreateSidebarTestContext(t)

	req := httptest.NewRequest(http.MethodPost, "/api/projects", bytes.NewBufferString(`{
		"name":"默认等级项目",
		"spaceId":"22222222-2222-4222-8222-222222222221",
		"leadBusinessId":"33333333-3333-4333-8333-333333333331",
		"projectType":"improvement"
	}`))
	req.Header.Set("Content-Type", "application/json")
	req = asProjectCreateSystemAdmin(req)
	rec := httptest.NewRecorder()
	CreateProjectHandler(svcCtx).ServeHTTP(rec, req)

	assertLifecycleStatus(t, rec, http.StatusCreated)
	var resp struct {
		Data map[string]any `json:"data"`
	}
	decodeLifecycleBody(t, rec, &resp)
	if resp.Data["projectLevel"] != "A" {
		t.Fatalf("expected default projectLevel A, got %#v body=%s", resp.Data["projectLevel"], rec.Body.String())
	}
	created, err := projectRepo.Get(context.Background(), "11111111-1111-4111-8111-111111111112")
	if err != nil {
		t.Fatalf("get created project: %v", err)
	}
	if created.ProjectLevel != "A" {
		t.Fatalf("expected persisted projectLevel A, got %q", created.ProjectLevel)
	}
}

func TestCreateProjectRejectsInvalidProjectLevel(t *testing.T) {
	t.Parallel()
	svcCtx, _, _, _, _ := newProjectCreateSidebarTestContext(t)

	req := httptest.NewRequest(http.MethodPost, "/api/projects", bytes.NewBufferString(`{
		"name":"非法等级项目",
		"spaceId":"22222222-2222-4222-8222-222222222221",
		"leadBusinessId":"33333333-3333-4333-8333-333333333331",
		"projectType":"improvement",
		"projectLevel":"Z"
	}`))
	req.Header.Set("Content-Type", "application/json")
	req = asProjectCreateSystemAdmin(req)
	rec := httptest.NewRecorder()
	CreateProjectHandler(svcCtx).ServeHTTP(rec, req)

	assertLifecycleError(t, rec, http.StatusBadRequest, "projectLevel must be one of: S, A, B, C")
}

func TestCreateProjectPersistsSidebarCreateFields(t *testing.T) {
	t.Parallel()
	svcCtx, projectRepo, tagRepo, projectTagRepo, relations := newProjectCreateSidebarTestContext(t)
	tagRepo.seed(repo.TagRecord{
		ID:      "tag-frontend",
		SpaceID: "22222222-2222-4222-8222-222222222221",
		Name:    "前端",
		Kind:    "CUSTOM",
	})

	body := `{
		"name":"侧栏完整项目",
		"description":"desc",
		"spaceId":"22222222-2222-4222-8222-222222222221",
		"leadBusinessId":"33333333-3333-4333-8333-333333333331",
		"businessIds":["33333333-3333-4333-8333-333333333332"],
		"projectType":"improvement",
		"projectLevel":"S",
		"approvalDate":1775001600,
		"milestone":"Q3 上线",
		"relatedProjectIds":["11111111-1111-4111-8111-111111111111","11111111-1111-4111-8111-111111111111"],
		"tags":["前端","新建标签"],
		"members":[{"roleKey":"PMO","memberType":"OWNER","users":["44444444-4444-4444-8444-444444444441"]}]
	}`
	req := httptest.NewRequest(http.MethodPost, "/api/projects", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-user-id", "44444444-4444-4444-8444-444444444441")
	req = asProjectCreateSystemAdmin(req)
	rec := httptest.NewRecorder()
	CreateProjectHandler(svcCtx).ServeHTTP(rec, req)

	assertLifecycleStatus(t, rec, http.StatusCreated)
	var resp struct {
		Data map[string]any `json:"data"`
	}
	decodeLifecycleBody(t, rec, &resp)

	if resp.Data["projectType"] != "improvement" {
		t.Fatalf("unexpected projectType: %#v", resp.Data["projectType"])
	}
	if resp.Data["projectLevel"] != "S" {
		t.Fatalf("unexpected projectLevel: %#v", resp.Data["projectLevel"])
	}
	if resp.Data["leadBusinessId"] != "33333333-3333-4333-8333-333333333331" {
		t.Fatalf("unexpected leadBusinessId: %#v", resp.Data["leadBusinessId"])
	}
	if resp.Data["milestone"] != "Q3 上线" {
		t.Fatalf("unexpected milestone: %#v", resp.Data["milestone"])
	}
	if _, ok := resp.Data["approvalDate"].(float64); !ok {
		t.Fatalf("expected approvalDate unix timestamp: %s", rec.Body.String())
	}
	businessIDs, _ := resp.Data["businessIds"].([]any)
	if len(businessIDs) != 1 || businessIDs[0] != "33333333-3333-4333-8333-333333333332" {
		t.Fatalf("unexpected collaboration businessIds: %#v", resp.Data["businessIds"])
	}
	relatedIDs, _ := resp.Data["relatedProjectIds"].([]any)
	if len(relatedIDs) != 1 || relatedIDs[0] != "11111111-1111-4111-8111-111111111111" {
		t.Fatalf("unexpected relatedProjectIds: %#v", resp.Data["relatedProjectIds"])
	}
	tags, _ := resp.Data["tags"].([]any)
	if len(tags) != 2 {
		t.Fatalf("expected 2 tags in response, got %#v", resp.Data["tags"])
	}

	createdID := "11111111-1111-4111-8111-111111111112"
	created, err := projectRepo.Get(context.Background(), createdID)
	if err != nil {
		t.Fatalf("get created project: %v", err)
	}
	if created.ProjectType != "improvement" || created.ProjectLevel != "S" {
		t.Fatalf("unexpected persisted type/level: type=%q level=%q", created.ProjectType, created.ProjectLevel)
	}
	if created.LeadBusinessID != "33333333-3333-4333-8333-333333333331" {
		t.Fatalf("unexpected persisted leadBusinessId: %q", created.LeadBusinessID)
	}
	if created.ApprovalDate == "" {
		t.Fatalf("expected approvalDate persisted")
	}
	var extra map[string]any
	if err := json.Unmarshal(created.Extra, &extra); err != nil {
		t.Fatalf("unmarshal extra: %v", err)
	}
	if extra["milestone"] != "Q3 上线" {
		t.Fatalf("expected milestone in extra, got %#v", extra["milestone"])
	}

	storedRelated := relations.related[createdID]
	if len(storedRelated) != 1 || storedRelated[0] != "11111111-1111-4111-8111-111111111111" {
		t.Fatalf("unexpected persisted related projects: %#v", storedRelated)
	}
	storedTags, err := projectTagRepo.ListByProjectID(context.Background(), createdID)
	if err != nil {
		t.Fatalf("list project tags: %v", err)
	}
	if len(storedTags) != 2 {
		t.Fatalf("expected 2 persisted tags, got %#v", storedTags)
	}
	names := map[string]bool{}
	for _, tag := range storedTags {
		names[tag.Name] = true
	}
	if !names["前端"] || !names["新建标签"] {
		t.Fatalf("unexpected tag names: %#v", storedTags)
	}
	if _, err := tagRepo.FindVisibleByName(context.Background(), "22222222-2222-4222-8222-222222222221", "新建标签"); err != nil {
		t.Fatalf("expected custom tag to be created: %v", err)
	}
}

func newProjectCreateSidebarTestContext(t *testing.T) (
	*svc.ServiceContext,
	*fakeProjectRepository,
	*fakeTagRepository,
	*fakeProjectTagRepository,
	*fakeProjectRelationsModel,
) {
	t.Helper()
	nexusServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/wikis":
			_ = json.NewEncoder(w).Encode(nexus.CreateWikiResponse{ID: "wiki-created", DisplayName: "侧栏项目", Classification: "Business"})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/permissions/users"):
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	t.Cleanup(nexusServer.Close)

	svcCtx, projectRepo, _, _, _ := newProjectTestServiceContext()
	svcCtx.NexusClient = nexus.NewClient(nexus.Config{BaseURL: nexusServer.URL, APIKey: "key", APIToken: "token"})

	tagRepo := newFakeTagRepository()
	projectTagRepo := newFakeProjectTagRepository(tagRepo)
	relations := newFakeProjectRelationsModel()
	svcCtx.TagRepo = tagRepo
	svcCtx.ProjectTagRepo = projectTagRepo
	svcCtx.ProjectRelationsModel = relations
	return svcCtx, projectRepo, tagRepo, projectTagRepo, relations
}

type fakeProjectRelationsModel struct {
	mu      sync.Mutex
	related map[string][]string
}

func newFakeProjectRelationsModel() *fakeProjectRelationsModel {
	return &fakeProjectRelationsModel{related: map[string][]string{}}
}

func (m *fakeProjectRelationsModel) FindRelatedIDs(_ context.Context, projectID string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.related[projectID]...), nil
}

func (m *fakeProjectRelationsModel) UpsertRelations(_ context.Context, projectID string, targetIDs []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	projectID = strings.TrimSpace(projectID)
	cleaned := make([]string, 0, len(targetIDs))
	seen := map[string]struct{}{}
	for _, id := range targetIDs {
		id = strings.TrimSpace(id)
		if id == "" || id == projectID {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		cleaned = append(cleaned, id)
	}
	m.related[projectID] = cleaned
	return nil
}

type fakeProjectTagRepository struct {
	mu   sync.Mutex
	byID map[string][]string
	tags *fakeTagRepository
}

func newFakeProjectTagRepository(tags *fakeTagRepository) *fakeProjectTagRepository {
	return &fakeProjectTagRepository{byID: map[string][]string{}, tags: tags}
}

func (r *fakeProjectTagRepository) ListByProjectID(_ context.Context, projectID string) ([]repo.TagRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.recordsLocked(projectID), nil
}

func (r *fakeProjectTagRepository) ListByProjectIDs(_ context.Context, projectIDs []string) (map[string][]repo.TagRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[string][]repo.TagRecord, len(projectIDs))
	for _, projectID := range projectIDs {
		out[projectID] = r.recordsLocked(projectID)
	}
	return out, nil
}

func (r *fakeProjectTagRepository) Replace(_ context.Context, projectID string, tagIDs []string, _ string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	cleaned := make([]string, 0, len(tagIDs))
	seen := map[string]struct{}{}
	for _, id := range tagIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		cleaned = append(cleaned, id)
	}
	r.byID[strings.TrimSpace(projectID)] = cleaned
	return nil
}

func (r *fakeProjectTagRepository) recordsLocked(projectID string) []repo.TagRecord {
	ids := r.byID[projectID]
	out := make([]repo.TagRecord, 0, len(ids))
	for _, id := range ids {
		if row, ok := r.tags.byID[id]; ok {
			out = append(out, row)
		}
	}
	return out
}

// asProjectCreateSystemAdmin 让请求以系统管理员身份创建项目。
// REQ-9603 之后创建项目只对系统管理员和资源池 PMO 开放；本文件的用例验证的是
// 字段落库，不是权限（权限用例在 logic/project_create_space_permission_test.go），
// 所以统一给一个过得了身份门槛的调用方。有 x-user-id 时沿用它，保持 created_by 断言不变。
func asProjectCreateSystemAdmin(req *http.Request) *http.Request {
	userID := strings.TrimSpace(req.Header.Get("x-user-id"))
	if userID == "" {
		userID = "44444444-4444-4444-8444-444444444441"
	}
	ctx := context.WithValue(req.Context(), ctxkey.UserIDKey, userID)
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	return req.WithContext(ctx)
}
