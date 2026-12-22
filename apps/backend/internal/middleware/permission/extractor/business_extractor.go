package extractor

import (
	"context"
	"net/http"

	"gateai_aicp/apps/backend/internal/repo"
)

// BusinessToSpaceIDExtractor 业务线 ID 转空间 ID
type BusinessToSpaceIDExtractor struct {
	baseExtractor
	spaceIDQueryRepo repo.SpaceIDQueryRepo
}

// Extract 从业务线 ID 提取空间 ID
func (e *BusinessToSpaceIDExtractor) Extract(ctx context.Context, r *http.Request) string {
	// 使用通用工具函数提取业务线 ID
	// 支持：URL 路径 -> Query 参数 -> JSON Body
	businessID := extractParamFromRequest(r, "businessId", "business_id")
	if businessID != "" {
		spaceID, err := e.spaceIDQueryRepo.GetSpaceIDByBusinessID(ctx, businessID)
		if err == nil && spaceID != "" {
			return spaceID
		}
	}
	return e.extractNext(ctx, r)
}
