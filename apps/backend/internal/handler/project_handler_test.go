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
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/pkg/nexus"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/rest/pathvar"
)

func TestProjectHandlers_CRUDAndMembers(t *testing.T) {
	t.Parallel()
	var nexusCreateReqs []nexus.CreateWikiRequest
	var nexusPermissionReqs []nexus.GrantWikiUserPermissionsRequest
	var deletedWikiIDs []string
	nexusServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/api/v1/wikis/wiki-created/context-bindings" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"items":[]}`))
			return
		}
		if r.Method == http.MethodDelete && r.URL.Path == "/api/v1/wikis/wiki-created" {
			deletedWikiIDs = append(deletedWikiIDs, "wiki-created")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method == http.MethodDelete && r.URL.Path == "/api/v1/wikis/wiki-created/permissions/users/pm@gate.me" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/api/v1/wikis/wiki-created/permissions/users" {
			var req nexus.GrantWikiUserPermissionsRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatalf("decode nexus permission request: %v", err)
			}
			nexusPermissionReqs = append(nexusPermissionReqs, req)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/wikis" {
			t.Fatalf("unexpected nexus request: %s %s", r.Method, r.URL.Path)
		}
		var nexusCreateReq nexus.CreateWikiRequest
		if err := json.NewDecoder(r.Body).Decode(&nexusCreateReq); err != nil {
			t.Fatalf("decode nexus create request: %v", err)
		}
		nexusCreateReqs = append(nexusCreateReqs, nexusCreateReq)
		_ = json.NewEncoder(w).Encode(nexus.CreateWikiResponse{ID: "wiki-created", DisplayName: "新项目", Classification: nexusCreateReq.Classification})
	}))
	t.Cleanup(nexusServer.Close)
	svcCtx, projectRepo, _, _, knowledgeMappingRepo := newProjectTestServiceContext()
	svcCtx.NexusClient = nexus.NewClient(nexus.Config{BaseURL: nexusServer.URL, APIKey: "key", APIToken: "token"})
	now := time.Unix(1775000000, 0).UTC()
	projectRepo.seedProject(repo.ProjectRecord{ID: "11111111-1111-4111-8111-111111111111", ProjectKey: "AICP-DEMO", Name: "AICP 需求联调演示项目", Description: "用于需求生命周期接口联调的演示项目", SpaceID: "22222222-2222-4222-8222-222222222221", SpaceName: "支付空间", BusinessID: "33333333-3333-4333-8333-333333333331", LeadBusinessID: "33333333-3333-4333-8333-333333333331", BusinessName: "支付业务线", Status: "planning", OwnerUserID: "44444444-4444-4444-8444-444444444441", PlannedDeliveryDate: "2026-06-30", ApprovalDate: "2026-04-01", Priority: "P0", CreatedAt: now, UpdatedAt: now, Extra: json.RawMessage(`{"knowledgeBaseId":"kb-1"}`)})
	knowledgeMappingRepo.record = repo.KnowledgeMappingRecord{ID: "mapping-1", ProjectID: "11111111-1111-4111-8111-111111111111", WikiID: "wiki-created", WikiName: "AICP 需求联调演示项目", Enabled: true, UpdatedAt: now}
	projectRepo.seedMembers("11111111-1111-4111-8111-111111111111", []repo.ProjectMemberRecord{{ID: "pm-1", ProjectID: "11111111-1111-4111-8111-111111111111", UserID: "44444444-4444-4444-8444-444444444441", UserKey: "hanmeimei", Username: "韩梅梅", Department: "产品技术中心", RoleID: "role-1", RoleKey: "PM", RoleName: "项目经理", MemberType: "OWNER", IsPrimary: true, JoinedAt: now, UpdatedAt: now}})

	t.Run("list without spaceId stays inside authorized spaces", func(t *testing.T) {
		svcCtx, projectRepo, _, _, _ := newProjectTestServiceContext()
		now := time.Unix(1775000000, 0).UTC()
		projectRepo.seedProject(repo.ProjectRecord{ID: "project-visible", Name: "可见项目", SpaceID: "space-1", BusinessID: "biz-1", Status: "planning", CreatedAt: now, UpdatedAt: now})
		projectRepo.seedProject(repo.ProjectRecord{ID: "project-hidden", Name: "其他空间项目", SpaceID: "space-2", BusinessID: "biz-1", Status: "planning", CreatedAt: now, UpdatedAt: now})
		ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{
			"authorized_business_ids": []string{"biz-1"},
			"authorized_space_ids":    []string{"space-1"},
		})

		direct, err := logic.NewLifecycleAPILogic(ctx, svcCtx).ListProjectsV2("", "", "", "", "", "", nil, 0, 0, "", "", "")
		if err != nil {
			t.Fatal(err)
		}
		if len(direct.List) != 2 {
			t.Fatalf("ListProjectsV2 empty space = %d projects, want both so global navigation stays unchanged", len(direct.List))
		}

		req := httptest.NewRequest(http.MethodGet, "/api/projects", nil).WithContext(ctx)
		rec := httptest.NewRecorder()
		ListLifecycleProjectsHandler(svcCtx).ServeHTTP(rec, req)
		assertLifecycleStatus(t, rec, http.StatusOK)
		var resp struct {
			Data struct {
				List []struct {
					ID      string `json:"id"`
					SpaceID string `json:"spaceId"`
				} `json:"list"`
			} `json:"data"`
		}
		decodeLifecycleBody(t, rec, &resp)
		if len(resp.Data.List) != 1 || resp.Data.List[0].ID != "project-visible" || resp.Data.List[0].SpaceID != "space-1" {
			t.Fatalf("unscoped project list = %+v, want project-visible", resp.Data.List)
		}
	})

	t.Run("list", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/projects?status=TODO&spaceId=22222222-2222-4222-8222-222222222221&businessId=33333333-3333-4333-8333-333333333331", nil)
		rec := httptest.NewRecorder()
		ListLifecycleProjectsHandler(svcCtx).ServeHTTP(rec, req)
		assertLifecycleStatus(t, rec, http.StatusOK)
		var resp struct {
			Data struct {
				List []map[string]any `json:"list"`
			} `json:"data"`
		}
		decodeLifecycleBody(t, rec, &resp)
		if len(resp.Data.List) != 1 {
			t.Fatalf("unexpected list response: %s", rec.Body.String())
		}
		members, ok := resp.Data.List[0]["members"].([]any)
		if !ok || len(members) != 1 {
			t.Fatalf("expected members in list response: %s", rec.Body.String())
		}
	})

	t.Run("create", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/projects", bytes.NewBufferString(`{"name":"新项目","description":"desc","spaceId":"22222222-2222-4222-8222-222222222221","businessId":"33333333-3333-4333-8333-333333333331","leadBusinessId":"33333333-3333-4333-8333-333333333331","businessIds":["33333333-3333-4333-8333-333333333331","33333333-3333-4333-8333-333333333332"],"projectType":"业务立项项目","priority":"P1","approvalDate":1775001600,"plannedDeliveryDate":1782777600,"members":[{"roleKey":"PM","memberType":"OWNER","users":["44444444-4444-4444-8444-444444444441"]},{"roleKey":"BE","memberType":"PARTICIPANT","users":["44444444-4444-4444-8444-444444444443","44444444-4444-4444-8444-444444444444"]}]}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("x-user-id", "u-9")
		req = asProjectCreateSystemAdmin(req)
		rec := httptest.NewRecorder()
		CreateProjectHandler(svcCtx).ServeHTTP(rec, req)
		assertLifecycleStatus(t, rec, http.StatusCreated)
		var resp struct {
			Data map[string]any `json:"data"`
		}
		decodeLifecycleBody(t, rec, &resp)
		if _, ok := resp.Data["plannedDeliveryDate"].(float64); !ok {
			t.Fatalf("expected plannedDeliveryDate unix timestamp: %s", rec.Body.String())
		}
		if resp.Data["wikiId"] != "wiki-created" || resp.Data["nexusWikiId"] != "wiki-created" {
			t.Fatalf("expected created project response to include nexus wiki id: %s", rec.Body.String())
		}
		if len(nexusCreateReqs) != 1 {
			t.Fatalf("expected one nexus wiki creation request, got %+v", nexusCreateReqs)
		}
		if nexusCreateReqs[0].DisplayName != "新项目" || nexusCreateReqs[0].Classification != "Business" {
			t.Fatalf("expected nexus create request to use Business, got %+v", nexusCreateReqs[0])
		}
		if knowledgeMappingRepo.record.ProjectID != "11111111-1111-4111-8111-111111111112" || knowledgeMappingRepo.record.WikiID != "wiki-created" || !knowledgeMappingRepo.record.Enabled {
			t.Fatalf("expected project default nexus mapping to be created, got %+v", knowledgeMappingRepo.record)
		}
		if len(nexusPermissionReqs) != 1 {
			t.Fatalf("expected one nexus wiki permission request, got %+v", nexusPermissionReqs)
		}
		if !containsNexusPermission(nexusPermissionReqs[0].Users, "pm@gate.me", "Write") ||
			!containsNexusPermission(nexusPermissionReqs[0].Users, "be-a@gate.me", "Write") ||
			!containsNexusPermission(nexusPermissionReqs[0].Users, "be-b@gate.me", "Write") ||
			!containsNexusPermission(nexusPermissionReqs[0].Users, "business@gate.me", "Write") ||
			!containsNexusPermission(nexusPermissionReqs[0].Users, "business-2-a@gate.me", "Write") ||
			!containsNexusPermission(nexusPermissionReqs[0].Users, "business-2-b@gate.me", "Write") {
			t.Fatalf("expected project and business members to receive nexus write permission, got %+v", nexusPermissionReqs[0].Users)
		}
	})

	t.Run("detail", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/projects/11111111-1111-4111-8111-111111111111", nil)
		req = pathvar.WithVars(req, map[string]string{"id": "11111111-1111-4111-8111-111111111111"})
		rec := httptest.NewRecorder()
		GetProjectHandler(svcCtx).ServeHTTP(rec, req)
		assertLifecycleStatus(t, rec, http.StatusOK)
		var resp struct {
			Data map[string]any `json:"data"`
		}
		decodeLifecycleBody(t, rec, &resp)
		members, ok := resp.Data["members"].([]any)
		if !ok || len(members) != 1 {
			t.Fatalf("expected members in detail response: %s", rec.Body.String())
		}
	})

	t.Run("patch", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPatch, "/api/projects/11111111-1111-4111-8111-111111111111", bytes.NewBufferString(`{"spaceId":"22222222-2222-4222-8222-222222222221","name":"升级版项目","priority":"P2","plannedDeliveryDate":1785456000,"approvalDate":1776211200}`))
		req = pathvar.WithVars(req, map[string]string{"id": "11111111-1111-4111-8111-111111111111"})
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		PatchProjectHandler(svcCtx).ServeHTTP(rec, req)
		assertLifecycleStatus(t, rec, http.StatusOK)
		var resp struct {
			Data map[string]any `json:"data"`
		}
		decodeLifecycleBody(t, rec, &resp)
		if _, ok := resp.Data["approvalDate"].(float64); !ok {
			t.Fatalf("expected approvalDate unix timestamp: %s", rec.Body.String())
		}
	})

	t.Run("patch business lines add", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPatch, "/api/projects/11111111-1111-4111-8111-111111111111", bytes.NewBufferString(`{"businessIds":["33333333-3333-4333-8333-333333333331","33333333-3333-4333-8333-333333333332"]}`))
		req = pathvar.WithVars(req, map[string]string{"id": "11111111-1111-4111-8111-111111111111"})
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		PatchProjectHandler(svcCtx).ServeHTTP(rec, req)
		assertLifecycleStatus(t, rec, http.StatusOK)

		ids, err := svcCtx.BusinessLinkRepo.GetProjectBusinessIDs(context.Background(), "11111111-1111-4111-8111-111111111111")
		if err != nil {
			t.Fatalf("get project business ids: %v", err)
		}
		if len(ids) != 2 || !containsString(ids, "33333333-3333-4333-8333-333333333331") || !containsString(ids, "33333333-3333-4333-8333-333333333332") {
			t.Fatalf("expected 33333333-3333-4333-8333-333333333331 and 33333333-3333-4333-8333-333333333332 project business links, got %+v", ids)
		}
	})

	t.Run("patch business lines remove", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPatch, "/api/projects/11111111-1111-4111-8111-111111111111", bytes.NewBufferString(`{"businessIds":["33333333-3333-4333-8333-333333333331"]}`))
		req = pathvar.WithVars(req, map[string]string{"id": "11111111-1111-4111-8111-111111111111"})
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		PatchProjectHandler(svcCtx).ServeHTTP(rec, req)
		assertLifecycleStatus(t, rec, http.StatusOK)

		ids, err := svcCtx.BusinessLinkRepo.GetProjectBusinessIDs(context.Background(), "11111111-1111-4111-8111-111111111111")
		if err != nil {
			t.Fatalf("get project business ids: %v", err)
		}
		if len(ids) != 1 || ids[0] != "33333333-3333-4333-8333-333333333331" {
			t.Fatalf("expected only 33333333-3333-4333-8333-333333333331 project business link, got %+v", ids)
		}
	})

	t.Run("patch business lines noop", func(t *testing.T) {
		before, err := svcCtx.BusinessLinkRepo.GetProjectBusinessIDs(context.Background(), "11111111-1111-4111-8111-111111111111")
		if err != nil {
			t.Fatalf("get project business ids before patch: %v", err)
		}

		req := httptest.NewRequest(http.MethodPatch, "/api/projects/11111111-1111-4111-8111-111111111111", bytes.NewBufferString(`{"name":"未触发KB同步的PATCH"}`))
		req = pathvar.WithVars(req, map[string]string{"id": "11111111-1111-4111-8111-111111111111"})
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		PatchProjectHandler(svcCtx).ServeHTTP(rec, req)
		assertLifecycleStatus(t, rec, http.StatusOK)

		after, err := svcCtx.BusinessLinkRepo.GetProjectBusinessIDs(context.Background(), "11111111-1111-4111-8111-111111111111")
		if err != nil {
			t.Fatalf("get project business ids after patch: %v", err)
		}
		if len(after) != len(before) || !containsString(after, "33333333-3333-4333-8333-333333333331") {
			t.Fatalf("expected project business links unchanged, before=%+v after=%+v", before, after)
		}
	})

	t.Run("members list", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/projects/11111111-1111-4111-8111-111111111111/members?page=1&pageSize=20", nil)
		req = pathvar.WithVars(req, map[string]string{"id": "11111111-1111-4111-8111-111111111111"})
		rec := httptest.NewRecorder()
		ListProjectMembersHandler(svcCtx).ServeHTTP(rec, req)
		assertLifecycleStatus(t, rec, http.StatusOK)
		var resp struct {
			Data struct {
				Members []map[string]any `json:"members"`
				Total   float64          `json:"total"`
				Page    float64          `json:"page"`
			} `json:"data"`
		}
		decodeLifecycleBody(t, rec, &resp)
		populated := 0
		for _, group := range resp.Data.Members {
			users, ok := group["users"].([]any)
			if !ok {
				t.Fatalf("expected grouped users response: %s", rec.Body.String())
			}
			if len(users) > 0 {
				populated++
				if len(users) != 1 {
					t.Fatalf("expected one member in populated group: %s", rec.Body.String())
				}
			}
		}
		if populated != 1 {
			t.Fatalf("expected one populated member group: %s", rec.Body.String())
		}
	})

	t.Run("member create", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/projects/11111111-1111-4111-8111-111111111111/members", bytes.NewBufferString(`{"users":["44444444-4444-4444-8444-444444444442"],"roleKey":"DEV","memberType":"PARTICIPANT"}`))
		req = pathvar.WithVars(req, map[string]string{"id": "11111111-1111-4111-8111-111111111111"})
		req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "u-9"))
		req = req.WithContext(context.WithValue(req.Context(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true}))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("x-user-id", "u-9")
		beforeNexusPermissionReqs := len(nexusPermissionReqs)
		rec := httptest.NewRecorder()
		AddProjectMemberHandler(svcCtx).ServeHTTP(rec, req)
		assertLifecycleStatus(t, rec, http.StatusCreated)
		if len(nexusPermissionReqs) <= beforeNexusPermissionReqs || !containsNexusPermission(nexusPermissionReqs[len(nexusPermissionReqs)-1].Users, "dev@gate.me", "Write") {
			t.Fatalf("expected added project member to receive nexus write permission: %+v", nexusPermissionReqs)
		}
	})

	t.Run("member patch", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPatch, "/api/projects/11111111-1111-4111-8111-111111111111/members", bytes.NewBufferString(`{"roleKey":"PMO","memberType":"PARTICIPANT","users":["44444444-4444-4444-8444-444444444441","44444444-4444-4444-8444-444444444442"]}`))
		req = pathvar.WithVars(req, map[string]string{"id": "11111111-1111-4111-8111-111111111111"})
		req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "u-9"))
		req = req.WithContext(context.WithValue(req.Context(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true}))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("x-user-id", "u-9")
		beforeNexusPermissionReqs := len(nexusPermissionReqs)
		rec := httptest.NewRecorder()
		PatchProjectMemberHandler(svcCtx).ServeHTTP(rec, req)
		assertLifecycleStatus(t, rec, http.StatusOK)
		members, _, err := projectRepo.ListMembers(context.Background(), "11111111-1111-4111-8111-111111111111", 1, 20, "")
		if err != nil {
			t.Fatalf("list members after patch: %v", err)
		}
		if len(members) < 2 {
			t.Fatalf("expected at least 2 members after patch, got %d", len(members))
		}
		if len(nexusPermissionReqs) <= beforeNexusPermissionReqs || !containsNexusPermission(nexusPermissionReqs[len(nexusPermissionReqs)-1].Users, "pm@gate.me", "Write") {
			t.Fatalf("expected patched project member to receive nexus write permission: %+v", nexusPermissionReqs)
		}
		detailReq := httptest.NewRequest(http.MethodGet, "/api/projects/11111111-1111-4111-8111-111111111111", nil)
		detailReq = pathvar.WithVars(detailReq, map[string]string{"id": "11111111-1111-4111-8111-111111111111"})
		detailRec := httptest.NewRecorder()
		GetProjectHandler(svcCtx).ServeHTTP(detailRec, detailReq)
		assertLifecycleStatus(t, detailRec, http.StatusOK)
		var detailResp struct {
			Data struct {
				Members []struct {
					RoleKey    string `json:"roleKey"`
					MemberType string `json:"memberType"`
					Users      []struct {
						UserID string `json:"userId"`
					} `json:"users"`
				} `json:"members"`
			} `json:"data"`
		}
		decodeLifecycleBody(t, detailRec, &detailResp)
		for _, group := range detailResp.Data.Members {
			if group.RoleKey == "PMO" && group.MemberType == "PARTICIPANT" && len(group.Users) == 2 {
				return
			}
		}
		t.Fatalf("expected detail members to include the patched PMO contacts: %s", detailRec.Body.String())
	})

	t.Run("member delete", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodDelete, "/api/projects/11111111-1111-4111-8111-111111111111/members/44444444-4444-4444-8444-444444444441?member_type=PARTICIPANT&roleKey=PMO", nil)
		req = pathvar.WithVars(req, map[string]string{"id": "11111111-1111-4111-8111-111111111111", "userId": "44444444-4444-4444-8444-444444444441"})
		req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "u-9"))
		req = req.WithContext(context.WithValue(req.Context(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true}))
		req.Header.Set("x-user-id", "u-9")
		rec := httptest.NewRecorder()
		DeleteProjectMemberHandler(svcCtx).ServeHTTP(rec, req)
		assertLifecycleStatus(t, rec, http.StatusOK)
	})

	t.Run("delete", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodDelete, "/api/projects/11111111-1111-4111-8111-111111111111", nil)
		req = pathvar.WithVars(req, map[string]string{"id": "11111111-1111-4111-8111-111111111111"})
		rec := httptest.NewRecorder()
		DeleteProjectHandler(svcCtx).ServeHTTP(rec, req)
		assertLifecycleStatus(t, rec, http.StatusOK)
		if !containsString(deletedWikiIDs, "wiki-created") {
			t.Fatalf("expected project deletion to delete nexus wiki, got %+v", deletedWikiIDs)
		}
	})

	t.Run("detail not found", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/projects/missing", nil)
		req = pathvar.WithVars(req, map[string]string{"id": "missing"})
		rec := httptest.NewRecorder()
		GetProjectHandler(svcCtx).ServeHTTP(rec, req)
		assertLifecycleError(t, rec, http.StatusNotFound, "project not found")
	})
}

