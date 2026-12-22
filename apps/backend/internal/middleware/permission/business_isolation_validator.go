package permission

import (
	"context"
	"net/http"
	"sync"

	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
)

// BusinessIsolationValidator 业务线数据隔离校验器
// 负责计算用户有权访问的业务线和空间 ID 列表，并注入到 ValidatorContext.Data 中
//
// 注入的数据：
// - authorized_business_ids: 用户有权访问的业务线 ID 列表
// - authorized_space_ids: 用户有权访问的空间 ID 列表
//
// 使用场景：
// 1. 列表查询：业务层使用 authorized_business_ids 进行 WHERE IN 过滤
// 2. 创建/更新：ResourceAccessValidator 使用 authorized_space_ids 验证目标资源归属
// 3. 删除：ResourceAccessValidator 使用 authorized_space_ids 验证被删除资源归属
// 4. 详情查询：ResourceAccessValidator 使用 authorized_space_ids 验证被查询资源归属
type BusinessIsolationValidator struct {
	svcCtx *svc.ServiceContext
}

// NewBusinessIsolationValidator 创建业务线隔离校验器
func NewBusinessIsolationValidator(svcCtx *svc.ServiceContext) *BusinessIsolationValidator {
	return &BusinessIsolationValidator{
		svcCtx: svcCtx,
	}
}

func (v *BusinessIsolationValidator) Name() string {
	return "business_isolation"
}

func (v *BusinessIsolationValidator) ShouldSkip(ctx context.Context, r *http.Request, vc *ValidatorContext) bool {
	// 系统管理员跳过（系统管理员拥有所有业务线的访问权限，不需要再计算）
	// 注意：系统管理员在 RoleValidator 中已设置 is_system_admin=true，并会跳过所有后续校验器
	if isAdmin, ok := vc.Data["is_system_admin"].(bool); ok && isAdmin {
		return true
	}

	// Skill 删除由业务层 owner/admin 校验；这里不参与空间范围判定，避免历史数据被拦截。
	if r != nil && r.Method == http.MethodDelete && matchPathWithWildcard("/api/spaces/*/skill-management/skills/*", r.URL.Path) {
		return true
	}

	// 所有 HTTP 方法都需要计算业务线权限范围：
	// - GET: 列表查询需要 authorized_business_ids/space_ids 进行 WHERE IN 过滤
	// - POST: 创建资源需要验证目标业务线是否在授权范围内
	// - PUT/PATCH: 更新资源需要验证目标业务线是否在授权范围内
	// - DELETE: 删除资源需要验证被删除资源所属业务线是否在授权范围内
	// 因此不应该按 HTTP 方法跳过，所有请求都需要注入权限数据

	return false
}

