package permission

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/agentmcp"
	"gateai_aicp/apps/backend/internal/svc"
)

func TestCollaborationAssessmentRoutesAreBuiltInSelfService(t *testing.T) {
	path := "/api/collaboration-assessment-work-items/7c210747-ae0a-482b-af65-2b948641f0d2/confirm"
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		if !isBuiltInSelfServiceAPI(path, method) {
			t.Fatalf("expected collaboration route to be self-service: %s %s", method, path)
		}
	}
}

func TestAcceptanceReportRoutesAreBuiltInSelfService(t *testing.T) {
	tests := []struct {
		path   string
		method string
	}{
		{path: "/api/acceptance-work-items/7c210747-ae0a-482b-af65-2b948641f0d2/report", method: http.MethodGet},
		{path: "/api/acceptance-work-items/7c210747-ae0a-482b-af65-2b948641f0d2/report", method: http.MethodPut},
		{path: "/api/requirements/req-1/acceptance-reports", method: http.MethodGet},
	}
	for _, test := range tests {
		if !isBuiltInSelfServiceAPI(test.path, test.method) {
			t.Fatalf("expected acceptance report route to be self-service: %s %s", test.method, test.path)
		}
	}
}

func TestCommandCenterRoutesAreBuiltInSelfService(t *testing.T) {
	tests := []struct {
		method string
		path   string
	}{
		{method: http.MethodGet, path: "/api/global-search"},
		{method: http.MethodGet, path: "/api/navigation/capabilities"},
		{method: http.MethodGet, path: "/api/navigation/favorites"},
		{method: http.MethodPut, path: "/api/navigation/favorites"},
		{method: http.MethodDelete, path: "/api/navigation/favorites/favorite-1"},
		{method: http.MethodPost, path: "/api/navigation/favorites/favorite-1/touch"},
	}
	for _, tt := range tests {
		if !isBuiltInSelfServiceAPI(tt.path, tt.method) {
			t.Fatalf("expected self-service route: %s %s", tt.method, tt.path)
		}
	}
}

type apiPermissionUserGroups struct{}

func (apiPermissionUserGroups) UserSharesAnySpace(context.Context, string, []string) (bool, error) {
	return true, nil
}

func (apiPermissionUserGroups) FindUserGroupIDs(context.Context, string) ([]string, error) {
	return []string{"user-group-1"}, nil
}

func (apiPermissionUserGroups) FindUserGroupIDsBySpace(context.Context, string, string) ([]string, error) {
	return []string{"user-group-1"}, nil
}

type apiPermissionNoUserGroups struct{}

func (apiPermissionNoUserGroups) UserSharesAnySpace(context.Context, string, []string) (bool, error) {
	return false, nil
}

func (apiPermissionNoUserGroups) FindUserGroupIDs(context.Context, string) ([]string, error) {
	return []string{}, nil
}

func (apiPermissionNoUserGroups) FindUserGroupIDsBySpace(context.Context, string, string) ([]string, error) {
	return []string{}, nil
}

func TestFeedbackCreationDoesNotRequireUserGroupPermission(t *testing.T) {
	validator := NewAPIPermissionValidator(&svc.ServiceContext{ModelStores: svc.ModelStores{
		UserGroupMembersModel: apiPermissionNoUserGroups{},
	}})
	vc := &ValidatorContext{Data: map[string]interface{}{"space_id": "space-a"}}
	request := httptest.NewRequest(http.MethodPost, "/api/feedbacks", nil)
	allowed, err := validator.Validate(context.Background(), request, "member", vc)
	if err != nil || !allowed {
		t.Fatalf("space members must reach feedback creation without a user group: allowed=%v err=%v", allowed, err)
	}
	// Unregistered deletion routes keep their API gate.
	for _, route := range []struct{ method, path string }{
		{http.MethodDelete, "/api/feedbacks/feedback-a/unknown"},
	} {
		allowed, err := validator.Validate(context.Background(), httptest.NewRequest(route.method, route.path, nil), "member", vc)
		if err != nil || allowed {
			t.Fatalf("unexpected gate change for %s %s: allowed=%v err=%v", route.method, route.path, allowed, err)
		}
	}
}

func TestFeedbackWorkflowDelegatesToExistingObjectAndNodeGuards(t *testing.T) {
	validator := NewAPIPermissionValidator(&svc.ServiceContext{ModelStores: svc.ModelStores{UserGroupMembersModel: apiPermissionNoUserGroups{}}})
	for _, route := range []struct{ method, path string }{
		{http.MethodGet, "/api/feedbacks/feedback-a"},
		{http.MethodDelete, "/api/feedbacks/feedback-a"},
		{http.MethodGet, "/api/feedbacks/feedback-a/history"},
		{http.MethodPatch, "/api/feedbacks/feedback-a"},
		{http.MethodPost, "/api/feedbacks/feedback-a/links"},
		{http.MethodPost, "/api/feedbacks/feedback-a/bugs"},
		{http.MethodPost, "/api/feedbacks/feedback-a/actions"},
		{http.MethodDelete, "/api/feedbacks/feedback-a/links/link-a"},
	} {
		allowed, err := validator.Validate(context.Background(), httptest.NewRequest(route.method, route.path, nil), "assigned-qc", &ValidatorContext{Data: map[string]interface{}{}})
		if err != nil || !allowed {
			t.Fatalf("assigned users must reach the domain guards without a permission group: %s %s allowed=%v err=%v", route.method, route.path, allowed, err)
		}
	}
	for _, route := range []struct{ method, path string }{
		{http.MethodDelete, "/api/feedbacks/feedback-a/unknown"},
		{http.MethodDelete, "/api/feedbacks/feedback-a/actions"},
		{http.MethodPost, "/api/feedbacks/feedback-a/links/link-a"},
		{http.MethodPost, "/api/feedbacks/feedback-a/actions/extra"},
	} {
		if isBuiltInSelfServiceAPI(route.path, route.method) {
			t.Fatalf("unexpected self service route: %s %s", route.method, route.path)
		}
	}
}