func TestEnsureProjectNexusWikiGrantsAllProjectRoleMembers(t *testing.T) {
	t.Parallel()

	var nexusPermissionReqs []nexus.GrantWikiUserPermissionsRequest
	nexusServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/wikis":
			var req nexus.CreateWikiRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatalf("decode nexus create request: %v", err)
			}
			_ = json.NewEncoder(w).Encode(nexus.CreateWikiResponse{ID: "wiki-history", DisplayName: req.DisplayName, Classification: req.Classification})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/wikis/wiki-history/permissions/users":
			var req nexus.GrantWikiUserPermissionsRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatalf("decode nexus permission request: %v", err)
			}
			nexusPermissionReqs = append(nexusPermissionReqs, req)
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Fatalf("unexpected nexus request: %s %s", r.Method, r.URL.Path)
		}
	}))
	t.Cleanup(nexusServer.Close)

	svcCtx, projectRepo, _, _, _ := newProjectTestServiceContext()
	svcCtx.NexusClient = nexus.NewClient(nexus.Config{BaseURL: nexusServer.URL, APIKey: "key", APIToken: "token"})
	now := time.Unix(1775000000, 0).UTC()
	projectRepo.seedProject(repo.ProjectRecord{ID: "proj-history", ProjectKey: "AICP-HISTORY", Name: "历史项目", SpaceID: "22222222-2222-4222-8222-222222222221", BusinessID: "33333333-3333-4333-8333-333333333331", Status: "TODO", OwnerUserID: "44444444-4444-4444-8444-444444444441", CreatedAt: now, UpdatedAt: now, Extra: json.RawMessage(`{"ownerUserIds":["44444444-4444-4444-8444-444444444441"]}`)})
	projectRepo.seedMembers("proj-history", []repo.ProjectMemberRecord{
		{ID: "pm-owner", ProjectID: "proj-history", UserID: "44444444-4444-4444-8444-444444444441", UserKey: "pm", RoleKey: "PM", RoleName: "项目经理", JoinedAt: now, UpdatedAt: now},
		{ID: "pm-pmo", ProjectID: "proj-history", UserID: "44444444-4444-4444-8444-444444444445", UserKey: "pmo", RoleKey: "PMO", RoleName: "PMO", JoinedAt: now, UpdatedAt: now},
	})

	req := httptest.NewRequest(http.MethodPost, "/api/projects/proj-history/nexus-wiki:ensure", nil)
	req = pathvar.WithVars(req, map[string]string{"id": "proj-history"})
	rec := httptest.NewRecorder()
	EnsureProjectNexusWikiHandler(svcCtx).ServeHTTP(rec, req)
	assertLifecycleStatus(t, rec, http.StatusOK)

	if len(nexusPermissionReqs) != 1 {
		t.Fatalf("expected one nexus permission request, got %+v", nexusPermissionReqs)
	}
	if !containsNexusPermission(nexusPermissionReqs[0].Users, "pmo@gate.me", "Write") {
		t.Fatalf("expected PMO member to receive nexus write permission, got %+v", nexusPermissionReqs[0].Users)
	}
}

