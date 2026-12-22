package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/model"
	"gorm.io/gorm"
)

// List projections expose only the latest result of already-published tasks;
// role decisions, assignment diagnostics and snapshots remain private.
func loadPublishedMissionAcceptanceResults(ctx context.Context, db *gorm.DB, missions []*model.Mission) (map[string]*string, error) {
	out := map[string]*string{}
	var ids []string
	for _, m := range missions {
		if m != nil && m.TaskType == "acceptance" {
			ids = append(ids, m.ID)
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	var rows []struct {
		MissionID string
		Result    *string
	}
	err := db.WithContext(ctx).Table("mission_acceptance_records ar").Select("ar.mission_id,ar.result").Joins("JOIN missions m ON m.id=ar.mission_id AND m.deleted_at IS NULL AND m.task_type='acceptance'").Where("ar.mission_id IN ?", ids).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.MissionID] = row.Result
	}
	return out, nil
}
