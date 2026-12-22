package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/rest/pathvar"
)

func TestListSpacesHandler_ReturnsProtocolEnvelope(t *testing.T) {
	t.Parallel()

	svcCtx, spaceRepo := newSpaceTestServiceContext()
	now := time.Unix(1775000000, 0).UTC()
	spaceRepo.seedSpace(repo.SpaceRecord{
		ID:          "space-1",
		Name:        "支付空间",
		Description: "支付业务线专用空间",
		Status:      "ACTIVE",
		CreatedBy:   "u-1",
		UpdatedBy:   "u-1",
		CreatedAt:   now,
		UpdatedAt:   now,
	})
	spaceRepo.seedSpace(repo.SpaceRecord{
		ID:          "space-2",
		Name:        "风控空间",
		Description: "风控业务线专用空间",
		Status:      "INACTIVE",
		CreatedBy:   "u-2",
		UpdatedBy:   "u-2",
		CreatedAt:   now.Add(10 * time.Second),
		UpdatedAt:   now.Add(10 * time.Second),
	})

	req := httptest.NewRequest(http.MethodGet, "/api/spaces?status=ACTIVE&page=1&pageSize=20", nil)
	rec := httptest.NewRecorder()

	ListSpacesHandler(svcCtx).ServeHTTP(rec, req)

	assertLifecycleStatus(t, rec, http.StatusOK)
	var resp struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			List []struct {
				ID            string `json:"id"`
				Name          string `json:"name"`
				Description   string `json:"description"`
				Status        string `json:"status"`
				CreatedBy     string `json:"createdBy"`
				CreatedByName string `json:"createdByName"`
				CreatedAt     int64  `json:"createdAt"`
				UpdatedAt     int64  `json:"updatedAt"`
			} `json:"list"`
			Total    int64 `json:"total"`
			Page     int   `json:"page"`
			PageSize int   `json:"pageSize"`
		} `json:"data"`
	}
	decodeLifecycleBody(t, rec, &resp)

	if resp.Code != 200 || resp.Message != "success" {
		t.Fatalf("unexpected envelope: %#v", resp)
	}
	if resp.Data.Total != 1 || resp.Data.Page != 1 || resp.Data.PageSize != 20 {
		t.Fatalf("unexpected pagination: %#v", resp.Data)
	}
	if len(resp.Data.List) != 1 {
		t.Fatalf("expected 1 item, got %d", len(resp.Data.List))
	}
	item := resp.Data.List[0]
	if item.ID != "space-1" || item.Name != "支付空间" || item.CreatedByName != "u-1" {
		t.Fatalf("unexpected list item: %#v", item)
	}
	if item.CreatedAt != 1775000000 || item.UpdatedAt != 1775000000 {
		t.Fatalf("unexpected timestamps: %#v", item)
	}
}

