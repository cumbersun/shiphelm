package extractor

import (
	"context"
	"net/http"

	"gateai_aicp/apps/backend/internal/model"
)

// CardToSpaceIDExtractor 第四级：卡片 ID 转空间 ID
type CardToSpaceIDExtractor struct {
	baseExtractor
	requirementsModel model.RequirementsModel
}

// Extract 从卡片 ID 提取空间 ID
// 链路：卡片 -> 需求 -> 项目 -> 空间
func (e *CardToSpaceIDExtractor) Extract(ctx context.Context, r *http.Request) string {
	// 使用通用工具函数提取卡片 ID
	// 支持：URL 路径 -> Query 参数 -> JSON Body
	cardID := extractParamFromRequest(r, "cardId", "card_id")
	if cardID != "" {
		// 通过卡片 ID 查询空间 ID
		spaceID, err := e.requirementsModel.GetSpaceIDByCardID(ctx, cardID)
		if err == nil && spaceID != "" {
			return spaceID
		}
	}

	// 降级：尝试从下一个提取器获取（如果还有更多提取器）
	return e.extractNext(ctx, r)
}