func TestEnsureProjectNexusWikiRepairsExistingMappingPermissions(t *testing.T) {
	t.Parallel()

	var nexusPermissionReqs []nexus.GrantWikiUserPermissionsRequest
	nexusServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/wikis/wiki-existing/permissions/users" {
			t.Fatalf("unexpected nexus request: %s %s", r.Method, r.URL.Path)
		}
		var req nexus.GrantWikiUserPermissionsRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decode nexus permission request: %v", err)
		}
		nexusPermissionReqs = append(nexusPermissionReqs, req)
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(nexusServer.Close)

	svcCtx, projectRepo, _, _, mappingRepo := newProjectTestServiceContext()
	svcCtx.NexusClient = nexus.NewClient(nexus.Config{BaseURL: nexusServer.URL, APIKey: "key", APIToken: "token"})
	now := time.Unix(1775000000, 0).UTC()
	projectRepo.seedProject(repo.ProjectRecord{ID: "proj-existing", ProjectKey: "AICP-EXISTING", Name: "已有知识库项目", SpaceID: "22222222-2222-4222-8222-222222222221", BusinessID: "33333333-3333-4333-8333-333333333331", Status: "TODO", OwnerUserID: "44444444-4444-4444-8444-444444444441", CreatedAt: now, UpdatedAt: now, Extra: json.RawMessage(`{"ownerUserIds":["44444444-4444-4444-8444-444444444441"]}`)})
	projectRepo.seedMembers("proj-existing", []repo.ProjectMemberRecord{
		{ID: "pm-owner", ProjectID: "proj-existing", UserID: "44444444-4444-4444-8444-444444444441", UserKey: "pm", RoleKey: "PM", RoleName: "项目经理", JoinedAt: now, UpdatedAt: now},
		{ID: "pm-pmo", ProjectID: "proj-existing", UserID: "44444444-4444-4444-8444-444444444445", UserKey: "pmo", RoleKey: "PMO", RoleName: "PMO", JoinedAt: now, UpdatedAt: now},
	})
	mappingRepo.record = repo.KnowledgeMappingRecord{ID: "mapping-existing", ProjectID: "proj-existing", WikiID: "wiki-existing", WikiName: "已有知识库项目", Enabled: true, UpdatedAt: now}

	req := httptest.NewRequest(http.MethodPost, "/api/projects/proj-existing/nexus-wiki:ensure", nil)
	req = pathvar.WithVars(req, map[string]string{"id": "proj-existing"})
	rec := httptest.NewRecorder()
	EnsureProjectNexusWikiHandler(svcCtx).ServeHTTP(rec, req)
	assertLifecycleStatus(t, rec, http.StatusOK)

	if len(nexusPermissionReqs) != 1 {
		t.Fatalf("expected one nexus permission repair request, got %+v", nexusPermissionReqs)
	}
	if !containsNexusPermission(nexusPermissionReqs[0].Users, "pmo@gate.me", "Write") {
		t.Fatalf("expected existing mapping ensure to repair PMO permission, got %+v", nexusPermissionReqs[0].Users)
	}
}

