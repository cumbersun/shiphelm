package extractor

import (
	"context"
	"net/http"

	"gateai_aicp/apps/backend/internal/repo"
)

// UserGroupToSpaceIDExtractor 用户组 ID 转空间 ID
type UserGroupToSpaceIDExtractor struct {
	baseExtractor
	spaceIDQueryRepo repo.SpaceIDQueryRepo
}

// Extract 从用户组 ID 提取空间 ID
func (e *UserGroupToSpaceIDExtractor) Extract(ctx context.Context, r *http.Request) string {
	// 使用通用工具函数提取用户组 ID
	// 支持：URL 路径 -> Query 参数 -> JSON Body
	userGroupID := extractParamFromRequest(r, "userGroupId", "user_group_id")
	if userGroupID != "" {
		spaceID, err := e.spaceIDQueryRepo.GetSpaceIDByUserGroupID(ctx, userGroupID)
		if err == nil && spaceID != "" {
			return spaceID
		}
	}
	return e.extractNext(ctx, r)
}