func TestCreateSpaceHandler_ReturnsProtocolEnvelope(t *testing.T) {
	t.Parallel()

	svcCtx, _ := newSpaceTestServiceContext()
	req := httptest.NewRequest(http.MethodPost, "/api/spaces", bytes.NewBufferString(`{"name":"支付空间","description":"支付业务线专用空间","status":"ACTIVE"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-user-id", "u-1")
	rec := httptest.NewRecorder()

	CreateSpaceHandler(svcCtx).ServeHTTP(rec, req)

	assertLifecycleStatus(t, rec, http.StatusCreated)
	var resp struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			ID            string `json:"id"`
			Name          string `json:"name"`
			Description   string `json:"description"`
			Status        string `json:"status"`
			CreatedBy     string `json:"createdBy"`
			CreatedByName string `json:"createdByName"`
			CreatedAt     int64  `json:"createdAt"`
			UpdatedAt     int64  `json:"updatedAt"`
		} `json:"data"`
	}
	decodeLifecycleBody(t, rec, &resp)

	if resp.Code != 201 || resp.Message != "success" {
		t.Fatalf("unexpected envelope: %#v", resp)
	}
	if resp.Data.ID == "" || resp.Data.Name != "支付空间" || resp.Data.CreatedBy != "u-1" || resp.Data.CreatedByName != "u-1" {
		t.Fatalf("unexpected create data: %#v", resp.Data)
	}
	if resp.Data.Status != "ACTIVE" || resp.Data.CreatedAt == 0 || resp.Data.UpdatedAt == 0 {
		t.Fatalf("unexpected create timestamps/status: %#v", resp.Data)
	}
}

func TestGetSpaceHandler_ReturnsProtocolEnvelope(t *testing.T) {
	t.Parallel()

	svcCtx, spaceRepo := newSpaceTestServiceContext()
	now := time.Unix(1775000000, 0).UTC()
	spaceRepo.seedSpace(repo.SpaceRecord{
		ID:          "space-1",
		Name:        "支付空间",
		Description: "支付业务线专用空间",
		Status:      "ACTIVE",
		CreatedBy:   "u-1",
		UpdatedBy:   "u-1",
		CreatedAt:   now,
		UpdatedAt:   now,
	})
	spaceRepo.seedBusinesses("space-1", []repo.SpaceBusinessRecord{{ID: "101", Name: "支付业务线", ConfiguredAt: now}})

	req := httptest.NewRequest(http.MethodGet, "/api/spaces/space-1", nil)
	req = pathvar.WithVars(req, map[string]string{"id": "space-1"})
	rec := httptest.NewRecorder()

	GetSpaceHandler(svcCtx).ServeHTTP(rec, req)

	assertLifecycleStatus(t, rec, http.StatusOK)
	var resp struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			Description string `json:"description"`
			Status      string `json:"status"`
			Business    []struct {
				ID           string `json:"id"`
				Name         string `json:"name"`
				ConfiguredAt int64  `json:"configuredAt"`
			} `json:"business"`
			CreatedBy     string `json:"createdBy"`
			CreatedByName string `json:"createdByName"`
			CreatedAt     int64  `json:"createdAt"`
			UpdatedAt     int64  `json:"updatedAt"`
		} `json:"data"`
	}
	decodeLifecycleBody(t, rec, &resp)

	if resp.Data.ID != "space-1" || len(resp.Data.Business) != 1 {
		t.Fatalf("unexpected detail payload: %#v", resp.Data)
	}
	if resp.Data.Business[0].ID != "101" || resp.Data.Business[0].ConfiguredAt != 1775000000 {
		t.Fatalf("unexpected business payload: %#v", resp.Data.Business[0])
	}
}

func TestPatchSpaceHandler_ReturnsProtocolEnvelope(t *testing.T) {
	t.Parallel()

	svcCtx, spaceRepo := newSpaceTestServiceContext()
	now := time.Unix(1775000000, 0).UTC()
	spaceRepo.seedSpace(repo.SpaceRecord{
		ID:          "space-1",
		Name:        "支付空间",
		Description: "支付业务线专用空间",
		Status:      "ACTIVE",
		CreatedBy:   "u-1",
		UpdatedBy:   "u-1",
		CreatedAt:   now,
		UpdatedAt:   now,
	})

	req := httptest.NewRequest(http.MethodPatch, "/api/spaces/space-1", bytes.NewBufferString(`{"name":"支付核心空间","description":"支付核心业务线专用空间","status":"INACTIVE"}`))
	req = pathvar.WithVars(req, map[string]string{"id": "space-1"})
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-user-id", "u-9")
	rec := httptest.NewRecorder()

	PatchSpaceHandler(svcCtx).ServeHTTP(rec, req)

	assertLifecycleStatus(t, rec, http.StatusOK)
	var resp struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			ID            string `json:"id"`
			Name          string `json:"name"`
			Description   string `json:"description"`
			Status        string `json:"status"`
			UpdatedBy     string `json:"updatedBy"`
			UpdatedByName string `json:"updatedByName"`
			UpdatedAt     int64  `json:"updatedAt"`
		} `json:"data"`
	}
	decodeLifecycleBody(t, rec, &resp)

	if resp.Data.Name != "支付核心空间" || resp.Data.Status != "INACTIVE" || resp.Data.UpdatedBy != "u-9" || resp.Data.UpdatedByName != "u-9" {
		t.Fatalf("unexpected patch payload: %#v", resp.Data)
	}
	if resp.Data.UpdatedAt <= 1775000000 {
		t.Fatalf("expected updated timestamp changed, got %d", resp.Data.UpdatedAt)
	}
}

func TestDeleteSpaceHandler_ReturnsProtocolEnvelope(t *testing.T) {
	t.Parallel()

	svcCtx, spaceRepo := newSpaceTestServiceContext()
	spaceRepo.seedSpace(repo.SpaceRecord{
		ID:          "space-1",
		Name:        "支付空间",
		Description: "支付业务线专用空间",
		Status:      "ACTIVE",
		CreatedBy:   "u-1",
		UpdatedBy:   "u-1",
		CreatedAt:   time.Unix(1775000000, 0).UTC(),
		UpdatedAt:   time.Unix(1775000000, 0).UTC(),
	})

	req := httptest.NewRequest(http.MethodDelete, "/api/spaces/space-1", nil)
	req = pathvar.WithVars(req, map[string]string{"id": "space-1"})
	rec := httptest.NewRecorder()

	DeleteSpaceHandler(svcCtx).ServeHTTP(rec, req)

	assertLifecycleStatus(t, rec, http.StatusOK)
	var resp struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			ID      string `json:"id"`
			Message string `json:"message"`
		} `json:"data"`
	}
	decodeLifecycleBody(t, rec, &resp)

	if resp.Data.ID != "space-1" || resp.Data.Message != "deleted successfully" {
		t.Fatalf("unexpected delete payload: %#v", resp.Data)
	}
}

func TestCreateSpaceHandler_WithSpaceAdmins_RequiresDatabase(t *testing.T) {
	t.Parallel()

	svcCtx, _ := newSpaceTestServiceContext()
	body := `{"name":"带管理员的空间","description":"d","status":"ACTIVE","spaceAdmins":[{"userId":"u-1"}]}`
	req := httptest.NewRequest(http.MethodPost, "/api/spaces", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-user-id", "u-1")
	rec := httptest.NewRecorder()

	CreateSpaceHandler(svcCtx).ServeHTTP(rec, req)

	assertLifecycleError(t, rec, http.StatusInternalServerError, "database not configured")
}

func TestPatchSpaceHandler_WithSpaceAdmins_RequiresDatabase(t *testing.T) {
	t.Parallel()

	svcCtx, spaceRepo := newSpaceTestServiceContext()
	now := time.Unix(1775000000, 0).UTC()
	spaceRepo.seedSpace(repo.SpaceRecord{
		ID:          "space-1",
		Name:        "支付空间",
		Description: "支付业务线专用空间",
		Status:      "ACTIVE",
		CreatedBy:   "u-1",
		UpdatedBy:   "u-1",
		CreatedAt:   now,
		UpdatedAt:   now,
	})
	body := `{"spaceAdmins":[{"userId":"u-2"}]}`
	req := httptest.NewRequest(http.MethodPatch, "/api/spaces/space-1", bytes.NewBufferString(body))
	req = pathvar.WithVars(req, map[string]string{"id": "space-1"})
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-user-id", "u-9")
	rec := httptest.NewRecorder()

	PatchSpaceHandler(svcCtx).ServeHTTP(rec, req)

	assertLifecycleError(t, rec, http.StatusInternalServerError, "database not configured")
}

func TestSpaceHandlers_ErrorEnvelope(t *testing.T) {
	t.Parallel()

	t.Run("create validation error", func(t *testing.T) {
		svcCtx, _ := newSpaceTestServiceContext()
		req := httptest.NewRequest(http.MethodPost, "/api/spaces", bytes.NewBufferString(`{"description":"x"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()

		CreateSpaceHandler(svcCtx).ServeHTTP(rec, req)

		assertLifecycleError(t, rec, http.StatusBadRequest, "name is required")
	})

	t.Run("create duplicate error", func(t *testing.T) {
		svcCtx, spaceRepo := newSpaceTestServiceContext()
		spaceRepo.seedSpace(repo.SpaceRecord{
			ID:          "space-1",
			Name:        "支付空间",
			Description: "支付业务线专用空间",
			Status:      "ACTIVE",
			CreatedBy:   "u-1",
			UpdatedBy:   "u-1",
			CreatedAt:   time.Unix(1775000000, 0).UTC(),
			UpdatedAt:   time.Unix(1775000000, 0).UTC(),
		})
		body := bytes.NewBufferString(`{"name":"支付空间","description":"支付业务线专用空间"}`)
		req := httptest.NewRequest(http.MethodPost, "/api/spaces", body)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()

		CreateSpaceHandler(svcCtx).ServeHTTP(rec, req)

		assertLifecycleError(t, rec, http.StatusConflict, "space already exists")
	})

	t.Run("detail not found", func(t *testing.T) {
		svcCtx, _ := newSpaceTestServiceContext()
		req := httptest.NewRequest(http.MethodGet, "/api/spaces/missing", nil)
		req = pathvar.WithVars(req, map[string]string{"id": "missing"})
		rec := httptest.NewRecorder()

		GetSpaceHandler(svcCtx).ServeHTTP(rec, req)

		assertLifecycleError(t, rec, http.StatusNotFound, "space not found")
	})
}

func newSpaceTestServiceContext() (*svc.ServiceContext, *fakeSpaceRepository) {
	svcCtx := svc.NewServiceContext(config.Config{})
	repo := newFakeSpaceRepository()
	svcCtx.SpaceRepo = repo
	return svcCtx, repo
}

func assertLifecycleStatus(t *testing.T, rec *httptest.ResponseRecorder, statusCode int) {
	t.Helper()
	if rec.Code != statusCode {
		t.Fatalf("expected status %d, got %d, body=%s", statusCode, rec.Code, rec.Body.String())
	}
}

func assertLifecycleError(t *testing.T, rec *httptest.ResponseRecorder, statusCode int, message string) {
	t.Helper()
	assertLifecycleStatus(t, rec, statusCode)
	var resp struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    any    `json:"data"`
	}
	decodeLifecycleBody(t, rec, &resp)
	if resp.Code != statusCode || resp.Message != message || resp.Data != nil {
		t.Fatalf("unexpected error envelope: %#v", resp)
	}
}