func newProjectTestServiceContext() (*svc.ServiceContext, *fakeProjectRepository, *fakeKnowledgeBaseRepository, *fakeKnowledgeBasePermissionRepository, *fakeProjectKnowledgeMappingRepository) {
	svcCtx := svc.NewServiceContext(config.Config{})
	projectRepo := newFakeProjectRepository()
	knowledgeBaseRepo := &fakeKnowledgeBaseRepository{}
	knowledgePermissionRepo := newFakeKnowledgeBasePermissionRepository()
	knowledgeMappingRepo := &fakeProjectKnowledgeMappingRepository{}
	businessLinkRepo := newFakeBusinessLinkRepository()
	// 默认 11111111-1111-4111-8111-111111111111 关联到 33333333-3333-4333-8333-333333333331（与 CreateProject 写完后的状态一致）。
	businessLinkRepo.projects["11111111-1111-4111-8111-111111111111"] = []string{"33333333-3333-4333-8333-333333333331"}
	svcCtx.ProjectRepo = projectRepo
	svcCtx.KnowledgeBaseRepo = knowledgeBaseRepo
	svcCtx.KnowledgeBasePermissionRepo = knowledgePermissionRepo
	svcCtx.BusinessLinkRepo = businessLinkRepo
	svcCtx.KnowledgeBaseIdentityRepo = &fakeKnowledgeBaseIdentityRepository{
		userEmails:     map[string]string{"44444444-4444-4444-8444-444444444441": "pm@gate.me", "44444444-4444-4444-8444-444444444442": "dev@gate.me", "44444444-4444-4444-8444-444444444443": "be-a@gate.me", "44444444-4444-4444-8444-444444444444": "be-b@gate.me", "44444444-4444-4444-8444-444444444445": "pmo@gate.me"},
		businessEmails: map[string][]string{"33333333-3333-4333-8333-333333333331": []string{"business@gate.me", "dev@gate.me"}, "33333333-3333-4333-8333-333333333332": []string{"business-2-a@gate.me", "business-2-b@gate.me"}},
	}
	svcCtx.KnowledgeMappingRepo = knowledgeMappingRepo
	return svcCtx, projectRepo, knowledgeBaseRepo, knowledgePermissionRepo, knowledgeMappingRepo
}