type apiPermissionBusinessGroups struct{}

func (apiPermissionBusinessGroups) FindPermissionGroupIDs(context.Context, []string) ([]string, error) {
	return []string{"permission-group-1"}, nil
}

func (apiPermissionBusinessGroups) FindPermissionGroupIDsByBusiness(context.Context, []string, string) ([]string, error) {
	return []string{"permission-group-1"}, nil
}

type apiPermissionGroupItems struct{}

func (apiPermissionGroupItems) FindPermissionItemIDs(context.Context, []string) ([]string, error) {
	return []string{"10000000-0000-0000-0000-000000000001"}, nil
}

type apiPermissionItems struct {
	model.PermissionItemsModel
	directAllowed bool
	mappedKeys    []string
	directCalls   int
	directPath    string
	directMethod  string
}

func (m *apiPermissionItems) HasAnyPermissionKey(_ context.Context, _ []string, keys []string) (bool, error) {
	m.mappedKeys = append([]string(nil), keys...)
	return true, nil
}

func (m *apiPermissionItems) HasPermission(_ context.Context, _ []string, path, method string) (bool, error) {
	m.directCalls++
	m.directPath = path
	m.directMethod = method
	return m.directAllowed, nil
}

func TestCompositeAgentRouteFallsBackToCurrentPlatformPermissionKey(t *testing.T) {
	items := &apiPermissionItems{}
	validator := NewAPIPermissionValidator(&svc.ServiceContext{ModelStores: svc.ModelStores{
		UserGroupMembersModel:             apiPermissionUserGroups{},
		BusinessUserGroupPermissionsModel: apiPermissionBusinessGroups{},
		PermissionGroupItemsModel:         apiPermissionGroupItems{},
		PermissionItemsModel:              items,
	}})

	allowed, err := validator.checkPermissionFromDB(
		context.Background(),
		"user-1",
		"/api/agent/requirements/requirement-1/nodes:assign",
		"POST",
		&ValidatorContext{Data: map[string]interface{}{}},
	)
	if err != nil || !allowed {
		t.Fatalf("allowed=%v err=%v", allowed, err)
	}
	if !reflect.DeepEqual(items.mappedKeys, []string{"CARD_EDIT"}) {
		t.Fatalf("mapped keys=%v", items.mappedKeys)
	}
	if items.directCalls != 1 || items.directPath != "/api/requirements/:id/cards/:cardId" || items.directMethod != "PATCH" {
		t.Fatalf("equivalent calls=%d route=%s %s", items.directCalls, items.directMethod, items.directPath)
	}
}

func TestBusinessRepositoryWritesDelegateToBusinessLayer(t *testing.T) {
	for _, test := range []struct {
		name   string
		path   string
		method string
	}{
		{name: "add", path: "/api/businesses/business-1/repositories", method: http.MethodPost},
		{name: "delete", path: "/api/businesses/business-1/repositories/repository-1", method: http.MethodDelete},
	} {
		t.Run(test.name, func(t *testing.T) {
			if !isBuiltInSelfServiceAPI(test.path, test.method) {
				t.Fatalf("%s %s should delegate authorization to business logic", test.method, test.path)
			}
		})
	}
}

func TestMulticaRoutesAreAuthenticatedSelfServiceAPIs(t *testing.T) {
	validator := NewAPIPermissionValidator(&svc.ServiceContext{})
	tests := []struct {
		method string
		path   string
	}{
		{method: http.MethodGet, path: "/api/integrations/multica/connection"},
		{method: http.MethodPut, path: "/api/integrations/multica/credential"},
		{method: http.MethodDelete, path: "/api/integrations/multica/credential"},
		{method: http.MethodGet, path: "/api/integrations/multica/workspaces"},
		{method: http.MethodGet, path: "/api/integrations/multica/workspaces/workspace-1/projects"},
		{method: http.MethodGet, path: "/api/integrations/multica/workspaces/workspace-1/agents"},
		{method: http.MethodGet, path: "/api/integrations/multica/work-items/work-item-1/binding"},
		{method: http.MethodPost, path: "/api/integrations/multica/work-items/work-item-1/issues"},
	}

	for _, test := range tests {
		t.Run(test.method+" "+test.path, func(t *testing.T) {
			if !isBuiltInSelfServiceAPI(test.path, test.method) {
				t.Fatalf("expected %s %s to be available to authenticated users", test.method, test.path)
			}
			allowed, err := validator.Validate(
				context.Background(),
				httptest.NewRequest(test.method, test.path, nil),
				"ordinary-user",
				&ValidatorContext{Data: map[string]interface{}{"is_system_admin": false, "is_space_admin": false}},
			)
			if err != nil || !allowed {
				t.Fatalf("ordinary authenticated user allowed=%v err=%v", allowed, err)
			}
		})
	}

	if isBuiltInSelfServiceAPI("/api/integrations/another-provider/credential", http.MethodPut) {
		t.Fatal("Multica self-service permission must not cover other integrations")
	}
}