func decodeLifecycleBody(t *testing.T, rec *httptest.ResponseRecorder, v any) {
	t.Helper()
	if err := json.Unmarshal(rec.Body.Bytes(), v); err != nil {
		t.Fatalf("unmarshal response: %v, body=%s", err, rec.Body.String())
	}
}

type fakeSpaceRepository struct {
	spaces     map[string]repo.SpaceRecord
	businesses map[string][]repo.SpaceBusinessRecord
	sequence   int
}

func newFakeSpaceRepository() *fakeSpaceRepository {
	return &fakeSpaceRepository{
		spaces:     make(map[string]repo.SpaceRecord),
		businesses: make(map[string][]repo.SpaceBusinessRecord),
	}
}

func (r *fakeSpaceRepository) seedSpace(space repo.SpaceRecord) {
	r.spaces[space.ID] = space
	if r.sequence < len(r.spaces) {
		r.sequence = len(r.spaces)
	}
}

func (r *fakeSpaceRepository) seedBusinesses(spaceID string, businesses []repo.SpaceBusinessRecord) {
	r.businesses[spaceID] = append([]repo.SpaceBusinessRecord(nil), businesses...)
}

func (r *fakeSpaceRepository) List(_ context.Context, filter repo.SpaceListFilter) ([]repo.SpaceRecord, int64, error) {
	all := make([]repo.SpaceRecord, 0, len(r.spaces))
	for _, item := range r.spaces {
		if filter.Status != "" && item.Status != filter.Status {
			continue
		}
		all = append(all, item)
	}
	total := int64(len(all))
	if filter.Limit <= 0 {
		return all, total, nil
	}
	start := filter.Offset
	if start > len(all) {
		start = len(all)
	}
	end := start + filter.Limit
	if end > len(all) {
		end = len(all)
	}
	return all[start:end], total, nil
}

