package permission

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/agentmcp"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
)

// 强制权限前缀（§4.0-1）：命中者不吃 `/* GET` 全量白名单，也不吃精确白名单项。
func TestCaseEnforcedPrefixBeatsWildcardWhitelist(t *testing.T) {
	cfg := config.Config{}
	cfg.Auth.PermissionWhiteList = []config.AuthAPI{
		{Path: "/*", Method: "GET"},
		{Path: "/api/case-sets", Method: "GET"},
	}
	validator := NewAPIPermissionValidator(&svc.ServiceContext{Config: cfg})

	cases := []struct {
		method, path string
		want         bool
	}{
		{http.MethodGet, "/api/case-sets", false},
		{http.MethodGet, "/api/case-modules", false},
		{http.MethodGet, "/api/cases/abc", false},
		{http.MethodGet, "/api/agent/case-field-rules", false},
		{http.MethodGet, "/api/requirements", true}, // 其余路由仍吃 `/* GET`
	}
	for _, tc := range cases {
		if got := validator.isInPermissionWhitelist(tc.path, tc.method); got != tc.want {
			t.Fatalf("whitelist(%s %s) = %v, want %v", tc.method, tc.path, got, tc.want)
		}
	}
}

// 六类路由能力键映射（§4.0-3/§4.1）：只命中其一必须拒绝由 HasAnyPermissionKey 的任一语义保证，
// 这里校验映射表本身。
func TestCaseRequiredPermissionKeys(t *testing.T) {
	cases := []struct {
		method, path string
		want         []string
	}{
		{http.MethodGet, "/api/case-sets", []string{"CASE_VIEW"}},
		{http.MethodGet, "/api/case-sets/id1/graph", []string{"CASE_VIEW"}},
		{http.MethodGet, "/api/case-recycle", []string{"CASE_VIEW"}},
		{http.MethodPost, "/api/case-sets", []string{"CASE_EDIT"}},
		{http.MethodPost, "/api/case-sets/id1/draft/commit", []string{"CASE_EDIT"}},
		{http.MethodPost, "/api/case-sets/id1/publish", []string{"CASE_EDIT"}},
		{http.MethodPost, "/api/case-sets/id1/exports", []string{"CASE_VIEW"}},
		{http.MethodPost, "/api/case-sets/id1/unblock", nil}, // 平台管理员专属
		{http.MethodPost, "/api/cases/id1/deprecate", []string{"CASE_EDIT"}},
		{http.MethodGet, "/api/case-groups/id1/delete-check", []string{"CASE_VIEW"}},
		{http.MethodPatch, "/api/case-groups/id1", []string{"CASE_EDIT"}}, // 2026-11-25：既有分组改名 / 删除
		{http.MethodDelete, "/api/case-groups/id1", []string{"CASE_EDIT"}},
		{http.MethodPost, "/api/case-modules", []string{"CASE_EDIT"}},
		{http.MethodPost, "/api/case-imports", []string{"CASE_IMPORT"}},
		{http.MethodPost, "/api/case-imports/id1/confirm", []string{"CASE_IMPORT"}},
		{http.MethodPost, "/api/case-docs", []string{"CASE_IMPORT"}},
		{http.MethodGet, "/api/case-docs/MM-需求-ui-20261030-1/download-markdown", []string{"CASE_VIEW"}},
		{http.MethodGet, "/api/case-docs/MM-需求-ui-20261030-1/cases", []string{"CASE_VIEW"}},
		{http.MethodGet, "/api/case-sets/MM-需求-ui-20261030-1/graph", []string{"CASE_VIEW"}},
		{http.MethodPost, "/api/case-sets/id1/markdown/ops", []string{"CASE_EDIT"}},
		{http.MethodPost, "/api/case-sets/id1/markdown/rollback", []string{"CASE_EDIT"}},
		{http.MethodPut, "/api/case-sets/id1/markdown/content", []string{"CASE_EDIT"}},
		{http.MethodGet, "/api/case-sets/id1/markdown/xmind", []string{"CASE_VIEW"}},
		{http.MethodDelete, "/api/case-sets/id1/markdown/draft", []string{"CASE_EDIT"}},
		{http.MethodPost, "/api/case-sets/id1/markdown/review", []string{"CASE_VIEW"}}, // 2026-11-25：能看到集合就能给评审结论
		{http.MethodGet, "/api/case-sets/id1/markdown/reviews", []string{"CASE_VIEW"}},
		{http.MethodPost, "/api/case-converts/preview", []string{"CASE_EDIT", "CASE_TRANSFER"}},
		{http.MethodPost, "/api/case-reviews", []string{"CASE_REVIEW_INITIATE"}},
		{http.MethodPost, "/api/case-reviews/id1/comments", []string{"CASE_REVIEW_PARTICIPATE"}},
		{http.MethodPost, "/api/case-reviews/id1/close", []string{"CASE_REVIEW_CLOSE"}},
		{http.MethodPost, "/api/case-reviews/id1/withdraw", []string{"CASE_REVIEW_INITIATE"}},
		{http.MethodPost, "/api/case-reviews/id1/participants/u1/done", []string{"CASE_REVIEW_PARTICIPATE"}},
		{http.MethodPatch, "/api/case-reviews/id1/participants", []string{"CASE_REVIEW_CLOSE"}},
		{http.MethodPost, "/api/case-proposals/id1/accept", []string{"CASE_PROPOSAL_DECIDE"}},
		{http.MethodPost, "/api/case-tags", []string{"CASE_CONFIG"}},
		{http.MethodPatch, "/api/case-field-defs/id1", []string{"CASE_CONFIG"}},
		{http.MethodPut, "/api/case-business-settings/b1", []string{"CASE_CONFIG"}},
		// 非用例域与 agent 路由不经本映射
		{http.MethodGet, "/api/requirements", nil},
		{http.MethodPost, "/api/agent/case-sets/save", nil},
	}
	for _, tc := range cases {
		if got := caseRequiredPermissionKeys(tc.method, tc.path); !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("keys(%s %s) = %v, want %v", tc.method, tc.path, got, tc.want)
		}
	}
}

