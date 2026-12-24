package permission

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strings"

	"gateai_aicp/apps/backend/internal/pkg/agentmcp"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
)

// APIPermissionValidator 接口权限校验器
// 负责校验用户是否有某接口的调用权限
type APIPermissionValidator struct {
	svcCtx *svc.ServiceContext
}

// NewAPIPermissionValidator 创建接口权限校验器
func NewAPIPermissionValidator(svcCtx *svc.ServiceContext) *APIPermissionValidator {
	return &APIPermissionValidator{
		svcCtx: svcCtx,
	}
}

func (v *APIPermissionValidator) Name() string {
	return "api_permission"
}

func (v *APIPermissionValidator) ShouldSkip(ctx context.Context, r *http.Request, vc *ValidatorContext) bool {
	// Skill 删除由业务层 owner/admin 二次校验，接口权限校验器直接跳过。
	if r != nil &&
		r.Method == http.MethodDelete &&
		strings.HasPrefix(r.URL.Path, "/api/spaces/") &&
		strings.Contains(r.URL.Path, "/skill-management/skills/") {
		return true
	}

	// 系统管理员跳过
	if isAdmin, ok := vc.Data["is_system_admin"].(bool); ok && isAdmin {
		return true
	}

	// OWNER 的空间配置能力严格限定为：读取已授权业务线、维护其 GIT 仓库。
	// 具体业务线范围和仓库写权限仍由后续范围计算与业务逻辑二次校验。
	if isOwner, ok := vc.Data["is_owner"].(bool); ok && isOwner && isOwnerBusinessConfigurationAPI(r) {
		return true
	}

	// 空间管理员跳过（对整个空间的所有接口都有权限）
	if isSpaceAdmin, ok := vc.Data["is_space_admin"].(bool); ok && isSpaceAdmin {
		// 空间管理员可访问角色管理列表和 Owner 配置写接口；空间范围及仅 Owner
		// 可写约束由业务层二次校验，防止绕过前端越权修改系统角色。
		if r != nil && ((r.Method == http.MethodGet && r.URL.Path == "/api/user-role-scopes") ||
			(r.Method == http.MethodPut && r.URL.Path == "/api/user-role-scopes:batch")) {
			return true
		}
		// 但以下两类接口必须进入 Validate 执行更细粒度的限制：
		// 1) PermissionOnlySystemAdmin：仅系统管理员可调用的接口（Nacos 配置）
		// 2) 权限域 API：权限项/权限组/角色授权等系统级能力（需要阻断空间管理员越权）
		apiPath := r.URL.Path
		httpMethod := r.Method
		if v.isOnlySystemAdminAllowIncludingEquivalent(apiPath, httpMethod) || isPermissionDomainAPI(apiPath) {
			return false
		}
		return true
	}

	return false
}

func isOwnerBusinessConfigurationAPI(r *http.Request) bool {
	if r == nil {
		return false
	}
	apiPath := r.URL.Path
	if r.Method == http.MethodGet && (apiPath == "/api/businesses" || apiPath == "/api/businesses/configurable") {
		return true
	}
	return strings.HasPrefix(apiPath, "/api/businesses/") && strings.Contains(apiPath, "/repositories") &&
		(r.Method == http.MethodGet || r.Method == http.MethodPost || r.Method == http.MethodDelete)
}

func (v *APIPermissionValidator) Validate(ctx context.Context, r *http.Request, userID string, vc *ValidatorContext) (bool, error) {
	apiPath := r.URL.Path
	httpMethod := r.Method

	// 1. 系统管理员直接放行
	isAdmin, _ := vc.Data["is_system_admin"].(bool)
	if isAdmin {
		return true, nil
	}

	// 2. Skill 删除由业务层 owner/admin 二次校验，这里强制放行避免权限组配置缺失导致创建者被拦截。
	// 注意：此检查必须在 isOnlySystemAdminAllow 之前，因为 /api/spaces/* DELETE 在 PermissionOnlySystemAdmin 配置中，
	// 但 skill 删除应该允许创建者自行删除。
	if httpMethod == http.MethodDelete &&
		strings.Contains(apiPath, "/skill-management/skills/") &&
		strings.HasPrefix(apiPath, "/api/spaces/") {
		return true, nil
	}

	// 3. 系统管理员才允许的接口
	if v.isOnlySystemAdminAllowIncludingEquivalent(apiPath, httpMethod) {
		return false, nil
	}

	// 特殊处理：权限域的管理权限
	if isPermissionDomainAPI(apiPath) {
		return v.checkPermissionDomainAccess(ctx, userID, apiPath, httpMethod, vc)
	}
	// 其它自服务接口也放行（无需权限组配置）。
	if isBuiltInSelfServiceAPI(apiPath, httpMethod) || v.isFeedbackSharedRequest(ctx, r) {
		return true, nil
	}
	return v.checkNormalAPIPermission(ctx, userID, apiPath, httpMethod, vc)
}