func (r *fakeSpaceRepository) Create(_ context.Context, input repo.CreateSpaceInput) (repo.SpaceRecord, error) {
	for _, item := range r.spaces {
		if item.Name == input.Name {
			return repo.SpaceRecord{}, repo.ErrSpaceAlreadyExists
		}
	}
	r.sequence++
	now := time.Now().UTC()
	space := repo.SpaceRecord{
		ID:          "space-created",
		Name:        input.Name,
		Description: input.Description,
		Status:      input.Status,
		CreatedBy:   input.CreatedBy,
		UpdatedBy:   input.UpdatedBy,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	r.spaces[space.ID] = space
	return space, nil
}

func (r *fakeSpaceRepository) Get(_ context.Context, id string) (repo.SpaceRecord, error) {
	space, ok := r.spaces[id]
	if !ok {
		return repo.SpaceRecord{}, repo.ErrSpaceNotFound
	}
	return space, nil
}

func (r *fakeSpaceRepository) ListBusinesses(_ context.Context, spaceID string) ([]repo.SpaceBusinessRecord, error) {
	items := r.businesses[spaceID]
	return append([]repo.SpaceBusinessRecord(nil), items...), nil
}

func (r *fakeSpaceRepository) Update(_ context.Context, input repo.UpdateSpaceInput) (repo.SpaceRecord, error) {
	space, ok := r.spaces[input.ID]
	if !ok {
		return repo.SpaceRecord{}, repo.ErrSpaceNotFound
	}
	for _, item := range r.spaces {
		if item.ID != input.ID && item.Name == input.Name {
			return repo.SpaceRecord{}, repo.ErrSpaceAlreadyExists
		}
	}
	space.Name = input.Name
	space.Description = input.Description
	space.Status = input.Status
	space.UpdatedBy = input.UpdatedBy
	space.UpdatedAt = time.Now().UTC()
	r.spaces[input.ID] = space
	return space, nil
}

func (r *fakeSpaceRepository) Delete(_ context.Context, id, _ string) error {
	if _, ok := r.spaces[id]; !ok {
		return repo.ErrSpaceNotFound
	}
	delete(r.spaces, id)
	delete(r.businesses, id)
	return nil
}
