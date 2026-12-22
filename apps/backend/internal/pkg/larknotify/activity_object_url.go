package larknotify

import (
	"net/url"
	"strings"

	"gateai_aicp/apps/backend/internal/config"
)

const (
	// ActivityRequirementListPath 需求/任务飞书卡片跳转到需求列表页（抽屉深链）。
	ActivityRequirementListPath = "/project-space/requirements-v2"
	// ActivityRequirementListViewID 列表系统视图；与前端 requirements-v2 抽屉深链一致。
	ActivityRequirementListViewID = "requirements_system_mine_created"

	// ActivityItemIDQueryParam 动态区深链：评论/话题/回复 ID。
	ActivityItemIDQueryParam = "activityItemId"
	// ActivityItemTypeQueryParam 动态区深链：comment | topic | reply。
	ActivityItemTypeQueryParam = "activityItemType"
	// ActivityParentItemIDQueryParam 回复所在线程根 ID（comment/topic）。
	ActivityParentItemIDQueryParam = "activityParentItemId"
	// ActivityParentItemTypeQueryParam 回复所在线程根类型（comment/topic）。
	ActivityParentItemTypeQueryParam = "activityParentItemType"
)

// ActivityObjectLink 按业务对象拼飞书卡片跳转 URL 所需的标识。
type ActivityObjectLink struct {
	ObjectType    string
	ObjectID      string
	SpaceID       string
	RequirementID string
	WorkItemID    string
}

// ActivityItemAnchor 动态区条目深链参数（拼在实体详情 URL 的 query 上）。
type ActivityItemAnchor struct {
	ItemType       string
	ItemID         string
	ParentItemType string
	ParentItemID   string
}

// ActivityObjectURL 按动态对象类型拼详情深链。
//
//	BUG：        {BoardBaseURL}/project-space/bugs/{bugId}?spaceId={spaceId}
//	需求：        {BoardBaseURL}/project-space/requirements-v2?spaceId=...&viewId=requirements_system_mine_created&previewRequirementId=...
//	任务：        需求 URL + &workItemId=...
func ActivityObjectURL(cfg *config.Config, link ActivityObjectLink) string {
	if cfg == nil {
		return ""
	}
	base := strings.TrimSuffix(strings.TrimSpace(cfg.LarkNotify.BoardBaseURL), "/")
	if base == "" {
		return ""
	}
	objectID := strings.TrimSpace(link.ObjectID)
	spaceID := strings.TrimSpace(link.SpaceID)
	requirementID := strings.TrimSpace(link.RequirementID)
	workItemID := strings.TrimSpace(link.WorkItemID)

	switch strings.TrimSpace(link.ObjectType) {
	case "feedback":
		if objectID == "" || spaceID == "" {
			return ""
		}
		return base + "/project-space/feedbacks/" + url.PathEscape(objectID) + "?" + encodeQueryPairs([][2]string{{"spaceId", spaceID}})
	case "bug":
		if objectID == "" {
			return ""
		}
		return buildBugDetailURL(cfg, objectID, spaceID)
	case "requirement":
		if requirementID == "" {
			requirementID = objectID
		}
		return buildRequirementPreviewURL(base, spaceID, requirementID, "")
	case "task":
		if workItemID == "" {
			workItemID = objectID
		}
		return buildRequirementPreviewURL(base, spaceID, requirementID, workItemID)
	default:
		return ""
	}
}

func buildRequirementPreviewURL(base, spaceID, requirementID, workItemID string) string {
	if base == "" || requirementID == "" {
		return ""
	}
	pairs := [][2]string{
		{"spaceId", spaceID},
		{"viewId", ActivityRequirementListViewID},
		{"previewRequirementId", requirementID},
	}
	if workItemID != "" {
		pairs = append(pairs, [2]string{"workItemId", workItemID})
	}
	query := encodeQueryPairs(pairs)
	if query == "" {
		return ""
	}
	return base + ActivityRequirementListPath + "?" + query
}

func encodeQueryPairs(pairs [][2]string) string {
	parts := make([]string, 0, len(pairs))
	for _, pair := range pairs {
		key := strings.TrimSpace(pair[0])
		value := strings.TrimSpace(pair[1])
		if key == "" || value == "" {
			continue
		}
		parts = append(parts, url.QueryEscape(key)+"="+url.QueryEscape(value))
	}
	return strings.Join(parts, "&")
}

// AppendActivityItemAnchor 在实体详情 URL 上追加动态区定位 query。
func AppendActivityItemAnchor(rawURL string, anchor ActivityItemAnchor) string {
	base := strings.TrimSpace(rawURL)
	itemID := strings.TrimSpace(anchor.ItemID)
	itemType := strings.TrimSpace(anchor.ItemType)
	if base == "" || itemID == "" || itemType == "" {
		return base
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return base
	}
	query := parsed.Query()
	query.Set(ActivityItemIDQueryParam, itemID)
	query.Set(ActivityItemTypeQueryParam, itemType)
	parentType := strings.TrimSpace(anchor.ParentItemType)
	parentID := strings.TrimSpace(anchor.ParentItemID)
	if parentType != "" && parentID != "" {
		query.Set(ActivityParentItemTypeQueryParam, parentType)
		query.Set(ActivityParentItemIDQueryParam, parentID)
	}
	parsed.RawQuery = query.Encode()
	return parsed.String()
}
