package auto

import (
	"context"

	"gateai_aicp/apps/event-consumer/internal/builder"
)

func init() {
	builder.Register("space", buildSpace)
}

func buildSpace(
	_ context.Context,
	bctx *builder.BuilderContext,
	resourceID string,
	_ string,
	base map[string]any,
) (map[string]any, error) {
	type adminRow struct {
		UserID     string
		UserKey    string
		Username   string
		AvatarURL  string
		Department string
	}
	var admins []adminRow
	if err := bctx.DB.Table("user_groups ug").
		Select("u.id AS user_id, u.user_key, u.username, u.avatar_url, u.department").
		Joins("JOIN user_group_members ugm ON ugm.user_group_id = ug.id AND ugm.deleted_at IS NULL").
		Joins("JOIN users u ON u.id = ugm.user_id AND u.deleted_at IS NULL").
		Where("ug.space_id = ? AND ug.group_type = 'SPACE_ADMIN' AND ug.deleted_at IS NULL", resourceID).
		Order("ug.created_at ASC, ugm.joined_at ASC").
		Scan(&admins).Error; err != nil {
		return nil, err
	}
	adminPayload := make([]map[string]any, 0, len(admins))
	for _, admin := range admins {
		adminPayload = append(adminPayload, map[string]any{
			"userId":     admin.UserID,
			"userKey":    admin.UserKey,
			"username":   admin.Username,
			"avatarUrl":  admin.AvatarURL,
			"department": admin.Department,
		})
	}
	base["spaceAdmins"] = adminPayload
	return base, nil
}