type fakeProjectRepository struct {
	projects map[string]repo.ProjectRecord
	members  map[string][]repo.ProjectMemberRecord
}

func newFakeProjectRepository() *fakeProjectRepository {
	return &fakeProjectRepository{projects: map[string]repo.ProjectRecord{}, members: map[string][]repo.ProjectMemberRecord{}}
}

func (r *fakeProjectRepository) seedProject(item repo.ProjectRecord) { r.projects[item.ID] = item }
func (r *fakeProjectRepository) seedMembers(projectID string, items []repo.ProjectMemberRecord) {
	r.members[projectID] = append([]repo.ProjectMemberRecord(nil), items...)
}

func (r *fakeProjectRepository) List(_ context.Context, filter repo.ProjectListFilter) ([]repo.ProjectRecord, error) {
	result := []repo.ProjectRecord{}
	for _, item := range r.projects {
		if filter.Status != "" && item.Status != filter.Status {
			continue
		}
		if filter.SpaceID != "" && item.SpaceID != filter.SpaceID {
			continue
		}
		if filter.BusinessID != "" && item.BusinessID != filter.BusinessID {
			continue
		}
		result = append(result, item)
	}
	return result, nil
}

func (r *fakeProjectRepository) Create(_ context.Context, input repo.CreateProjectInput) (repo.ProjectRecord, error) {
	now := time.Now().UTC()
	extra, _ := json.Marshal(input.ExtraPayload)
	item := repo.ProjectRecord{ID: "11111111-1111-4111-8111-111111111112", ProjectKey: input.ProjectKey, Name: input.Name, Description: input.Description, SpaceID: input.SpaceID, SpaceName: "支付空间", BusinessID: input.BusinessID, LeadBusinessID: input.LeadBusinessID, BusinessName: "支付业务线", ProjectType: input.ProjectType, ProjectLevel: input.ProjectLevel, Priority: input.Priority, Status: input.Status, OwnerUserID: input.OwnerUserID, PlannedDeliveryDate: formatPtrDate(input.PlannedDeliveryDate), ApprovalDate: formatPtrDate(input.ApprovalDate), CreatedAt: now, UpdatedAt: now, CreatedBy: input.CreatedBy, UpdatedBy: input.UpdatedBy, Extra: extra}
	r.projects[item.ID] = item
	if len(input.Members) > 0 {
		members := make([]repo.ProjectMemberRecord, 0, len(input.Members))
		for idx, member := range input.Members {
			memberID := "pm-seeded-1"
			if idx > 0 {
				memberID = "pm-seeded-extra"
			}
			members = append(members, repo.ProjectMemberRecord{ID: memberID, ProjectID: item.ID, UserID: member.UserID, UserKey: "hanmeimei", Username: "韩梅梅", Department: "产品技术中心", RoleID: "role-1", RoleKey: member.RoleKey, RoleName: "项目经理", MemberType: "OWNER", IsPrimary: false, JoinedAt: now, UpdatedAt: now})
		}
		r.members[item.ID] = members
	}
	return item, nil
}

