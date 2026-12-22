package handler

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/rest/pathvar"
)

func TestCreateTagHandler_LowercasesAndCreates(t *testing.T) {
	svcCtx, tags := newTagTestServiceContext()
	req := httptest.NewRequest(http.MethodPost, "/api/tags", bytes.NewBufferString(`{"spaceId":"space-1","name":"BUG"}`))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
	rec := httptest.NewRecorder()
	CreateTagHandler(svcCtx).ServeHTTP(rec, req)

	assertLifecycleStatus(t, rec, http.StatusCreated)
	var resp struct {
		Data struct {
			Name    string `json:"name"`
			Kind    string `json:"kind"`
			SpaceID string `json:"spaceId"`
		} `json:"data"`
	}
	decodeLifecycleBody(t, rec, &resp)
	if resp.Data.Name != "bug" || resp.Data.Kind != "CUSTOM" || resp.Data.SpaceID != "space-1" {
		t.Fatalf("unexpected tag: %#v", resp.Data)
	}
	if len(tags.byID) != 1 {
		t.Fatalf("stored=%d", len(tags.byID))
	}
}

func TestCreateTagHandler_DuplicateConflict(t *testing.T) {
	svcCtx, tags := newTagTestServiceContext()
	tags.seed(repo.TagRecord{ID: "t1", SpaceID: "space-1", Name: "bug", Kind: "CUSTOM", CreatedAt: time.Unix(1, 0), UpdatedAt: time.Unix(1, 0)})
	req := httptest.NewRequest(http.MethodPost, "/api/tags", bytes.NewBufferString(`{"spaceId":"space-1","name":"Bug"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	CreateTagHandler(svcCtx).ServeHTTP(rec, req)
	assertLifecycleError(t, rec, http.StatusConflict, "已存在同名标签（名称大小写不敏感）")
}

func TestCreateTagHandler_CustomRequiresSpaceID(t *testing.T) {
	svcCtx, _ := newTagTestServiceContext()
	req := httptest.NewRequest(http.MethodPost, "/api/tags", bytes.NewBufferString(`{"name":"bug"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	CreateTagHandler(svcCtx).ServeHTTP(rec, req)
	assertLifecycleError(t, rec, http.StatusBadRequest, "spaceId is required")
}

func TestCreateTagHandler_SystemDoesNotRequireSpaceID(t *testing.T) {
	svcCtx, tags := newTagTestServiceContext()
	req := httptest.NewRequest(http.MethodPost, "/api/tags", bytes.NewBufferString(`{"name":"GatePay-L1潜在影响","kind":"SYSTEM"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	CreateTagHandler(svcCtx).ServeHTTP(rec, req)
	assertLifecycleStatus(t, rec, http.StatusCreated)
	var resp struct {
		Data struct {
			Name    string `json:"name"`
			Kind    string `json:"kind"`
			SpaceID string `json:"spaceId"`
		} `json:"data"`
	}
	decodeLifecycleBody(t, rec, &resp)
	if resp.Data.Name != "gatepay-l1潜在影响" || resp.Data.Kind != "SYSTEM" || resp.Data.SpaceID != "" {
		t.Fatalf("unexpected system tag: %#v", resp.Data)
	}
	if len(tags.byID) != 1 {
		t.Fatalf("stored=%d", len(tags.byID))
	}
}

func TestCreateTagHandler_CustomConflictsWithSystem(t *testing.T) {
	svcCtx, tags := newTagTestServiceContext()
	now := time.Unix(1, 0).UTC()
	tags.seed(repo.TagRecord{ID: "sys", SpaceID: "", Name: "宣发", Kind: "SYSTEM", CreatedAt: now, UpdatedAt: now})
	req := httptest.NewRequest(http.MethodPost, "/api/tags", bytes.NewBufferString(`{"spaceId":"space-1","name":"宣发"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	CreateTagHandler(svcCtx).ServeHTTP(rec, req)
	assertLifecycleError(t, rec, http.StatusConflict, "已存在同名标签（名称大小写不敏感）")
}

func TestCreateTagHandler_NameTooLong(t *testing.T) {
	svcCtx, _ := newTagTestServiceContext()
	req := httptest.NewRequest(http.MethodPost, "/api/tags", bytes.NewBufferString(`{"spaceId":"space-1","name":"abcdefghijklmnopqrstu"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	CreateTagHandler(svcCtx).ServeHTTP(rec, req)
	assertLifecycleError(t, rec, http.StatusBadRequest, "tag name is too long")
}

func TestListTagsHandler_RequiresSpaceID(t *testing.T) {
	svcCtx, _ := newTagTestServiceContext()
	req := httptest.NewRequest(http.MethodGet, "/api/tags", nil)
	rec := httptest.NewRecorder()
	ListTagsHandler(svcCtx).ServeHTTP(rec, req)
	assertLifecycleError(t, rec, http.StatusBadRequest, "spaceId is required")
}

func TestListTagsHandler_IncludesGlobalSystem(t *testing.T) {
	svcCtx, tags := newTagTestServiceContext()
	now := time.Unix(10, 0).UTC()
	tags.seed(repo.TagRecord{ID: "sys", SpaceID: "", Name: "宣发", Kind: "SYSTEM", CreatedAt: now, UpdatedAt: now})
	tags.seed(repo.TagRecord{ID: "a", SpaceID: "space-1", Name: "bug", Kind: "CUSTOM", CreatedAt: now, UpdatedAt: now})
	tags.seed(repo.TagRecord{ID: "b", SpaceID: "space-2", Name: "hotfix", Kind: "CUSTOM", CreatedAt: now, UpdatedAt: now})

	req := httptest.NewRequest(http.MethodGet, "/api/tags?spaceId=space-1", nil)
	rec := httptest.NewRecorder()
	ListTagsHandler(svcCtx).ServeHTTP(rec, req)
	assertLifecycleStatus(t, rec, http.StatusOK)
	var resp struct {
		Data struct {
			List []struct {
				ID string `json:"id"`
			} `json:"list"`
			Total int64 `json:"total"`
		} `json:"data"`
	}
	decodeLifecycleBody(t, rec, &resp)
	if resp.Data.Total != 2 {
		t.Fatalf("unexpected list: %#v", resp.Data)
	}
	got := map[string]struct{}{}
	for _, item := range resp.Data.List {
		got[item.ID] = struct{}{}
	}
	if _, ok := got["sys"]; !ok {
		t.Fatal("missing global system tag")
	}
	if _, ok := got["a"]; !ok {
		t.Fatal("missing space custom tag")
	}
	if _, ok := got["b"]; ok {
		t.Fatal("other space custom tag leaked")
	}
}

func TestListTagsHandler_StableShape(t *testing.T) {
	svcCtx, tags := newTagTestServiceContext()
	now := time.Unix(10, 0).UTC()
	tags.seed(repo.TagRecord{ID: "sys", SpaceID: "", Name: "宣发", Code: "promo", Kind: "SYSTEM", CreatedAt: now, UpdatedAt: now})
	tags.seed(repo.TagRecord{ID: "c1", SpaceID: "space-1", Name: "qc", Kind: "CUSTOM", CreatedAt: now, UpdatedAt: now})

	req := httptest.NewRequest(http.MethodGet, "/api/tags?spaceId=space-1", nil)
	rec := httptest.NewRecorder()
	ListTagsHandler(svcCtx).ServeHTTP(rec, req)
	assertLifecycleStatus(t, rec, http.StatusOK)
	var resp struct {
		Data struct {
			List []map[string]any `json:"list"`
		} `json:"data"`
	}
	decodeLifecycleBody(t, rec, &resp)
	if len(resp.Data.List) != 2 {
		t.Fatalf("list=%#v", resp.Data.List)
	}
	for _, item := range resp.Data.List {
		for _, key := range []string{"id", "spaceId", "name", "code", "kind"} {
			if _, ok := item[key]; !ok {
				t.Fatalf("missing %s: %v", key, item)
			}
		}
		if _, ok := item["createdAt"]; ok {
			t.Fatalf("createdAt should be omitted: %v", item)
		}
		if _, ok := item["updatedAt"]; ok {
			t.Fatalf("updatedAt should be omitted: %v", item)
		}
	}
}

func TestGetPatchDeleteTagHandlers(t *testing.T) {
	svcCtx, tags := newTagTestServiceContext()
	now := time.Unix(10, 0).UTC()
	tags.seed(repo.TagRecord{ID: "t1", SpaceID: "space-1", Name: "bug", Kind: "CUSTOM", CreatedAt: now, UpdatedAt: now})

	getReq := pathvar.WithVars(httptest.NewRequest(http.MethodGet, "/api/tags/t1", nil), map[string]string{"id": "t1"})
	getRec := httptest.NewRecorder()
	GetTagHandler(svcCtx).ServeHTTP(getRec, getReq)
	assertLifecycleStatus(t, getRec, http.StatusOK)

	patchReq := pathvar.WithVars(httptest.NewRequest(http.MethodPatch, "/api/tags/t1", bytes.NewBufferString(`{"name":"HOTFIX","kind":"SYSTEM"}`)), map[string]string{"id": "t1"})
	patchReq.Header.Set("Content-Type", "application/json")
	patchRec := httptest.NewRecorder()
	PatchTagHandler(svcCtx).ServeHTTP(patchRec, patchReq)
	assertLifecycleStatus(t, patchRec, http.StatusOK)
	var patchResp struct {
		Data struct {
			Name string `json:"name"`
			Kind string `json:"kind"`
		} `json:"data"`
	}
	decodeLifecycleBody(t, patchRec, &patchResp)
	if patchResp.Data.Name != "hotfix" || patchResp.Data.Kind != "SYSTEM" {
		t.Fatalf("patch=%#v", patchResp.Data)
	}
	if tags.byID["t1"].SpaceID != "" {
		t.Fatalf("system tag must clear spaceId, got %q", tags.byID["t1"].SpaceID)
	}

	delReq := pathvar.WithVars(httptest.NewRequest(http.MethodDelete, "/api/tags/t1", nil), map[string]string{"id": "t1"})
	delRec := httptest.NewRecorder()
	DeleteTagHandler(svcCtx).ServeHTTP(delRec, delReq)
	assertLifecycleStatus(t, delRec, http.StatusOK)
	if _, ok := tags.byID["t1"]; ok {
		t.Fatal("expected soft delete")
	}
	getMissing := pathvar.WithVars(httptest.NewRequest(http.MethodGet, "/api/tags/t1", nil), map[string]string{"id": "t1"})
	missingRec := httptest.NewRecorder()
	GetTagHandler(svcCtx).ServeHTTP(missingRec, getMissing)
	assertLifecycleError(t, missingRec, http.StatusNotFound, repo.ErrTagNotFound.Error())
}

func TestGetTagHandler_ReturnsCode(t *testing.T) {
	svcCtx, tags := newTagTestServiceContext()
	now := time.Unix(10, 0).UTC()
	tags.seed(repo.TagRecord{ID: "sys", SpaceID: "", Name: "宣发", Code: "promo", Kind: "SYSTEM", CreatedAt: now, UpdatedAt: now})

	req := pathvar.WithVars(httptest.NewRequest(http.MethodGet, "/api/tags/sys", nil), map[string]string{"id": "sys"})
	rec := httptest.NewRecorder()
	GetTagHandler(svcCtx).ServeHTTP(rec, req)
	assertLifecycleStatus(t, rec, http.StatusOK)
	var resp struct {
		Data struct {
			Name string `json:"name"`
			Code string `json:"code"`
			Kind string `json:"kind"`
		} `json:"data"`
	}
	decodeLifecycleBody(t, rec, &resp)
	if resp.Data.Name != "宣发" || resp.Data.Code != "promo" || resp.Data.Kind != "SYSTEM" {
		t.Fatalf("unexpected tag: %#v", resp.Data)
	}
}

func newTagTestServiceContext() (*svc.ServiceContext, *fakeTagRepository) {
	tags := newFakeTagRepository()
	return &svc.ServiceContext{TagRepo: tags}, tags
}

type fakeTagRepository struct {
	mu   sync.Mutex
	byID map[string]repo.TagRecord
	seq  int
}

func newFakeTagRepository() *fakeTagRepository {
	return &fakeTagRepository{byID: map[string]repo.TagRecord{}}
}

func (r *fakeTagRepository) seed(row repo.TagRecord) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.byID[row.ID] = row
}

func (r *fakeTagRepository) List(_ context.Context, filter repo.TagListFilter) ([]repo.TagRecord, int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]repo.TagRecord, 0)
	for _, row := range r.byID {
		if !tagVisibleInSpace(row, filter.SpaceID, filter.Kind) {
			continue
		}
		if filter.Keyword != "" && !strings.Contains(row.Name, filter.Keyword) {
			continue
		}
		out = append(out, row)
	}
	total := int64(len(out))
	if filter.Limit > 0 {
		start := filter.Offset
		if start > len(out) {
			start = len(out)
		}
		end := start + filter.Limit
		if end > len(out) {
			end = len(out)
		}
		out = out[start:end]
	}
	return out, total, nil
}

func (r *fakeTagRepository) Get(_ context.Context, id string) (repo.TagRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	row, ok := r.byID[id]
	if !ok {
		return repo.TagRecord{}, repo.ErrTagNotFound
	}
	return row, nil
}

func (r *fakeTagRepository) FindVisibleByName(_ context.Context, spaceID, name string) (repo.TagRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var custom repo.TagRecord
	foundCustom := false
	for _, row := range r.byID {
		if row.Name != name {
			continue
		}
		if row.Kind == "SYSTEM" && row.SpaceID == "" {
			return row, nil
		}
		if row.Kind == "CUSTOM" && row.SpaceID == spaceID {
			custom = row
			foundCustom = true
		}
	}
	if foundCustom {
		return custom, nil
	}
	return repo.TagRecord{}, repo.ErrTagNotFound
}

func (r *fakeTagRepository) Create(_ context.Context, input repo.CreateTagInput) (repo.TagRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	spaceID := input.SpaceID
	if input.Kind == "SYSTEM" {
		spaceID = ""
	}
	for _, row := range r.byID {
		if row.Name != input.Name {
			continue
		}
		if input.Kind == "SYSTEM" && row.Kind == "SYSTEM" && row.SpaceID == "" {
			return repo.TagRecord{}, repo.ErrTagDuplicate
		}
		if input.Kind != "SYSTEM" && ((row.Kind == "SYSTEM" && row.SpaceID == "") || (row.Kind == "CUSTOM" && row.SpaceID == spaceID)) {
			return repo.TagRecord{}, repo.ErrTagDuplicate
		}
	}
	r.seq++
	now := time.Unix(int64(100+r.seq), 0).UTC()
	row := repo.TagRecord{
		ID:        fmt.Sprintf("tag-%d", r.seq),
		SpaceID:   spaceID,
		Name:      input.Name,
		Kind:      input.Kind,
		CreatedBy: input.CreatedBy,
		UpdatedBy: input.CreatedBy,
		CreatedAt: now,
		UpdatedAt: now,
	}
	r.byID[row.ID] = row
	return row, nil
}

func (r *fakeTagRepository) Update(_ context.Context, input repo.UpdateTagInput) (repo.TagRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	row, ok := r.byID[input.ID]
	if !ok {
		return repo.TagRecord{}, repo.ErrTagNotFound
	}
	row.Name = input.Name
	row.Kind = input.Kind
	if input.Kind == "SYSTEM" {
		row.SpaceID = ""
	}
	row.UpdatedBy = input.UpdatedBy
	row.UpdatedAt = time.Unix(200, 0).UTC()
	r.byID[input.ID] = row
	return row, nil
}

func (r *fakeTagRepository) SoftDelete(_ context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.byID[id]; !ok {
		return repo.ErrTagNotFound
	}
	delete(r.byID, id)
	return nil
}

func TestPutRequirementTagsHandler_ReplaceCreateUnbindAndClear(t *testing.T) {
	svcCtx, tags, bindings := newRequirementTagTestServiceContext()
	now := time.Unix(10, 0).UTC()
	tags.seed(repo.TagRecord{ID: "defect", SpaceID: "space-1", Name: "缺陷", Kind: "CUSTOM", CreatedAt: now, UpdatedAt: now})
	tags.seed(repo.TagRecord{ID: "hotfix", SpaceID: "space-1", Name: "hotfix", Kind: "CUSTOM", CreatedAt: now, UpdatedAt: now})
	tags.seed(repo.TagRecord{ID: "urgent", SpaceID: "space-1", Name: "紧急", Kind: "CUSTOM", CreatedAt: now, UpdatedAt: now})
	bindings.replace("req-1", []string{"defect", "hotfix", "urgent"})

	req := pathvar.WithVars(httptest.NewRequest(http.MethodPut, "/api/requirements/req-1/tags", bytes.NewBufferString(`{"names":["缺陷","P0"]}`)), map[string]string{"id": "req-1"})
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
	rec := httptest.NewRecorder()
	PutRequirementTagsHandler(svcCtx).ServeHTTP(rec, req)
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
	if len(bindings.byReq["req-1"]) != 2 {
		t.Fatalf("bindings=%v", bindings.byReq["req-1"])
	}

	clearReq := pathvar.WithVars(httptest.NewRequest(http.MethodPut, "/api/requirements/req-1/tags", bytes.NewBufferString(`{"names":[]}`)), map[string]string{"id": "req-1"})
	clearReq.Header.Set("Content-Type", "application/json")
	clearReq = withRequirementTagTestActor(clearReq)
	clearRec := httptest.NewRecorder()
	PutRequirementTagsHandler(svcCtx).ServeHTTP(clearRec, clearReq)
	assertLifecycleStatus(t, clearRec, http.StatusOK)
	if len(bindings.byReq["req-1"]) != 0 {
		t.Fatalf("expected empty bindings, got %v", bindings.byReq["req-1"])
	}
}

func TestPutRequirementTagsHandler_ReuseSystemLongName(t *testing.T) {
	svcCtx, tags, _ := newRequirementTagTestServiceContext()
	now := time.Unix(10, 0).UTC()
	tags.seed(repo.TagRecord{ID: "sys-1", SpaceID: "", Name: "gatepay-l1潜在影响", Kind: "SYSTEM", CreatedAt: now, UpdatedAt: now})

	req := pathvar.WithVars(httptest.NewRequest(http.MethodPut, "/api/requirements/req-1/tags", bytes.NewBufferString(`{"names":["GatePay-L1潜在影响"]}`)), map[string]string{"id": "req-1"})
	req.Header.Set("Content-Type", "application/json")
	req = withRequirementTagTestActor(req)
	rec := httptest.NewRecorder()
	PutRequirementTagsHandler(svcCtx).ServeHTTP(rec, req)
	assertLifecycleStatus(t, rec, http.StatusOK)
	if len(tags.byID) != 1 {
		t.Fatalf("should reuse system tag, stored=%d", len(tags.byID))
	}
}

func TestPutRequirementTagsHandler_NameLengthBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name  string
		valid bool
	}{
		{"一二三四五六七八九十", true},
		{"一二三四五六七八九十一", false},
		{"abcdefghijklmnopqrst", true},
		{"abcdefghijklmnopqrstu", false},
		{"中文abcdefgh", true},
		{"中文abcdefghi", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svcCtx, tags, bindings := newRequirementTagTestServiceContext()
			req := pathvar.WithVars(httptest.NewRequest(http.MethodPut, "/api/requirements/req-1/tags", bytes.NewBufferString(fmt.Sprintf(`{"names":[%q]}`, tc.name))), map[string]string{"id": "req-1"})
			req.Header.Set("Content-Type", "application/json")
			req = withRequirementTagTestActor(req)
			rec := httptest.NewRecorder()
			PutRequirementTagsHandler(svcCtx).ServeHTTP(rec, req)
			if !tc.valid {
				assertLifecycleError(t, rec, http.StatusBadRequest, "tag name is too long")
				if len(tags.byID) != 0 || len(bindings.byReq["req-1"]) != 0 {
					t.Fatal("invalid name must not create or bind a tag")
				}
				return
			}
			assertLifecycleStatus(t, rec, http.StatusOK)
			var resp struct {
				Data struct {
					Tags []struct {
						Name string `json:"name"`
					} `json:"tags"`
				} `json:"data"`
			}
			decodeLifecycleBody(t, rec, &resp)
			if len(resp.Data.Tags) != 1 || resp.Data.Tags[0].Name != tc.name || len(tags.byID) != 1 || len(bindings.byReq["req-1"]) != 1 {
				t.Fatalf("tag must be returned, stored and bound: %+v", resp)
			}
		})
	}
}

func TestPutRequirementTagsHandler_CustomLimitAndNewNameTooLong(t *testing.T) {
	svcCtx, tags, _ := newRequirementTagTestServiceContext()
	now := time.Unix(10, 0).UTC()
	names := make([]string, 0, 11)
	for i := 1; i <= 10; i++ {
		name := fmt.Sprintf("标签%d", i)
		names = append(names, name)
		tags.seed(repo.TagRecord{ID: fmt.Sprintf("c%d", i), SpaceID: "space-1", Name: name, Kind: "CUSTOM", CreatedAt: now, UpdatedAt: now})
	}
	names = append(names, "第十一")

	limitBody, _ := json.Marshal(map[string]any{"names": names})
	limitReq := pathvar.WithVars(httptest.NewRequest(http.MethodPut, "/api/requirements/req-1/tags", bytes.NewBuffer(limitBody)), map[string]string{"id": "req-1"})
	limitReq.Header.Set("Content-Type", "application/json")
	limitReq = withRequirementTagTestActor(limitReq)
	limitRec := httptest.NewRecorder()
	PutRequirementTagsHandler(svcCtx).ServeHTTP(limitRec, limitReq)
	assertLifecycleError(t, limitRec, http.StatusBadRequest, "自定义标签最多 10 个")

	longReq := pathvar.WithVars(httptest.NewRequest(http.MethodPut, "/api/requirements/req-1/tags", bytes.NewBufferString(`{"names":["abcdefghijklmnopqrstu"]}`)), map[string]string{"id": "req-1"})
	longReq.Header.Set("Content-Type", "application/json")
	longReq = withRequirementTagTestActor(longReq)
	longRec := httptest.NewRecorder()
	PutRequirementTagsHandler(svcCtx).ServeHTTP(longRec, longReq)
	assertLifecycleError(t, longRec, http.StatusBadRequest, "tag name is too long")
}

func TestPutRequirementTagsHandler_RequirementNotFound(t *testing.T) {
	svcCtx, _, _ := newRequirementTagTestServiceContext()
	req := pathvar.WithVars(httptest.NewRequest(http.MethodPut, "/api/requirements/missing/tags", bytes.NewBufferString(`{"names":[]}`)), map[string]string{"id": "missing"})
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	PutRequirementTagsHandler(svcCtx).ServeHTTP(rec, req)
	assertLifecycleError(t, rec, http.StatusNotFound, "requirement not found")
}

func newRequirementTagTestServiceContext() (*svc.ServiceContext, *fakeTagRepository, *fakeRequirementTagRepository) {
	tags := newFakeTagRepository()
	bindings := newFakeRequirementTagRepository(tags)
	return &svc.ServiceContext{
		ModelStores: svc.ModelStores{RequirementsModel: &stubRequirementSpaceModel{
			spaceByID: map[string]string{"req-1": "space-1"},
		}},
		TagRepo:            tags,
		RequirementTagRepo: bindings,
	}, tags, bindings
}

type stubRequirementSpaceModel struct {
	model.RequirementsModel
	spaceByID map[string]string
	row       *model.Requirements
}

func (m *stubRequirementSpaceModel) FindOne(_ context.Context, id string) (*model.Requirements, error) {
	if _, ok := m.spaceByID[id]; !ok {
		return nil, model.ErrNotFound
	}
	if m.row != nil {
		return m.row, nil
	}
	return &model.Requirements{Id: id, Status: "ACTIVE", CreatedBy: sql.NullString{String: "user-1", Valid: true}}, nil
}

func withRequirementTagTestActor(req *http.Request) *http.Request {
	return req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
}

func (m *stubRequirementSpaceModel) GetSpaceIDByRequirementID(_ context.Context, id string) (string, error) {
	if space, ok := m.spaceByID[id]; ok {
		return space, nil
	}
	return "", model.ErrNotFound
}

type fakeRequirementTagRepository struct {
	mu    sync.Mutex
	byReq map[string][]string
	tags  *fakeTagRepository
}

func newFakeRequirementTagRepository(tags *fakeTagRepository) *fakeRequirementTagRepository {
	return &fakeRequirementTagRepository{byReq: map[string][]string{}, tags: tags}
}

func (r *fakeRequirementTagRepository) replace(requirementID string, tagIDs []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	copied := append([]string{}, tagIDs...)
	r.byReq[requirementID] = copied
}

func (r *fakeRequirementTagRepository) ListByRequirementID(_ context.Context, requirementID string) ([]repo.TagRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.recordsLocked(requirementID), nil
}

func (r *fakeRequirementTagRepository) ListByRequirementIDs(_ context.Context, requirementIDs []string) (map[string][]repo.TagRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[string][]repo.TagRecord, len(requirementIDs))
	for _, id := range requirementIDs {
		out[id] = r.recordsLocked(id)
	}
	return out, nil
}

func (r *fakeRequirementTagRepository) Replace(_ context.Context, requirementID string, tagIDs []string, _ string) error {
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
	r.byReq[requirementID] = copied
	return nil
}

func (r *fakeRequirementTagRepository) recordsLocked(requirementID string) []repo.TagRecord {
	ids := r.byReq[requirementID]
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

func tagVisibleInSpace(row repo.TagRecord, spaceID, kind string) bool {
	isSystem := row.Kind == "SYSTEM" && row.SpaceID == ""
	isCustom := row.Kind == "CUSTOM" && row.SpaceID == spaceID
	switch kind {
	case "SYSTEM":
		return isSystem
	case "CUSTOM":
		return isCustom
	default:
		return isSystem || isCustom
	}
}
