package handler

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/rest/pathvar"
)

func TestPutBugTagsHandler_ReplaceCreateUnbindAndClear(t *testing.T) {
	svcCtx, tags, bindings := newBugTagTestServiceContext()
	now := time.Unix(10, 0).UTC()
	tags.seed(repo.TagRecord{ID: "defect", SpaceID: "space-1", Name: "缺陷", Kind: "CUSTOM", CreatedAt: now, UpdatedAt: now})
	tags.seed(repo.TagRecord{ID: "hotfix", SpaceID: "space-1", Name: "hotfix", Kind: "CUSTOM", CreatedAt: now, UpdatedAt: now})
	tags.seed(repo.TagRecord{ID: "urgent", SpaceID: "space-1", Name: "紧急", Kind: "CUSTOM", CreatedAt: now, UpdatedAt: now})
	bindings.replace("bug-1", []string{"defect", "hotfix", "urgent"})

	req := pathvar.WithVars(httptest.NewRequest(http.MethodPut, "/api/bugs/bug-1/tags", bytes.NewBufferString(`{"names":["缺陷","P0"]}`)), map[string]string{"id": "bug-1"})
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
	rec := httptest.NewRecorder()
	PutBugTagsHandler(svcCtx).ServeHTTP(rec, req)
	assertLifecycleStatus(t, rec, http.StatusOK)

	var resp struct {
		Data struct {
			Tags []struct {
				ID   string `json:"id"`
				Name string `json:"name"`
				Kind string `json:"kind"`
			} `json:"tags"`
		} `json:"data"`
	}
	decodeLifecycleBody(t, rec, &resp)
	if len(resp.Data.Tags) != 2 {
		t.Fatalf("tags=%#v", resp.Data.Tags)
	}
	got := map[string]string{}
	for _, tag := range resp.Data.Tags {
		got[tag.Name] = tag.Kind
	}
	if got["缺陷"] != "CUSTOM" || got["p0"] != "CUSTOM" {
		t.Fatalf("got=%v", got)
	}
	if _, ok := tags.byID["hotfix"]; !ok {
		t.Fatal("unbind must keep dictionary row")
	}
	if len(bindings.byBug["bug-1"]) != 2 {
		t.Fatalf("bindings=%v", bindings.byBug["bug-1"])
	}

	clearReq := pathvar.WithVars(httptest.NewRequest(http.MethodPut, "/api/bugs/bug-1/tags", bytes.NewBufferString(`{"names":[]}`)), map[string]string{"id": "bug-1"})
	clearReq.Header.Set("Content-Type", "application/json")
	clearRec := httptest.NewRecorder()
	PutBugTagsHandler(svcCtx).ServeHTTP(clearRec, clearReq)
	assertLifecycleStatus(t, clearRec, http.StatusOK)
	if len(bindings.byBug["bug-1"]) != 0 {
		t.Fatalf("expected empty bindings, got %v", bindings.byBug["bug-1"])
	}
}

func TestPutBugTagsHandler_ReuseSystemLongName(t *testing.T) {
	svcCtx, tags, _ := newBugTagTestServiceContext()
	now := time.Unix(10, 0).UTC()
	tags.seed(repo.TagRecord{ID: "sys-1", SpaceID: "", Name: "gatepay-l1潜在影响", Kind: "SYSTEM", CreatedAt: now, UpdatedAt: now})

	req := pathvar.WithVars(httptest.NewRequest(http.MethodPut, "/api/bugs/bug-1/tags", bytes.NewBufferString(`{"names":["GatePay-L1潜在影响"]}`)), map[string]string{"id": "bug-1"})
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	PutBugTagsHandler(svcCtx).ServeHTTP(rec, req)
	assertLifecycleStatus(t, rec, http.StatusOK)
	if len(tags.byID) != 1 {
		t.Fatalf("should reuse system tag, stored=%d", len(tags.byID))
	}
}

func TestPutBugTagsHandler_CustomLimitAndNewNameTooLong(t *testing.T) {
	svcCtx, tags, _ := newBugTagTestServiceContext()
	now := time.Unix(10, 0).UTC()
	names := make([]string, 0, 11)
	for i := 1; i <= 10; i++ {
		name := fmt.Sprintf("标签%d", i)
		names = append(names, name)
		tags.seed(repo.TagRecord{ID: fmt.Sprintf("c%d", i), SpaceID: "space-1", Name: name, Kind: "CUSTOM", CreatedAt: now, UpdatedAt: now})
	}
	names = append(names, "第十一")

	limitBody, _ := json.Marshal(map[string]any{"names": names})
	limitReq := pathvar.WithVars(httptest.NewRequest(http.MethodPut, "/api/bugs/bug-1/tags", bytes.NewBuffer(limitBody)), map[string]string{"id": "bug-1"})
	limitReq.Header.Set("Content-Type", "application/json")
	limitRec := httptest.NewRecorder()
	PutBugTagsHandler(svcCtx).ServeHTTP(limitRec, limitReq)
	assertLifecycleError(t, limitRec, http.StatusBadRequest, "自定义标签最多 10 个")

	longReq := pathvar.WithVars(httptest.NewRequest(http.MethodPut, "/api/bugs/bug-1/tags", bytes.NewBufferString(`{"names":["abcdefghijklmnopqrstu"]}`)), map[string]string{"id": "bug-1"})
	longReq.Header.Set("Content-Type", "application/json")
	longRec := httptest.NewRecorder()
	PutBugTagsHandler(svcCtx).ServeHTTP(longRec, longReq)
	assertLifecycleError(t, longRec, http.StatusBadRequest, "tag name is too long")
}

