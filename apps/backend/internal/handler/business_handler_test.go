package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

func asSystemAdmin(req *http.Request) *http.Request {
	return req.WithContext(context.WithValue(req.Context(), ctxkey.PermissionDataKey, map[string]interface{}{
		"is_system_admin": true,
	}))
}

func TestListBusinessesHandler_ReturnsEnvelope(t *testing.T) {
	t.Parallel()

	svcCtx, businessRepo := newBusinessTestServiceContext()
	now := time.Unix(1776000000, 0).UTC()
	businessRepo.seedBusiness(repo.BusinessRecord{ID: "biz-1", SpaceID: "RDJ", SpaceName: "RDJ空间", Name: "支付业务线", Description: "支付主业务", Status: "ACTIVE", CreatedBy: "u-1", UpdatedBy: "u-1", CreatedAt: now, UpdatedAt: now})
	businessRepo.seedBusiness(repo.BusinessRecord{ID: "biz-2", SpaceID: "OTHER", SpaceName: "其他空间", Name: "风控业务线", Description: "风控主业务", Status: "INACTIVE", CreatedBy: "u-2", UpdatedBy: "u-2", CreatedAt: now.Add(10 * time.Second), UpdatedAt: now.Add(10 * time.Second)})

	req := httptest.NewRequest(http.MethodGet, "/api/businesses?spaceId=RDJ&status=ACTIVE&page=1&pageSize=20", nil)
	rec := httptest.NewRecorder()

	ListBusinessesHandler(svcCtx).ServeHTTP(rec, req)

	assertLifecycleStatus(t, rec, http.StatusOK)
	var resp struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			List []struct {
				ID            string `json:"id"`
				SpaceID       string `json:"spaceId"`
				SpaceName     string `json:"spaceName"`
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

	if resp.Code != 200 || resp.Message != "success" || resp.Data.Total != 1 {
		t.Fatalf("unexpected response: %#v", resp)
	}
	if len(resp.Data.List) != 1 || resp.Data.List[0].ID != "biz-1" || resp.Data.List[0].Name != "支付业务线" {
		t.Fatalf("unexpected list item: %#v", resp.Data.List)
	}
	if resp.Data.List[0].SpaceID != "RDJ" || resp.Data.List[0].SpaceName != "RDJ空间" {
		t.Fatalf("unexpected space fields: %#v", resp.Data.List[0])
	}
}

func TestListBusinessesHandlerIncludesInactiveChildrenOnlyWhenRequested(t *testing.T) {
	service, businesses := newBusinessTestServiceContext()
	for _, row := range []repo.BusinessRecord{
		{ID: "parent", SpaceID: "RDJ", Name: "主业务线", Status: "ACTIVE"},
		{ID: "inactive-child", SpaceID: "RDJ", ParentID: "parent", Name: "禁用子业务线", Status: "INACTIVE"},
		{ID: "foreign", SpaceID: "OTHER", Name: "其他空间业务线", Status: "ACTIVE"},
	} {
		businesses.seedBusiness(row)
	}
	for _, query := range []struct {
		suffix   string
		children int
	}{
		{"", 0}, {"&includeInactiveChildren=true", 1}, {"&includeInactiveChildren=true&status=ACTIVE", 0},
	} {
		r := httptest.NewRequest(http.MethodGet, "/api/businesses?spaceId=RDJ"+query.suffix, nil)
		w := httptest.NewRecorder()
		ListBusinessesHandler(service)(w, r)
		assertLifecycleStatus(t, w, http.StatusOK)
		var response struct {
			Data types.LifecycleBusinessesResponse `json:"data"`
		}
		decodeLifecycleBody(t, w, &response)
		if len(response.Data.List) != 1 || response.Data.List[0].ID != "parent" || len(response.Data.List[0].Children) != query.children {
			t.Fatalf("query %s returned unexpected scoped children: %s", query.suffix, w.Body.String())
		}
	}
}

func TestListConfigurableBusinessesHandlerReturnsModulesForFirstLevelBusiness(t *testing.T) {
	svcCtx, businessRepo := newBusinessTestServiceContext()
	spaceID := "82bc37e3-5f27-43aa-9b42-834bc46c3501"
	businessID := uuid.MustParse("8d6b8f0b-72cc-42ba-b192-6cb4b3fc27f2")
	moduleID := uuid.MustParse("c2ae87a8-7f54-45f6-bbb6-005e767225cc")
	now := time.Unix(1776000000, 0).UTC()
	businessRepo.seedBusiness(repo.BusinessRecord{
		ID: businessID.String(), SpaceID: spaceID, Name: "一级业务线", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now,
	})
	svcCtx.BusinessModuleRepo.(*fakeBusinessModuleRepository).modules = []repo.BusinessModule{{
		ID: moduleID, SpaceID: uuid.MustParse(spaceID), BusinessID: businessID,
		Name: "支付模块", Status: repo.BusinessModuleStatusActive, Version: 1,
	}}

	req := httptest.NewRequest(http.MethodGet, "/api/businesses/configurable?spaceId="+spaceID, nil)
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true}))
	rec := httptest.NewRecorder()
	ListConfigurableBusinessesHandler(svcCtx).ServeHTTP(rec, req)

	assertLifecycleStatus(t, rec, http.StatusOK)
	var resp struct {
		Data struct {
			List []struct {
				ID      string                 `json:"id"`
				Modules []types.BusinessModule `json:"modules"`
			} `json:"list"`
		} `json:"data"`
	}
	decodeLifecycleBody(t, rec, &resp)
	if len(resp.Data.List) != 1 || resp.Data.List[0].ID != businessID.String() {
		t.Fatalf("unexpected business list: %#v", resp.Data.List)
	}
	if len(resp.Data.List[0].Modules) != 1 || resp.Data.List[0].Modules[0].ID != moduleID.String() {
		t.Fatalf("expected first-level business module in list response, got %#v", resp.Data.List[0].Modules)
	}
}