// agent 侧 4 条路由经 agentmcp 映射到平台能力键（§8.1）。
func TestAgentCaseRoutePlatformKeys(t *testing.T) {
	cases := []struct {
		method, path string
		want         []string
	}{
		{http.MethodPost, "/api/agent/case-sets/save", []string{"CASE_EDIT"}},
		{http.MethodGet, "/api/agent/case-sets/3fa85f64-5717-4562-b3fc-2c963f66afa6", []string{"CASE_VIEW"}},
		{http.MethodGet, "/api/agent/case-write-requests/req-1", []string{"CASE_VIEW"}},
		{http.MethodGet, "/api/agent/case-field-rules", []string{"CASE_VIEW"}},
	}
	for _, tc := range cases {
		if got := agentmcp.RequiredPlatformPermissionKeys(tc.method, tc.path); !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("agent keys(%s %s) = %v, want %v", tc.method, tc.path, got, tc.want)
		}
	}
}

// caseScopeRepo 只实现 GetBusinessIDsByUserID；其余方法落到嵌入的 nil 接口，被调用即 panic（这些测试不该走到）。
type caseScopeRepo struct {
	repo.BusinessScopeRepo
	businessIDs []string
	err         error
	calls       int
}

func (r *caseScopeRepo) GetBusinessIDsByUserID(context.Context, string) ([]string, error) {
	r.calls++
	return r.businessIDs, r.err
}

