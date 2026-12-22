package logic

import (
	"context"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

func TestListBusinessesTreeStaysInsideAuthorizedSpaces(t *testing.T) {
	spaces := &agentResolveSpaceRepo{rows: []repo.SpaceRecord{
		{ID: "space-1", Name: "当前空间", Status: "ACTIVE"},
		{ID: "space-default", Name: "试用空间", Status: "ACTIVE", IsDefault: true},
		{ID: "space-hidden", Name: "其他空间", Status: "ACTIVE"},
	}}
	businesses := &agentResolveBusinessRepo{rowsBySpace: map[string][]repo.BusinessRecord{
		"space-1":       {{ID: "biz-1", SpaceID: "space-1", Name: "当前业务线", Status: "ACTIVE"}},
		"space-default": {{ID: "biz-default", SpaceID: "space-default", Name: "试用业务线", Status: "ACTIVE"}},
		"space-hidden":  {{ID: "biz-hidden", SpaceID: "space-hidden", Name: "隐藏业务线", Status: "ACTIVE"}},
	}}
	ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{
		"authorized_space_ids": []string{"space-1", "space-default"},
	})
	logicSvc := NewLifecycleAPILogic(ctx, &svc.ServiceContext{SpaceRepo: spaces, BusinessRepo: businesses, BusinessModuleRepo: &emptyBusinessModuleRepo{}})

	resp, err := logicSvc.ListBusinessesTree(&types.LifecycleBusinessesTreeQuery{SpaceID: "space-1"})
	if err != nil {
		t.Fatal(err)
	}
	if ids := businessTreeSpaceIDs(resp); len(ids) != 1 || ids[0] != "space-1" {
		t.Fatalf("non-default entry tree = %v, want [space-1]", ids)
	}

	resp, err = logicSvc.ListBusinessesTree(&types.LifecycleBusinessesTreeQuery{SpaceID: "space-default"})
	if err != nil {
		t.Fatal(err)
	}
	ids := businessTreeSpaceIDs(resp)
	if len(ids) != 2 || ids[0] != "space-default" || !containsBusinessTreeSpace(ids, "space-1") || containsBusinessTreeSpace(ids, "space-hidden") {
		t.Fatalf("default entry tree = %v, want authorized spaces only", ids)
	}
}

func TestListBusinessesTreeSystemAdminKeepsExistingSpaceRule(t *testing.T) {
	spaces := &agentResolveSpaceRepo{rows: []repo.SpaceRecord{
		{ID: "space-1", Name: "当前空间", Status: "ACTIVE"},
		{ID: "space-default", Name: "试用空间", Status: "ACTIVE", IsDefault: true},
		{ID: "space-hidden", Name: "其他空间", Status: "ACTIVE"},
	}}
	businesses := &agentResolveBusinessRepo{rowsBySpace: map[string][]repo.BusinessRecord{
		"space-1":       {{ID: "biz-1", SpaceID: "space-1", Name: "当前业务线", Status: "ACTIVE"}},
		"space-default": {{ID: "biz-default", SpaceID: "space-default", Name: "试用业务线", Status: "ACTIVE"}},
		"space-hidden":  {{ID: "biz-hidden", SpaceID: "space-hidden", Name: "隐藏业务线", Status: "ACTIVE"}},
	}}
	ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{
		"is_system_admin":      true,
		"authorized_space_ids": []string{"space-1"},
	})
	logicSvc := NewLifecycleAPILogic(ctx, &svc.ServiceContext{SpaceRepo: spaces, BusinessRepo: businesses, BusinessModuleRepo: &emptyBusinessModuleRepo{}})

	resp, err := logicSvc.ListBusinessesTree(&types.LifecycleBusinessesTreeQuery{SpaceID: "space-1"})
	if err != nil {
		t.Fatal(err)
	}
	ids := businessTreeSpaceIDs(resp)
	if !containsBusinessTreeSpace(ids, "space-hidden") || containsBusinessTreeSpace(ids, "space-default") {
		t.Fatalf("system admin tree = %v, want non-default spaces including space-hidden", ids)
	}
}

func TestRestrictProjectListToAuthorizedSpaces(t *testing.T) {
	resp := &types.LifecycleProjectsResponse{List: []types.LifecycleProject{
		{ID: "project-1", SpaceID: "space-1"},
		{ID: "project-2", SpaceID: "space-2"},
	}}
	ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{
		"authorized_space_ids": []string{"space-1"},
	})
	RestrictProjectListToAuthorizedSpaces(ctx, resp)
	if len(resp.List) != 1 || resp.List[0].ID != "project-1" {
		t.Fatalf("scoped list = %+v, want project-1", resp.List)
	}

	untouched := &types.LifecycleProjectsResponse{List: []types.LifecycleProject{
		{ID: "project-1", SpaceID: "space-1"},
		{ID: "project-2", SpaceID: "space-2"},
	}}
	RestrictProjectListToAuthorizedSpaces(context.Background(), untouched)
	if len(untouched.List) != 2 {
		t.Fatalf("unscoped list = %+v, want both projects", untouched.List)
	}

	adminCtx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{
		"is_system_admin":      true,
		"authorized_space_ids": []string{"space-1"},
	})
	adminResp := &types.LifecycleProjectsResponse{List: []types.LifecycleProject{
		{ID: "project-1", SpaceID: "space-1"},
		{ID: "project-2", SpaceID: "space-2"},
	}}
	RestrictProjectListToAuthorizedSpaces(adminCtx, adminResp)
	if len(adminResp.List) != 2 {
		t.Fatalf("system admin list = %+v, want both projects", adminResp.List)
	}
}

func businessTreeSpaceIDs(resp *types.LifecycleBusinessesTreeResponse) []string {
	if resp == nil {
		return nil
	}
	ids := make([]string, 0, len(resp.List))
	for _, item := range resp.List {
		ids = append(ids, item.ID)
	}
	return ids
}

func containsBusinessTreeSpace(ids []string, target string) bool {
	for _, id := range ids {
		if id == target {
			return true
		}
	}
	return false
}
