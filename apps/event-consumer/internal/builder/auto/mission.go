package auto

import (
	"context"
	"fmt"
	"strings"

	"gateai_aicp/apps/event-consumer/internal/builder"
)

func init() {
	builder.Register("mission", buildMission)
}

func buildMission(ctx context.Context, bctx *builder.BuilderContext, missionID, eventType string, base map[string]any) (map[string]any, error) {
	if eventType == "mission.deleted" {
		return base, nil
	}
	type member struct {
		UserID   string `json:"userId"`
		RoleKey  string `json:"roleKey"`
		Username string `json:"username,omitempty"`
	}
	members := make([]member, 0)
	if err := bctx.DB.WithContext(ctx).Table("mission_members AS mm").
		Select("mm.user_id, LOWER(mm.member_type) AS role_key, u.username").
		Joins("LEFT JOIN users AS u ON u.id = mm.user_id AND u.deleted_at IS NULL").
		Where("mm.mission_id = ? AND mm.deleted_at IS NULL", missionID).
		Order("mm.member_type, mm.user_id").
		Scan(&members).Error; err != nil {
		return nil, fmt.Errorf("load Mission members: %w", err)
	}
	if creatorID := strings.TrimSpace(stringValue(base["creatorId"])); creatorID != "" {
		members = append(members, member{UserID: creatorID, RoleKey: "creator", Username: stringValue(base["creatorName"])})
	}
	base["members"] = members
	return base, nil
}