func TestListBusinessesHandler_ReturnsRepositoriesForParentWithoutChildren(t *testing.T) {
	t.Parallel()

	svcCtx, businessRepo := newBusinessTestServiceContext()
	now := time.Unix(1776000000, 0).UTC()
	businessRepo.seedBusiness(repo.BusinessRecord{ID: "parent-1", SpaceID: "RDJ", Name: "无子级业务线", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now})
	svcCtx.BusinessRepositoryBindingRepo = &fakeBusinessRepositoryBindingRepository{repositories: []repo.BusinessRepositoryRecord{
		{ID: "repository-1", BusinessID: "parent-1", RepoName: "parent-repo", RepoURL: "https://gitlab.example.com/group/parent-repo.git", DevTags: []string{"BE"}, CreatedAt: now, UpdatedAt: now},
	}}

	req := httptest.NewRequest(http.MethodGet, "/api/businesses?spaceId=RDJ", nil)
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true}))
	rec := httptest.NewRecorder()

	ListBusinessesHandler(svcCtx).ServeHTTP(rec, req)
	assertLifecycleStatus(t, rec, http.StatusOK)
	var resp struct {
		Data struct {
			List []struct {
				ID                    string                     `json:"id"`
				Repositories          []types.BusinessRepository `json:"repositories"`
				CanManageRepositories bool                       `json:"canManageRepositories"`
			} `json:"list"`
		} `json:"data"`
	}
	decodeLifecycleBody(t, rec, &resp)
	if len(resp.Data.List) != 1 || len(resp.Data.List[0].Repositories) != 1 {
		t.Fatalf("unexpected parent repositories: %#v", resp.Data.List)
	}
	if resp.Data.List[0].Repositories[0].RepoName != "parent-repo" || !resp.Data.List[0].CanManageRepositories {
		t.Fatalf("unexpected parent repository fields: %#v", resp.Data.List[0])
	}
}

func TestListBusinessesHandler_OwnerSeesAllBusinessesInSpace(t *testing.T) {
	t.Parallel()
	svcCtx, businessRepo := newBusinessTestServiceContext()
	now := time.Unix(1776000000, 0).UTC()
	businessRepo.seedBusiness(repo.BusinessRecord{ID: "biz-allowed", SpaceID: "RDJ", Name: "可见业务线", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now})
	businessRepo.seedBusiness(repo.BusinessRecord{ID: "biz-hidden", SpaceID: "RDJ", Name: "隐藏业务线", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now})

	req := httptest.NewRequest(http.MethodGet, "/api/businesses?spaceId=RDJ", nil)
	ctx := context.WithValue(req.Context(), ctxkey.PermissionDataKey, map[string]interface{}{
		"is_owner":                      true,
		"authorized_business_ids":       []string{"biz-allowed", "biz-hidden"},
		"owner_authorized_business_ids": []string{"biz-allowed"},
	})
	req = req.WithContext(ctx)
	rec := httptest.NewRecorder()

	ListBusinessesHandler(svcCtx).ServeHTTP(rec, req)
	assertLifecycleStatus(t, rec, http.StatusOK)
	var resp struct {
		Data struct {
			List []struct {
				ID string `json:"id"`
			} `json:"list"`
		} `json:"data"`
	}
	decodeLifecycleBody(t, rec, &resp)
	if len(resp.Data.List) != 2 {
		t.Fatalf("owner list = %#v, want all businesses in space", resp.Data.List)
	}
}

func TestListBusinessesHandler_SpaceAdminSeesAllBusinessesInSpace(t *testing.T) {
	t.Parallel()
	svcCtx, businessRepo := newBusinessTestServiceContext()
	now := time.Unix(1776000000, 0).UTC()
	businessRepo.seedBusiness(repo.BusinessRecord{ID: "biz-1", SpaceID: "RDJ", Name: "业务线一", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now})
	businessRepo.seedBusiness(repo.BusinessRecord{ID: "biz-2", SpaceID: "RDJ", Name: "业务线二", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now})

	req := httptest.NewRequest(http.MethodGet, "/api/businesses?spaceId=RDJ", nil)
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.PermissionDataKey, map[string]interface{}{
		"is_space_admin":          true,
		"authorized_business_ids": []string{"biz-1", "biz-2"},
	}))
	rec := httptest.NewRecorder()

	ListBusinessesHandler(svcCtx).ServeHTTP(rec, req)
	assertLifecycleStatus(t, rec, http.StatusOK)
	var resp struct {
		Data struct {
			List []struct {
				ID string `json:"id"`
			} `json:"list"`
		} `json:"data"`
	}
	decodeLifecycleBody(t, rec, &resp)
	if len(resp.Data.List) != 2 {
		t.Fatalf("space admin list = %#v, want all businesses in space", resp.Data.List)
	}
}

