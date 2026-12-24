package agentmcp

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestAgentReadAdaptersMapToExistingPlatformRoutes(t *testing.T) {
	routes := []struct {
		agentMethod, agentPath, platformMethod, platformPath string
	}{
		{"GET", "/api/agent/artifacts/artifact-1", "GET", "/api/artifacts/:artifact_id/content"},
		{"POST", "/api/agent/context/v1/browse", "POST", "/api/query"},
		{"POST", "/api/agent/context/v1/read", "POST", "/api/query"},
		{"POST", "/api/agent/context/v2/search", "POST", "/api/query"},
		{"POST", "/api/agent/context/v2/read", "POST", "/api/query"},
		{"POST", "/api/agent/entities:resolve", "POST", "/api/query"},
		{"POST", "/api/agent/users:search", "GET", "/api/users"},
		{"POST", "/api/agent/audit-logs:search", "GET", "/api/audit-logs"},
		{"POST", "/api/agent/enums:search", "GET", "/api/enums"},
		{"POST", "/api/agent/bugs:search", "GET", "/api/bugs"},
	}
	for _, route := range routes {
		method, path, ok := EquivalentPlatformRoute(route.agentMethod, route.agentPath)
		if !ok || method != route.platformMethod || path != route.platformPath {
			t.Fatalf("route %s maps to %s %s ok=%v", route.agentPath, method, path, ok)
		}
		if keys := RequiredPlatformPermissionKeys(route.agentMethod, route.agentPath); len(keys) != 0 {
			t.Fatalf("route %s invented platform permissions: %v", route.agentPath, keys)
		}
	}
	method, path, ok := EquivalentPlatformRoute("POST", "/api/agent/projects")
	if !ok || method != "POST" || path != "/api/projects" {
		t.Fatalf("project creation mapping=%s %s ok=%v", method, path, ok)
	}
}

func TestAgentRequirementAndSpaceListsMapToExistingPlatformRoutesAndPermissions(t *testing.T) {
	routes := []struct {
		agentPath, platformPath string
	}{
		{"/api/agent/requirements:search", "/api/requirements"},
		{"/api/agent/spaces:search", "/api/spaces"},
	}
	for _, route := range routes {
		method, platformPath, ok := EquivalentPlatformRoute("POST", route.agentPath)
		if !ok || method != "GET" || platformPath != route.platformPath {
			t.Fatalf("route %s maps to %s %s ok=%v", route.agentPath, method, platformPath, ok)
		}
		if keys := RequiredPlatformPermissionKeys("POST", route.agentPath); len(keys) != 0 {
			t.Fatalf("route %s must not add a permission-key fallback: %v", route.agentPath, keys)
		}
	}
}

func TestRequirementNodeSearchReusesMyNodeCalendarRoute(t *testing.T) {
	method, route, ok := EquivalentPlatformRoute("POST", "/api/agent/requirement-nodes:search")
	if !ok || method != "GET" || route != "/api/requirements/my-nodes/calendar" {
		t.Fatalf("requirement node search mapping=%s %s ok=%v", method, route, ok)
	}
	if keys := RequiredPlatformPermissionKeys("POST", "/api/agent/requirement-nodes:search"); len(keys) != 0 {
		t.Fatalf("requirement node search must not add a permission-key fallback: %v", keys)
	}
}

func TestWorkItemDeleteReusesOrdinaryPlatformDeleteRoute(t *testing.T) {
	method, route, ok := EquivalentPlatformRoute("DELETE", "/api/agent/work-items/work-1")
	if !ok || method != "DELETE" || route != "/api/work-items/:id" {
		t.Fatalf("delete mapping=%s %s ok=%v", method, route, ok)
	}
	if keys := RequiredPlatformPermissionKeys("DELETE", "/api/agent/work-items/work-1"); len(keys) != 0 {
		t.Fatalf("work item delete invented platform permission keys: %v", keys)
	}
}

