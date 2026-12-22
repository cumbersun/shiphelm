package extractor

import (
	"context"
	"net/http"

	"gateai_aicp/apps/backend/internal/repo"
)

// PermissionGroupToSpaceIDExtractor 权限组 ID 转空间 ID
type PermissionGroupToSpaceIDExtractor struct {
	baseExtractor
	spaceIDQueryRepo repo.SpaceIDQueryRepo
}

// Extract 从权限组 ID 提取空间 ID
func (e *PermissionGroupToSpaceIDExtractor) Extract(ctx context.Context, r *http.Request) string {
	// 使用通用工具函数提取权限组 ID
	// 支持：URL 路径 -> Query 参数 -> JSON Body
	permissionGroupID := extractParamFromRequest(r, "permissionGroupId", "permission_group_id")
	if permissionGroupID != "" {
		spaceID, err := e.spaceIDQueryRepo.GetSpaceIDByPermissionGroupID(ctx, permissionGroupID)
		if err == nil && spaceID != "" {
			return spaceID
		}
	}
	return e.extractNext(ctx, r)
}