func TestWorkflowWritesAreAuthenticatedSelfServiceAPIs(t *testing.T) {
	validator := NewAPIPermissionValidator(&svc.ServiceContext{ModelStores: svc.ModelStores{
		UserGroupMembersModel: apiPermissionNoUserGroups{},
	}})
	allowedRoutes := []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/api/workflows"},
		{http.MethodPut, "/api/workflows/workflow-1"},
		{http.MethodDelete, "/api/workflows/workflow-1"},
		{http.MethodPost, "/api/workflows/workflow-1/publish"},
		{http.MethodPut, "/api/user/workflow-favorites/workflow-1"},
		{http.MethodDelete, "/api/user/workflow-favorites/workflow-1"},
	}
	for _, route := range allowedRoutes {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			request := httptest.NewRequest(route.method, route.path, nil)
			vc := &ValidatorContext{Data: map[string]interface{}{"is_system_admin": false, "is_space_admin": false}}
			if validator.ShouldSkip(context.Background(), request, vc) {
				t.Fatal("ordinary user must still pass through permission validation")
			}
			allowed, err := validator.Validate(context.Background(), request, "ordinary-user", vc)
			if err != nil || !allowed {
				t.Fatalf("ordinary authenticated user allowed=%v err=%v", allowed, err)
			}
		})
	}

	for _, route := range []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/api/workflows/workflow-1"},
		{http.MethodPut, "/api/workflows/workflow-1/publish"},
		{http.MethodDelete, "/api/workflows/workflow-1/publish"},
		{http.MethodPut, "/api/workflows/workflow-1/other"},
		{http.MethodPut, "/api/user/workflow-favorites/workflow-1/other"},
	} {
		if isBuiltInSelfServiceAPI(route.path, route.method) {
			t.Errorf("unrelated route unexpectedly self-service: %s %s", route.method, route.path)
		}
	}
}

func TestOwnerCanReachConfigurableBusinessList(t *testing.T) {
	validator := NewAPIPermissionValidator(&svc.ServiceContext{})
	request := httptest.NewRequest(http.MethodGet, "/api/businesses/configurable?spaceId=space-1", nil)
	vc := &ValidatorContext{Data: map[string]interface{}{"is_owner": true}}
	if !validator.ShouldSkip(context.Background(), request, vc) {
		t.Fatal("owner should reach configurable business list; business logic applies the explicit scope")
	}
}

func TestAgentRoutePrefersEquivalentPlatformRoutePermission(t *testing.T) {
	items := &apiPermissionItems{directAllowed: true}
	validator := NewAPIPermissionValidator(&svc.ServiceContext{ModelStores: svc.ModelStores{
		UserGroupMembersModel:             apiPermissionUserGroups{},
		BusinessUserGroupPermissionsModel: apiPermissionBusinessGroups{},
		PermissionGroupItemsModel:         apiPermissionGroupItems{},
		PermissionItemsModel:              items,
	}})

	allowed, err := validator.checkPermissionFromDB(
		context.Background(),
		"user-1",
		"/api/agent/projects:search",
		"POST",
		&ValidatorContext{Data: map[string]interface{}{}},
	)
	if err != nil || !allowed {
		t.Fatalf("allowed=%v err=%v", allowed, err)
	}
	if items.directCalls != 1 || items.directPath != "/api/projects" || items.directMethod != "GET" {
		t.Fatalf("equivalent calls=%d route=%s %s", items.directCalls, items.directMethod, items.directPath)
	}
	if len(items.mappedKeys) != 0 {
		t.Fatalf("platform key fallback must not run after equivalent route grant: %v", items.mappedKeys)
	}
}

func TestOrdinaryWebRouteAuthorizationDoesNotDependOnAgentMapping(t *testing.T) {
	items := &apiPermissionItems{directAllowed: true}
	validator := NewAPIPermissionValidator(&svc.ServiceContext{ModelStores: svc.ModelStores{
		UserGroupMembersModel:             apiPermissionUserGroups{},
		BusinessUserGroupPermissionsModel: apiPermissionBusinessGroups{},
		PermissionGroupItemsModel:         apiPermissionGroupItems{},
		PermissionItemsModel:              items,
	}})

	allowed, err := validator.checkPermissionFromDB(
		context.Background(),
		"user-1",
		"/api/projects",
		"GET",
		&ValidatorContext{Data: map[string]interface{}{}},
	)
	if err != nil || !allowed {
		t.Fatalf("allowed=%v err=%v", allowed, err)
	}
	if items.directCalls != 1 || items.directPath != "/api/projects" || items.directMethod != "GET" {
		t.Fatalf("direct calls=%d route=%s %s", items.directCalls, items.directMethod, items.directPath)
	}
	if len(items.mappedKeys) != 0 {
		t.Fatalf("ordinary Web route must not use Agent mapping: %v", items.mappedKeys)
	}
}

func TestTranslationRoutesReuseRequirementPermissions(t *testing.T) {
	tests := []struct {
		method         string
		path           string
		expectedMethod string
	}{
		{method: http.MethodGet, path: "/api/requirements/req-1/translation-orders", expectedMethod: http.MethodGet},
		{method: http.MethodPut, path: "/api/requirements/req-1/translation-orders/order-1", expectedMethod: http.MethodPatch},
		{method: http.MethodPut, path: "/api/requirements/req-1/translation-orders/689da2445781c697b6b2ed0c&", expectedMethod: http.MethodPatch},
		{method: http.MethodDelete, path: "/api/requirements/req-1/translation-orders/order-1", expectedMethod: http.MethodPatch},
		{method: http.MethodPut, path: "/api/requirements/req-1/tags", expectedMethod: http.MethodPatch},
	}

	for _, tt := range tests {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			items := &apiPermissionItems{directAllowed: true}
			validator := NewAPIPermissionValidator(&svc.ServiceContext{ModelStores: svc.ModelStores{
				UserGroupMembersModel:             apiPermissionUserGroups{},
				BusinessUserGroupPermissionsModel: apiPermissionBusinessGroups{},
				PermissionGroupItemsModel:         apiPermissionGroupItems{},
				PermissionItemsModel:              items,
			}})

			allowed, err := validator.checkPermissionFromDB(
				context.Background(), "user-1", tt.path, tt.method,
				&ValidatorContext{Data: map[string]interface{}{}},
			)
			if err != nil || !allowed {
				t.Fatalf("allowed=%v err=%v", allowed, err)
			}
			if items.directCalls != 1 || items.directPath != "/api/requirements/:id" || items.directMethod != tt.expectedMethod {
				t.Fatalf("direct calls=%d route=%s %s", items.directCalls, items.directMethod, items.directPath)
			}
		})
	}
}