// isPermissionDomainAPI 判断是否是权限域相关 API
func isPermissionDomainAPI(apiPath string) bool {
	// 权限域相关 API 路径
	permissionPaths := []string{
		"/api/permission-items",  // 权限项管理（系统级）
		"/api/permission-groups", // 权限组管理
		"/api/role-assignments",  // 角色授权管理（系统级）
		"/api/users/",            // 用户相关（特指 /api/users/:id/roles）
		"/api/user-role-scopes",  // 用户维度权限管理（系统级）
	}

	for _, path := range permissionPaths {
		if strings.HasPrefix(apiPath, path) {
			// 特殊处理：/api/users/:id/roles 这种路径
			if path == "/api/users/" && !strings.Contains(apiPath, "/roles") {
				continue
			}
			return true
		}
	}

	return false
}

// checkPermissionDomainAccess 检查权限域访问权限
func (v *APIPermissionValidator) checkPermissionDomainAccess(
	ctx context.Context, userID, apiPath, httpMethod string, vc *ValidatorContext) (bool, error) {

	// 1. 系统管理员直接放行
	if isAdmin, ok := vc.Data["is_system_admin"].(bool); ok && isAdmin {
		return true, nil
	}

	// 2. 空间管理员可以管理本空间的所有资源
	if isSpaceAdmin, ok := vc.Data["is_space_admin"].(bool); ok && isSpaceAdmin {
		spaceID, hasSpaceID := vc.Data["space_id"].(string)

		// 空间管理员可以访问的权限域 API：
		// - 权限组管理（创建、编辑、删除本空间的自定义权限组）
		// - 权限组配置（配置权限组与权限项的关联关系）
		if strings.Contains(apiPath, "/api/permission-groups") {
			// 注意：这里后续可以添加空间 ID 校验逻辑
			// 确保空间管理员只能操作本空间的权限组
			return true, nil
		}

		// 空间管理员不能访问的系统级 API（需要有 spaceId 参数才能判断是否是本空间）：
		// - 权限项管理（permission-items）：权限项是系统级配置，只能由系统管理员管理
		// - 角色授权管理（role-assignments）：涉及系统管理员、空间管理员的分配
		// - 用户角色分配（users/:id/roles）：涉及系统级角色分配

		// 如果请求中没有 spaceId 参数，说明是系统级操作，拒绝访问
		if !hasSpaceID || spaceID == "" {
			return false, errors.New("permission domain access denied: space admin requires spaceId parameter")
		}

		// 如果有 spaceId 参数，且是本空间的管理员，允许访问（后续在其他校验器中会校验资源归属）
		// 例如：/api/projects?spaceId=xxx, /api/requirements?spaceId=xxx
		return true, nil
	}

	// 3. 普通用户无权访问权限域管理 API
	return false, errors.New("permission domain access denied")
}

