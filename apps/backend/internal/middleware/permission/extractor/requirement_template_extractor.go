package extractor

import (
	"context"
	"net/http"
)

// RequirementTemplateToSpaceIDExtractor 需求模板 ID 转空间 ID
type RequirementTemplateToSpaceIDExtractor struct {
	baseExtractor
}

// Extract 从模板 ID 提取空间 ID
// 需求模板是全局共享资源，不属于任何空间，因此始终返回空并交给下一级提取器处理
func (e *RequirementTemplateToSpaceIDExtractor) Extract(ctx context.Context, r *http.Request) string {
	return e.extractNext(ctx, r)
}