func TestBugTagRouteReusesBugEditPermission(t *testing.T) {
	items := &apiPermissionItems{directAllowed: true}
	validator := NewAPIPermissionValidator(&svc.ServiceContext{ModelStores: svc.ModelStores{
		UserGroupMembersModel:             apiPermissionUserGroups{},
		BusinessUserGroupPermissionsModel: apiPermissionBusinessGroups{},
		PermissionGroupItemsModel:         apiPermissionGroupItems{},
		PermissionItemsModel:              items,
	}})

	allowed, err := validator.checkPermissionFromDB(
		context.Background(), "user-1", "/api/bugs/bug-1/tags", http.MethodPut,
		&ValidatorContext{Data: map[string]interface{}{}},
	)
	if err != nil || !allowed {
		t.Fatalf("allowed=%v err=%v", allowed, err)
	}
	if items.directCalls != 1 || items.directPath != "/api/bugs/:id" || items.directMethod != http.MethodPatch {
		t.Fatalf("direct calls=%d route=%s %s", items.directCalls, items.directMethod, items.directPath)
	}
}

func TestBugDocumentRouteReusesBugEditPermission(t *testing.T) {
	items := &apiPermissionItems{directAllowed: true}
	validator := NewAPIPermissionValidator(&svc.ServiceContext{ModelStores: svc.ModelStores{
		UserGroupMembersModel:             apiPermissionUserGroups{},
		BusinessUserGroupPermissionsModel: apiPermissionBusinessGroups{},
		PermissionGroupItemsModel:         apiPermissionGroupItems{},
		PermissionItemsModel:              items,
	}})

	allowed, err := validator.checkPermissionFromDB(
		context.Background(), "user-1", "/api/bugs/bug-1/documents/links", http.MethodPost,
		&ValidatorContext{Data: map[string]interface{}{}},
	)
	if err != nil || !allowed {
		t.Fatalf("allowed=%v err=%v", allowed, err)
	}
	if items.directCalls != 1 || items.directPath != "/api/bugs/:id" || items.directMethod != http.MethodPatch {
		t.Fatalf("direct calls=%d route=%s %s", items.directCalls, items.directMethod, items.directPath)
	}
}

func TestUnmappedAgentRouteCannotUseIndependentPermissionItem(t *testing.T) {
	items := &apiPermissionItems{directAllowed: true}
	validator := NewAPIPermissionValidator(&svc.ServiceContext{ModelStores: svc.ModelStores{
		UserGroupMembersModel:             apiPermissionUserGroups{},
		BusinessUserGroupPermissionsModel: apiPermissionBusinessGroups{},
		PermissionGroupItemsModel:         apiPermissionGroupItems{},
		PermissionItemsModel:              items,
	}})

	allowed, err := validator.checkPermissionFromDB(
		context.Background(),
		"user-1",
		"/api/agent/future-capability",
		"POST",
		&ValidatorContext{Data: map[string]interface{}{}},
	)
	if err != nil || allowed {
		t.Fatalf("allowed=%v err=%v", allowed, err)
	}
	if items.directCalls != 0 || len(items.mappedKeys) != 0 {
		t.Fatalf("unmapped Agent route reached permission items: direct=%d keys=%v", items.directCalls, items.mappedKeys)
	}
}

func TestAgentReadAdaptersReuseEquivalentPlatformWhitelist(t *testing.T) {
	validator := NewAPIPermissionValidator(&svc.ServiceContext{Config: config.Config{Auth: config.AuthConfig{
		PermissionWhiteList: []config.AuthAPI{
			{Path: "/api/query", Method: "POST"},
			{Path: "/*", Method: "GET"},
		},
	}}})
	for _, path := range []string{
		"/api/agent/entities:resolve",
		"/api/agent/users:search",
		"/api/agent/audit-logs:search",
		"/api/agent/enums:search",
		"/api/agent/bugs:search",
	} {
		allowed, err := validator.checkNormalAPIPermission(
			context.Background(),
			"user-without-permission-group",
			path,
			"POST",
			&ValidatorContext{Data: map[string]interface{}{}},
		)
		if err != nil || !allowed {
			t.Fatalf("path=%s allowed=%v err=%v", path, allowed, err)
		}
	}
}

func TestAgentRequirementAndSpaceListsReuseEquivalentPlatformWhitelist(t *testing.T) {
	validator := NewAPIPermissionValidator(&svc.ServiceContext{
		Config: config.Config{Auth: config.AuthConfig{
			PermissionWhiteList: []config.AuthAPI{
				{Path: "/api/requirements", Method: "GET"},
				{Path: "/api/spaces", Method: "GET"},
			},
		}},
		ModelStores: svc.ModelStores{
			UserGroupMembersModel: apiPermissionNoUserGroups{},
		},
	})
	for _, path := range []string{
		"/api/agent/requirements:search",
		"/api/agent/spaces:search",
	} {
		allowed, err := validator.checkNormalAPIPermission(
			context.Background(),
			"user-without-permission-group",
			path,
			"POST",
			&ValidatorContext{Data: map[string]interface{}{}},
		)
		if err != nil || !allowed {
			t.Fatalf("path=%s allowed=%v err=%v", path, allowed, err)
		}
	}
}