func TestListConfigurableBusinessesHandler_OwnerSeesOnlyExplicitlyAuthorizedBusinesses(t *testing.T) {
	t.Parallel()
	svcCtx, businessRepo := newBusinessTestServiceContext()
	now := time.Unix(1776000000, 0).UTC()
	businessRepo.seedBusiness(repo.BusinessRecord{ID: "parent-allowed", SpaceID: "RDJ", Name: "已授权一级", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now})
	businessRepo.seedBusiness(repo.BusinessRecord{ID: "child-allowed", SpaceID: "RDJ", ParentID: "parent-allowed", Name: "已授权二级", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now})
	businessRepo.seedBusiness(repo.BusinessRecord{ID: "parent-default-only", SpaceID: "RDJ", Name: "默认空间未授权", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now})

	req := httptest.NewRequest(http.MethodGet, "/api/businesses/configurable?spaceId=RDJ&page=1&pageSize=100", nil)
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.PermissionDataKey, map[string]interface{}{
		"is_owner":                      true,
		"authorized_business_ids":       []string{"parent-allowed", "child-allowed", "parent-default-only"},
		"owner_authorized_business_ids": []string{"parent-allowed", "child-allowed"},
	}))
	rec := httptest.NewRecorder()

	ListConfigurableBusinessesHandler(svcCtx).ServeHTTP(rec, req)
	assertLifecycleStatus(t, rec, http.StatusOK)
	var resp struct {
		Data types.LifecycleBusinessesResponse `json:"data"`
	}
	decodeLifecycleBody(t, rec, &resp)
	if len(resp.Data.List) != 1 || resp.Data.List[0].ID != "parent-allowed" {
		t.Fatalf("configurable parents = %#v, want only parent-allowed", resp.Data.List)
	}
	if !resp.Data.List[0].CanManageRepositories {
		t.Fatalf("configurable parent = %#v, want repository management enabled", resp.Data.List[0])
	}
	if len(resp.Data.List[0].Children) != 1 || resp.Data.List[0].Children[0].ID != "child-allowed" {
		t.Fatalf("configurable children = %#v, want only child-allowed", resp.Data.List[0].Children)
	}
	if !resp.Data.List[0].Children[0].CanManageRepositories {
		t.Fatalf("configurable child = %#v, want repository management enabled", resp.Data.List[0].Children[0])
	}
}

func TestListConfigurableBusinessesHandler_OwnerWithoutExplicitAuthorizationGetsEmptyList(t *testing.T) {
	t.Parallel()
	svcCtx, businessRepo := newBusinessTestServiceContext()
	now := time.Unix(1776000000, 0).UTC()
	businessRepo.seedBusiness(repo.BusinessRecord{ID: "default-visible", SpaceID: "RDJ", Name: "默认可见", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now})

	req := httptest.NewRequest(http.MethodGet, "/api/businesses/configurable?spaceId=RDJ", nil)
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.PermissionDataKey, map[string]interface{}{
		"is_owner":                      true,
		"authorized_business_ids":       []string{"default-visible"},
		"owner_authorized_business_ids": []string{},
	}))
	rec := httptest.NewRecorder()

	ListConfigurableBusinessesHandler(svcCtx).ServeHTTP(rec, req)
	assertLifecycleStatus(t, rec, http.StatusOK)
	var resp struct {
		Data types.LifecycleBusinessesResponse `json:"data"`
	}
	decodeLifecycleBody(t, rec, &resp)
	if len(resp.Data.List) != 0 || resp.Data.Total != 0 {
		t.Fatalf("response = %#v, want empty explicit scope", resp.Data)
	}
}

func TestListConfigurableBusinessesHandler_RejectsSpaceAdmin(t *testing.T) {
	t.Parallel()
	svcCtx, businessRepo := newBusinessTestServiceContext()
	now := time.Unix(1776000000, 0).UTC()
	businessRepo.seedBusiness(repo.BusinessRecord{ID: "biz-1", SpaceID: "RDJ", Name: "业务线一", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now})
	businessRepo.seedBusiness(repo.BusinessRecord{ID: "biz-2", SpaceID: "RDJ", Name: "业务线二", Status: "ACTIVE", CreatedAt: now, UpdatedAt: now})

	req := httptest.NewRequest(http.MethodGet, "/api/businesses/configurable?spaceId=RDJ", nil)
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.PermissionDataKey, map[string]interface{}{
		"is_space_admin":    true,
		"managed_space_ids": []string{"RDJ"},
	}))
	rec := httptest.NewRecorder()

	ListConfigurableBusinessesHandler(svcCtx).ServeHTTP(rec, req)
	assertLifecycleStatus(t, rec, http.StatusForbidden)
}

