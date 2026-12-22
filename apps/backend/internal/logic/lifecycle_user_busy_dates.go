package logic

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/types"
)

// GetUserScheduleBusyDates 返回指定用户在日期范围内的排期繁忙日期和任务列表。
func (l *LifecycleAPILogic) GetUserScheduleBusyDates(userID, startDate, endDate string) (*types.UserBusyDateResponse, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, fmt.Errorf("userId is required")
	}
	startDate = strings.TrimSpace(startDate)
	endDate = strings.TrimSpace(endDate)
	if startDate == "" || endDate == "" {
		return nil, fmt.Errorf("startDate and endDate are required")
	}

	// 校验日期格式
	startTime, err := time.Parse("2006-01-02", startDate)
	if err != nil {
		return nil, fmt.Errorf("invalid date format, expected YYYY-MM-DD")
	}
	endTime, err := time.Parse("2006-01-02", endDate)
	if err != nil {
		return nil, fmt.Errorf("invalid date format, expected YYYY-MM-DD")
	}
	if endTime.Before(startTime) {
		return nil, fmt.Errorf("startDate must be <= endDate")
	}
	if err := l.ensureCallerMayViewUserSchedule(userID); err != nil {
		return nil, err
	}

	if l.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("database not configured")
	}

	type busyRow struct {
		BusyDate      string `gorm:"column:busy_date"`
		WorkItemID    string `gorm:"column:work_item_id"`
		Title         string `gorm:"column:title"`
		RequirementID string `gorm:"column:requirement_id"`
		PlannedStart  string `gorm:"column:planned_start"`
		PlannedEnd    string `gorm:"column:planned_end"`
	}

	var rows []busyRow
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
		SELECT DISTINCT to_char(scheduled_day.work_day, 'YYYY-MM-DD') AS busy_date,
			wi.id AS work_item_id,
			wi.title,
			wi.requirement_id::text AS requirement_id,
			to_char(wi.planned_start_at, 'YYYY-MM-DD') AS planned_start,
			to_char(wi.planned_end_at, 'YYYY-MM-DD') AS planned_end
		FROM work_items wi
		JOIN requirements req ON req.id::text = wi.requirement_id::text
			AND req.deleted_at IS NULL
			AND LOWER(TRIM(req.status)) <> 'terminated'
		CROSS JOIN LATERAL generate_series(
			GREATEST(wi.planned_start_at::date, ?::date),
			LEAST(wi.planned_end_at::date, ?::date),
			interval '1 day'
		) AS scheduled_day(work_day)
		WHERE wi.assignee_user_id = ?
			AND wi.deleted_at IS NULL
			AND wi.planned_start_at IS NOT NULL
			AND wi.planned_end_at IS NOT NULL
			AND wi.planned_start_at <= ?::date
			AND wi.planned_end_at >= ?::date
		ORDER BY busy_date, wi.id
	`, startDate, endDate, userID, endDate, startDate).Scan(&rows).Error; err != nil {
		return nil, err
	}

	busyDays := make([]string, 0, len(rows))
	busyDaySeen := make(map[string]bool)
	type taskInfo struct {
		WorkItemID    string
		Title         string
		RequirementID string
		PlannedStart  string
		PlannedEnd    string
	}
	taskMap := make(map[string]*taskInfo)
	reqIDSet := make(map[string]struct{})
	for _, r := range rows {
		if r.BusyDate != "" && !busyDaySeen[r.BusyDate] {
			busyDaySeen[r.BusyDate] = true
			busyDays = append(busyDays, r.BusyDate)
		}
		if _, exists := taskMap[r.WorkItemID]; !exists && r.WorkItemID != "" {
			taskMap[r.WorkItemID] = &taskInfo{
				WorkItemID:    r.WorkItemID,
				Title:         r.Title,
				RequirementID: r.RequirementID,
				PlannedStart:  r.PlannedStart,
				PlannedEnd:    r.PlannedEnd,
			}
			if r.RequirementID != "" {
				reqIDSet[r.RequirementID] = struct{}{}
			}
		}
	}

	// 查询需求名称
	reqIDs := make([]string, 0, len(reqIDSet))
	for id := range reqIDSet {
		reqIDs = append(reqIDs, id)
	}
	reqNameMap, err := l.batchGetRequirementNames(reqIDs)
	if err != nil {
		return nil, err
	}

	// 复用 SearchQueryLogic 的批量可见需求查询（与资源日历一致）
	visibleReqIDs, err := NewSearchQueryLogic(l.ctx, l.svcCtx).batchGetVisibleRequirementIDs(reqIDs)
	if err != nil {
		return nil, err
	}
	visibleSet := make(map[string]struct{}, len(visibleReqIDs))
	for _, id := range visibleReqIDs {
		visibleSet[id] = struct{}{}
	}

	// 构建返回 tasks
	tasks := make([]types.UserBusyTask, 0, len(taskMap))
	for _, t := range taskMap {
		task := types.UserBusyTask{
			WorkItemID:      t.WorkItemID,
			Title:           t.Title,
			RequirementID:   t.RequirementID,
			RequirementName: reqNameMap[t.RequirementID],
			PlannedStart:    t.PlannedStart,
			PlannedEnd:      t.PlannedEnd,
			CanView:         true,
		}
		if _, ok := visibleSet[t.RequirementID]; !ok {
			redactHiddenScheduleTask(&task)
		}
		tasks = append(tasks, task)
	}
	sort.Slice(tasks, func(i, j int) bool {
		return tasks[i].PlannedStart < tasks[j].PlannedStart
	})

	return &types.UserBusyDateResponse{
		BusyDays: busyDays,
		Tasks:    tasks,
	}, nil
}

func redactHiddenScheduleTask(task *types.UserBusyTask) {
	task.CanView = false
	task.Title = "******"
	task.RequirementName = "******"
}

// batchGetRequirementNames 批量查询需求名称。
func (l *LifecycleAPILogic) batchGetRequirementNames(reqIDs []string) (map[string]string, error) {
	if len(reqIDs) == 0 {
		return map[string]string{}, nil
	}

	type reqRow struct {
		ID    string `gorm:"column:id"`
		Title string `gorm:"column:title"`
	}

	var items []reqRow
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("requirements").
		Select("id, title").
		Where("id IN ? AND deleted_at IS NULL", reqIDs).
		Find(&items).Error; err != nil {
		return nil, err
	}

	result := make(map[string]string, len(items))
	for _, item := range items {
		result[item.ID] = item.Title
	}
	return result, nil
}

func (l *LifecycleAPILogic) ensureCallerMayViewUserSchedule(targetUserID string) error {
	if IsSystemAdminFromCtx(l.ctx) {
		return nil
	}
	if callerID, err := GetUserIDFromCtx(l.ctx); err == nil && callerID == targetUserID {
		return nil
	}
	scope, ok := ctxkey.GetListScope(l.ctx)
	if !ok {
		return nil
	}
	if l.svcCtx == nil || l.svcCtx.UserGroupMembersModel == nil {
		return ErrUserScheduleSpaceDenied
	}
	shares, err := l.svcCtx.UserGroupMembersModel.UserSharesAnySpace(l.ctx, targetUserID, scope.SpaceIDs)
	if err != nil {
		return err
	}
	if !shares {
		return ErrUserScheduleSpaceDenied
	}
	return nil
}
