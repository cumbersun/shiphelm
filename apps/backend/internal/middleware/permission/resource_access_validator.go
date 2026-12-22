package permission

import (
	"context"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
)

// ResourceAccessValidator 资源访问校验器
// 负责校验用户对具体资源（空间/项目/需求/卡片）的访问权限
//
// 依赖：
// - BusinessIsolationValidator 注入的 authorized_space_ids
//
// 校验逻辑：
// 1. 从请求中提取资源 ID（space_id, project_id, requirement_id, cardId）
// 2. 验证资源所属空间是否在 authorized_space_ids 中
// 3. 如果不在授权范围内，拒绝访问
//
// 注意：此校验器对所有 HTTP 方法生效（GET/POST/PUT/DELETE）
type ResourceAccessValidator struct {
	svcCtx *svc.ServiceContext
}

// NewResourceAccessValidator 创建资源访问校验器
func NewResourceAccessValidator(svcCtx *svc.ServiceContext) *ResourceAccessValidator {
	return &ResourceAccessValidator{
		svcCtx: svcCtx,
	}
}

func (v *ResourceAccessValidator) Name() string {
	return "resource_access"
}

func (v *ResourceAccessValidator) ShouldSkip(ctx context.Context, r *http.Request, vc *ValidatorContext) bool {
	if r != nil && r.URL != nil && (isAcceptanceSnapshotReadAPI(r.URL.Path, r.Method) || isAcceptanceManagementAPI(r.URL.Path, r.Method)) {
		return true
	}
	// 系统管理员跳过（系统管理员拥有所有权限）
	if isAdmin, ok := vc.Data["is_system_admin"].(bool); ok && isAdmin {
		return true
	}
	// Skill 删除走业务层 owner/admin 二次校验；这里跳过资源层空间拦截，
	// 保障创建者可删除自己上传的 skill（包括历史无空间绑定数据）。
	if r != nil && r.Method == http.MethodDelete && matchPathWithWildcard("/api/spaces/*/skill-management/skills/*", r.URL.Path) {
		return true
	}

	// 空间管理员和普通员工都不跳过
	// 因为需要在 Validate 中用 authorized_space_ids 进行校验
	// 用户可能同时拥有多个角色，需要严格校验资源访问权限
	return false
}