func (r *fakeProjectRepository) Get(_ context.Context, id string) (repo.ProjectRecord, error) {
	item, ok := r.projects[id]
	if !ok {
		return repo.ProjectRecord{}, repo.ErrProjectNotFound
	}
	return item, nil
}

func (r *fakeProjectRepository) BatchGet(_ context.Context, ids []string) ([]repo.ProjectRecord, error) {
	result := make([]repo.ProjectRecord, 0, len(ids))
	for _, id := range ids {
		if item, ok := r.projects[id]; ok {
			result = append(result, item)
		}
	}
	return result, nil
}

func (r *fakeProjectRepository) Update(_ context.Context, input repo.UpdateProjectInput) (repo.ProjectRecord, error) {
	item, ok := r.projects[input.ID]
	if !ok {
		return repo.ProjectRecord{}, repo.ErrProjectNotFound
	}
	item.Name = input.Name
	item.Description = input.Description
	item.SpaceID = input.SpaceID
	item.BusinessID = input.BusinessID
	item.LeadBusinessID = input.LeadBusinessID
	item.ProjectType = input.ProjectType
	item.Priority = input.Priority
	item.Status = input.Status
	item.OwnerUserID = input.OwnerUserID
	item.PlannedDeliveryDate = formatPtrDate(input.PlannedDeliveryDate)
	item.ApprovalDate = formatPtrDate(input.ApprovalDate)
	item.UpdatedAt = time.Now().UTC()
	r.projects[input.ID] = item
	return item, nil
}

func (r *fakeProjectRepository) Delete(_ context.Context, id, _ string) error {
	if _, ok := r.projects[id]; !ok {
		return repo.ErrProjectNotFound
	}
	delete(r.projects, id)
	delete(r.members, id)
	return nil
}

func (r *fakeProjectRepository) ListMembers(_ context.Context, projectID string, page, pageSize int, memberType string) ([]repo.ProjectMemberRecord, int64, error) {
	items := append([]repo.ProjectMemberRecord(nil), r.members[projectID]...)
	if memberType = strings.ToUpper(strings.TrimSpace(memberType)); memberType != "" {
		filtered := make([]repo.ProjectMemberRecord, 0, len(items))
		for _, item := range items {
			if strings.ToUpper(strings.TrimSpace(item.MemberType)) == memberType {
				filtered = append(filtered, item)
			}
		}
		items = filtered
	}
	total := int64(len(items))
	start := (page - 1) * pageSize
	if start > len(items) {
		start = len(items)
	}
	end := start + pageSize
	if end > len(items) {
		end = len(items)
	}
	return items[start:end], total, nil
}

func (r *fakeProjectRepository) BatchListMembers(_ context.Context, projectIDs []string) (map[string][]repo.ProjectMemberRecord, error) {
	result := make(map[string][]repo.ProjectMemberRecord, len(projectIDs))
	for _, projectID := range projectIDs {
		result[projectID] = append([]repo.ProjectMemberRecord(nil), r.members[projectID]...)
	}
	return result, nil
}

func (r *fakeProjectRepository) AddMember(_ context.Context, input repo.AddProjectMemberInput) (repo.ProjectMemberRecord, error) {
	now := time.Now().UTC()
	roleID, roleName := fakeRoleMeta(input.RoleKey)
	item := repo.ProjectMemberRecord{ID: "pm-created", ProjectID: input.ProjectID, UserID: input.UserID, UserKey: "lilei", Username: "李雷", Department: "研发中心", RoleID: roleID, RoleKey: input.RoleKey, RoleName: roleName, MemberType: input.MemberType, IsPrimary: false, JoinedAt: now, UpdatedAt: now}
	r.members[input.ProjectID] = append(r.members[input.ProjectID], item)
	return item, nil
}

func (r *fakeProjectRepository) UpdateMember(_ context.Context, input repo.UpdateProjectMemberInput) (repo.ProjectMemberRecord, error) {
	items := r.members[input.ProjectID]
	for i := range items {
		if items[i].UserID == input.UserID {
			if input.RoleKey != "" {
				items[i].RoleID, items[i].RoleName = fakeRoleMeta(input.RoleKey)
				items[i].RoleKey = input.RoleKey
			} else {
				items[i].RoleID = input.RoleID
			}
			items[i].IsPrimary = input.IsPrimary
			items[i].UpdatedAt = time.Now().UTC()
			r.members[input.ProjectID] = items
			return items[i], nil
		}
	}
	return repo.ProjectMemberRecord{}, repo.ErrProjectMemberNotFound
}

