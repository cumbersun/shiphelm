package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"gorm.io/gorm"
)

var ErrReleaseDashboardForbidden = errors.New("暂无权限访问发布看板")

type ReleaseDashboardLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	now    func() time.Time
}

func NewReleaseDashboardLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ReleaseDashboardLogic {
	return &ReleaseDashboardLogic{ctx: ctx, svcCtx: svcCtx, now: time.Now}
}

func (l *ReleaseDashboardLogic) GetDashboard(filters types.ReleaseDashboardFilters, todayPage int) (*types.ReleaseDashboardResponse, error) {
	scope, err := l.resolveScope(filters.SpaceIDs)
	if err != nil {
		return nil, err
	}
	window := BuildReleaseDashboardWindow(l.now())
	response := emptyReleaseDashboard(window, l.now())
	response.SpaceOptions = scope.SpaceOptions
	if len(scope.SpaceIDs) == 0 {
		return response, nil
	}

	err = l.svcCtx.DefaultDB.WithContext(l.ctx).Transaction(func(tx *gorm.DB) error {
		readModel := model.NewReleaseDashboardModel(tx)
		rows, queryErr := readModel.LoadRows(l.ctx, scope.SpaceIDs, filters)
		if queryErr != nil {
			return queryErr
		}
		allSpaceIDs := make([]string, 0, len(scope.SpaceOptions))
		for _, space := range scope.SpaceOptions {
			allSpaceIDs = append(allSpaceIDs, space.ID)
		}
		businessRows, queryErr := readModel.LoadBusinessRows(l.ctx, allSpaceIDs)
		if queryErr != nil {
			return queryErr
		}
		buildReleaseDashboardResponse(response, rows, businessRows, window, todayPage)
		response.SpaceOptions = buildReleaseDashboardSpaceOptions(scope.SpaceOptions, businessRows)
		return nil
	}, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, err
	}
	return response, nil
}

func (l *ReleaseDashboardLogic) GetDay(filters types.ReleaseDashboardFilters, date string, page, pageSize int) (*types.ReleaseDashboardRequirementPage, error) {
	scope, err := l.resolveScope(filters.SpaceIDs)
	if err != nil {
		return nil, err
	}
	window := BuildReleaseDashboardWindow(l.now())
	if date < window.StartDate || date > window.EndDate {
		return nil, fmt.Errorf("日期必须位于 %s 至 %s", window.StartDate, window.EndDate)
	}
	rows, err := model.NewReleaseDashboardModel(l.svcCtx.DefaultDB).LoadRows(l.ctx, scope.SpaceIDs, filters)
	if err != nil {
		return nil, err
	}
	items := make([]types.ReleaseDashboardRequirement, 0)
	for _, row := range rows {
		item, reasons := convertReleaseDashboardRow(row, window.Today)
		if len(reasons) == 0 && item.ReleasedDate == date {
			items = append(items, item)
		}
	}
	return paginateReleaseDashboardRequirements(items, page, pageSize), nil
}

func (l *ReleaseDashboardLogic) GetAnomalies(filters types.ReleaseDashboardFilters, page, pageSize int) (*types.ReleaseDashboardAnomalyPage, error) {
	scope, err := l.resolveScope(filters.SpaceIDs)
	if err != nil {
		return nil, err
	}
	rows, err := model.NewReleaseDashboardModel(l.svcCtx.DefaultDB).LoadRows(l.ctx, scope.SpaceIDs, filters)
	if err != nil {
		return nil, err
	}
	window := BuildReleaseDashboardWindow(l.now())
	items := make([]types.ReleaseDashboardAnomalyRequirement, 0)
	for _, row := range rows {
		item, reasons := convertReleaseDashboardRow(row, window.Today)
		if len(reasons) == 0 {
			continue
		}
		items = append(items, types.ReleaseDashboardAnomalyRequirement{
			ReleaseDashboardRequirement: item,
			Reasons:                     reasons,
			TemplateName:                row.TemplateName,
			TemplateVersion:             row.TemplateVersion,
		})
	}
	return paginateReleaseDashboardAnomalies(items, page, pageSize), nil
}