func (v *ResourceAccessValidator) Validate(ctx context.Context, r *http.Request, userID string, vc *ValidatorContext) (bool, error) {
	// 从请求中提取需要校验的资源
	resources := v.extractResources(r)
	if len(resources) == 0 {
		// 没有资源 ID，跳过校验
		return true, nil
	}

	// 获取业务线隔离校验器注入的权限数据
	// 注意：不强制要求存在，因为某些接口可能不需要空间概念
	authorizedSpaceIDs, hasSpaceIDs := vc.Data["authorized_space_ids"].([]string)

	// 如果用户没有任何授权空间（空切片），说明业务线隔离校验器已经计算过但结果为空
	// 这种情况应该拒绝访问（除非是系统管理员，但系统管理员已在 ShouldSkip 跳过）
	if hasSpaceIDs && len(authorizedSpaceIDs) == 0 {
		logx.WithContext(ctx).Errorf("[resource_access] user=%s has no authorized spaces", userID)
		return false, nil
	}

	// 逐个校验资源
	for _, resource := range resources {
		switch resource.Type {
		case "space":
			// 校验空间 ID
			if hasSpaceIDs && len(authorizedSpaceIDs) > 0 {
				if !v.containsString(authorizedSpaceIDs, resource.ID) {
					logx.WithContext(ctx).Errorf("[resource_access] space access denied, user=%s, space_id=%s",
						userID, resource.ID)
					return false, nil
				}
			}
			// 如果没有 hasSpaceIDs，说明这个接口不需要空间校验，直接通过

		case "project":
			// 校验项目所属空间
			projectID := resource.ID
			project, err := v.svcCtx.ProjectRepo.Get(ctx, projectID)
			if err != nil {
				return false, err
			}
			if hasSpaceIDs && len(authorizedSpaceIDs) > 0 {
				if !v.containsString(authorizedSpaceIDs, project.SpaceID) {
					logx.WithContext(ctx).Errorf("[resource_access] project access denied, user=%s, project_id=%s, space_id=%s",
						userID, resource.ID, project.SpaceID)
					return false, nil
				}
			} else {
				// 没有授权空间列表，拒绝访问
				logx.WithContext(ctx).Errorf("[resource_access] no authorized spaces for project, user=%s, project_id=%s",
					userID, resource.ID)
				return false, nil
			}

			/*case "requirement":
				// 校验需求所属空间
				requirementID := resource.ID
				requirement, err := v.svcCtx.RequirementRepo.GetByID(ctx, requirementID)
				if err != nil {
					return false, errors.Wrap(err, "failed to get requirement")
				}
				if hasSpaceIDs && len(authorizedSpaceIDs) > 0 {
					if !v.containsString(authorizedSpaceIDs, requirement.SpaceID) {
						logx.WithContext(ctx).Errorf("[resource_access] requirement access denied, user=%s, requirement_id=%s, space_id=%s",
							userID, resource.ID, requirement.SpaceID)
						return false, nil
					}
				} else {
					logx.WithContext(ctx).Errorf("[resource_access] no authorized spaces for requirement, user=%s, requirement_id=%s",
						userID, resource.ID)
					return false, nil
				}

			case "card":
				// 校验卡片所属需求/项目/空间
				// TODO: 根据实际业务逻辑实现卡片的空间归属校验
				cardID := resource.ID
				card, err := v.svcCtx.CardRepo.GetByID(ctx, cardID)
				if err != nil {
					return false, errors.Wrap(err, "failed to get card")
				}
				// 假设卡片关联需求，需求关联空间
				if card.RequirementID != "" {
					requirement, err := v.svcCtx.RequirementRepo.GetByID(ctx, card.RequirementID)
					if err != nil {
						return false, errors.Wrap(err, "failed to get card requirement")
					}
					if hasSpaceIDs && len(authorizedSpaceIDs) > 0 {
						if !v.containsString(authorizedSpaceIDs, requirement.SpaceID) {
							logx.WithContext(ctx).Errorf("[resource_access] card access denied, user=%s, card_id=%s, space_id=%s",
								userID, resource.ID, requirement.SpaceID)
							return false, nil
						}
					} else {
						logx.WithContext(ctx).Errorf("[resource_access] no authorized spaces for card, user=%s, card_id=%s",
							userID, resource.ID)
						return false, nil
					}
				}*/
		}
	}

	return true, nil
}

// containsString 判断字符串切片是否包含某个值
func (v *ResourceAccessValidator) containsString(slice []string, val string) bool {
	for _, v := range slice {
		if v == val {
			return true
		}
	}
	return false
}

// extractResources 从请求中提取资源 ID
func (v *ResourceAccessValidator) extractResources(r *http.Request) []ResourceCheck {
	var resources []ResourceCheck

	// 从 Path/Query 中提取各种资源 ID
	if spaceID := getPathOrQueryParam(r, "space_id"); spaceID != "" {
		resources = append(resources, ResourceCheck{Type: "space", ID: spaceID})
	}
	if projectID := getPathOrQueryParam(r, "project_id"); projectID != "" {
		resources = append(resources, ResourceCheck{Type: "project", ID: projectID})
	}
	if requirementID := getPathOrQueryParam(r, "id"); requirementID != "" {
		// 根据路径判断是需求还是项目
		if strings.Contains(r.URL.Path, "/requirements/") {
			resources = append(resources, ResourceCheck{Type: "requirement", ID: requirementID})
		} else if strings.Contains(r.URL.Path, "/projects/") {
			resources = append(resources, ResourceCheck{Type: "project", ID: requirementID})
		}
	}
	if cardID := getPathOrQueryParam(r, "cardId"); cardID != "" {
		resources = append(resources, ResourceCheck{Type: "card", ID: cardID})
	}

	return resources
}

// getPathOrQueryParam 获取 Path 或 Query 参数
func getPathOrQueryParam(r *http.Request, key string) string {
	// go-zero 会自动将 Path 参数放入 Query
	if val := r.URL.Query().Get(key); val != "" {
		return strings.TrimSpace(val)
	}
	return ""
}

// ResourceCheck 资源检查项
type ResourceCheck struct {
	Type string // 资源类型：space/project/requirement/card
	ID   string // 资源 ID
}
