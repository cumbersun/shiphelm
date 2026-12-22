package extractor

import (
	"context"
	"net/http"

	"gateai_aicp/apps/backend/internal/model"
)

// ProjectToSpaceIDExtractor 第二级：项目 ID 转空间 ID
type ProjectToSpaceIDExtractor struct {
	baseExtractor
	projectsModel model.ProjectsModel
}

// Extract 从项目 ID 提取空间 ID
func (e *ProjectToSpaceIDExtractor) Extract(ctx context.Context, r *http.Request) string {
	// 使用通用工具函数提取项目 ID
	// 支持：URL 路径 -> Query 参数 -> JSON Body
	projectID := extractParamFromRequest(r, "projectId", "project_id")
	if projectID != "" {
		// 通过项目 ID 查询空间 ID
		spaceID, err := e.projectsModel.GetSpaceIDByProjectID(ctx, projectID)
		if err == nil && spaceID != "" {
			return spaceID
		}
	}

	// 降级：尝试从下一个提取器获取
	return e.extractNext(ctx, r)
}