func TestEveryAgentRouteReusesEquivalentPlatformWhitelist(t *testing.T) {
	enforced := (&config.Config{}).EnforcedPermissionPrefixes()
	for _, mapping := range agentmcp.RoutePermissionMappings() {
		// 用例域（§4.0-1 强制权限前缀）刻意不吃白名单：授权面是平台能力键
		// （PlatformKeys→HasAnyPermissionKey），白名单复用断言对其不适用。
		skipByPrefix := false
		for _, prefix := range enforced {
			if strings.HasPrefix(mapping.PlatformPath, prefix) || strings.HasPrefix(mapping.Path, prefix) {
				skipByPrefix = true
				break
			}
		}
		if skipByPrefix {
			continue
		}
		validator := NewAPIPermissionValidator(&svc.ServiceContext{
			Config: config.Config{Auth: config.AuthConfig{
				PermissionWhiteList: []config.AuthAPI{
					{Path: mapping.PlatformPath, Method: mapping.PlatformMethod},
				},
			}},
			ModelStores: svc.ModelStores{
				UserGroupMembersModel: apiPermissionNoUserGroups{},
			},
		})
		agentPath := strings.ReplaceAll(mapping.Path, "*", "resource-id")
		allowed, err := validator.checkNormalAPIPermission(
			context.Background(),
			"user-without-permission-group",
			agentPath,
			mapping.Method,
			&ValidatorContext{Data: map[string]interface{}{}},
		)
		if err != nil || !allowed {
			t.Errorf("%s path=%s allowed=%v err=%v", mapping.AgentKey, agentPath, allowed, err)
		}
	}
}

func TestMappedAgentRouteIgnoresAgentOnlyWhitelist(t *testing.T) {
	validator := NewAPIPermissionValidator(&svc.ServiceContext{
		Config: config.Config{Auth: config.AuthConfig{
			PermissionWhiteList: []config.AuthAPI{
				{Path: "/api/agent/projects:search", Method: "POST"},
			},
		}},
		ModelStores: svc.ModelStores{
			UserGroupMembersModel: apiPermissionNoUserGroups{},
		},
	})
	allowed, err := validator.checkNormalAPIPermission(
		context.Background(),
		"user-without-permission-group",
		"/api/agent/projects:search",
		"POST",
		&ValidatorContext{Data: map[string]interface{}{}},
	)
	if err != nil || allowed {
		t.Fatalf("Agent-only whitelist must not bypass Web permission: allowed=%v err=%v", allowed, err)
	}
}

func TestMappedAgentRouteDoesNotInheritWrongWebMethodWhitelist(t *testing.T) {
	validator := NewAPIPermissionValidator(&svc.ServiceContext{
		Config: config.Config{Auth: config.AuthConfig{
			PermissionWhiteList: []config.AuthAPI{
				{Path: "/api/projects", Method: "POST"},
			},
		}},
		ModelStores: svc.ModelStores{
			UserGroupMembersModel: apiPermissionNoUserGroups{},
		},
	})
	allowed, err := validator.checkNormalAPIPermission(
		context.Background(),
		"user-without-permission-group",
		"/api/agent/projects:search",
		"POST",
		&ValidatorContext{Data: map[string]interface{}{}},
	)
	if err != nil || allowed {
		t.Fatalf("wrong Web method must not authorize Agent route: allowed=%v err=%v", allowed, err)
	}
}

func TestMappedAgentWritesReuseWebWildcardWhitelist(t *testing.T) {
	validator := NewAPIPermissionValidator(&svc.ServiceContext{
		Config: config.Config{Auth: config.AuthConfig{
			PermissionWhiteList: []config.AuthAPI{
				{Path: "/api/projects/*", Method: "*"},
				{Path: "/api/requirements/*", Method: "*"},
				{Path: "/api/work-items/*", Method: "*"},
			},
		}},
		ModelStores: svc.ModelStores{
			UserGroupMembersModel: apiPermissionNoUserGroups{},
		},
	})
	tests := []struct {
		method string
		path   string
	}{
		{"PATCH", "/api/agent/projects/project-1"},
		{"POST", "/api/agent/requirements/requirement-1/nodes/node-1:complete"},
		{"PATCH", "/api/agent/work-items/work-item-1"},
	}
	for _, test := range tests {
		allowed, err := validator.checkNormalAPIPermission(
			context.Background(),
			"user-without-permission-group",
			test.path,
			test.method,
			&ValidatorContext{Data: map[string]interface{}{}},
		)
		if err != nil || !allowed {
			t.Errorf("%s %s allowed=%v err=%v", test.method, test.path, allowed, err)
		}
	}
}

func TestEveryAgentRouteInheritsEquivalentPlatformAdminOnlyBoundary(t *testing.T) {
	for _, mapping := range agentmcp.RoutePermissionMappings() {
		validator := NewAPIPermissionValidator(&svc.ServiceContext{
			Config: config.Config{Auth: config.AuthConfig{
				PermissionOnlySystemAdmin: []config.AuthAPI{
					{Path: mapping.PlatformPath, Method: mapping.PlatformMethod},
				},
			}},
		})
		agentPath := strings.ReplaceAll(mapping.Path, "*", "resource-id")
		if !validator.isOnlySystemAdminAllowIncludingEquivalent(agentPath, mapping.Method) {
			t.Errorf("%s path=%s did not inherit %s %s",
				mapping.AgentKey, agentPath, mapping.PlatformMethod, mapping.PlatformPath)
		}
	}
}