func (r *fakeProjectRepository) DeleteMember(_ context.Context, projectID, userID, memberType, roleKey, _ string) error {
	items := r.members[projectID]
	for i := range items {
		if items[i].UserID == userID && strings.EqualFold(items[i].MemberType, memberType) && strings.EqualFold(items[i].RoleKey, roleKey) {
			r.members[projectID] = append(items[:i], items[i+1:]...)
			return nil
		}
	}
	return repo.ErrProjectMemberNotFound
}

func (r *fakeProjectRepository) ListRoleInstances(context.Context, string) ([]repo.ProjectRoleInstanceRecord, error) {
	return nil, nil
}

// AddRoleInstance 是 2026-09-14 master 给 ProjectRepository 加的方法（项目角色实例），
// 与项目接口的测试无关；这里只为满足接口，空实现。
// 补它的直接原因：缺了这一个方法，整个 internal/handler 测试包编译不过，
// 连带别人的测试也一起跑不了（2026-09-18 在 test 分支上实际撞到）。
func (r *fakeProjectRepository) AddRoleInstance(context.Context, repo.AddProjectRoleInstanceInput) error {
	return nil
}

func (r *fakeProjectRepository) DeleteRoleInstance(context.Context, string, string, string, string) error {
	return nil
}

func (r *fakeProjectRepository) UpdateHealthStatus(context.Context, string, string, string) error {
	return nil
}

func formatPtrDate(value *time.Time) string {
	if value == nil {
		return ""
	}
	return value.UTC().Format("2006-01-02")
}

func fakeRoleMeta(roleKey string) (string, string) {
	switch roleKey {
	case "PMO":
		return "role-pmo", "PMO"
	case "DEV":
		return "role-dev", "开发"
	default:
		return "role-generic", roleKey
	}
}

type fakeKnowledgeBaseRepository struct {
	created []repo.CreateKnowledgeBaseInput
}

func (r *fakeKnowledgeBaseRepository) List(context.Context, repo.KnowledgeBaseListFilter) ([]repo.KnowledgeBaseRecord, error) {
	return nil, nil
}

func (r *fakeKnowledgeBaseRepository) Get(context.Context, string) (repo.KnowledgeBaseRecord, error) {
	return repo.KnowledgeBaseRecord{}, repo.ErrKnowledgeBaseNotFound
}

func (r *fakeKnowledgeBaseRepository) Create(_ context.Context, input repo.CreateKnowledgeBaseInput) (repo.KnowledgeBaseRecord, error) {
	r.created = append(r.created, input)
	return repo.KnowledgeBaseRecord{ID: "kb-created", SpaceID: input.SpaceID, BusinessID: input.BusinessID, Name: input.Name, Description: input.Description, RepoURL: input.RepoURL, Branch: "main", Provider: "gitlab", CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}, nil
}

func (r *fakeKnowledgeBaseRepository) Update(context.Context, repo.UpdateKnowledgeBaseInput) (repo.KnowledgeBaseRecord, error) {
	return repo.KnowledgeBaseRecord{}, nil
}

func (r *fakeKnowledgeBaseRepository) Delete(context.Context, string) error { return nil }

func (r *fakeKnowledgeBaseRepository) ListByBusiness(context.Context, string) ([]repo.KnowledgeBaseRecord, error) {
	return nil, nil
}

func (r *fakeKnowledgeBaseRepository) GetProjectIDByKnowledgeBaseID(_ context.Context, knowledgeBaseID string) (string, error) {
	// 测试中项目 kb-1 绑定到 11111111-1111-4111-8111-111111111111。空 kbID 返回空。
	switch strings.TrimSpace(knowledgeBaseID) {
	case "kb-1":
		return "11111111-1111-4111-8111-111111111111", nil
	default:
		return "", nil
	}
}

type fakeKnowledgeBasePermissionRepository struct {
	grants []repo.GrantKnowledgeBaseWriterInput
	// businessGrants: kbID -> {active: {bizID: true}, revoked: {bizID: true}}
	// 用于 PATCH 业务线和 POST /permissions/business-lines 的 diff 行为断言。
	businessGrants map[string]*businessGrantState
}

type businessGrantState struct {
	active  map[string]bool
	revoked map[string]bool
}

func newFakeKnowledgeBasePermissionRepository() *fakeKnowledgeBasePermissionRepository {
	return &fakeKnowledgeBasePermissionRepository{businessGrants: map[string]*businessGrantState{}}
}

func (r *fakeKnowledgeBasePermissionRepository) stateFor(kbID string) *businessGrantState {
	s, ok := r.businessGrants[kbID]
	if !ok {
		s = &businessGrantState{active: map[string]bool{}, revoked: map[string]bool{}}
		r.businessGrants[kbID] = s
	}
	return s
}

func (r *fakeKnowledgeBasePermissionRepository) GrantWriters(_ context.Context, input repo.GrantKnowledgeBaseWriterInput) error {
	r.grants = append(r.grants, input)
	if biz := strings.TrimSpace(input.BusinessID); biz != "" {
		kbID := strings.TrimSpace(input.KnowledgeBaseID)
		if kbID != "" {
			s := r.stateFor(kbID)
			s.active[biz] = true
			delete(s.revoked, biz)
		}
	}
	return nil
}

func (r *fakeKnowledgeBasePermissionRepository) RevokeWriters(context.Context, repo.RevokeKnowledgeBaseWriterInput) error {
	return nil
}

func (r *fakeKnowledgeBasePermissionRepository) RevokeBusinessGrant(_ context.Context, input repo.RevokeKnowledgeBaseBusinessGrantInput) (int, error) {
	kbID := strings.TrimSpace(input.KnowledgeBaseID)
	bizID := strings.TrimSpace(input.BusinessID)
	if kbID == "" || bizID == "" {
		return 0, nil
	}
	s := r.stateFor(kbID)
	if !s.active[bizID] {
		return 0, nil
	}
	delete(s.active, bizID)
	s.revoked[bizID] = true
	return 1, nil
}