// Validate 计算并注入用户的业务线和空间权限
//
// 权限计算逻辑（并发执行）：
// 1. 系统管理员：获取所有业务线和空间 ID
// 2. 空间管理员：获取管理的空间 ID + 这些空间下的所有业务线 ID
// 3. 普通成员：获取参与的业务线 ID + 这些业务线关联的空间 ID
// 4. 默认空间：获取所有默认空间 ID + 关联的业务线 ID（所有用户首次登录可访问）
//
// 注意：此方法不直接校验权限，只负责注入权限数据
// 实际的资源访问校验由 ResourceAccessValidator 完成
func (v *BusinessIsolationValidator) Validate(ctx context.Context, r *http.Request, userID string, vc *ValidatorContext) (bool, error) {
	var (
		allBusinessIDs    []string
		allSpaceIDs       []string
		memberBusinessIDs []string
		managedSpaceIDs   []string
		crossSpaceIDs     []string
		wg                sync.WaitGroup
		mu                sync.Mutex
		firstErr          error
	)

	// 1. 系统管理员权限（并发获取）
	if isAdmin, ok := vc.Data["is_system_admin"].(bool); ok && isAdmin {
		wg.Add(1)
		go func() {
			defer wg.Done()
			businessIDs, err := v.svcCtx.BusinessScopeRepo.GetAllBusinessIDs(ctx)
			if err != nil {
				mu.Lock()
				firstErr = err
				mu.Unlock()
				return
			}
			spaceIDs, err := v.svcCtx.BusinessScopeRepo.GetAllSpaceIDs(ctx)
			if err != nil {
				mu.Lock()
				firstErr = err
				mu.Unlock()
				return
			}
			mu.Lock()
			allBusinessIDs = v.mergeStrings(allBusinessIDs, businessIDs)
			allSpaceIDs = v.mergeStrings(allSpaceIDs, spaceIDs)
			mu.Unlock()
		}()
	}

	// 2. 空间管理员权限（并发获取）
	if isSpaceAdmin, ok := vc.Data["is_space_admin"].(bool); ok && isSpaceAdmin {
		wg.Add(1)
		go func() {
			defer wg.Done()
			spaceIDs, err := v.svcCtx.BusinessScopeRepo.GetManagedSpaceIDs(ctx, userID)
			if err != nil {
				mu.Lock()
				firstErr = err
				mu.Unlock()
				return
			}
			businessIDs, err := v.svcCtx.BusinessScopeRepo.GetBusinessIDsBySpaceIDs(ctx, spaceIDs)
			if err != nil {
				mu.Lock()
				firstErr = err
				mu.Unlock()
				return
			}
			mu.Lock()
			managedSpaceIDs = v.mergeStrings(managedSpaceIDs, spaceIDs)
			allBusinessIDs = v.mergeStrings(allBusinessIDs, businessIDs)
			allSpaceIDs = v.mergeStrings(allSpaceIDs, spaceIDs)
			mu.Unlock()
		}()
	}

	// 3. 普通成员权限（并发获取）
	// 注意：即使有管理员角色，也可能需要普通员工的权限（比如跨空间协作）
	wg.Add(1)
	go func() {
		defer wg.Done()
		businessIDs, err := v.svcCtx.BusinessScopeRepo.GetBusinessIDsByUserID(ctx, userID)
		if err != nil {
			mu.Lock()
			firstErr = err
			mu.Unlock()
			return
		}
		spaceIDs, err := v.svcCtx.BusinessScopeRepo.GetSpaceIDsByBusinessIDs(ctx, businessIDs)
		if err != nil {
			mu.Lock()
			firstErr = err
			mu.Unlock()
			return
		}
		mu.Lock()
		memberBusinessIDs = v.mergeStrings(memberBusinessIDs, businessIDs)
		allBusinessIDs = v.mergeStrings(allBusinessIDs, businessIDs)
		allSpaceIDs = v.mergeStrings(allSpaceIDs, spaceIDs)
		mu.Unlock()
	}()

	// 4. 默认空间权限（并发获取）
	// 所有用户首次登录时可访问所有默认空间
	wg.Add(1)
	go func() {
		defer wg.Done()
		defaultSpaceIDs, err := v.svcCtx.BusinessScopeRepo.GetDefaultSpaceIDs(ctx)
		if err != nil {
			mu.Lock()
			// 记录错误但不阻塞主流程
			logx.WithContext(ctx).Errorf("[business_isolation] get default spaces failed, err=%v", err)
			mu.Unlock()
			return
		}
		// 获取默认空间关联的业务线（如果需要）
		var defaultBusinessIDs []string
		if len(defaultSpaceIDs) > 0 {
			defaultBusinessIDs, _ = v.svcCtx.BusinessScopeRepo.GetBusinessIDsBySpaceIDs(ctx, defaultSpaceIDs)
		}
		mu.Lock()
		allSpaceIDs = v.mergeStrings(allSpaceIDs, defaultSpaceIDs)
		allBusinessIDs = v.mergeStrings(allBusinessIDs, defaultBusinessIDs)
		mu.Unlock()
	}()

	wg.Wait()

	if firstErr != nil {
		return false, firstErr
	}

	// 5. 跨空间权限（串行获取，复用已计算好的 allBusinessIDs）
	// A 空间的需求跨空间选择了 B 空间的业务线，B 空间成员需要能看到 A 空间
	if v.svcCtx.CrossSpaceCache != nil && len(allBusinessIDs) > 0 {
		crossSpaceIDs = v.svcCtx.CrossSpaceCache.QuerySpaceIDs(ctx, allBusinessIDs)
		allSpaceIDs = v.mergeStrings(allSpaceIDs, crossSpaceIDs)
	}

	// 注入合并后的权限
	vc.Data["authorized_business_ids"] = allBusinessIDs
	vc.Data["authorized_space_ids"] = allSpaceIDs
	// 只包含通过 SPACE_ADMIN 授权实际管理的空间；不能混入普通成员或默认空间。
	vc.Data["managed_space_ids"] = managedSpaceIDs
	// OWNER 的空间配置只消费显式业务线授权，不把默认空间的公开可见业务线当作可维护范围。
	vc.Data["owner_authorized_business_ids"] = memberBusinessIDs

	// 记录日志，方便调试
	logx.WithContext(ctx).Infof("[business_isolation] user=%s, roles: system_admin=%v, space_admin=%v, business_count=%d, space_count=%d",
		userID, vc.Data["is_system_admin"], vc.Data["is_space_admin"], len(allBusinessIDs), len(allSpaceIDs))

	return true, nil
}

// mergeStrings 合并两个字符串切片并去重
func (v *BusinessIsolationValidator) mergeStrings(a, b []string) []string {
	set := make(map[string]struct{})
	for _, val := range a {
		if val != "" {
			set[val] = struct{}{}
		}
	}
	for _, val := range b {
		if val != "" {
			set[val] = struct{}{}
		}
	}
	result := make([]string, 0, len(set))
	for val := range set {
		result = append(result, val)
	}
	return result
}