func TestEquivalentAdminOnlyRuleWinsOverEquivalentWhitelist(t *testing.T) {
	validator := NewAPIPermissionValidator(&svc.ServiceContext{
		Config: config.Config{Auth: config.AuthConfig{
			PermissionWhiteList: []config.AuthAPI{
				{Path: "/api/projects", Method: "GET"},
			},
			PermissionOnlySystemAdmin: []config.AuthAPI{
				{Path: "/api/projects", Method: "GET"},
			},
		}},
	})
	request, err := http.NewRequest(http.MethodPost, "/api/agent/projects:search", nil)
	if err != nil {
		t.Fatal(err)
	}
	allowed, err := validator.Validate(
		context.Background(),
		request,
		"user-1",
		&ValidatorContext{Data: map[string]interface{}{}},
	)
	if err != nil || allowed {
		t.Fatalf("administrator-only boundary must win: allowed=%v err=%v", allowed, err)
	}
}

func TestMappedAgentRouteIgnoresAgentOnlyAdminRule(t *testing.T) {
	validator := NewAPIPermissionValidator(&svc.ServiceContext{
		Config: config.Config{Auth: config.AuthConfig{
			PermissionOnlySystemAdmin: []config.AuthAPI{
				{Path: "/api/agent/projects:search", Method: "POST"},
			},
		}},
	})
	if validator.isOnlySystemAdminAllowIncludingEquivalent("/api/agent/projects:search", "POST") {
		t.Fatal("Agent-only administrator rule must not make the mapped route stricter than Web")
	}
}

func TestAgentWorkItemDeleteReusesOrdinaryPlatformWhitelist(t *testing.T) {
	validator := NewAPIPermissionValidator(&svc.ServiceContext{Config: config.Config{Auth: config.AuthConfig{
		PermissionWhiteList: []config.AuthAPI{
			{Path: "/api/work-items/*", Method: "*"},
		},
	}}})
	allowed, err := validator.checkNormalAPIPermission(
		context.Background(),
		"user-without-permission-group",
		"/api/agent/work-items/work-1",
		"DELETE",
		&ValidatorContext{Data: map[string]interface{}{}},
	)
	if err != nil || !allowed {
		t.Fatalf("allowed=%v err=%v", allowed, err)
	}
}

// TestAgentCommentSaveReusesOrdinaryPlatformWhitelist 验证 Agent 评论创建（多实体泛化后）沿用普通评论接口授权。
func TestAgentCommentSaveReusesOrdinaryPlatformWhitelist(t *testing.T) {
	validator := NewAPIPermissionValidator(&svc.ServiceContext{Config: config.Config{Auth: config.AuthConfig{
		PermissionWhiteList: []config.AuthAPI{
			{Path: "/api/comments", Method: "POST"},
		},
	}}})
	allowed, err := validator.checkNormalAPIPermission(
		context.Background(),
		"user-without-permission-group",
		"/api/agent/comments",
		"POST",
		&ValidatorContext{Data: map[string]interface{}{}},
	)
	if err != nil || !allowed {
		t.Fatalf("allowed=%v err=%v", allowed, err)
	}
}

// TestAgentCommentListReusesOrdinaryPlatformWhitelist 验证 Agent 评论查询沿用普通评论查询接口授权。
func TestAgentCommentListReusesOrdinaryPlatformWhitelist(t *testing.T) {
	validator := NewAPIPermissionValidator(&svc.ServiceContext{Config: config.Config{Auth: config.AuthConfig{
		PermissionWhiteList: []config.AuthAPI{
			{Path: "/api/comments", Method: "GET"},
		},
	}}})
	allowed, err := validator.checkNormalAPIPermission(
		context.Background(),
		"user-without-permission-group",
		"/api/agent/comments:search",
		"POST",
		&ValidatorContext{Data: map[string]interface{}{}},
	)
	if err != nil || !allowed {
		t.Fatalf("allowed=%v err=%v", allowed, err)
	}
}

func TestActivityCommentAndReplyWritesReuseTimelineWhitelistBoundary(t *testing.T) {
	validator := NewAPIPermissionValidator(&svc.ServiceContext{
		Config: config.Config{Auth: config.AuthConfig{
			PermissionWhiteList: []config.AuthAPI{
				{Path: "/*", Method: "GET"},
				{Path: "/api/activity/comments", Method: "POST"},
				{Path: "/api/activity/comments/*", Method: "PATCH"},
				{Path: "/api/activity/comments/*", Method: "DELETE"},
				{Path: "/api/activity/items/*/*/replies", Method: "POST"},
				{Path: "/api/activity/replies/*", Method: "PATCH"},
				{Path: "/api/activity/replies/*", Method: "DELETE"},
				{Path: "/api/activity/topics", Method: "POST"},
				{Path: "/api/activity/topics/*", Method: "PATCH"},
				{Path: "/api/activity/topics/*", Method: "DELETE"},
				{Path: "/api/activity/attachments:pre-upload", Method: "POST"},
			},
		}},
		ModelStores: svc.ModelStores{UserGroupMembersModel: apiPermissionNoUserGroups{}},
	})

	tests := []struct {
		method string
		path   string
	}{
		{"GET", "/api/activity/timeline"},
		{"POST", "/api/activity/comments"},
		{"PATCH", "/api/activity/comments/1cd06bdc-9a0c-443b-88a6-0f8c212621ad"},
		{"DELETE", "/api/activity/comments/1cd06bdc-9a0c-443b-88a6-0f8c212621ad"},
		{"POST", "/api/activity/items/comment/739f0da9-88b6-4f54-aec1-ea068b20ee16/replies"},
		{"PATCH", "/api/activity/replies/6012506c-d1d8-4513-9ebf-fc52181559f9"},
		{"DELETE", "/api/activity/replies/b7ad9943-5bb2-4ac9-8ace-6c36c5f58feb"},
		{"POST", "/api/activity/topics"},
		{"PATCH", "/api/activity/topics/248441c3-375a-446b-a6c4-c11b356ab6db"},
		{"DELETE", "/api/activity/topics/248441c3-375a-446b-a6c4-c11b356ab6db"},
		{"POST", "/api/activity/attachments:pre-upload"},
	}
	for _, test := range tests {
		allowed, err := validator.checkNormalAPIPermission(
			context.Background(),
			"user-without-permission-group",
			test.path,
			test.method,
			&ValidatorContext{Data: map[string]interface{}{}},
		)
		if err != nil || !allowed {
			t.Fatalf("%s %s allowed=%v err=%v", test.method, test.path, allowed, err)
		}
	}
}