func (r *fakeKnowledgeBasePermissionRepository) ListGrantedBusinessIDs(_ context.Context, knowledgeBaseID string) ([]string, error) {
	kbID := strings.TrimSpace(knowledgeBaseID)
	if kbID == "" {
		return []string{}, nil
	}
	s, ok := r.businessGrants[kbID]
	if !ok {
		return []string{}, nil
	}
	out := make([]string, 0, len(s.active))
	for id := range s.active {
		out = append(out, id)
	}
	return out, nil
}

type fakeBusinessLinkRepository struct {
	projects     map[string][]string
	requirements map[string][]string
}

func newFakeBusinessLinkRepository() *fakeBusinessLinkRepository {
	return &fakeBusinessLinkRepository{projects: map[string][]string{}, requirements: map[string][]string{}}
}

func (r *fakeBusinessLinkRepository) ReplaceProjectBusinesses(_ context.Context, projectID string, businessIDs []string) error {
	r.projects[projectID] = append([]string(nil), businessIDs...)
	return nil
}

func (r *fakeBusinessLinkRepository) GetProjectBusinessIDs(_ context.Context, projectID string) ([]string, error) {
	return append([]string(nil), r.projects[projectID]...), nil
}

func (r *fakeBusinessLinkRepository) BatchGetProjectBusinessIDs(_ context.Context, projectIDs []string) (map[string][]string, error) {
	out := make(map[string][]string, len(projectIDs))
	for _, id := range projectIDs {
		out[id] = append([]string(nil), r.projects[id]...)
	}
	return out, nil
}

func (r *fakeBusinessLinkRepository) ReplaceRequirementBusinesses(_ context.Context, requirementID string, businessIDs []string) error {
	r.requirements[requirementID] = append([]string(nil), businessIDs...)
	return nil
}

func (r *fakeBusinessLinkRepository) GetRequirementBusinessIDs(_ context.Context, requirementID string) ([]string, error) {
	return append([]string(nil), r.requirements[requirementID]...), nil
}

func (r *fakeBusinessLinkRepository) BatchGetRequirementBusinessIDs(_ context.Context, requirementIDs []string) (map[string][]string, error) {
	out := make(map[string][]string, len(requirementIDs))
	for _, id := range requirementIDs {
		out[id] = append([]string(nil), r.requirements[id]...)
	}
	return out, nil
}

type fakeProjectKnowledgeMappingRepository struct {
	record repo.KnowledgeMappingRecord
}

func (r *fakeProjectKnowledgeMappingRepository) GetForTask(context.Context, string, []string) (repo.KnowledgeMappingRecord, error) {
	if r.record.ID == "" {
		return repo.KnowledgeMappingRecord{}, repo.ErrKnowledgeMappingNotFound
	}
	return r.record, nil
}

func (r *fakeProjectKnowledgeMappingRepository) GetProjectDefault(context.Context, string) (repo.KnowledgeMappingRecord, error) {
	if r.record.ID == "" {
		return repo.KnowledgeMappingRecord{}, repo.ErrKnowledgeMappingNotFound
	}
	return r.record, nil
}

func (r *fakeProjectKnowledgeMappingRepository) UpsertProjectDefault(_ context.Context, rec repo.KnowledgeMappingRecord) (repo.KnowledgeMappingRecord, error) {
	rec.ID = "mapping-created"
	rec.UpdatedAt = time.Now().UTC()
	r.record = rec
	return rec, nil
}

func (r *fakeProjectKnowledgeMappingRepository) ListEnabledMappings(context.Context) ([]repo.KnowledgeMappingRecord, error) {
	if r.record.ID == "" || !r.record.Enabled {
		return []repo.KnowledgeMappingRecord{}, nil
	}
	return []repo.KnowledgeMappingRecord{r.record}, nil
}

func (r *fakeProjectKnowledgeMappingRepository) UpsertStandaloneWikiVisibility(context.Context, string, []string) error {
	return nil
}

func (r *fakeProjectKnowledgeMappingRepository) DeleteStandaloneWikiVisibility(context.Context, string) error {
	return nil
}

func (r *fakeProjectKnowledgeMappingRepository) DeleteWikiMappings(_ context.Context, wikiID string) error {
	if r.record.WikiID == wikiID {
		r.record = repo.KnowledgeMappingRecord{}
	}
	return nil
}

type fakeKnowledgeBaseIdentityRepository struct {
	userEmails     map[string]string
	businessEmails map[string][]string
}

func (r *fakeKnowledgeBaseIdentityRepository) ListUserEmails(_ context.Context, userIDs []string) ([]string, error) {
	emails := make([]string, 0, len(userIDs))
	for _, userID := range userIDs {
		if email := strings.TrimSpace(r.userEmails[userID]); email != "" {
			emails = append(emails, email)
		}
	}
	return emails, nil
}

func (r *fakeKnowledgeBaseIdentityRepository) ListBusinessUserEmails(_ context.Context, businessID string) ([]string, error) {
	return append([]string{}, r.businessEmails[strings.TrimSpace(businessID)]...), nil
}

func (r *fakeKnowledgeBaseIdentityRepository) GetUserEmailsByUserID(_ context.Context, userIDs []string) (map[string]string, error) {
	out := make(map[string]string, len(userIDs))
	for _, userID := range userIDs {
		if email := strings.TrimSpace(r.userEmails[userID]); email != "" {
			out[userID] = email
		}
	}
	return out, nil
}

func containsString(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}

func containsNexusPermission(items []nexus.GrantWikiUserPermissionRequest, identity, permission string) bool {
	for _, item := range items {
		if item.Identity == identity && item.Permission == permission {
			return true
		}
	}
	return false
}

func containsKnowledgeGrant(grants []repo.GrantKnowledgeBaseWriterInput, knowledgeBaseID, businessID, userID string) bool {
	for _, grant := range grants {
		if grant.KnowledgeBaseID == knowledgeBaseID && grant.BusinessID == businessID && containsString(grant.UserIDs, userID) {
			return true
		}
	}
	return false
}

func decodeProjectBody(t *testing.T, rec *httptest.ResponseRecorder, v any) {
	t.Helper()
	if err := json.Unmarshal(rec.Body.Bytes(), v); err != nil {
		t.Fatalf("unmarshal project response: %v, body=%s", err, rec.Body.String())
	}
}
