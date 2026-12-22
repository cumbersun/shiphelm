package logic

import "strings"

// resolveRequirementCreateOwnershipSpaceID 创建需求时的归属空间：
// 优先主导业务线所属空间，没有才回退请求里的 spaceId。
func resolveRequirementCreateOwnershipSpaceID(leadBusinessSpaceID, requestSpaceID string) string {
	if spaceID := strings.TrimSpace(leadBusinessSpaceID); spaceID != "" {
		return spaceID
	}
	return strings.TrimSpace(requestSpaceID)
}