func TestAgentReadAdapterDoesNotBypassMissingPlatformPermission(t *testing.T) {
	items := &apiPermissionItems{}
	validator := NewAPIPermissionValidator(&svc.ServiceContext{ModelStores: svc.ModelStores{
		UserGroupMembersModel:             apiPermissionUserGroups{},
		BusinessUserGroupPermissionsModel: apiPermissionBusinessGroups{},
		PermissionGroupItemsModel:         apiPermissionGroupItems{},
		PermissionItemsModel:              items,
	}})

	allowed, err := validator.checkNormalAPIPermission(
		context.Background(), "user-1", "/api/agent/bugs:search", "POST",
		&ValidatorContext{Data: map[string]interface{}{}},
	)
	if err != nil || allowed {
		t.Fatalf("allowed=%v err=%v", allowed, err)
	}
	if items.directCalls != 1 || items.directPath != "/api/bugs" || items.directMethod != "GET" {
		t.Fatalf("equivalent route calls=%d path=%s method=%s", items.directCalls, items.directPath, items.directMethod)
	}
}

func TestAgentReadAdapterInheritsEquivalentPlatformAdminOnlyRule(t *testing.T) {
	validator := NewAPIPermissionValidator(&svc.ServiceContext{Config: config.Config{Auth: config.AuthConfig{
		PermissionOnlySystemAdmin: []config.AuthAPI{{Path: "/api/bugs", Method: "GET"}},
	}}})
	request, err := http.NewRequest(http.MethodPost, "/api/agent/bugs:search", nil)
	if err != nil {
		t.Fatal(err)
	}
	validatorContext := &ValidatorContext{Data: map[string]interface{}{}}
	if validator.ShouldSkip(context.Background(), request, &ValidatorContext{Data: map[string]interface{}{"is_space_admin": true}}) {
		t.Fatal("space admin must not skip an administrator-only equivalent route")
	}
	allowed, err := validator.Validate(context.Background(), request, "user-1", validatorContext)
	if err != nil || allowed {
		t.Fatalf("allowed=%v err=%v", allowed, err)
	}
}

func TestSpaceAdminCanReadAndWriteScopedOwnerRole(t *testing.T) {
	validator := NewAPIPermissionValidator(&svc.ServiceContext{})
	vc := &ValidatorContext{Data: map[string]interface{}{"is_space_admin": true}}

	getRequest := httptest.NewRequest(http.MethodGet, "/api/user-role-scopes", nil)
	if !validator.ShouldSkip(context.Background(), getRequest, vc) {
		t.Fatal("space admin should be allowed to read scoped role management")
	}

	putRequest := httptest.NewRequest(http.MethodPut, "/api/user-role-scopes:batch", nil)
	if !validator.ShouldSkip(context.Background(), putRequest, vc) {
		t.Fatal("space admin should reach scoped owner role writes")
	}
}

func TestAgentProjectListAuthorizationUsesPlatformProjectListPermission(t *testing.T) {
	items := &apiPermissionItems{directAllowed: true}
	validator := NewAPIPermissionValidator(&svc.ServiceContext{ModelStores: svc.ModelStores{
		UserGroupMembersModel:             apiPermissionUserGroups{},
		BusinessUserGroupPermissionsModel: apiPermissionBusinessGroups{},
		PermissionGroupItemsModel:         apiPermissionGroupItems{},
		PermissionItemsModel:              items,
	}})

	allowed, err := validator.checkPermissionFromDB(
		context.Background(),
		"user-1",
		"/api/agent/projects:search",
		"POST",
		&ValidatorContext{Data: map[string]interface{}{}},
	)
	if err != nil || !allowed {
		t.Fatalf("allowed=%v err=%v", allowed, err)
	}
	if len(items.mappedKeys) != 0 {
		t.Fatalf("project list must not add a permission-key fallback: %v", items.mappedKeys)
	}
	if items.directCalls != 1 || items.directPath != "/api/projects" || items.directMethod != "GET" {
		t.Fatalf("equivalent calls=%d route=%s %s", items.directCalls, items.directMethod, items.directPath)
	}
}

func TestAgentReferenceListsUseExistingPlatformListPermissions(t *testing.T) {
	tests := []struct {
		path           string
		platformPath   string
		platformMethod string
	}{
		{"/api/agent/templates:search", "/api/requirement-templates", "GET"},
		{"/api/agent/spaces:search", "/api/spaces", "GET"},
		{"/api/agent/businesses:search", "/api/businesses", "GET"},
	}
	for _, test := range tests {
		t.Run(test.platformPath, func(t *testing.T) {
			items := &apiPermissionItems{directAllowed: true}
			validator := NewAPIPermissionValidator(&svc.ServiceContext{ModelStores: svc.ModelStores{
				UserGroupMembersModel:             apiPermissionUserGroups{},
				BusinessUserGroupPermissionsModel: apiPermissionBusinessGroups{},
				PermissionGroupItemsModel:         apiPermissionGroupItems{},
				PermissionItemsModel:              items,
			}})
			allowed, err := validator.checkPermissionFromDB(
				context.Background(), "user-1", test.path, "POST", &ValidatorContext{Data: map[string]interface{}{}},
			)
			if err != nil || !allowed {
				t.Fatalf("allowed=%v err=%v", allowed, err)
			}
			if len(items.mappedKeys) != 0 || items.directCalls != 1 ||
				items.directPath != test.platformPath || items.directMethod != test.platformMethod {
				t.Fatalf("mapped keys=%v direct=%d route=%s %s", items.mappedKeys, items.directCalls, items.directMethod, items.directPath)
			}
		})
	}
}