func TestBugRemindAdaptersReuseOrdinaryPlatformRoutes(t *testing.T) {
	method, route, ok := EquivalentPlatformRoute("POST", "/api/agent/bugs/remind-candidates:search")
	if !ok || method != "GET" || route != "/api/bugs" {
		t.Fatalf("candidate mapping=%s %s ok=%v", method, route, ok)
	}
	method, route, ok = EquivalentPlatformRoute("POST", "/api/agent/bugs/bug-1/remind")
	if !ok || method != "POST" || route != "/api/bugs/:id/remind" {
		t.Fatalf("remind mapping=%s %s ok=%v", method, route, ok)
	}
	if keys := RequiredPlatformPermissionKeys("POST", "/api/agent/bugs/bug-1/remind"); len(keys) != 0 {
		t.Fatalf("bug remind invented platform permission keys: %v", keys)
	}
}

func TestEveryAgentRouteReusesAPlatformPermissionBoundary(t *testing.T) {
	mappings := RoutePermissionMappings()
	// Artifact get 加上 T28 的 AGENT_REQUIREMENT_BATCH_GET 与 Context V2 search/read 后为 41。
	// REQ-2847 新增 AGENT_BUG_GET（Bug 正文直读）后为 42；再加动态区三条后为 45；补齐迭代与需求产物两条后为 47；
	// REQ-3560 新增 Artifact 直传 prepare/complete 两条后为 49；
	// REQ-3774 G-1 新增工作项详情、我的工作看板、@我的评论三条读路由后为 52；
	// REQ-3774 E 新增审查读与审查处理两条后为 54；
	// REQ-3774 F 新增保存视图列表与运行两条后为 56；
	// REQ-3774 G-2 新增任务查询与排期查询两条后为 58。
	// MCP 周审查第三轮 P2 新增项目详情读一条后为 59；P1 新增协作群读写两条后为 61。
	// REQ-5209 新增 AGENT_IMAGE_UPLOAD 一条——它复用富文本物料上传
	// （POST /api/projects/materials）那条平台边界：同一个图床、同一种公网 URL，
	// 网页上能往富文本里贴图的人，让 Abee 代劳也该能。
	// 本分支（test）另含 REQ-2737 的 5 条 lark.* 路由（尚未进 master），故为 67；
	// master 侧同一守卫是 62，两边基线不同是正常的，别照抄对方的数字。
	// 这个计数是刻意的守卫：
	// 加路由必须同步想清楚它复用哪个平台权限边界，不允许无声新增。
	// REQ-5237 增加五个 Lark 只读路由及一个群日报只读路由后为 68。
	// master 124 条 + 用例管理平台（技术方案 §8.1）四条 = 128：save→CASE_EDIT、get/write-request/
	// field-rules→CASE_VIEW。授权面是平台能力键（强制前缀 §4.0-1 下白名单不适用）。
	// 当前基线全量映射为 166 条：162 条用户认证受保护路由（见 agent_mcp_handler_test.go）+ 4 条 Context V1/V2 路由。
	if len(mappings) != 166 {
		t.Fatalf("route mapping count=%d want=166", len(mappings))
	}
	compositeFallbacks := map[string][]string{
		"AGENT_NODE_ASSIGN":            {"CARD_EDIT"},
		"AGENT_CASE_SET_LIST":          {"CASE_VIEW"},
		"AGENT_CASE_MARKDOWN_GET":      {"CASE_VIEW"},
		"AGENT_CASE_MARKDOWN_IMPORT":   {"CASE_IMPORT"},
		"AGENT_CASE_REVIEW_LIST":       {"CASE_VIEW"},
		"AGENT_CASE_REVIEW_GET":        {"CASE_VIEW"},
		"AGENT_CASE_REVIEW_CREATE":     {"CASE_REVIEW_INITIATE"},
		"AGENT_CASE_REVIEW_MARK":       {"CASE_REVIEW_PARTICIPATE"},
		"AGENT_CASE_REVIEW_CLOSE":      {"CASE_REVIEW_CLOSE"},
		"AGENT_CASE_REVIEW_DONE":       {"CASE_REVIEW_PARTICIPATE"},
		"AGENT_CASE_REVIEW_COMMENT":    {"CASE_REVIEW_PARTICIPATE"},
		"AGENT_CASE_REVIEW_COMMENTS":   {"CASE_VIEW"},
		"AGENT_CASE_SET_PUBLISH":       {"CASE_EDIT"},
		"AGENT_CASE_SET_ARCHIVE":       {"CASE_EDIT"},
		"AGENT_CASE_SET_MOVE":          {"CASE_EDIT"},
		"AGENT_CASE_SET_UNARCHIVE":     {"CASE_EDIT"},
		"AGENT_CASE_SET_SAVE":          {"CASE_EDIT"},
		"AGENT_CASE_SET_GET":           {"CASE_VIEW"},
		"AGENT_CASE_WRITE_REQUEST_GET": {"CASE_VIEW"},
		"AGENT_CASE_FIELD_RULE_LIST":   {"CASE_VIEW"},
	}
	seenKeys := map[string]struct{}{}
	seenRoutes := map[string]struct{}{}
	for _, mapping := range mappings {
		if _, exists := seenKeys[mapping.AgentKey]; exists {
			t.Errorf("duplicate Agent permission key %s", mapping.AgentKey)
		}
		seenKeys[mapping.AgentKey] = struct{}{}
		routeKey := mapping.Method + " " + mapping.Path
		if _, exists := seenRoutes[routeKey]; exists {
			t.Errorf("duplicate Agent route %s", routeKey)
		}
		seenRoutes[routeKey] = struct{}{}
		if strings.TrimSpace(mapping.PlatformPath) == "" || strings.TrimSpace(mapping.PlatformMethod) == "" {
			t.Errorf("%s must reuse an existing platform route", mapping.AgentKey)
		}
		expectedFallback := compositeFallbacks[mapping.AgentKey]
		if strings.Join(mapping.PlatformKeys, ",") != strings.Join(expectedFallback, ",") {
			t.Errorf("%s platform-key fallback=%v want=%v", mapping.AgentKey, mapping.PlatformKeys, expectedFallback)
		}
		for _, key := range mapping.PlatformKeys {
			if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(key)), "AGENT_") {
				t.Errorf("%s must not require Agent-only permission key %s", mapping.AgentKey, key)
			}
		}
		concretePath := strings.ReplaceAll(mapping.Path, "*", "resource-id")
		matchCount := 0
		for _, candidate := range mappings {
			if strings.EqualFold(mapping.Method, candidate.Method) && matchRoute(candidate.Path, concretePath) {
				matchCount++
			}
		}
		if matchCount != 1 {
			t.Errorf("%s concrete path %s matches %d Agent mappings", mapping.AgentKey, concretePath, matchCount)
		}
	}
}

