package extractor

import (
	"context"
	"net/http"
)

// DirectSpaceIDExtractor 第一级：直接从参数获取空间 ID
type DirectSpaceIDExtractor struct {
	baseExtractor
}

// Extract 从请求参数中提取空间 ID
// 支持驼峰命名（spaceId）和下划线命名（space_id）
// 支持从 URL 路径、Query 参数、JSON Body 中提取
func (e *DirectSpaceIDExtractor) Extract(ctx context.Context, r *http.Request) string {
	// 使用通用参数提取工具函数
	// 按优先级：URL 路径 -> Query 参数 -> JSON Body
	spaceID := extractParamFromRequest(r, "spaceId", "space_id")
	if spaceID != "" {
		return spaceID
	}

	// 降级：尝试从下一个提取器获取
	return e.extractNext(ctx, r)
}
