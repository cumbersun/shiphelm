/**
 * @file apps/backend/internal/logic/workbench/board_missions.go
 * @module backend/logic/workbench
 * @description 工作台看板双路径：另起协程查 OWNER missions，按列挂到 Query() 结果上；不改 groups。
 * @owner totoro-wbe
 */
package workbench

import (
	"context"
	"sort"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	platformtypes "gateai_aicp/apps/backend/internal/types"
)

type BoardMissionStore interface {
	FindBoardMissions(ctx context.Context, userID string, completedSince time.Time, filter model.BoardMissionFilter) ([]model.BoardMissionRow, error)
}

type BoardMissionDTO struct {
	ID            string           `json:"id"`
	Kind          string           `json:"kind"`
	MissionNo     string           `json:"missionNo,omitempty"`
	TaskType      string           `json:"taskType"`
	CanEdit       bool             `json:"canEdit"`
	Title         string           `json:"title"`
	Priority      string           `json:"priority"`
	Status        BoardStatus      `json:"status"`
	ScheduleStart string           `json:"scheduleStart,omitempty"`
	ScheduleEnd   string           `json:"scheduleEnd,omitempty"`
	CreatedAt     string           `json:"createdAt"`
	UpdatedAt     string           `json:"updatedAt"`
	Assignee      BoardAssigneeDTO `json:"assignee"`
}

func (s *BoardService) WithMissions(store BoardMissionStore) *BoardService {
	if s == nil {
		return nil
	}
	s.missions = store
	return s
}

func (s *BoardService) QueryWithMissions(ctx context.Context, userID string, quickFilters ...platformtypes.WorkbenchQuickFilter) (*BoardResponse, error) {
	type missionOutcome struct {
		rows []model.BoardMissionRow
		err  error
	}
	missionsCh := make(chan missionOutcome, 1)
	go func() {
		rows, err := s.loadBoardMissions(ctx, userID, quickFilters)
		missionsCh <- missionOutcome{rows: rows, err: err}
	}()

	response, err := s.Query(ctx, userID, quickFilters...)
	outcome := <-missionsCh
	if err != nil {
		return nil, err
	}
	if outcome.err != nil {
		return nil, outcome.err
	}
	attachBoardMissions(response, outcome.rows, completedBoardSince(s.now()))
	return response, nil
}

func (s *BoardService) loadBoardMissions(ctx context.Context, userID string, quickFilters []platformtypes.WorkbenchQuickFilter) ([]model.BoardMissionRow, error) {
	if s == nil || s.missions == nil || strings.TrimSpace(userID) == "" {
		return []model.BoardMissionRow{}, nil
	}
	now := s.now()
	filter, err := newBoardFilter(now, quickFilters)
	if err != nil {
		return nil, err
	}
	if filter.QuickFilter == platformtypes.WorkbenchQuickFilterBug {
		return []model.BoardMissionRow{}, nil
	}
	missionFilter := model.BoardMissionFilter{
		QuickFilter:  string(filter.QuickFilter),
		ReferenceDay: filter.FilterReferenceDay,
	}

	return s.missions.FindBoardMissions(ctx, strings.TrimSpace(userID), completedBoardSince(now), missionFilter)
}

func attachBoardMissions(response *BoardResponse, rows []model.BoardMissionRow, completedSince time.Time) {
	if response == nil {
		return
	}
	visible := make([]model.BoardMissionRow, 0, len(rows))
	for _, row := range rows {
		status, ok := boardMissionStatus(row)
		if !ok {
			continue
		}
		if status == BoardCompleted && (row.CompletedAt == nil || row.CompletedAt.Before(completedSince)) {
			continue
		}
		visible = append(visible, row)
	}
	sort.SliceStable(visible, func(i, j int) bool {
		if !visible[i].CreatedAt.Equal(visible[j].CreatedAt) {
			return visible[i].CreatedAt.After(visible[j].CreatedAt)
		}
		return visible[i].ID > visible[j].ID
	})
	byStatus := map[BoardStatus][]BoardMissionDTO{
		BoardPending:       {},
		BoardInProgress:    {},
		BoardPendingReview: {},
		BoardCompleted:     {},
	}
	for _, row := range visible {
		// 待完成与 work-items 一样由 FINAL 交付物算出，不是 missions.status 枚举。
		status, _ := boardMissionStatus(row)
		byStatus[status] = append(byStatus[status], boardMissionDTO(row, status))
	}
	for i := range response.Columns {
		column := &response.Columns[i]
		missions := byStatus[column.Status]
		if missions == nil {
			missions = []BoardMissionDTO{}
		}
		column.Missions = missions
		column.MissionCount = len(missions)
	}
}

func boardMissionStatus(row model.BoardMissionRow) (BoardStatus, bool) {
	raw := strings.ToLower(strings.TrimSpace(row.Status))
	if raw == string(BoardCompleted) {
		return BoardCompleted, true
	}
	if raw == "canceled" || raw == "cancelled" {
		return "", false
	}
	if row.HasMaterials {
		return BoardPendingReview, true
	}
	if raw == string(BoardInProgress) {
		return BoardInProgress, true
	}
	if raw == string(BoardPending) || raw == "" {
		return BoardPending, true
	}
	return "", false
}

func boardMissionDTO(row model.BoardMissionRow, status BoardStatus) BoardMissionDTO {
	dto := BoardMissionDTO{
		ID:        strings.TrimSpace(row.ID),
		Kind:      "mission",
		MissionNo: strings.TrimSpace(row.MissionNo),
		TaskType:  "normal",
		CanEdit:   true,
		Title:     strings.TrimSpace(row.Title),
		Priority:  strings.TrimSpace(row.Priority),
		Status:    status,
		CreatedAt: row.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt: row.UpdatedAt.UTC().Format(time.RFC3339),
		Assignee: BoardAssigneeDTO{
			ID:        strings.TrimSpace(row.AssigneeUserID),
			Name:      strings.TrimSpace(row.AssigneeName),
			AvatarURL: strings.TrimSpace(row.AssigneeAvatarURL),
		},
	}
	if row.TaskType == "acceptance" {
		dto.TaskType = "acceptance"
		shanghai := time.FixedZone("Asia/Shanghai", 8*60*60)
		if row.PlannedStartAt != nil {
			dto.ScheduleStart = row.PlannedStartAt.In(shanghai).Format("2006-01-02")
		}
		if row.PlannedEndAt != nil {
			dto.ScheduleEnd = row.PlannedEndAt.Add(-time.Nanosecond).In(shanghai).Format("2006-01-02")
		}
		return dto
	}
	if row.PlannedStartAt != nil {
		dto.ScheduleStart = row.PlannedStartAt.UTC().Format("2006-01-02")
	}
	if row.PlannedEndAt != nil {
		dto.ScheduleEnd = row.PlannedEndAt.UTC().Format("2006-01-02")
	}
	return dto
}