// checkNormalAPIPermission 检查普通接口权限（通过数据库查询）
func (v *APIPermissionValidator) checkNormalAPIPermission(
	ctx context.Context, userID, apiPath, httpMethod string, vc *ValidatorContext) (bool, error) {
	if published, err := publishedAcceptanceMissionRequest(ctx, v.svcCtx, apiPath, httpMethod); err != nil || published {
		return published, err
	}
	// 1. 检查权限校验白名单（需要登录，但不需要数据库权限配置）。
	// A mapped Agent route only inherits the Web/API counterpart's whitelist;
	// an Agent-only whitelist entry must never create a second authorization
	// source. Unmapped private Agent routes fail closed.
	if platformMethod, platformPath, ok := equivalentPlatformPermissionRoute(httpMethod, apiPath); ok {
		if v.isInPermissionWhitelist(platformPath, platformMethod) {
			logx.WithContext(ctx).Infof("[api_permission] flag1 returned by whitelist user_id=%s method=%s path=%s", userID, httpMethod, apiPath)
			return true, nil
		}
	} else {
		if strings.HasPrefix(apiPath, "/api/agent/") {
			return false, nil
		}
		if v.isInPermissionWhitelist(apiPath, httpMethod) {
			logx.WithContext(ctx).Infof("[api_permission] flag2 returned by whitelist user_id=%s method=%s path=%s", userID, httpMethod, apiPath)
			return true, nil
		}
	}

	// 2. 查询数据库中的权限配置（拆分查询，避免 4 表联查）
	logx.WithContext(ctx).Infof("[api_permission] start db permission check user_id=%s method=%s path=%s", userID, httpMethod, apiPath)
	hasPermission, err := v.checkPermissionFromDB(ctx, userID, apiPath, httpMethod, vc)
	if err != nil {
		return false, fmt.Errorf("check permission from db failed: %w", err)
	}
	if hasPermission {
		return true, nil
	}

	// 3. 用例域兜底：权限组没给到时，业务线成员按默认键判定（见 caseMemberDefaultAllows）。
	return v.caseMemberDefaultAllows(ctx, userID, apiPath, httpMethod, vc)
}

// isOnlySystemAdminAllow 检查系统管理员专属接口
func (v *APIPermissionValidator) isOnlySystemAdminAllow(apiPath, httpMethod string) bool {
	if v.svcCtx.Conf().Auth.PermissionOnlySystemAdmin == nil {
		return false
	}

	for _, whitelistItem := range v.svcCtx.Conf().Auth.PermissionOnlySystemAdmin {
		// 检查方法是否匹配（支持通配符 *）
		methodMatch := whitelistItem.Method == "*" || whitelistItem.Method == httpMethod

		if !methodMatch {
			continue
		}

		// 精确匹配路径
		if whitelistItem.Path == apiPath {
			return true
		}

		// 支持路径通配符，如 "/api/public/*"（前缀匹配）和 "/api/spaces/*/sub/*"（中间通配符）
		if matchPathWithWildcard(whitelistItem.Path, apiPath) {
			return true
		}
	}

	return false
}

// isOnlySystemAdminAllowIncludingEquivalent keeps private Agent adapters on
// the same administrator-only boundary as their existing platform route.
func (v *APIPermissionValidator) isOnlySystemAdminAllowIncludingEquivalent(apiPath, httpMethod string) bool {
	if platformMethod, platformPath, ok := equivalentPlatformPermissionRoute(httpMethod, apiPath); ok {
		return v.isOnlySystemAdminAllow(platformPath, platformMethod)
	}
	return v.isOnlySystemAdminAllow(apiPath, httpMethod)
}

// isInPermissionWhitelist 检查是否在权限校验白名单中（需要登录，但不需要数据库权限配置）
func (v *APIPermissionValidator) isInPermissionWhitelist(apiPath, httpMethod string) bool {
	// 强制权限前缀（§4.0-1）：命中者不吃任何白名单（含 Nacos `/* GET` 全量放行），
	// 必须走权限键/能力位校验。先于内置自服务名单判定。
	for _, prefix := range v.svcCtx.Conf().EnforcedPermissionPrefixes() {
		if strings.HasPrefix(apiPath, prefix) {
			return false
		}
	}

	// Agent 管理属于已登录用户的自服务能力，不依赖权限组配置。
	// 否则在普通用户尚未绑定权限组时，会被误拦截为 permission_denied。
	if isBuiltInSelfServiceAPI(apiPath, httpMethod) {
		return true
	}

	if v.svcCtx.Conf().Auth.PermissionWhiteList == nil {
		return false
	}

	for _, whitelistItem := range v.svcCtx.Conf().Auth.PermissionWhiteList {
		// 检查方法是否匹配（支持通配符 *）
		methodMatch := whitelistItem.Method == "*" || whitelistItem.Method == httpMethod

		if !methodMatch {
			continue
		}

		// 精确匹配路径
		if whitelistItem.Path == apiPath {
			return true
		}

		// 支持路径通配符，如 "/api/public/*"（前缀匹配）和 "/api/spaces/*/sub/*"（中间通配符）
		if matchPathWithWildcard(whitelistItem.Path, apiPath) {
			return true
		}
	}

	return false
}