// 业务线成员默认授权（2026-11-23 决议）：没有任何权限组、但有授权业务线的成员，日常用例操作默认放行，
// 且记为持 CASE_VIEW（被拒时回 403 而非 404）；配置、提案裁决、unblock 仍须显式授予；非用例域路由不受影响。
func TestCaseBusinessMemberDefaultAccess(t *testing.T) {
	scope := &caseScopeRepo{businessIDs: []string{"business-1"}}
	validator := NewAPIPermissionValidator(&svc.ServiceContext{
		ModelStores:       svc.ModelStores{UserGroupMembersModel: apiPermissionNoUserGroups{}},
		BusinessScopeRepo: scope,
	})
	cases := []struct {
		method, path   string
		want, wantView bool
	}{
		{http.MethodGet, "/api/case-modules", true, true},
		{http.MethodGet, "/api/case-sets/id1/graph", true, true},
		{http.MethodPost, "/api/case-sets", true, true},
		{http.MethodPost, "/api/case-sets/id1/publish", true, true},
		{http.MethodPost, "/api/case-docs", true, true},
		{http.MethodPost, "/api/case-imports", true, true},
		{http.MethodPost, "/api/case-converts/preview", true, true},
		{http.MethodPost, "/api/case-reviews", true, true},
		{http.MethodPost, "/api/case-reviews/id1/comments", true, true},
		{http.MethodPost, "/api/case-reviews/id1/close", true, true},
		{http.MethodPost, "/api/agent/case-sets/save", true, true},
		{http.MethodGet, "/api/agent/case-field-rules", true, true},
		{http.MethodPost, "/api/case-tags", false, true},
		{http.MethodPut, "/api/case-business-settings/b1", false, true},
		{http.MethodPost, "/api/case-proposals/id1/accept", false, true},
		{http.MethodPost, "/api/case-sets/id1/unblock", false, false}, // 平台管理员专属，照旧按隐藏口径拒绝
	}
	for _, tc := range cases {
		vc := &ValidatorContext{Data: map[string]interface{}{"space_id": "space-a"}}
		allowed, err := validator.Validate(context.Background(), httptest.NewRequest(tc.method, tc.path, nil), "member", vc)
		if err != nil || allowed != tc.want {
			t.Fatalf("%s %s: allowed=%v err=%v, want %v", tc.method, tc.path, allowed, err, tc.want)
		}
		if hasView, _ := vc.Data["case_has_view"].(bool); hasView != tc.wantView {
			t.Fatalf("%s %s: case_has_view=%v, want %v", tc.method, tc.path, hasView, tc.wantView)
		}
	}

	calls := scope.calls
	vc := &ValidatorContext{Data: map[string]interface{}{"space_id": "space-a"}}
	allowed, err := validator.Validate(context.Background(), httptest.NewRequest(http.MethodPost, "/api/requirements", nil), "member", vc)
	if err != nil || allowed {
		t.Fatalf("non-case route must keep its gate: allowed=%v err=%v", allowed, err)
	}
	if scope.calls != calls {
		t.Fatalf("non-case route must not load business scope, calls %d -> %d", calls, scope.calls)
	}
}

// 没有授权业务线就没有默认授权；业务线查询失败如实报错，不放行。
func TestCaseDefaultAccessNeedsAuthorizedBusiness(t *testing.T) {
	cases := []struct {
		name    string
		scope   repo.BusinessScopeRepo
		wantErr bool
	}{
		{"no business", &caseScopeRepo{}, false},
		{"scope error", &caseScopeRepo{err: errors.New("db down")}, true},
		{"scope repo missing", nil, false},
	}
	for _, tc := range cases {
		validator := NewAPIPermissionValidator(&svc.ServiceContext{
			ModelStores:       svc.ModelStores{UserGroupMembersModel: apiPermissionNoUserGroups{}},
			BusinessScopeRepo: tc.scope,
		})
		vc := &ValidatorContext{Data: map[string]interface{}{"space_id": "space-a"}}
		allowed, err := validator.Validate(context.Background(), httptest.NewRequest(http.MethodGet, "/api/case-modules", nil), "outsider", vc)
		if allowed || (err != nil) != tc.wantErr {
			t.Fatalf("%s: allowed=%v err=%v, wantErr=%v", tc.name, allowed, err, tc.wantErr)
		}
		if hasView, _ := vc.Data["case_has_view"].(bool); hasView {
			t.Fatalf("%s: outsider must not count as holding CASE_VIEW", tc.name)
		}
	}
}

// 权限组显式授予的键照旧优先：命中就放行，不再查业务线（管理类键只能这样拿到）。
func TestCaseExplicitGrantSkipsBusinessScope(t *testing.T) {
	scope := &caseScopeRepo{}
	validator := NewAPIPermissionValidator(&svc.ServiceContext{
		ModelStores: svc.ModelStores{
			UserGroupMembersModel:             apiPermissionUserGroups{},
			BusinessUserGroupPermissionsModel: apiPermissionBusinessGroups{},
			PermissionGroupItemsModel:         apiPermissionGroupItems{},
			PermissionItemsModel:              &apiPermissionItems{},
		},
		BusinessScopeRepo: scope,
	})
	vc := &ValidatorContext{Data: map[string]interface{}{"space_id": "space-a"}}
	allowed, err := validator.Validate(context.Background(), httptest.NewRequest(http.MethodPost, "/api/case-tags", nil), "config-owner", vc)
	if err != nil || !allowed {
		t.Fatalf("explicit CASE_CONFIG grant must pass: allowed=%v err=%v", allowed, err)
	}
	if scope.calls != 0 {
		t.Fatalf("explicit grant must not load business scope, calls=%d", scope.calls)
	}
}
