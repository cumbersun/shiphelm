package permission

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/middleware/permission/extractor"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/google/uuid"
)

// RoleValidator 角色判定校验器
// 负责判断用户角色等级（系统管理员/空间管理员/普通成员）
type RoleValidator struct {
	svcCtx           *svc.ServiceContext
	spaceIDExtractor *extractor.SpaceIDExtractChain
}

// NewRoleValidator 创建角色判定校验器
func NewRoleValidator(svcCtx *svc.ServiceContext) *RoleValidator {
	return &RoleValidator{
		svcCtx: svcCtx,
		spaceIDExtractor: extractor.NewSpaceIDExtractChain(
			svcCtx.ProjectsModel,
			svcCtx.RequirementsModel,
			svcCtx.SpaceIDQueryRepo,
		),
	}
}

func (v *RoleValidator) Name() string {
	return "role"
}

func (v *RoleValidator) ShouldSkip(ctx context.Context, r *http.Request, vc *ValidatorContext) bool {
	// 角色判定必须执行（后续校验器依赖此结果）
	return false
}

func (v *RoleValidator) Validate(ctx context.Context, r *http.Request, userID string, vc *ValidatorContext) (bool, error) {
	// Step 1: 判断系统管理员
	isAdmin, err := v.checkSystemAdmin(ctx, userID)
	if err != nil {
		return false, fmt.Errorf("check system admin failed: %w", err)
	}
	vc.Data["is_system_admin"] = isAdmin

	// 如果是系统管理员，标记跳过后续所有权限校验
	if isAdmin {
		vc.SkipAllSubsequent = true
		vc.SkipReason = "SYSTEM_ADMIN_BYPASS"
		vc.Data["admin_bypass"] = true

		return true, nil
	}

	// Step 2: 判断空间管理员
	// 对于列表接口，检查用户是否有任何空间的管理员权限
	// 对于单资源接口，只检查该特定空间的权限
	spaceID := v.spaceIDExtractor.Extract(ctx, r)
	isOwner := false
	if spaceID != "" {
		isOwner, err = v.svcCtx.RoleAssignmentsModel.IsSpaceOwner(ctx, userID, spaceID)
		if err != nil {
			return false, fmt.Errorf("check space owner failed: %w", err)
		}
	}
	vc.Data["is_owner"] = isOwner

	if spaceID != "" {
		// 单资源接口：检查特定空间的权限
		isSpaceAdmin, err := v.checkSpaceAdmin(ctx, userID, spaceID)
		if err != nil {
			return false, fmt.Errorf("check space admin failed: %w", err)
		}
		vc.Data["is_space_admin"] = isSpaceAdmin
		vc.Data["space_id"] = spaceID

		if isSpaceAdmin {
			vc.Data["space_admin_bypass"] = true
		}
	} else {
		// 列表接口：检查用户是否有任何空间的管理员权限
		// 这样 BusinessIsolationValidator 才能正确计算权限范围
		hasAnySpaceAdminRole, err := v.checkHasAnySpaceAdminRole(ctx, userID)
		if err != nil {
			return false, fmt.Errorf("check has any space admin role failed: %w", err)
		}
		vc.Data["is_space_admin"] = hasAnySpaceAdminRole
	}

	// Step 3: 注入用户角色 category 对应的 role_id 列表（供 Skill 管理等场景使用）
	roleIDs, err := v.resolveCategoryRoleIDs(ctx, userID)
	if err != nil {
		return false, fmt.Errorf("resolve category role ids failed: %w", err)
	}
	vc.Data["category_role_ids"] = roleIDs

	return true, nil
}

// resolveCategoryRoleIDs 通过 user_roles → roles 获取用户所有角色的 category，
// 再反查 roles 获取这些 category 下所有 role_id（去重），返回去重后的 role_id 列表。
func (v *RoleValidator) resolveCategoryRoleIDs(ctx context.Context, userID string) ([]string, error) {
	if v.svcCtx == nil || v.svcCtx.DefaultDB == nil {
		return nil, nil
	}

	// 1) 获取用户当前角色的所有 category（去重）
	type categoryRow struct {
		Category string `gorm:"column:category"`
	}
	var categories []categoryRow
	if err := v.svcCtx.DefaultDB.WithContext(ctx).
		Table("user_roles ur").
		Select("distinct r.category").
		Joins("JOIN roles r ON r.id = ur.role_id AND r.deleted_at IS NULL AND r.status = 'ACTIVE'").
		Where("ur.user_id = ? AND ur.deleted_at IS NULL AND r.category IS NOT NULL AND r.category != ''", userID).
		Scan(&categories).Error; err != nil {
		return nil, err
	}

	if len(categories) == 0 {
		return nil, nil
	}

	// 提取 category 值
	catValues := make([]string, 0, len(categories))
	for _, c := range categories {
		catValues = append(catValues, c.Category)
	}

	// 2) 反查 roles 表，获取所有同 category 的 role_id
	type roleIDRow struct {
		RoleID string `gorm:"column:role_id"`
	}
	var roleIDs []roleIDRow
	if err := v.svcCtx.DefaultDB.WithContext(ctx).
		Table("roles").
		Select("id as role_id").
		Where("category IN ? AND deleted_at IS NULL AND status = 'ACTIVE'", catValues).
		Scan(&roleIDs).Error; err != nil {
		return nil, err
	}

	out := make([]string, 0, len(roleIDs))
	for _, r := range roleIDs {
		id := strings.TrimSpace(r.RoleID)
		if id == "" {
			continue
		}
		if _, err := uuid.Parse(id); err != nil {
			continue
		}
		out = append(out, id)
	}
	return out, nil
}

// checkSystemAdmin 检查用户是否是系统管理员
func (v *RoleValidator) checkSystemAdmin(ctx context.Context, userID string) (bool, error) {
	return v.svcCtx.RoleAssignmentsModel.IsSystemAdmin(ctx, userID)
}

// checkHasAnySpaceAdminRole 检查用户是否有任何空间的管理员权限
// 用于列表接口的权限判定
func (v *RoleValidator) checkHasAnySpaceAdminRole(ctx context.Context, userID string) (bool, error) {
	// 查询用户是否在任何空间管理员组中
	// 路径：user -> user_group_members -> role_assignments(SPACE_ADMIN)
	var count int64
	err := v.svcCtx.DefaultDB.WithContext(ctx).
		Table("user_group_members ugm").
		Joins("JOIN role_assignments ra ON ra.user_group_id = ugm.user_group_id").
		Where("ugm.user_id = ? AND ugm.deleted_at IS NULL AND ra.role_type = 'SPACE_ADMIN' AND ra.deleted_at IS NULL", userID).
		Count(&count).Error
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// checkSpaceAdmin 检查用户是否是指定空间的管理员
func (v *RoleValidator) checkSpaceAdmin(ctx context.Context, userID, spaceID string) (bool, error) {
	return v.svcCtx.RoleAssignmentsModel.IsSpaceAdmin(ctx, userID, spaceID)
}
