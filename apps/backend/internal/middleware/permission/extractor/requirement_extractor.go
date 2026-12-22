package extractor

import (
	"context"
	"net/http"

	"gateai_aicp/apps/backend/internal/model"
)

// RequirementToSpaceIDExtractor 第三级：需求 ID 转空间 ID
type RequirementToSpaceIDExtractor struct {
	baseExtractor
	requirementsModel model.RequirementsModel
}

// Extract 从需求 ID 提取空间 ID
// 链路：需求 -> 项目 -> 空间
func (e *RequirementToSpaceIDExtractor) Extract(ctx context.Context, r *http.Request) string {
	// 使用通用工具函数提取需求 ID
	// 支持：URL 路径 -> Query 参数 -> JSON Body
	requirementID := extractParamFromRequest(r, "requirementId", "requirement_id")
	if requirementID != "" {
		// 通过需求 ID 查询空间 ID
		spaceID, err := e.requirementsModel.GetSpaceIDByRequirementID(ctx, requirementID)
		if err == nil && spaceID != "" {
			return spaceID
		}
	}

	// 降级：尝试从下一个提取器获取
	return e.extractNext(ctx, r)
}