func TestEveryEquivalentPlatformRouteExistsInWebRouter(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("..", "..", "handler", "routes.go"))
	if err != nil {
		t.Fatal(err)
	}
	routePattern := regexp.MustCompile(`\{Method: http\.Method([A-Za-z]+), Path: "([^"]+)"`)
	methods := map[string]string{
		"Get": "GET", "Post": "POST", "Patch": "PATCH", "Put": "PUT", "Delete": "DELETE",
	}
	webRoutes := map[string]struct{}{}
	for _, match := range routePattern.FindAllStringSubmatch(string(source), -1) {
		method := methods[match[1]]
		if method != "" {
			webRoutes[method+" "+match[2]] = struct{}{}
		}
	}
	for _, mapping := range RoutePermissionMappings() {
		route := mapping.PlatformMethod + " " + mapping.PlatformPath
		if _, exists := webRoutes[route]; !exists {
			t.Errorf("%s references missing Web route %s", mapping.AgentKey, route)
		}
	}
}

func TestEveryProtectedAgentRouteHasExactlyOnePermissionMapping(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("..", "..", "handler", "routes.go"))
	if err != nil {
		t.Fatal(err)
	}
	routePattern := regexp.MustCompile(`\{Method: http\.Method([A-Za-z]+), Path: "(/api/agent/[^"]+)"`)
	methods := map[string]string{
		"Get": "GET", "Post": "POST", "Patch": "PATCH", "Put": "PUT", "Delete": "DELETE",
	}
	pathParameter := regexp.MustCompile(`/:[A-Za-z][A-Za-z0-9_]*`)
	protectedRoutes := map[string]struct{}{}
	for _, match := range routePattern.FindAllStringSubmatch(string(source), -1) {
		if isAgentRouteExcludedFromPermissionMapping(match[2]) {
			continue
		}
		method := methods[match[1]]
		if method == "" {
			continue
		}
		protectedRoutes[method+" "+pathParameter.ReplaceAllString(match[2], "/*")] = struct{}{}
	}

	mappedRoutes := map[string]int{}
	for _, mapping := range RoutePermissionMappings() {
		mappedRoutes[mapping.Method+" "+mapping.Path]++
	}
	for route := range protectedRoutes {
		if mappedRoutes[route] != 1 {
			t.Errorf("protected Agent route %s has %d permission mappings", route, mappedRoutes[route])
		}
	}
	for route, count := range mappedRoutes {
		if _, exists := protectedRoutes[route]; !exists {
			t.Errorf("permission mapping %s has no protected Agent route", route)
		}
		if count != 1 {
			t.Errorf("permission mapping %s appears %d times", route, count)
		}
	}
}