func isBuiltInSelfServiceAPI(apiPath, httpMethod string) bool {
	if isAcceptanceManagementAPI(apiPath, httpMethod) || isWorkflowSelfServiceAPI(apiPath, httpMethod) || isFeedbackSelfServiceAPI(apiPath, httpMethod) || isAcceptanceSnapshotReadAPI(apiPath, httpMethod) {
		return true
	}
	defaultWhitelist := []struct {
		Path   string
		Method string
	}{
		// 认证自服务接口：任何已登录用户始终可查询自身信息与撤销自己的会话。
		{Path: "/api/auth/logout", Method: http.MethodPost},
		{Path: "/api/auth/logout-all", Method: http.MethodPost},
		{Path: "/api/user/me", Method: http.MethodGet},
		// 个人 Webhook（REQ-3732）：每个人自己登记的收件地址，与 Agent 个人凭证同一性质。
		// 归属校验在 logic 层（findOwnedUserSubscription 只认 ctx 里的当前用户，
		// 拿别人的 id 一律按 not_found 处理），这里只要求"已登录"。
		// 不放进来的话，没绑权限组的普通用户连自己的推送都建不了——
		// 而"每个人都能用"正是这个需求的全部意义。
		{Path: "/api/user-webhooks", Method: "*"},
		{Path: "/api/user-webhooks/*", Method: "*"},
		{Path: "/api/agents", Method: "*"},
		{Path: "/api/agents/skill-options", Method: "*"},
		// /api/agents/* 放开 GET/PATCH/DELETE，handler 层已有 canManagePublicAgent 做归属校验。
		// Agent 管理属于已登录用户的自服务能力，不依赖权限组配置。
		// 否则在普通用户尚未绑定权限组时，会被中间件误拦截为 permission_denied。
		{Path: "/api/agents/*", Method: "*"},
		// /api/agents/*/skills 由 handler 层做归属校验
		{Path: "/api/platform-agents", Method: "*"},
		{Path: "/api/platform-agents/added", Method: "*"},
		{Path: "/api/platform-agents/*/add", Method: "*"},
		// Multica 是登录用户的个人集成能力。个人凭证及远端资源按当前用户隔离，
		// work item 绑定与创建继续由 Multica 业务层执行对象级可见性校验。
		{Path: "/api/integrations/multica/*", Method: "*"},
		// Skill 删除走业务层 owner/admin 二次校验；这里放开接口级权限，避免普通创建者被提前拦截。
		{Path: "/api/spaces/*/skill-management/skills/*", Method: "DELETE"},
		// 仓库关联由业务层按业务线 Owner / 空间管理员 / 系统管理员做最终校验。
		// 这里仅要求已登录，避免 Owner 因未加入通用 BUSINESS_EDIT 权限组而被提前拦截。
		{Path: "/api/businesses/*/repositories", Method: http.MethodPost},
		{Path: "/api/businesses/*/repositories/*", Method: http.MethodDelete},
		// 全局 Skill 管理（不关联空间）：登录用户自服务能力，可见性/归属由业务层校验
		// （读=authorizedSkillIDsGlobal，可见性=创建者+系统管理员，编辑/删除=canEditSkill）。
		{Path: "/api/skill-management/*", Method: "*"},
		// Skill 收藏是登录用户的个人自服务能力；Skill 可见性与工作项范围由业务层继续校验。
		{Path: "/api/user/skill-favorites/*", Method: http.MethodPut},
		{Path: "/api/user/skill-favorites/*", Method: http.MethodDelete},
		{Path: "/api/user/agent-favorites/*", Method: http.MethodPut},
		{Path: "/api/user/agent-favorites/*", Method: http.MethodDelete},
		// 引导完成状态只允许读写当前认证用户。
		{Path: "/api/user/workbench-onboarding", Method: http.MethodGet},
		{Path: "/api/user/workbench-onboarding", Method: http.MethodPut},
		// 工作台：登录用户的个人自服务视图（工作项查询/计数、自定义分类均按 $me/当前用户隔离，
		// 不依赖权限组配置）。否则普通用户未绑定权限组时，POST /work-items/* 与 /views 会被误拦为 403。
		{Path: "/api/workbench/*", Method: "*"},
		// Personal notifications: every handler checks recipient and current object access.
		{Path: "/api/notifications", Method: "GET"},
		{Path: "/api/notifications/*", Method: "*"},
		// 审查任务由业务层按需求可见性、任务负责人和需求编辑权限做对象级校验。
		{Path: "/api/review-work-items/*", Method: "*"},
		{Path: "/api/quality-review-work-items/*", Method: "*"},
		// PD 验收报告由业务层按需求可见性、任务负责人和报告状态做对象级校验。
		// 普通用户（尤其是验收任务负责人）不能因未绑定通用权限组而在中间件层被拦截。
		{Path: "/api/acceptance-work-items/*", Method: "*"},
		{Path: "/api/requirements/*/acceptance-reports", Method: http.MethodGet},
		// 协同确认由业务层按需求可见性、任务负责人和版本 guard 做对象级校验。
		{Path: "/api/collaboration-assessment-work-items/*", Method: "*"},
		// 全局命令中心：聚合搜索继续沿用各领域的可见范围，收藏由业务层按当前用户隔离。
		{Path: "/api/global-search", Method: http.MethodGet},
		{Path: "/api/navigation/capabilities", Method: http.MethodGet},
		{Path: "/api/navigation/favorites", Method: "*"},
		{Path: "/api/navigation/favorites/*", Method: "*"},
		// 数据与度量：只读聚合指标，登录用户自服务可见，不依赖权限组配置。
		{Path: "/api/metrics/*", Method: "GET"},
		// CLI 登录 token 签发属于已登录用户的自服务能力，handler 层已校验 uid。
		{Path: "/api/nexus/cli-login-token", Method: "POST"},
		// 协作群（REQ-3933）：对已登录用户可见的需求 / 项目做建群、绑群、解绑等自服务操作，
		// 不依赖权限组配置。否则未绑定权限组的普通用户会在中间件层被拦成 403 —— 写方法
		// 既不在 permission_items 里登记，也不被配置白名单的 `/* GET` 覆盖。
		{Path: "/api/lark-chats", Method: "*"},
		{Path: "/api/lark-chats/*", Method: "*"},
		// 评论同步由业务层校验动态作者、对象可见性及当前绑定。
		{Path: "/api/activity/items/*/*/collab-sync", Method: http.MethodPost},
	}

	for _, item := range defaultWhitelist {
		methodMatch := item.Method == "*" || item.Method == httpMethod
		if !methodMatch {
			continue
		}
		if item.Path == apiPath || matchPathWithWildcard(item.Path, apiPath) {
			return true
		}
	}
	return false
}