type releaseDashboardScope struct {
	SpaceIDs     []string
	SpaceOptions []types.ReleaseDashboardSpaceOption
}

func (l *ReleaseDashboardLogic) resolveScope(requestedSpaceIDs []string) (releaseDashboardScope, error) {
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return releaseDashboardScope{}, errors.New("release dashboard database is unavailable")
	}
	permissionData, _ := l.ctx.Value(ctxkey.PermissionDataKey).(map[string]interface{})
	isSystemAdmin, _ := permissionData["is_system_admin"].(bool)
	managedSpaceIDs := releaseDashboardManagedSpaceIDs(permissionData["managed_space_ids"])
	if !isSystemAdmin && len(managedSpaceIDs) == 0 {
		return releaseDashboardScope{}, ErrReleaseDashboardForbidden
	}

	excluded := make(map[string]struct{}, len(l.svcCtx.Conf().ReleaseDashboard.ExcludedSpaceIDs))
	for _, rawID := range l.svcCtx.Conf().ReleaseDashboard.ExcludedSpaceIDs {
		id := strings.TrimSpace(rawID)
		if id == "" {
			continue
		}
		if _, err := uuid.Parse(id); err != nil {
			return releaseDashboardScope{}, fmt.Errorf("ReleaseDashboard.ExcludedSpaceIDs contains invalid UUID")
		}
		excluded[id] = struct{}{}
	}

	spaces := make([]types.ReleaseDashboardSpaceOption, 0)
	query := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("spaces").Select("id::text AS id, name").Where("deleted_at IS NULL").Where("TRIM(name) <> ?", "测试空间")
	if !isSystemAdmin {
		query = query.Where("id::text = ANY(?::text[])", pq.Array(managedSpaceIDs))
	}
	if err := query.Order("name ASC, id ASC").Scan(&spaces).Error; err != nil {
		return releaseDashboardScope{}, err
	}
	allowed := make([]types.ReleaseDashboardSpaceOption, 0, len(spaces))
	for _, space := range spaces {
		if _, skip := excluded[space.ID]; !skip {
			allowed = append(allowed, space)
		}
	}
	spaceIDs, err := selectReleaseDashboardSpaceIDs(allowed, requestedSpaceIDs)
	if err != nil {
		return releaseDashboardScope{}, err
	}
	return releaseDashboardScope{SpaceIDs: spaceIDs, SpaceOptions: allowed}, nil
}