func isAgentRouteExcludedFromPermissionMapping(path string) bool {
	if path == "/api/agent/health/ready" || path == "/api/agent/session" {
		return true
	}
	// 接入中心的两个只读接口与凭证管理同性质：面向已登录用户的自助能力，
	// 只挂 authMw、不读写任何业务对象（一个返回本环境 MCP 地址，一个返回工具目录元数据），
	// 因此不进 Agent 路由权限映射表，否则等于给它们发明一个平台权限。
	if path == "/api/agent/mcp-connection" || path == "/api/agent/mcp-tools" {
		return true
	}
	// 统计上报只接受 Agent MCP 的服务凭证，不代表任何登录用户。
	if path == "/api/agent/mcp-statistics" {
		return true
	}
	// REQ-8592: Bug 只读凭证管理接口在 routes.go 独立挂载为 key-auth 管理路由，
	// 不走个人会话认证或 Agent 权限中间件，与 mcp-statistics / api-credentials 同类排除。
	if path == "/api/agent/bug-read-credentials" || strings.HasPrefix(path, "/api/agent/bug-read-credentials/") {
		return true
	}
	return strings.HasPrefix(path, "/api/agent/api-credentials")
}

// TestCommentSaveAndListReuseOrdinaryPlatformCommentRoute 验证 Agent 评论（多实体泛化后）不发明新的平台权限。
func TestCommentSaveAndListReuseOrdinaryPlatformCommentRoute(t *testing.T) {
	saveMethod, saveRoute, ok := EquivalentPlatformRoute("POST", "/api/agent/comments")
	if !ok || saveMethod != "POST" || saveRoute != "/api/comments" {
		t.Fatalf("comment save mapping=%s %s ok=%v", saveMethod, saveRoute, ok)
	}
	if keys := RequiredPlatformPermissionKeys("POST", "/api/agent/comments"); len(keys) != 0 {
		t.Fatalf("comment save invented platform permission keys: %v", keys)
	}
	listMethod, listRoute, ok := EquivalentPlatformRoute("POST", "/api/agent/comments:search")
	if !ok || listMethod != "GET" || listRoute != "/api/comments" {
		t.Fatalf("comment list mapping=%s %s ok=%v", listMethod, listRoute, ok)
	}
	if keys := RequiredPlatformPermissionKeys("POST", "/api/agent/comments:search"); len(keys) != 0 {
		t.Fatalf("comment list invented platform permission keys: %v", keys)
	}
}