// Workflow 写入是登录用户的自服务能力：新建只能是个人级，编辑、删除、
// 发布由 handler 校验 owner_user_id，升级共享级别还需管理员身份。
// 仅匹配当前已注册的具体路由，避免将未来的嵌套管理接口一并放开。
func isWorkflowSelfServiceAPI(apiPath, httpMethod string) bool {
	parts := strings.Split(apiPath, "/")
	if len(parts) == 3 && parts[0] == "" && parts[1] == "api" && parts[2] == "workflows" {
		return httpMethod == http.MethodPost
	}
	if len(parts) == 4 && parts[0] == "" && parts[1] == "api" && parts[2] == "workflows" && parts[3] != "" {
		return httpMethod == http.MethodPut || httpMethod == http.MethodDelete
	}
	if len(parts) == 5 && parts[0] == "" && parts[1] == "api" && parts[2] == "workflows" && parts[3] != "" && parts[4] == "publish" {
		return httpMethod == http.MethodPost
	}
	return len(parts) == 5 && parts[0] == "" && parts[1] == "api" && parts[2] == "user" &&
		parts[3] == "workflow-favorites" && parts[4] != "" &&
		(httpMethod == http.MethodPut || httpMethod == http.MethodDelete)
}

// checkPermissionFromDB 通过数据库查询权限（拆分查询，避免 4 表联查）
// 查询逻辑：
// 1. 查用户在该空间下的用户组
// 2. 查用户组有权限的权限组
// 3. 查权限组包含的权限项
// 4. 检查是否包含目标接口
func (v *APIPermissionValidator) checkPermissionFromDB(
	ctx context.Context, userID, apiPath, httpMethod string, vc *ValidatorContext) (bool, error) {

	// 从 vc.Data 中获取 space_id（如果有的话）
	spaceID, _ := vc.Data["space_id"].(string)

	// 步骤 1: 查询用户在该空间下的用户组 ID 列表
	var groupIDs []string
	var err error

	if spaceID != "" {
		// 如果有 space_id，查询该空间下的用户组
		groupIDs, err = v.svcCtx.UserGroupMembersModel.FindUserGroupIDsBySpace(ctx, userID, spaceID)
		if err != nil {
			return false, fmt.Errorf("find user groups by space failed: %w", err)
		}
	} else {
		// 如果没有 space_id，查询所有用户组
		groupIDs, err = v.svcCtx.UserGroupMembersModel.FindUserGroupIDs(ctx, userID)
		if err != nil {
			return false, fmt.Errorf("find user groups failed: %w", err)
		}
	}

	// 如果用户不在任何用户组，直接返回无权限
	if len(groupIDs) == 0 {
		return false, nil
	}

	// 步骤 2: 查询用户组被授权的权限组 ID 列表
	// 注意：这里不限制 business_id，查询所有授权
	permissionGroupIDs, err := v.svcCtx.BusinessUserGroupPermissionsModel.
		FindPermissionGroupIDs(ctx, groupIDs)
	if err != nil {
		return false, fmt.Errorf("find permission groups failed: %w", err)
	}

	// 如果用户组没有被授权任何权限组，返回无权限
	if len(permissionGroupIDs) == 0 {
		return false, nil
	}

	// 步骤 3: 查询权限组包含的权限项 ID 列表
	permissionItemIDs, err := v.svcCtx.PermissionGroupItemsModel.
		FindPermissionItemIDs(ctx, permissionGroupIDs)
	if err != nil {
		return false, fmt.Errorf("find permission items failed: %w", err)
	}

	// 如果权限组没有包含任何权限项，返回无权限
	if len(permissionItemIDs) == 0 {
		return false, nil
	}

	// 用例域能力位（§4.0/§4.1）：按路由映射到权限键任一命中即过；
	// 同时把 CASE_VIEW 持有情况写入 vc，供拒绝口径分层（404 隐藏 vs 403 拒绝）。
	if keys := caseRequiredPermissionKeys(httpMethod, apiPath); len(keys) > 0 {
		hasPermission, err := v.svcCtx.PermissionItemsModel.HasAnyPermissionKey(ctx, permissionItemIDs, keys)
		if err != nil {
			return false, fmt.Errorf("check case permission keys failed: %w", err)
		}
		hasView := hasPermission && len(keys) == 1 && keys[0] == caseKeyView
		if !hasView {
			hasView, err = v.svcCtx.PermissionItemsModel.HasAnyPermissionKey(ctx, permissionItemIDs, []string{caseKeyView})
			if err != nil {
				return false, fmt.Errorf("check case view key failed: %w", err)
			}
		}
		vc.Data["case_has_view"] = hasView
		return hasPermission, nil
	}

	// Agent protocol routes first reuse the exact permission boundary of their
	// existing Web/API counterpart. This is a one-way adapter: Web routes never
	// depend on Agent routes or Agent permission items.
	if platformMethod, platformPath, ok := equivalentPlatformPermissionRoute(httpMethod, apiPath); ok {
		hasPermission, err := v.svcCtx.PermissionItemsModel.
			HasPermission(ctx, permissionItemIDs, platformPath, platformMethod)
		if err != nil {
			return false, fmt.Errorf("check equivalent platform permission failed: %w", err)
		}
		if hasPermission {
			return true, nil
		}
	}

	// Stable platform keys are a compatibility fallback for composite Agent
	// operations whose Web authorization is represented by an existing platform
	// capability rather than a dedicated route permission. AGENT_* keys are
	// route catalog records only and are never consulted here.
	if platformKeys := agentmcp.RequiredPlatformPermissionKeys(httpMethod, apiPath); len(platformKeys) > 0 {
		hasPermission, err := v.svcCtx.PermissionItemsModel.HasAnyPermissionKey(ctx, permissionItemIDs, platformKeys)
		if err != nil {
			return false, fmt.Errorf("check mapped platform permission failed: %w", err)
		}
		return hasPermission, nil
	}
	if _, _, ok := equivalentPlatformPermissionRoute(httpMethod, apiPath); ok {
		return false, nil
	}
	// A newly added private Agent route must declare an existing platform
	// permission boundary before it can be authorized. Never fall back to an
	// independently granted AGENT_* permission item.
	if strings.HasPrefix(apiPath, "/api/agent/") {
		return false, nil
	}

	// 步骤 4: 检查是否包含目标接口
	hasPermission, err := v.svcCtx.PermissionItemsModel.
		HasPermission(ctx, permissionItemIDs, apiPath, httpMethod)
	if err != nil {
		return false, fmt.Errorf("check permission failed: %w", err)
	}

	return hasPermission, nil
}