func TestIsBuiltInSelfServiceAPIAllowsSkillFavoriteMutations(t *testing.T) {
	path := "/api/user/skill-favorites/d85ef086-da5e-5192-b0d3-11b156f2cc68"

	for _, method := range []string{http.MethodPut, http.MethodDelete} {
		t.Run(method, func(t *testing.T) {
			if !isBuiltInSelfServiceAPI(path, method) {
				t.Fatalf("expected %s %s to be a built-in self-service API", method, path)
			}
		})
	}
}

func TestIsBuiltInSelfServiceAPIAllowsAgentFavoriteMutations(t *testing.T) {
	path := "/api/user/agent-favorites/d85ef086-da5e-5192-b0d3-11b156f2cc68"
	for _, method := range []string{http.MethodPut, http.MethodDelete} {
		if !isBuiltInSelfServiceAPI(path, method) {
			t.Fatalf("expected %s %s to be a built-in self-service API", method, path)
		}
	}
}

func TestIsBuiltInSelfServiceAPIRejectsUnsupportedSkillFavoriteMethods(t *testing.T) {
	path := "/api/user/skill-favorites/d85ef086-da5e-5192-b0d3-11b156f2cc68"

	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodPatch} {
		t.Run(method, func(t *testing.T) {
			if isBuiltInSelfServiceAPI(path, method) {
				t.Fatalf("expected %s %s not to be a built-in self-service API", method, path)
			}
		})
	}
}

func TestAcceptanceSnapshotRoutesDelegateOnlyReadAuthorization(t *testing.T) {
	for _, path := range []string{"/api/requirements/r/acceptance-review-context", "/api/requirements/r/acceptance-snapshots", "/api/requirements/r/acceptance-snapshots/s", "/api/requirements/r/acceptance-snapshots/s/attachments/a/content"} {
		if !isBuiltInSelfServiceAPI(path, http.MethodGet) {
			t.Fatalf("snapshot read not delegated %s", path)
		}
		validator := &ResourceAccessValidator{}
		request := httptest.NewRequest(http.MethodGet, path, nil)
		if !validator.ShouldSkip(context.Background(), request, &ValidatorContext{Data: map[string]interface{}{"authorized_space_ids": []string{}}}) {
			t.Fatalf("snapshot assignment blocked by ordinary space scope %s", path)
		}
		if isAcceptanceSnapshotReadAPI(path, http.MethodPost) {
			t.Fatal("snapshot write delegated")
		}
	}
	for _, path := range []string{"/api/requirements/r", "/api/requirements/r/acceptance-snapshots/s/unknown", "/api/requirements/r/acceptance-snapshots/s/attachments/a/other"} {
		if isAcceptanceSnapshotReadAPI(path, http.MethodGet) {
			t.Fatalf("broadened requirement authorization %s", path)
		}
	}
}

func TestAcceptanceManagementRoutesDelegateOnlyExactOperations(t *testing.T) {
	for _, tt := range []struct{ method, path string }{{"GET", "/api/product-acceptance-review/reviewers"}, {"GET", "/api/product-acceptance-review/capabilities"}, {"GET", "/api/product-acceptance-review/diagnostics"}, {"GET", "/api/product-acceptance-review/runs/recoverable"}, {"POST", "/api/product-acceptance-review/runs/resume"}, {"POST", "/api/product-acceptance-review/manual"}, {"PUT", "/api/product-acceptance-review/selections/s/assignee"}} {
		if !isBuiltInSelfServiceAPI(tt.path, tt.method) {
			t.Fatalf("management route not delegated: %+v", tt)
		}
		if !(&ResourceAccessValidator{}).ShouldSkip(context.Background(), httptest.NewRequest(tt.method, tt.path, nil), &ValidatorContext{Data: map[string]interface{}{}}) {
			t.Fatal("ordinary space scope overrides domain permission")
		}
	}
	for _, tt := range []struct{ method, path string }{{"DELETE", "/api/product-acceptance-review/manual"}, {"GET", "/api/product-acceptance-review/selections/s/assignee"}, {"PUT", "/api/product-acceptance-review/selections/s/assignee/other"}, {"POST", "/api/product-acceptance-review/diagnostics"}, {"GET", "/api/product-acceptance-review/runs"}, {"GET", "/api/product-acceptance-review/runs/resume"}, {"POST", "/api/product-acceptance-review/runs/recoverable"}} {
		if isAcceptanceManagementAPI(tt.path, tt.method) {
			t.Fatalf("unregistered operation delegated: %+v", tt)
		}
	}
}

func TestAcceptanceAgentMissionUsesWebPermission(t *testing.T) {
	for _, grant := range []bool{false, true} {
		items := &apiPermissionItems{directAllowed: grant}
		v := NewAPIPermissionValidator(&svc.ServiceContext{ModelStores: svc.ModelStores{UserGroupMembersModel: apiPermissionUserGroups{}, BusinessUserGroupPermissionsModel: apiPermissionBusinessGroups{}, PermissionGroupItemsModel: apiPermissionGroupItems{}, PermissionItemsModel: items}})
		allowed, err := v.checkPermissionFromDB(context.Background(), "reader", "/api/agent/missions/11111111-1111-4111-8111-111111111111", "GET", &ValidatorContext{Data: map[string]interface{}{}})
		if err != nil || allowed != grant || items.directPath != "/api/missions/:id" || items.directMethod != "GET" || len(items.mappedKeys) != 0 {
			t.Fatalf("allowed=%v err=%v boundary=%s %s", allowed, err, items.directMethod, items.directPath)
		}
	}
}
