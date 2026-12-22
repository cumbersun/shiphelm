/**
 * @file apps/backend/internal/model/missions_board.go
 * @module backend/model
 * @description 工作台看板 missions 全量查询：OWNER 可见、快捷筛选、近 7 日完成窗，不翻页、不按空间隔离。
 * @owner totoro-wbe
 */
package model

import (
	"context"
	"fmt"
	"gorm.io/gorm"
	"strings"
	"time"
)

// 与 work-items 看板同一口径：ACTIVE + FINAL 交付物存在则进入待完成。
const boardMissionFinalMaterialExists = `EXISTS (
	SELECT 1 FROM task_artifacts ta
	WHERE ta.deleted_at IS NULL
	  AND ta.status = 'ACTIVE'
	  AND ta.artifact_type = 'FINAL'
	  AND (
		EXISTS (
			SELECT 1 FROM artifacts_owner_bindings aob
			WHERE aob.artifact_id = ta.id
			  AND aob.deleted_at IS NULL
			  AND aob.owner_type = 'mission'
			  AND aob.owner_id = missions.id
		)
		OR (
			ta.task_id IS NOT NULL
			AND EXISTS (
				SELECT 1 FROM task_owner_bindings tob
				WHERE tob.task_id = ta.task_id
				  AND tob.deleted_at IS NULL
				  AND tob.owner_type = 'mission'
				  AND tob.owner_id = missions.id
			)
		)
	  )
)`

type BoardMissionFilter struct {
	QuickFilter  string
	ReferenceDay time.Time
}

type BoardMissionRow struct {
	SpaceID           string     `gorm:"column:space_id"`
	ID                string     `gorm:"column:id"`
	MissionNo         string     `gorm:"column:mission_no"`
	TaskType          string     `gorm:"column:task_type"`
	Title             string     `gorm:"column:title"`
	Priority          string     `gorm:"column:priority"`
	Status            string     `gorm:"column:status"`
	PlannedStartAt    *time.Time `gorm:"column:planned_start_at"`
	PlannedEndAt      *time.Time `gorm:"column:planned_end_at"`
	CompletedAt       *time.Time `gorm:"column:completed_at"`
	CreatedAt         time.Time  `gorm:"column:created_at"`
	UpdatedAt         time.Time  `gorm:"column:updated_at"`
	AssigneeUserID    string     `gorm:"column:assignee_user_id"`
	AssigneeName      string     `gorm:"column:assignee_name"`
	AssigneeAvatarURL string     `gorm:"column:assignee_avatar_url"`
	HasMaterials      bool       `gorm:"column:has_materials"`
}

func (m *MissionModel) FindBoardMissions(ctx context.Context, userID string, completedSince time.Time, filter BoardMissionFilter) ([]BoardMissionRow, error) {
	if m == nil || m.db == nil {
		return []BoardMissionRow{}, nil
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return []BoardMissionRow{}, nil
	}
	query := m.boardMissionsQuery(ctx, userID, completedSince, filter)
	rows := make([]BoardMissionRow, 0)
	if err := query.Order("missions.created_at DESC, missions.id DESC").Scan(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func (m *MissionModel) boardMissionsQuery(ctx context.Context, userID string, completedSince time.Time, filter BoardMissionFilter) *gorm.DB {
	query := m.db.WithContext(ctx).
		Table("missions").
		Select(`missions.id, missions.space_id,
			missions.mission_no,
 missions.task_type,
			missions.title,
			missions.priority,
			missions.status,
			missions.planned_start_at,
			missions.planned_end_at,
			missions.completed_at,
			missions.created_at,
			missions.updated_at,
			mm.user_id AS assignee_user_id,
			u.username AS assignee_name,
			u.avatar_url AS assignee_avatar_url,
			`+boardMissionFinalMaterialExists+` AS has_materials`).
		Joins("INNER JOIN mission_members mm ON mm.mission_id = missions.id AND mm.deleted_at IS NULL AND mm.member_type = ? AND mm.user_id = ?", "OWNER", userID).
		Joins("LEFT JOIN users u ON u.id = mm.user_id AND u.deleted_at IS NULL").
		Where("missions.deleted_at IS NULL").
		Where("(missions.task_type <> 'acceptance' OR EXISTS(SELECT 1 FROM mission_acceptance_records ar WHERE ar.mission_id=missions.id AND ar.reviewer_id=mm.user_id))").
		Where("missions.status <> ?", "canceled").
		Where("missions.status <> ? OR missions.completed_at >= ?", "completed", completedSince)

	day := filter.ReferenceDay.Format("2006-01-02")
	switch strings.TrimSpace(filter.QuickFilter) {
	case "unscheduled":
		query = query.Where("missions.planned_start_at IS NULL AND missions.planned_end_at IS NULL")
	case "overdue":
		query = query.Where("missions.status <> ?", "completed").
			Where("("+boardMissionOverdueDate+") < ?::date", day)
	case "due_today":
		query = query.Where("("+boardMissionEndDate+") = ?::date", day)
	case "starts_today":
		query = query.Where("("+boardMissionStartDate+") = ?::date", day)
	}
	return query
}

// FindBoardMissionsPage uses the same owner/material/window rules as the Web board, with bounded rows.
func (m *MissionModel) FindBoardMissionsPage(ctx context.Context, userID string, since time.Time, status, after string, limit int) ([]BoardMissionRow, int64, error) {
	if m == nil || m.db == nil {
		return nil, 0, fmt.Errorf("mission database unavailable")
	}
	day := time.Now().In(time.FixedZone("UTC+8", 8*3600))
	sub := m.boardMissionsQuery(ctx, userID, since, BoardMissionFilter{ReferenceDay: day})
	base := m.db.WithContext(ctx).Table("(?) bm", sub).Where("CASE WHEN status='completed' THEN 'completed' WHEN has_materials THEN 'pending_review' WHEN status='in_progress' THEN 'in_progress' ELSE 'pending' END = ?", status)
	var count int64
	if err := base.Session(&gorm.Session{}).Count(&count).Error; err != nil {
		return nil, 0, err
	}
	page := base.Session(&gorm.Session{})
	if after != "" {
		page = page.Where("id::text < ?", after)
	}
	rows := []BoardMissionRow{}
	err := page.Order("id DESC").Limit(limit).Scan(&rows).Error
	return rows, count, err
}

// Ordinary Mission dates remain UTC date carriers. Acceptance schedules are
// actual Shanghai instants with an exclusive end boundary.
const boardMissionStartDate = `CASE WHEN missions.task_type='acceptance' THEN (missions.planned_start_at AT TIME ZONE 'Asia/Shanghai')::date ELSE (missions.planned_start_at AT TIME ZONE 'UTC')::date END`
const boardMissionEndDate = `CASE WHEN missions.task_type='acceptance' THEN ((missions.planned_end_at-interval '1 microsecond') AT TIME ZONE 'Asia/Shanghai')::date ELSE (missions.planned_end_at AT TIME ZONE 'UTC')::date END`
const boardMissionOverdueDate = `CASE WHEN missions.task_type='acceptance' THEN (COALESCE(missions.planned_end_at-interval '1 microsecond',missions.planned_start_at) AT TIME ZONE 'Asia/Shanghai')::date ELSE (COALESCE(missions.planned_end_at, missions.planned_start_at) AT TIME ZONE 'UTC')::date END`