// equivalentPlatformPermissionRoute keeps adapter routes on an existing
// platform permission boundary. Translation routes deliberately reuse the
// requirement detail permissions instead of introducing independently granted
// permission items: list=GET (view), link/unlink=PATCH (edit).
func equivalentPlatformPermissionRoute(httpMethod, apiPath string) (string, string, bool) {
	if platformMethod, platformPath, ok := agentmcp.EquivalentPlatformRoute(httpMethod, apiPath); ok {
		return platformMethod, platformPath, true
	}

	parts := strings.Split(strings.Trim(apiPath, "/"), "/")
	if len(parts) == 5 && parts[0] == "api" && parts[1] == "projects" && parts[2] != "" && parts[3] == "statistics" && parts[4] == "metrics" && httpMethod == http.MethodGet {
		return http.MethodGet, "/api/projects/:id", true
	}
	if len(parts) >= 5 && parts[0] == "api" && parts[1] == "projects" && parts[2] != "" && parts[3] == "statistics" && parts[4] == "boards" {
		switch {
		case len(parts) == 6 && parts[5] != "" && httpMethod == http.MethodDelete:
			return http.MethodPatch, "/api/projects/:id", true
		case len(parts) == 5 && httpMethod == http.MethodGet:
			return http.MethodGet, "/api/projects/:id", true
		case len(parts) == 5 && (httpMethod == http.MethodPut || httpMethod == http.MethodPatch):
			return http.MethodPatch, "/api/projects/:id", true
		}
	}
	if len(parts) >= 4 && parts[0] == "api" && parts[1] == "projects" && parts[3] == "collaboration-businesses" {
		if (len(parts) == 4 || (len(parts) == 6 && parts[5] == "candidates")) && httpMethod == http.MethodGet {
			return http.MethodGet, "/api/projects/:id/members", true
		}
		if (len(parts) == 5 && (httpMethod == http.MethodPost || httpMethod == http.MethodDelete)) ||
			(len(parts) == 7 && parts[5] == "roles" && (httpMethod == http.MethodPut || httpMethod == http.MethodDelete)) {
			return http.MethodPatch, "/api/projects/:id/members", true
		}
	}
	if len(parts) >= 4 && parts[0] == "api" && strings.TrimSpace(parts[2]) != "" {
		if len(parts) == 4 && parts[3] == "tags" && httpMethod == http.MethodPut {
			switch parts[1] {
			case "requirements":
				return http.MethodPatch, "/api/requirements/:id", true
			case "bugs":
				return http.MethodPatch, "/api/bugs/:id", true
			}
		}
		if parts[1] == "bugs" && parts[3] == "documents" {
			if httpMethod == http.MethodGet {
				return http.MethodGet, "/api/bugs/:id", true
			}
			return http.MethodPatch, "/api/bugs/:id", true
		}
	}
	if len(parts) >= 4 && parts[0] == "api" && parts[1] == "requirements" && strings.TrimSpace(parts[2]) != "" {
		if parts[3] == "translation-orders" {
			if len(parts) == 4 && httpMethod == http.MethodGet {
				return http.MethodGet, "/api/requirements/:id", true
			}
			if len(parts) == 5 && strings.TrimSpace(parts[4]) != "" &&
				(httpMethod == http.MethodPut || httpMethod == http.MethodDelete) {
				return http.MethodPatch, "/api/requirements/:id", true
			}
		}
	}
	return "", "", false
}

// matchPathWithWildcard 支持通配符的路径匹配。
// pattern 中的 * 可匹配任意单段路径（不含 /），** 可匹配多段路径。
// 同时保持原有前缀匹配行为：pattern 以 * 结尾时匹配以该前缀开头的路径。
func matchPathWithWildcard(pattern, actualPath string) bool {
	// 前缀匹配：pattern 以 * 结尾且中间不含 *
	if strings.HasSuffix(pattern, "*") && !strings.Contains(strings.TrimSuffix(pattern, "*"), "*") {
		prefix := strings.TrimSuffix(pattern, "*")
		return strings.HasPrefix(actualPath, prefix)
	}
	// 使用 path.Match 支持中间通配符
	matched, err := path.Match(pattern, actualPath)
	return err == nil && matched
}
