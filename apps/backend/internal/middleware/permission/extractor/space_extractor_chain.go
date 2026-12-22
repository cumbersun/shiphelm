package extractor

import (
	"context"
	"net/http"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
)

// SpaceIDExtractChain 空间 ID 提取链（管理器）
type SpaceIDExtractChain struct {
	first SpaceIDExtractor
}

// NewSpaceIDExtractChain 创建空间 ID 提取链
// 按优先级构建责任链：
// 1. 直接获取 spaceId
// 2. 项目 ID 转空间 ID
// 3. 需求 ID 转空间 ID
// 4. 卡片 ID 转空间 ID
// 5. 任务 ID 转空间 ID（/api/tasks/:taskId/...）
// 6. 业务线 ID 转空间 ID
// 7. 用户组 ID 转空间 ID
// 8. 权限组 ID 转空间 ID
// 9. 模板 ID 转空间 ID
func NewSpaceIDExtractChain(
	projectsModel model.ProjectsModel,
	requirementsModel model.RequirementsModel,
	spaceIDQueryRepo repo.SpaceIDQueryRepo,
) *SpaceIDExtractChain {
	// 构建责任链
	direct := &DirectSpaceIDExtractor{}
	project := &ProjectToSpaceIDExtractor{projectsModel: projectsModel}
	requirement := &RequirementToSpaceIDExtractor{requirementsModel: requirementsModel}
	card := &CardToSpaceIDExtractor{requirementsModel: requirementsModel}

	// 新增的提取器（使用 SpaceIDQueryRepo）
	task := &TaskToSpaceIDExtractor{spaceIDQueryRepo: spaceIDQueryRepo}
	business := &BusinessToSpaceIDExtractor{spaceIDQueryRepo: spaceIDQueryRepo}
	userGroup := &UserGroupToSpaceIDExtractor{spaceIDQueryRepo: spaceIDQueryRepo}
	permissionGroup := &PermissionGroupToSpaceIDExtractor{spaceIDQueryRepo: spaceIDQueryRepo}
	template := &RequirementTemplateToSpaceIDExtractor{}

	// 连接责任链
	direct.SetNext(project).
		SetNext(requirement).
		SetNext(card).
		SetNext(task).
		SetNext(business).
		SetNext(userGroup).
		SetNext(permissionGroup).
		SetNext(template)

	return &SpaceIDExtractChain{first: direct}
}

// Extract 执行提取（从第一级开始，逐级降级）
func (c *SpaceIDExtractChain) Extract(ctx context.Context, r *http.Request) string {
	return c.first.Extract(ctx, r)
}
