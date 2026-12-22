package auto

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"gateai_aicp/apps/event-consumer/internal/builder"
)

func init() {
	builder.Register("activity", buildActivity)
}

func buildActivity(
	ctx context.Context,
	bctx *builder.BuilderContext,
	resourceID string,
	_ string,
	base map[string]any,
) (map[string]any, error) {
	result := make(map[string]any, len(base)+8)
	for key, value := range base {
		result[key] = value
	}

	request := decodeActivityJSON(base["_requestBody"])
	response := decodeActivityJSON(base["_responseBody"])
	data := activityData(response)
	if item, ok := data["item"].(map[string]any); ok {
		data = item
	} else if reply, ok := data["reply"].(map[string]any); ok {
		data = reply
	}
	for key, value := range data {
		result[key] = value
	}
	for key, value := range request {
		if _, exists := result[key]; !exists {
			result[key] = value
		}
	}

	if activityStringValue(result["id"]) == "" {
		result["id"] = resourceID
	}
	if activityStringValue(result["itemType"]) == "" {
		result["itemType"] = activityItemTypeFromResource(base["_resource"])
	}
	if activityStringValue(result["objectType"]) == "" {
		result["objectType"] = activityStringValue(request["objectType"])
	}
	if activityStringValue(result["objectId"]) == "" {
		result["objectId"] = activityStringValue(request["objectId"])
	}
	if result["deleted"] == nil && activityStringValue(result["deletedAt"]) != "" {
		result["deleted"] = true
	}

	objectType := strings.TrimSpace(activityStringValue(result["objectType"]))
	objectID := strings.TrimSpace(activityStringValue(result["objectId"]))
	if objectID != "" {
		switch objectType {
		case "requirement":
			result["requirementId"] = objectID
		case "task":
			result["taskId"] = objectID
		case "project":
			result["projectId"] = objectID
		case "bug":
			result["bugId"] = objectID
		}
	}
	if strings.EqualFold(objectType, "requirement") && objectID != "" {
		spaceID := firstActivityString(result, "spaceId", "spaceID", "codriveSpaceId", "externalWorkspaceId", "workspaceId")
		if spaceID == "" {
			var err error
			spaceID, err = resolveRequirementSpaceID(ctx, bctx, objectID)
			if err != nil {
				return nil, fmt.Errorf("resolve space for requirement %q: %w", objectID, err)
			}
		}
		if spaceID != "" {
			result["spaceId"] = spaceID
		}
	}
	if strings.EqualFold(objectType, "bug") && objectID != "" {
		spaceID := firstActivityString(result, "spaceId", "spaceID", "codriveSpaceId", "externalWorkspaceId", "workspaceId")
		if spaceID == "" {
			var err error
			spaceID, err = resolveBugSpaceID(ctx, bctx, objectID)
			if err != nil {
				return nil, fmt.Errorf("resolve space for bug %q: %w", objectID, err)
			}
		}
		if spaceID != "" {
			result["spaceId"] = spaceID
		}
	}
	return result, nil
}

func resolveRequirementSpaceID(ctx context.Context, bctx *builder.BuilderContext, requirementID string) (string, error) {
	if bctx == nil || bctx.DB == nil || requirementID == "" {
		return "", nil
	}

	var row struct {
		SpaceID string `gorm:"column:space_id"`
	}
	result := bctx.DB.WithContext(ctx).
		Table("requirements AS r").
		Select("p.space_id").
		Joins("JOIN projects AS p ON p.id = r.project_id").
		Where("r.id = ? AND r.deleted_at IS NULL AND p.deleted_at IS NULL", requirementID).
		Limit(1).
		Scan(&row)
	if result.Error != nil {
		return "", result.Error
	}
	return strings.TrimSpace(row.SpaceID), nil
}

func resolveBugSpaceID(ctx context.Context, bctx *builder.BuilderContext, bugID string) (string, error) {
	if bctx == nil || bctx.DB == nil || bugID == "" {
		return "", nil
	}

	var row struct {
		SpaceID string `gorm:"column:space_id"`
	}
	result := bctx.DB.WithContext(ctx).
		Table("bugs").
		Select("space_id").
		Where("id = ? AND deleted_at IS NULL", bugID).
		Limit(1).
		Scan(&row)
	if result.Error != nil {
		return "", result.Error
	}
	return strings.TrimSpace(row.SpaceID), nil
}

func firstActivityString(values map[string]any, keys ...string) string {
	for _, key := range keys {
		if value := activityStringValue(values[key]); value != "" {
			return value
		}
	}
	return ""
}

func decodeActivityJSON(value any) map[string]any {
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return map[string]any{}
	}
	var decoded map[string]any
	if json.Unmarshal([]byte(text), &decoded) != nil {
		return map[string]any{}
	}
	return decoded
}

func activityData(response map[string]any) map[string]any {
	if data, ok := response["data"].(map[string]any); ok {
		return data
	}
	return response
}

func activityItemTypeFromResource(value any) string {
	switch strings.TrimSpace(activityStringValue(value)) {
	case "activityComment", "activity_comment":
		return "comment"
	case "activityTopic", "activity_topic":
		return "topic"
	case "activityReply", "activity_reply":
		return "reply"
	default:
		return ""
	}
}

func activityStringValue(value any) string {
	text, _ := value.(string)
	return strings.TrimSpace(text)
}