func TestListConfigurableBusinessesHandler_RejectsUnprivilegedUser(t *testing.T) {
	t.Parallel()
	svcCtx, _ := newBusinessTestServiceContext()
	req := httptest.NewRequest(http.MethodGet, "/api/businesses/configurable?spaceId=RDJ", nil)
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.PermissionDataKey, map[string]interface{}{}))
	rec := httptest.NewRecorder()

	ListConfigurableBusinessesHandler(svcCtx).ServeHTTP(rec, req)
	assertLifecycleStatus(t, rec, http.StatusForbidden)
}

func TestCreateBusinessHandler_ReturnsEnvelope(t *testing.T) {
	t.Parallel()

	svcCtx, _ := newBusinessTestServiceContext()
	req := httptest.NewRequest(http.MethodPost, "/api/businesses", bytes.NewBufferString(`{"spaceID":"RDJ","name":"支付业务线","description":"支付主业务","status":"ACTIVE","iterationMode":"biweek"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-user-id", "u-1")
	req = asSystemAdmin(req)
	rec := httptest.NewRecorder()

	CreateBusinessHandler(svcCtx).ServeHTTP(rec, req)

	assertLifecycleStatus(t, rec, http.StatusCreated)
	var resp struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			ID            string `json:"id"`
			SpaceID       string `json:"spaceId"`
			SpaceName     string `json:"spaceName"`
			Name          string `json:"name"`
			Description   string `json:"description"`
			Status        string `json:"status"`
			IterationMode string `json:"iterationMode"`
			CreatedBy     string `json:"createdBy"`
			CreatedByName string `json:"createdByName"`
			CreatedAt     int64  `json:"createdAt"`
			UpdatedAt     int64  `json:"updatedAt"`
		} `json:"data"`
	}
	decodeLifecycleBody(t, rec, &resp)

	if resp.Code != 201 || resp.Data.ID == "" || resp.Data.Name != "支付业务线" || resp.Data.CreatedBy != "u-1" {
		t.Fatalf("unexpected create response: %#v", resp)
	}
	if resp.Data.SpaceID != "RDJ" || resp.Data.SpaceName != "RDJ空间" {
		t.Fatalf("unexpected create space fields: %#v", resp.Data)
	}
	if resp.Data.IterationMode != "biweek" {
		t.Fatalf("unexpected iterationMode: %#v", resp.Data)
	}
}

func TestCreateBusinessHandler_RejectsRepositoryOnlyOwner(t *testing.T) {
	t.Parallel()
	svcCtx, _ := newBusinessTestServiceContext()
	req := httptest.NewRequest(http.MethodPost, "/api/businesses", bytes.NewBufferString(`{"spaceId":"RDJ","name":"禁止新增"}`))
	ctx := context.WithValue(req.Context(), ctxkey.PermissionDataKey, map[string]interface{}{
		"is_owner": true,
	})
	req = req.WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	CreateBusinessHandler(svcCtx).ServeHTTP(rec, req)
	assertLifecycleStatus(t, rec, http.StatusForbidden)
}

func TestCreateBusinessHandler_RejectsSpaceAdmin(t *testing.T) {
	t.Parallel()
	svcCtx, _ := newBusinessTestServiceContext()
	req := httptest.NewRequest(http.MethodPost, "/api/businesses", bytes.NewBufferString(`{"spaceId":"RDJ","name":"新业务线"}`))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.PermissionDataKey, map[string]interface{}{
		"is_space_admin":    true,
		"managed_space_ids": []string{"RDJ"},
	}))
	rec := httptest.NewRecorder()

	CreateBusinessHandler(svcCtx).ServeHTTP(rec, req)
	assertLifecycleStatus(t, rec, http.StatusForbidden)
}

func TestGetBusinessHandler_ReturnsEnvelope(t *testing.T) {
	t.Parallel()

	svcCtx, businessRepo := newBusinessTestServiceContext()
	now := time.Unix(1776000000, 0).UTC()
	businessRepo.seedBusiness(repo.BusinessRecord{ID: "biz-1", SpaceID: "RDJ", SpaceName: "RDJ空间", Name: "支付业务线", Description: "支付主业务", Status: "ACTIVE", CreatedBy: "u-1", UpdatedBy: "u-1", CreatedAt: now, UpdatedAt: now})

	req := httptest.NewRequest(http.MethodGet, "/api/businesses/biz-1", nil)
	req = pathvar.WithVars(req, map[string]string{"id": "biz-1"})
	rec := httptest.NewRecorder()

	GetBusinessHandler(svcCtx).ServeHTTP(rec, req)

	assertLifecycleStatus(t, rec, http.StatusOK)
	var resp struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			ID            string `json:"id"`
			SpaceID       string `json:"spaceId"`
			SpaceName     string `json:"spaceName"`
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
	if resp.Data.ID != "biz-1" || resp.Data.Name != "支付业务线" {
		t.Fatalf("unexpected detail: %#v", resp.Data)
	}
	if resp.Data.SpaceID != "RDJ" || resp.Data.SpaceName != "RDJ空间" {
		t.Fatalf("unexpected detail space fields: %#v", resp.Data)
	}
}

func TestPatchBusinessHandler_ReturnsEnvelope(t *testing.T) {
	t.Parallel()

	svcCtx, businessRepo := newBusinessTestServiceContext()
	now := time.Unix(1776000000, 0).UTC()
	businessRepo.seedBusiness(repo.BusinessRecord{ID: "biz-1", SpaceID: "OLD", SpaceName: "旧空间", Name: "支付业务线", Description: "支付主业务", Status: "ACTIVE", CreatedBy: "u-1", UpdatedBy: "u-1", CreatedAt: now, UpdatedAt: now})

	req := httptest.NewRequest(http.MethodPatch, "/api/businesses/biz-1", bytes.NewBufferString(`{"spaceId":"RDJ","name":"支付核心业务线","description":"支付核心业务","status":"INACTIVE"}`))
	req = pathvar.WithVars(req, map[string]string{"id": "biz-1"})
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-user-id", "u-9")
	req = asSystemAdmin(req)
	rec := httptest.NewRecorder()

	PatchBusinessHandler(svcCtx).ServeHTTP(rec, req)

	assertLifecycleStatus(t, rec, http.StatusOK)
	var resp struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			ID            string `json:"id"`
			SpaceID       string `json:"spaceId"`
			Name          string `json:"name"`
			Description   string `json:"description"`
			Status        string `json:"status"`
			UpdatedBy     string `json:"updatedBy"`
			UpdatedByName string `json:"updatedByName"`
			UpdatedAt     int64  `json:"updatedAt"`
		} `json:"data"`
	}
	decodeLifecycleBody(t, rec, &resp)
	if resp.Data.Name != "支付核心业务线" || resp.Data.UpdatedBy != "u-9" || resp.Data.Status != "INACTIVE" {
		t.Fatalf("unexpected patch response: %#v", resp.Data)
	}
	if resp.Data.SpaceID != "RDJ" {
		t.Fatalf("unexpected patch space fields: %#v", resp.Data)
	}
}

func TestDeleteBusinessHandler_ConflictWhenBusinessInUse(t *testing.T) {
	t.Parallel()

	svcCtx, businessRepo := newBusinessTestServiceContext()
	businessRepo.seedBusiness(repo.BusinessRecord{ID: "biz-sub-1", SpaceID: "RDJ", SpaceName: "RDJ空间", ParentID: "biz-parent-1", Name: "子业务线", Description: "", Status: "ACTIVE", CreatedBy: "u-1", UpdatedBy: "u-1", CreatedAt: time.Unix(1776000000, 0).UTC(), UpdatedAt: time.Unix(1776000000, 0).UTC()})
	businessRepo.seedBusinessReferencedByProjectOrRequirement("biz-sub-1")

	req := httptest.NewRequest(http.MethodDelete, "/api/businesses/biz-sub-1", nil)
	req = pathvar.WithVars(asSystemAdmin(req), map[string]string{"id": "biz-sub-1"})
	rec := httptest.NewRecorder()

	DeleteBusinessHandler(svcCtx).ServeHTTP(rec, req)

	assertLifecycleError(t, rec, http.StatusConflict, "business is in use")
}

func TestDeleteBusinessHandler_ReturnsEnvelope(t *testing.T) {
	t.Parallel()

	svcCtx, businessRepo := newBusinessTestServiceContext()
	businessRepo.seedBusiness(repo.BusinessRecord{ID: "biz-1", SpaceID: "RDJ", SpaceName: "RDJ空间", Name: "支付业务线", Description: "支付主业务", Status: "ACTIVE", CreatedBy: "u-1", UpdatedBy: "u-1", CreatedAt: time.Unix(1776000000, 0).UTC(), UpdatedAt: time.Unix(1776000000, 0).UTC()})

	req := httptest.NewRequest(http.MethodDelete, "/api/businesses/biz-1", nil)
	req = pathvar.WithVars(asSystemAdmin(req), map[string]string{"id": "biz-1"})
	rec := httptest.NewRecorder()

	DeleteBusinessHandler(svcCtx).ServeHTTP(rec, req)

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
	if resp.Data.ID != "biz-1" || resp.Data.Message != "deleted successfully" {
		t.Fatalf("unexpected delete response: %#v", resp.Data)
	}
}

func TestBusinessRepositoryHandlers_ReturnEnvelope(t *testing.T) {
	t.Parallel()
	svcCtx, businessRepo := newBusinessTestServiceContext()
	businessRepo.seedBusiness(repo.BusinessRecord{ID: "parent-1", SpaceID: "RDJ", Name: "一级业务线", Status: "ACTIVE"})
	businessRepo.seedBusiness(repo.BusinessRecord{ID: "child-1", SpaceID: "RDJ", ParentID: "parent-1", Name: "二级业务线", Status: "ACTIVE", CreatedBy: "owner-1"})
	bindingRepo := &fakeBusinessRepositoryBindingRepository{}
	svcCtx.BusinessRepositoryBindingRepo = bindingRepo

	addReq := httptest.NewRequest(http.MethodPost, "/api/businesses/child-1/repositories", bytes.NewBufferString(`{
		"repoUrls":["https://gitlab.example.com/group/repo-a.git"],
		"devTags":["frontend","backend"]
	}`))
	addReq = pathvar.WithVars(addReq, map[string]string{"id": "child-1"})
	ownerContext := context.WithValue(addReq.Context(), ctxkey.UserIDKey, "owner-1")
	ownerContext = context.WithValue(ownerContext, ctxkey.PermissionDataKey, map[string]interface{}{
		"is_owner":                      true,
		"authorized_business_ids":       []string{"parent-1", "child-1"},
		"owner_authorized_business_ids": []string{"parent-1", "child-1"},
	})
	addReq = addReq.WithContext(ownerContext)
	addReq.Header.Set("Content-Type", "application/json")
	addRec := httptest.NewRecorder()
	AddBusinessRepositoriesHandler(svcCtx).ServeHTTP(addRec, addReq)
	assertLifecycleStatus(t, addRec, http.StatusOK)
	var addResp struct {
		Data struct {
			Repositories []struct {
				ID       string   `json:"id"`
				RepoName string   `json:"repoName"`
				DevTags  []string `json:"devTags"`
			} `json:"repositories"`
			AddedCount int `json:"addedCount"`
		} `json:"data"`
	}
	decodeLifecycleBody(t, addRec, &addResp)
	if addResp.Data.AddedCount != 1 || len(addResp.Data.Repositories) != 1 || addResp.Data.Repositories[0].RepoName != "repo-a" {
		t.Fatalf("unexpected add response: %#v", addResp.Data)
	}

	deleteReq := httptest.NewRequest(http.MethodDelete, "/api/businesses/child-1/repositories/repository-1", nil)
	deleteReq = pathvar.WithVars(deleteReq, map[string]string{"id": "child-1", "repositoryId": "repository-1"})
	deleteContext := context.WithValue(deleteReq.Context(), ctxkey.UserIDKey, "owner-1")
	deleteContext = context.WithValue(deleteContext, ctxkey.PermissionDataKey, map[string]interface{}{
		"is_owner":                      true,
		"authorized_business_ids":       []string{"parent-1", "child-1"},
		"owner_authorized_business_ids": []string{"parent-1", "child-1"},
	})
	deleteReq = deleteReq.WithContext(deleteContext)
	deleteRec := httptest.NewRecorder()
	DeleteBusinessRepositoryHandler(svcCtx).ServeHTTP(deleteRec, deleteReq)
	assertLifecycleStatus(t, deleteRec, http.StatusOK)
	var deleteResp struct {
		Data struct {
			Repositories []any `json:"repositories"`
		} `json:"data"`
	}
	decodeLifecycleBody(t, deleteRec, &deleteResp)
	if len(deleteResp.Data.Repositories) != 0 {
		t.Fatalf("unexpected delete response: %#v", deleteResp.Data)
	}
}

func TestBusinessRepositoryHandler_RejectsViewer(t *testing.T) {
	t.Parallel()
	svcCtx, businessRepo := newBusinessTestServiceContext()
	businessRepo.seedBusiness(repo.BusinessRecord{ID: "child-1", SpaceID: "RDJ", ParentID: "parent-1", Name: "二级业务线", Status: "ACTIVE", CreatedBy: "owner-1"})
	svcCtx.BusinessRepositoryBindingRepo = &fakeBusinessRepositoryBindingRepository{}

	req := httptest.NewRequest(http.MethodPost, "/api/businesses/child-1/repositories", bytes.NewBufferString(`{
		"repoUrls":["https://gitlab.example.com/group/repo-a.git"],
		"devTags":["frontend"]
	}`))
	req = pathvar.WithVars(req, map[string]string{"id": "child-1"})
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "viewer-1"))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	AddBusinessRepositoriesHandler(svcCtx).ServeHTTP(rec, req)
	assertLifecycleStatus(t, rec, http.StatusForbidden)
}

func TestBusinessHandlers_ErrorEnvelope(t *testing.T) {
	t.Parallel()

	t.Run("validation", func(t *testing.T) {
		svcCtx, _ := newBusinessTestServiceContext()
		req := asSystemAdmin(httptest.NewRequest(http.MethodPost, "/api/businesses", bytes.NewBufferString(`{"description":"x"}`)))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()

		CreateBusinessHandler(svcCtx).ServeHTTP(rec, req)

		assertLifecycleError(t, rec, http.StatusBadRequest, "spaceId is required")
	})

	t.Run("duplicate", func(t *testing.T) {
		svcCtx, businessRepo := newBusinessTestServiceContext()
		businessRepo.seedBusiness(repo.BusinessRecord{ID: "biz-1", SpaceID: "RDJ", SpaceName: "RDJ空间", Name: "支付业务线", Description: "支付主业务", Status: "ACTIVE", CreatedBy: "u-1", UpdatedBy: "u-1", CreatedAt: time.Unix(1776000000, 0).UTC(), UpdatedAt: time.Unix(1776000000, 0).UTC()})
		req := asSystemAdmin(httptest.NewRequest(http.MethodPost, "/api/businesses", bytes.NewBufferString(`{"spaceId":"RDJ","name":"支付业务线"}`)))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()

		CreateBusinessHandler(svcCtx).ServeHTTP(rec, req)

		assertLifecycleError(t, rec, http.StatusConflict, "business already exists")
	})

	t.Run("missing spaceId in list", func(t *testing.T) {
		svcCtx, _ := newBusinessTestServiceContext()
		req := httptest.NewRequest(http.MethodGet, "/api/businesses?page=1&pageSize=20", nil)
		rec := httptest.NewRecorder()

		ListBusinessesHandler(svcCtx).ServeHTTP(rec, req)

		assertLifecycleError(t, rec, http.StatusBadRequest, "spaceId is required")
	})

	t.Run("not found", func(t *testing.T) {
		svcCtx, _ := newBusinessTestServiceContext()
		req := httptest.NewRequest(http.MethodGet, "/api/businesses/missing", nil)
		req = pathvar.WithVars(req, map[string]string{"id": "missing"})
		rec := httptest.NewRecorder()

		GetBusinessHandler(svcCtx).ServeHTTP(rec, req)

		assertLifecycleError(t, rec, http.StatusNotFound, "business not found")
	})
}

func newBusinessTestServiceContext() (*svc.ServiceContext, *fakeBusinessRepository) {
	svcCtx := svc.NewServiceContext(config.Config{})
	repo := newFakeBusinessRepository()
	svcCtx.BusinessRepo = repo
	svcCtx.BusinessModuleRepo = &fakeBusinessModuleRepository{}
	return svcCtx, repo
}

type fakeBusinessModuleRepository struct {
	repo.BusinessModuleRepository
	modules []repo.BusinessModule
}

func (r *fakeBusinessModuleRepository) List(_ context.Context, businessID string) ([]repo.BusinessModule, error) {
	items := make([]repo.BusinessModule, 0)
	for _, module := range r.modules {
		if module.BusinessID.String() == businessID {
			items = append(items, module)
		}
	}
	return items, nil
}

func (r *fakeBusinessModuleRepository) ListByBusinessIDs(_ context.Context, businessIDs []string) ([]repo.BusinessModule, error) {
	allowed := make(map[string]struct{}, len(businessIDs))
	for _, id := range businessIDs {
		allowed[id] = struct{}{}
	}
	items := make([]repo.BusinessModule, 0)
	for _, module := range r.modules {
		if _, ok := allowed[module.BusinessID.String()]; ok {
			items = append(items, module)
		}
	}
	return items, nil
}

type fakeBusinessRepository struct {
	businesses map[string]repo.BusinessRecord
	inUse      map[string]struct{}
}

type fakeBusinessRepositoryBindingRepository struct {
	repositories []repo.BusinessRepositoryRecord
}

func (r *fakeBusinessRepositoryBindingRepository) ListByBusinessIDs(_ context.Context, businessIDs []string) ([]repo.BusinessRepositoryRecord, error) {
	allowed := make(map[string]struct{}, len(businessIDs))
	for _, id := range businessIDs {
		allowed[id] = struct{}{}
	}
	result := make([]repo.BusinessRepositoryRecord, 0)
	for _, item := range r.repositories {
		if _, ok := allowed[item.BusinessID]; ok {
			result = append(result, item)
		}
	}
	return result, nil
}

func (r *fakeBusinessRepositoryBindingRepository) CreateMany(_ context.Context, inputs []repo.CreateBusinessRepositoryInput) (int, error) {
	for _, input := range inputs {
		r.repositories = append(r.repositories, repo.BusinessRepositoryRecord{
			ID: "repository-1", BusinessID: input.BusinessID, RepoName: input.RepoName,
			RepoURL: input.RepoURL, DevTags: input.DevTags, CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
		})
	}
	return len(inputs), nil
}

func (r *fakeBusinessRepositoryBindingRepository) SoftDelete(_ context.Context, businessID, repositoryID string) error {
	for index, item := range r.repositories {
		if item.BusinessID == businessID && item.ID == repositoryID {
			r.repositories = append(r.repositories[:index], r.repositories[index+1:]...)
			return nil
		}
	}
	return repo.ErrBusinessRepositoryBindingNotFound
}

func newFakeBusinessRepository() *fakeBusinessRepository {
	return &fakeBusinessRepository{
		businesses: make(map[string]repo.BusinessRecord),
		inUse:      make(map[string]struct{}),
	}
}

func (r *fakeBusinessRepository) seedBusiness(item repo.BusinessRecord) {
	r.businesses[item.ID] = item
}

func (r *fakeBusinessRepository) seedBusinessReferencedByProjectOrRequirement(id string) {
	if r.inUse == nil {
		r.inUse = make(map[string]struct{})
	}
	r.inUse[id] = struct{}{}
}

func (r *fakeBusinessRepository) List(_ context.Context, filter repo.BusinessListFilter) ([]repo.BusinessRecord, int64, error) {
	items := make([]repo.BusinessRecord, 0, len(r.businesses))
	allowedBusinessIDs := make(map[string]struct{}, len(filter.BusinessIDs))
	for _, id := range filter.BusinessIDs {
		allowedBusinessIDs[id] = struct{}{}
	}
	for _, item := range r.businesses {
		if filter.SpaceID != "" && item.SpaceID != filter.SpaceID {
			continue
		}
		if filter.Status != "" && item.Status != filter.Status {
			continue
		}
		if filter.ParentID != nil {
			parentID := strings.TrimSpace(*filter.ParentID)
			if parentID == "" && strings.TrimSpace(item.ParentID) != "" {
				continue
			}
			if parentID != "" && strings.TrimSpace(item.ParentID) != parentID {
				continue
			}
		}
		if len(allowedBusinessIDs) > 0 {
			if _, allowed := allowedBusinessIDs[item.ID]; !allowed {
				continue
			}
		}
		items = append(items, item)
	}
	total := int64(len(items))
	if filter.Limit <= 0 {
		return items, total, nil
	}
	start := filter.Offset
	if start > len(items) {
		start = len(items)
	}
	end := start + filter.Limit
	if end > len(items) {
		end = len(items)
	}
	return items[start:end], total, nil
}

func (r *fakeBusinessRepository) Create(_ context.Context, input repo.CreateBusinessInput) (repo.BusinessRecord, error) {
	for _, item := range r.businesses {
		if item.Name == input.Name {
			return repo.BusinessRecord{}, repo.ErrBusinessAlreadyExists
		}
	}
	if input.SpaceID == "" {
		return repo.BusinessRecord{}, repo.ErrSpaceNotFound
	}
	now := time.Now().UTC()
	item := repo.BusinessRecord{
		ID:            "biz-created",
		SpaceID:       input.SpaceID,
		SpaceName:     spaceNameFromID(input.SpaceID),
		Name:          input.Name,
		Description:   input.Description,
		Status:        input.Status,
		IterationMode: input.IterationMode,
		CreatedBy:     input.CreatedBy,
		UpdatedBy:     input.UpdatedBy,
		CreatedAt:     now,
		UpdatedAt:     now,
	}

	r.businesses[item.ID] = item
	return item, nil
}

func (r *fakeBusinessRepository) Get(_ context.Context, id string) (repo.BusinessRecord, error) {
	item, ok := r.businesses[id]
	if !ok {
		return repo.BusinessRecord{}, repo.ErrBusinessNotFound
	}
	return item, nil
}

func (r *fakeBusinessRepository) Update(_ context.Context, input repo.UpdateBusinessInput) (repo.BusinessRecord, error) {
	item, ok := r.businesses[input.ID]
	if !ok {
		return repo.BusinessRecord{}, repo.ErrBusinessNotFound
	}
	if input.SpaceID == "" {
		return repo.BusinessRecord{}, repo.ErrSpaceNotFound
	}
	for _, existed := range r.businesses {
		if existed.ID != input.ID && existed.Name == input.Name {
			return repo.BusinessRecord{}, repo.ErrBusinessAlreadyExists
		}
	}
	item.SpaceID = input.SpaceID
	item.SpaceName = spaceNameFromID(input.SpaceID)
	item.Name = input.Name
	item.Description = input.Description
	item.Status = input.Status
	item.IterationMode = input.IterationMode
	item.UpdatedBy = input.UpdatedBy
	item.UpdatedAt = time.Now().UTC()
	r.businesses[input.ID] = item
	return item, nil
}

func (r *fakeBusinessRepository) Delete(_ context.Context, id, _ string) error {
	if _, ok := r.businesses[id]; !ok {
		return repo.ErrBusinessNotFound
	}
	for _, biz := range r.businesses {
		if biz.ParentID == id && biz.Status == "ACTIVE" {
			return repo.ErrBusinessHasActiveChildren
		}
	}
	if _, busy := r.inUse[id]; busy {
		return repo.ErrBusinessInUse
	}
	delete(r.businesses, id)
	return nil
}

func (r *fakeBusinessRepository) ListChildrenByParentIDs(_ context.Context, parentIDs []string, status string) ([]repo.BusinessRecord, error) {
	if len(parentIDs) == 0 {
		return []repo.BusinessRecord{}, nil
	}
	parentSet := make(map[string]struct{}, len(parentIDs))
	for _, p := range parentIDs {
		if p != "" {
			parentSet[p] = struct{}{}
		}
	}
	out := make([]repo.BusinessRecord, 0)
	for _, biz := range r.businesses {
		if biz.ParentID == "" {
			continue
		}
		if _, ok := parentSet[biz.ParentID]; !ok {
			continue
		}
		if status != "" && biz.Status != status {
			continue
		}
		out = append(out, biz)
	}
	return out, nil
}

func (r *fakeBusinessRepository) CountActiveChildren(_ context.Context, parentID string) (int64, error) {
	if parentID == "" {
		return 0, nil
	}
	var n int64
	for _, biz := range r.businesses {
		if biz.ParentID == parentID && biz.Status == "ACTIVE" {
			n++
		}
	}
	return n, nil
}

func spaceNameFromID(spaceID string) string {
	if spaceID == "RDJ" {
		return "RDJ空间"
	}
	return spaceID + "空间"
}

func decodeBusinessBody(t *testing.T, rec *httptest.ResponseRecorder, v any) {
	t.Helper()
	if err := json.Unmarshal(rec.Body.Bytes(), v); err != nil {
		t.Fatalf("unmarshal business response: %v, body=%s", err, rec.Body.String())
	}
}