func TestPutBugTagsHandler_BugNotFound(t *testing.T) {
	svcCtx, _, _ := newBugTagTestServiceContext()
	req := pathvar.WithVars(httptest.NewRequest(http.MethodPut, "/api/bugs/missing/tags", bytes.NewBufferString(`{"names":[]}`)), map[string]string{"id": "missing"})
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	PutBugTagsHandler(svcCtx).ServeHTTP(rec, req)
	assertLifecycleError(t, rec, http.StatusNotFound, "bug not found")
}

func TestPutBugTagsHandler_LegacyBugUsesPayloadSpaceID(t *testing.T) {
	svcCtx, tags, bindings := newBugTagTestServiceContext()
	req := pathvar.WithVars(httptest.NewRequest(http.MethodPut, "/api/bugs/bug-legacy/tags", bytes.NewBufferString(`{"names":["hotfix"],"spaceId":"space-1"}`)), map[string]string{"id": "bug-legacy"})
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	PutBugTagsHandler(svcCtx).ServeHTTP(rec, req)
	assertLifecycleStatus(t, rec, http.StatusOK)
	if len(bindings.byBug["bug-legacy"]) != 1 {
		t.Fatalf("bindings=%v", bindings.byBug["bug-legacy"])
	}
	created := tags.byID[bindings.byBug["bug-legacy"][0]]
	if created.Name != "hotfix" || created.Kind != "CUSTOM" || created.SpaceID != "space-1" {
		t.Fatalf("created=%#v", created)
	}
}

func TestPutBugTagsHandler_LegacyBugRequiresSpaceID(t *testing.T) {
	svcCtx, _, _ := newBugTagTestServiceContext()
	req := pathvar.WithVars(httptest.NewRequest(http.MethodPut, "/api/bugs/bug-legacy/tags", bytes.NewBufferString(`{"names":["hotfix"]}`)), map[string]string{"id": "bug-legacy"})
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	PutBugTagsHandler(svcCtx).ServeHTTP(rec, req)
	assertLifecycleError(t, rec, http.StatusBadRequest, "spaceId is required")
}

func newBugTagTestServiceContext() (*svc.ServiceContext, *fakeTagRepository, *fakeBugTagRepository) {
	tags := newFakeTagRepository()
	bindings := newFakeBugTagRepository(tags)
	return &svc.ServiceContext{
		ModelStores: svc.ModelStores{BugsModel: &stubBugsSpaceModel{
			spaceByID: map[string]string{"bug-1": "space-1", "bug-legacy": ""},
		}},
		TagRepo:    tags,
		BugTagRepo: bindings,
	}, tags, bindings
}

type stubBugsSpaceModel struct {
	model.BugsModel
	spaceByID map[string]string
}

func (m *stubBugsSpaceModel) FindOne(_ context.Context, id string) (*model.Bugs, error) {
	space, ok := m.spaceByID[id]
	if !ok {
		return nil, model.ErrNotFound
	}
	return &model.Bugs{
		Id:      id,
		SpaceId: sql.NullString{String: space, Valid: space != ""},
	}, nil
}

type fakeBugTagRepository struct {
	mu    sync.Mutex
	byBug map[string][]string
	tags  *fakeTagRepository
}

func newFakeBugTagRepository(tags *fakeTagRepository) *fakeBugTagRepository {
	return &fakeBugTagRepository{byBug: map[string][]string{}, tags: tags}
}

func (r *fakeBugTagRepository) replace(bugID string, tagIDs []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.byBug[bugID] = append([]string{}, tagIDs...)
}

func (r *fakeBugTagRepository) ListByBugID(_ context.Context, bugID string) ([]repo.TagRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.recordsLocked(bugID), nil
}

func (r *fakeBugTagRepository) ListByBugIDs(_ context.Context, bugIDs []string) (map[string][]repo.TagRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[string][]repo.TagRecord, len(bugIDs))
	for _, id := range bugIDs {
		out[id] = r.recordsLocked(id)
	}
	return out, nil
}

func (r *fakeBugTagRepository) Replace(_ context.Context, bugID string, tagIDs []string, _ string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	copied := make([]string, 0, len(tagIDs))
	seen := map[string]struct{}{}
	for _, id := range tagIDs {
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		copied = append(copied, id)
	}
	r.byBug[bugID] = copied
	return nil
}

func (r *fakeBugTagRepository) recordsLocked(bugID string) []repo.TagRecord {
	ids := r.byBug[bugID]
	out := make([]repo.TagRecord, 0, len(ids))
	r.tags.mu.Lock()
	defer r.tags.mu.Unlock()
	for _, id := range ids {
		if row, ok := r.tags.byID[id]; ok {
			out = append(out, row)
		}
	}
	return out
}