func selectReleaseDashboardSpaceIDs(allowed []types.ReleaseDashboardSpaceOption, requestedSpaceIDs []string) ([]string, error) {
	if len(requestedSpaceIDs) == 0 {
		spaceIDs := make([]string, 0, len(allowed))
		for _, space := range allowed {
			spaceIDs = append(spaceIDs, space.ID)
		}
		return spaceIDs, nil
	}
	allowedIDs := make(map[string]struct{}, len(allowed))
	for _, space := range allowed {
		allowedIDs[space.ID] = struct{}{}
	}
	result := make([]string, 0, len(requestedSpaceIDs))
	seen := make(map[string]struct{}, len(requestedSpaceIDs))
	for _, rawID := range requestedSpaceIDs {
		id := strings.TrimSpace(rawID)
		if _, ok := allowedIDs[id]; !ok {
			return nil, ErrReleaseDashboardForbidden
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		result = append(result, id)
	}
	return result, nil
}

func releaseDashboardManagedSpaceIDs(value interface{}) []string {
	var raw []string
	switch typed := value.(type) {
	case []string:
		raw = typed
	case []interface{}:
		for _, item := range typed {
			if text, ok := item.(string); ok {
				raw = append(raw, text)
			}
		}
	}
	seen := make(map[string]struct{}, len(raw))
	result := make([]string, 0, len(raw))
	for _, value := range raw {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func emptyReleaseDashboard(window types.ReleaseDashboardWindow, now time.Time) *types.ReleaseDashboardResponse {
	return &types.ReleaseDashboardResponse{
		GeneratedAt: now.Unix(),
		Timezone:    releaseDashboardTimezone,
		Window:      window,
		Metrics: types.ReleaseDashboardMetrics{
			TodayPlatformCounts: []types.ReleaseDashboardCount{},
		},
		Today:                  types.ReleaseDashboardRequirementPage{List: []types.ReleaseDashboardRequirement{}, Pagination: types.ReleaseDashboardPagination{Page: 1, PageSize: 5}},
		Calendar:               buildEmptyReleaseCalendar(window),
		BusinessDistribution:   []types.ReleaseDashboardBusinessDistribution{},
		ClientTypeDistribution: types.ReleaseDashboardClientDistribution{Items: []types.ReleaseDashboardCount{}},
		AnomalySummary:         types.ReleaseDashboardAnomalySummary{ReasonCounts: []types.ReleaseDashboardCount{}},
		SpaceOptions:           []types.ReleaseDashboardSpaceOption{},
		BusinessOptions:        []types.ReleaseDashboardBusinessOption{},
	}
}

func buildReleaseDashboardResponse(response *types.ReleaseDashboardResponse, rows []model.ReleaseDashboardRow, businessRows []model.ReleaseDashboardBusinessRow, window types.ReleaseDashboardWindow, todayPage int) {
	normal := make([]types.ReleaseDashboardRequirement, 0, len(rows))
	anomalyCounts := make(map[string]int)
	for _, row := range rows {
		item, reasons := convertReleaseDashboardRow(row, window.Today)
		if len(reasons) > 0 {
			response.AnomalySummary.Total++
			for _, reason := range reasons {
				anomalyCounts[string(reason)]++
			}
			continue
		}
		if item.ReleasedDate >= window.StartDate && item.ReleasedDate <= window.EndDate {
			normal = append(normal, item)
		}
	}
	for _, reason := range []types.ReleaseDashboardAnomalyReason{
		types.ReleaseDashboardAnomalyReleasedDateMissing,
	} {
		if count := anomalyCounts[string(reason)]; count > 0 {
			response.AnomalySummary.ReasonCounts = append(response.AnomalySummary.ReasonCounts, types.ReleaseDashboardCount{Reason: string(reason), Count: count})
		}
	}

	response.Metrics.WindowReleaseCount = len(normal)
	businessCounts := make(map[string]types.ReleaseDashboardBusinessDistribution)
	platformCounts := map[string]int{"APP": 0, "WEB": 0, "H5": 0, "BE": 0}
	todayPlatforms := map[string]int{"APP": 0, "WEB": 0, "H5": 0, "BE": 0}
	todayItems := make([]types.ReleaseDashboardRequirement, 0)
	calendarItems := make(map[string][]types.ReleaseDashboardRequirement)
	for _, item := range normal {
		calendarItems[item.ReleasedDate] = append(calendarItems[item.ReleasedDate], item)
		if item.Business != nil {
			businessCounts[item.Business.ID] = types.ReleaseDashboardBusinessDistribution{BusinessID: item.Business.ID, BusinessName: item.Business.Name, Count: businessCounts[item.Business.ID].Count + 1}
		}
		for _, clientType := range item.ClientTypes {
			platformCounts[clientType]++
		}
		if item.ReleasedDate == window.Today {
			todayItems = append(todayItems, item)
			if item.Status == types.ReleaseDashboardStatusCompleted {
				response.Metrics.TodayCompletedCount++
			}
			for _, clientType := range item.ClientTypes {
				todayPlatforms[clientType]++
			}
		}
	}
	response.Metrics.TodayPlannedCount = len(todayItems)
	if len(todayItems) > 0 {
		response.Metrics.TodayCompletionRatio = float64(response.Metrics.TodayCompletedCount) / float64(len(todayItems))
	}
	for _, clientType := range []string{"APP", "WEB", "H5", "BE"} {
		if todayPlatforms[clientType] > 0 {
			response.Metrics.TodayPlatformCounts = append(response.Metrics.TodayPlatformCounts, types.ReleaseDashboardCount{ClientType: clientType, Count: todayPlatforms[clientType]})
		}
		if platformCounts[clientType] > 0 {
			response.ClientTypeDistribution.TotalMemberships += platformCounts[clientType]
		}
	}
	for _, clientType := range []string{"APP", "WEB", "H5", "BE"} {
		if count := platformCounts[clientType]; count > 0 {
			ratio := float64(count) / float64(response.ClientTypeDistribution.TotalMemberships)
			response.ClientTypeDistribution.Items = append(response.ClientTypeDistribution.Items, types.ReleaseDashboardCount{ClientType: clientType, Count: count, Ratio: ratio})
		}
	}
	response.Metrics.WindowBusinessCount = len(businessCounts)
	for _, item := range businessCounts {
		response.BusinessDistribution = append(response.BusinessDistribution, item)
	}
	sort.Slice(response.BusinessDistribution, func(i, j int) bool {
		if response.BusinessDistribution[i].Count == response.BusinessDistribution[j].Count {
			return response.BusinessDistribution[i].BusinessName < response.BusinessDistribution[j].BusinessName
		}
		return response.BusinessDistribution[i].Count > response.BusinessDistribution[j].Count
	})
	response.Today = *paginateReleaseDashboardRequirements(todayItems, todayPage, 5)
	response.Calendar = buildReleaseCalendar(window, calendarItems)
	response.BusinessOptions = buildReleaseDashboardBusinessOptions(businessRows)
}

func convertReleaseDashboardRow(row model.ReleaseDashboardRow, todayValue string) (types.ReleaseDashboardRequirement, []types.ReleaseDashboardAnomalyReason) {
	item := types.ReleaseDashboardRequirement{
		ID: row.ID, RequirementNo: row.RequirementNo, Title: row.Title, Priority: row.Priority,
		ClientTypes: []string{}, ProductManagers: []types.ReleaseDashboardPerson{},
	}
	_ = json.Unmarshal([]byte(row.ClientTypesJSON), &item.ClientTypes)
	_ = json.Unmarshal([]byte(row.ProductManagersJSON), &item.ProductManagers)
	if row.BusinessID != "" {
		item.Business = &types.ReleaseDashboardBusiness{ID: row.BusinessID, Name: row.BusinessName}
	}

	reasons := make([]types.ReleaseDashboardAnomalyReason, 0, 1)
	if !row.ReleasedDate.Valid {
		reasons = append(reasons, types.ReleaseDashboardAnomalyReleasedDateMissing)
	} else {
		// released_date 是 date 列，直接按年月日格式化，不做 timestamptz 时区换算。
		item.ReleasedDate = row.ReleasedDate.Time.Format("2006-01-02")
		item.PlannedReleaseAt = row.ReleasedDate.Time.Unix()
	}
	if len(reasons) > 0 {
		return item, reasons
	}
	today, _ := time.Parse("2006-01-02", todayValue)
	releasedDate, _ := time.Parse("2006-01-02", item.ReleasedDate)
	item.Status, _ = ClassifyReleaseStatus(today, &releasedDate, row.RequirementStatus)
	return item, reasons
}

func buildEmptyReleaseCalendar(window types.ReleaseDashboardWindow) []types.ReleaseDashboardCalendarWeek {
	return buildReleaseCalendar(window, map[string][]types.ReleaseDashboardRequirement{})
}

func buildReleaseCalendar(window types.ReleaseDashboardWindow, items map[string][]types.ReleaseDashboardRequirement) []types.ReleaseDashboardCalendarWeek {
	result := make([]types.ReleaseDashboardCalendarWeek, 0, 2)
	for _, week := range window.Weeks {
		calendarWeek := types.ReleaseDashboardCalendarWeek{Key: week.Key, Label: week.Label, StartDate: week.StartDate, EndDate: week.EndDate, Days: []types.ReleaseDashboardDay{}}
		start, _ := time.Parse("2006-01-02", week.StartDate)
		for offset := 0; offset < 7; offset++ {
			date := start.AddDate(0, 0, offset)
			key := date.Format("2006-01-02")
			preview := items[key]
			if preview == nil {
				preview = []types.ReleaseDashboardRequirement{}
			}
			if len(preview) > 2 {
				preview = preview[:2]
			}
			calendarWeek.Days = append(calendarWeek.Days, types.ReleaseDashboardDay{Date: key, Weekday: int(date.Weekday()), Total: len(items[key]), Preview: preview})
		}
		result = append(result, calendarWeek)
	}
	return result
}

func paginateReleaseDashboardRequirements(items []types.ReleaseDashboardRequirement, page, pageSize int) *types.ReleaseDashboardRequirementPage {
	start, end, pagination := releaseDashboardPageBounds(len(items), page, pageSize)
	return &types.ReleaseDashboardRequirementPage{List: append([]types.ReleaseDashboardRequirement{}, items[start:end]...), Pagination: pagination}
}

func paginateReleaseDashboardAnomalies(items []types.ReleaseDashboardAnomalyRequirement, page, pageSize int) *types.ReleaseDashboardAnomalyPage {
	start, end, pagination := releaseDashboardPageBounds(len(items), page, pageSize)
	return &types.ReleaseDashboardAnomalyPage{List: append([]types.ReleaseDashboardAnomalyRequirement{}, items[start:end]...), Pagination: pagination}
}

func releaseDashboardPageBounds(total, page, pageSize int) (int, int, types.ReleaseDashboardPagination) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	totalPages := int(math.Ceil(float64(total) / float64(pageSize)))
	start := (page - 1) * pageSize
	if start > total {
		start = total
	}
	end := start + pageSize
	if end > total {
		end = total
	}
	return start, end, types.ReleaseDashboardPagination{Page: page, PageSize: pageSize, TotalItems: total, TotalPages: totalPages}
}

func buildReleaseDashboardBusinessOptions(rows []model.ReleaseDashboardBusinessRow) []types.ReleaseDashboardBusinessOption {
	children := make(map[string][]model.ReleaseDashboardBusinessRow)
	roots := make([]model.ReleaseDashboardBusinessRow, 0)
	seen := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		if _, exists := seen[row.ID]; exists {
			continue
		}
		seen[row.ID] = struct{}{}
		if row.ParentID == "" {
			roots = append(roots, row)
		} else {
			children[row.ParentID] = append(children[row.ParentID], row)
		}
	}
	result := make([]types.ReleaseDashboardBusinessOption, 0, len(roots))
	for _, root := range roots {
		option := types.ReleaseDashboardBusinessOption{ID: root.ID, Name: root.Name, Children: []types.ReleaseDashboardBusinessOption{}}
		for _, child := range children[root.ID] {
			option.Children = append(option.Children, types.ReleaseDashboardBusinessOption{ID: child.ID, Name: child.Name})
		}
		result = append(result, option)
	}
	return result
}

func buildReleaseDashboardSpaceOptions(spaces []types.ReleaseDashboardSpaceOption, rows []model.ReleaseDashboardBusinessRow) []types.ReleaseDashboardSpaceOption {
	rowsBySpace := make(map[string][]model.ReleaseDashboardBusinessRow)
	for _, row := range rows {
		rowsBySpace[row.SpaceID] = append(rowsBySpace[row.SpaceID], row)
	}
	result := make([]types.ReleaseDashboardSpaceOption, 0, len(spaces))
	for _, space := range spaces {
		space.BusinessOptions = buildReleaseDashboardBusinessOptions(rowsBySpace[space.ID])
		result = append(result, space)
	}
	return result
}
