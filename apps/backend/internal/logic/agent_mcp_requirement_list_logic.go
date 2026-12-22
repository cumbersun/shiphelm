// @owner Jory — Agent MCP query and audited action contracts.
package logic

import (
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

var agentRequirementListStatuses = map[string]struct{}{
	"in_progress": {},
	"completed":   {},
	"terminated":  {},
}

var agentRequirementListPriorities = map[string]struct{}{
	"P0": {},
	"P1": {},
	"P2": {},
	"P3": {},
}

const agentRequirementListMaxLimit = 100

// agentRequirementListDefaultLimit 不传 limit 时返回多少条。
// REQ-3732 8.4：这个值**只在这里定义一处**。
// 之前后端写 20、describe 写 10、agent-mcp 层再硬塞一个 limit:10，
// 三处各说各话，改任何一处另外两处都不会跟着动。
const agentRequirementListDefaultLimit = 10

type normalizedAgentRequirementListRequest struct {
	SpaceIDs      []string
	Filter        *QueryFilterNode
	EnteredStages *types.AgentRequirementEnteredStages
	EnteredFrom   *time.Time
	EnteredTo     *time.Time

	Complexities         []string
	WorkflowStatuses     []string
	GroupBy              []string
	LeadBusinessIDs      []string
	InitiatorBusinessIDs []string

	UserID              string
	SpaceID             string
	Statuses            []string
	Priorities          []string
	Keyword             string
	Title               string
	ProjectID           string
	AvailableForProject string
	ProjectName         string
	UpdatedAtFrom       *time.Time
	UpdatedAtTo         *time.Time
	ExpectedGoLiveFrom  *time.Time
	ExpectedGoLiveTo    *time.Time
	CompletedAtFrom     *time.Time
	CompletedAtTo       *time.Time
	ReleasedAtFrom      *time.Time
	ReleasedAtTo        *time.Time
	ReleasedDateFrom    *time.Time
	ReleasedDateTo      *time.Time
	Limit               int
	SummaryOnly         bool
	Cursor              *agentRequirementListCursor
}

type agentRequirementListBatch struct {
	participantsByRequirement   map[string][]*model.RequirementParticipants
	phaseNamesByRequirementCode map[string]string
	projectsByID                map[string]lifecycleRequirementProjectContext
	usersByID                   map[string]*model.Users
}

func normalizeAgentRequirementListRequest(req *types.AgentRequirementListRequest) (*normalizedAgentRequirementListRequest, error) {
	if req == nil {
		req = &types.AgentRequirementListRequest{}
	}
	normalized := &normalizedAgentRequirementListRequest{}
	var err error
	normalized.UserID, err = normalizeOptionalAgentRequirementListText(req.UserID, 128, "user_id")
	if err != nil {
		return nil, err
	}
	if normalized.UserID != "" {
		if _, parseErr := uuid.Parse(normalized.UserID); parseErr != nil {
			return nil, fmt.Errorf("%w: user_id must be a valid UUID", ErrAgentValidation)
		}
	}
	normalized.SpaceID, err = normalizeOptionalAgentRequirementListText(req.SpaceID, 128, "space_id")
	if err != nil {
		return nil, err
	}
	normalized.Keyword, err = normalizeOptionalAgentRequirementListText(req.Keyword, 200, "keyword")
	if err != nil {
		return nil, err
	}
	normalized.Title, err = normalizeOptionalAgentRequirementListText(req.Title, 200, "title")
	if err != nil {
		return nil, err
	}
	normalized.ProjectID, err = normalizeOptionalAgentRequirementListText(req.ProjectID, 128, "project_id")
	if err != nil {
		return nil, err
	}
	normalized.AvailableForProject, err = normalizeOptionalAgentRequirementListText(req.AvailableForProject, 128, "available_for_project")
	if err != nil {
		return nil, err
	}
	normalized.ProjectName, err = normalizeOptionalAgentRequirementListText(req.ProjectName, 200, "project_name")
	if err != nil {
		return nil, err
	}
	normalized.UpdatedAtFrom, err = normalizeOptionalAgentRequirementListDate(req.UpdatedAtFrom, "updated_at_from")
	if err != nil {
		return nil, err
	}
	normalized.UpdatedAtTo, err = normalizeOptionalAgentRequirementListDate(req.UpdatedAtTo, "updated_at_to")
	if err != nil {
		return nil, err
	}
	if normalized.UpdatedAtFrom != nil && normalized.UpdatedAtTo != nil && normalized.UpdatedAtFrom.After(*normalized.UpdatedAtTo) {
		return nil, fmt.Errorf("%w: updated_at_from must not exceed updated_at_to", ErrAgentValidation)
	}
	normalized.ExpectedGoLiveFrom, err = normalizeOptionalAgentRequirementListDate(req.ExpectedGoLiveFrom, "expected_go_live_from")
	if err != nil {
		return nil, err
	}
	normalized.ExpectedGoLiveTo, err = normalizeOptionalAgentRequirementListDate(req.ExpectedGoLiveTo, "expected_go_live_to")
	if err != nil {
		return nil, err
	}
	normalized.CompletedAtFrom, err = normalizeOptionalAgentRequirementListDate(req.CompletedAtFrom, "completed_at_from")
	if err != nil {
		return nil, err
	}
	normalized.CompletedAtTo, err = normalizeOptionalAgentRequirementListDate(req.CompletedAtTo, "completed_at_to")
	if err != nil {
		return nil, err
	}
	if normalized.CompletedAtFrom != nil && normalized.CompletedAtTo != nil && normalized.CompletedAtFrom.After(*normalized.CompletedAtTo) {
		return nil, fmt.Errorf("%w: completed_at_from must not exceed completed_at_to", ErrAgentValidation)
	}
	normalized.ReleasedAtFrom, err = normalizeOptionalAgentRequirementListDate(req.ReleasedAtFrom, "released_at_from")
	if err != nil {
		return nil, err
	}
	normalized.ReleasedAtTo, err = normalizeOptionalAgentRequirementListDate(req.ReleasedAtTo, "released_at_to")
	if err != nil {
		return nil, err
	}
	if normalized.ReleasedAtFrom != nil && normalized.ReleasedAtTo != nil && normalized.ReleasedAtFrom.After(*normalized.ReleasedAtTo) {
		return nil, fmt.Errorf("%w: released_at_from must not exceed released_at_to", ErrAgentValidation)
	}
	normalized.ReleasedDateFrom, err = normalizeOptionalAgentRequirementListDate(req.ReleasedDateFrom, "released_date_from")
	if err != nil {
		return nil, err
	}
	normalized.ReleasedDateTo, err = normalizeOptionalAgentRequirementListDate(req.ReleasedDateTo, "released_date_to")
	if err != nil {
		return nil, err
	}
	if normalized.ReleasedDateFrom != nil && normalized.ReleasedDateTo != nil && normalized.ReleasedDateFrom.After(*normalized.ReleasedDateTo) {
		return nil, fmt.Errorf("%w: released_date_from must not exceed released_date_to", ErrAgentValidation)
	}
	if req.Cursor != nil {
		cursor, cursorErr := decodeAgentRequirementListCursor(*req.Cursor)
		if cursorErr != nil {
			return nil, cursorErr
		}
		// summary_only 是"一次拿到全量分组统计"，本来就不分页；
		// 两个一起传多半是调用方搞混了，与其给出一份被游标截断的统计，不如当场报错。
		if cursor != nil && req.SummaryOnly {
			return nil, fmt.Errorf("%w: cursor cannot be combined with summary_only", ErrAgentValidation)
		}
		normalized.Cursor = cursor
	}
	if normalized.ExpectedGoLiveFrom != nil && normalized.ExpectedGoLiveTo != nil && normalized.ExpectedGoLiveFrom.After(*normalized.ExpectedGoLiveTo) {
		return nil, fmt.Errorf("%w: expected_go_live_from must not exceed expected_go_live_to", ErrAgentValidation)
	}
	normalized.Statuses, err = normalizeAgentRequirementListValues(req.Statuses, agentRequirementListStatuses, 3, "statuses")
	if err != nil {
		return nil, err
	}
	normalized.Priorities, err = normalizeAgentRequirementListValues(req.Priorities, agentRequirementListPriorities, 4, "priorities")
	if err != nil {
		return nil, err
	}
	if req.Limit != nil {
		if *req.Limit < 1 || *req.Limit > agentRequirementListMaxLimit {
			return nil, fmt.Errorf("%w: limit must be between 1 and %d", ErrAgentValidation, agentRequirementListMaxLimit)
		}
		normalized.Limit = *req.Limit
	} else {
		normalized.Limit = agentRequirementListDefaultLimit
	}
	normalized.SummaryOnly = req.SummaryOnly
	if err := normalizeAgentRequirementStatistics(req, normalized); err != nil {
		return nil, err
	}
	return normalized, nil
}

func normalizeOptionalAgentRequirementListDate(value *string, field string) (*time.Time, error) {
	if value == nil {
		return nil, nil
	}
	normalized := strings.TrimSpace(*value)
	if normalized == "" {
		return nil, fmt.Errorf("%w: %s must not be empty", ErrAgentValidation, field)
	}
	// 按平台时区（UTC+8）解释日期：页面筛选与查询引擎（query_search_logic 的 cstTimezone）都是这个口径。
	// 2026-09-15 实测：按 UTC 解释时，7 月 1 日 00:18（北京时间）完成的需求会被 "Q3 完成" 漏掉，
	// 与页面上看到的不一致；两端各差 8 小时。
	parsed, err := time.ParseInLocation(types.TimeFormatDate, normalized, cstTimezone)
	if err != nil {
		// 错误信息里必须带样例：模型传错格式时才知道该怎么改，
		// 只说 "must be a valid ISO date" 它会继续猜（2026/07/01、07-01-2026…）。
		return nil, fmt.Errorf("%w: %s must be a date like 2026-07-01 (got %q)", ErrAgentValidation, field, normalized)
	}
	return &parsed, nil
}

func normalizeOptionalAgentRequirementListText(value *string, maxRunes int, field string) (string, error) {
	if value == nil {
		return "", nil
	}
	normalized := strings.TrimSpace(*value)
	if normalized == "" {
		return "", fmt.Errorf("%w: %s must not be empty", ErrAgentValidation, field)
	}
	if utf8.RuneCountInString(normalized) > maxRunes {
		return "", fmt.Errorf("%w: %s must not exceed %d characters", ErrAgentValidation, field, maxRunes)
	}
	return normalized, nil
}

func normalizeAgentRequirementListValues(values []string, allowed map[string]struct{}, maxItems int, field string) ([]string, error) {
	if values == nil {
		return nil, nil
	}
	if len(values) == 0 || len(values) > maxItems {
		return nil, fmt.Errorf("%w: %s must contain between 1 and %d items", ErrAgentValidation, field, maxItems)
	}
	normalized := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if _, ok := allowed[value]; !ok {
			return nil, fmt.Errorf("%w: %s contains an unsupported value", ErrAgentValidation, field)
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		normalized = append(normalized, value)
	}
	return normalized, nil
}

// SearchRequirements returns a page of visible matches ordered by updated_at
// descending and ID ascending, or aggregate statistics when requested.
func (l *AgentMCPLogic) SearchRequirements(req *types.AgentRequirementListRequest) (*types.AgentRequirementListResponse, error) {
	if req != nil && req.DescribeStatistics {
		return &types.AgentRequirementListResponse{Requirements: []types.AgentRequirementListItem{}, StatisticsFields: agentRequirementStatisticsFields()}, nil
	}
	// P1a：模型没传 space_id 时用管道注入的当前空间收窄，避免拿回全平台数据。
	// 模型显式传了就尊重它（可能确实要跨空间查），后续仍走原有授权校验。
	if req != nil && !req.AllVisibleSpaces && len(req.SpaceIDs) == 0 && (req.SpaceID == nil || strings.TrimSpace(*req.SpaceID) == "") {
		if piped := pipedSpaceIDForRead(l.ctx); piped != "" {
			req.SpaceID = &piped
		}
	}
	normalized, err := normalizeAgentRequirementListRequest(req)
	if err != nil {
		return nil, err
	}
	empty := func() *types.AgentRequirementListResponse {
		return &types.AgentRequirementListResponse{Requirements: []types.AgentRequirementListItem{}, Truncated: false}
	}
	if l == nil || l.svcCtx == nil {
		return nil, fmt.Errorf("service context is not configured")
	}

	if req != nil && req.IncludeWorkflowStatus && normalized.SummaryOnly {
		return nil, fmt.Errorf("%w: include_workflow_status is a detail projection; omit summary_only", ErrAgentValidation)
	}
	if normalized.hasStatisticsDimensions() {
		summary, err := l.agentRequirementStatistics(normalized)
		if err != nil {
			return nil, err
		}
		return &types.AgentRequirementListResponse{Total: summary.Total, Requirements: []types.AgentRequirementListItem{}, Summary: summary}, nil
	}
	// R8：只要统计时，直连路径直接 GROUP BY，不拉行。走不了直连（比如带 user_id 的
	// "我的需求"语义）就落到下面的全量行内存分组——那条路本来就把全部可见行读进来了。
	if normalized.SummaryOnly {
		if summary, used, err := l.directAgentRequirementListSummary(normalized); err != nil {
			return nil, err
		} else if used {
			return &types.AgentRequirementListResponse{Total: summary.Total, Requirements: []types.AgentRequirementListItem{}, Summary: summary}, nil
		}
	}
	rows, totalRows, totalDetermined, err := l.visibleAgentRequirementListRows(normalized)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		if normalized.SummaryOnly {
			summary := agentRequirementListSummary(nil)
			return &types.AgentRequirementListResponse{Requirements: []types.AgentRequirementListItem{}, Summary: summary}, nil
		}
		return empty(), nil
	}
	batch, err := l.loadAgentRequirementListBatch(rows, normalized.UserID)
	if err != nil {
		return nil, err
	}
	if normalized.UserID != "" && batch.usersByID[normalized.UserID] == nil {
		return empty(), nil
	}
	if normalized.ProjectID != "" {
		project := batch.projectsByID[normalized.ProjectID]
		if strings.TrimSpace(project.ProjectID) == "" {
			return empty(), nil
		}
	}

	statusSet := agentRequirementListValueSet(normalized.Statuses)
	prioritySet := agentRequirementListValueSet(normalized.Priorities)
	normalizedKeyword := strings.ToLower(normalized.Keyword)
	normalizedTitle := strings.ToLower(normalized.Title)
	normalizedProjectName := strings.ToLower(normalized.ProjectName)
	mineBatch := &lifecycleRequirementBatchData{participantsByRequirement: batch.participantsByRequirement}
	items := make([]types.AgentRequirementListItem, 0, len(rows))
	for _, row := range rows {
		if row == nil {
			continue
		}
		status := string(requirementStatusToLifecycle(row.Status))
		if len(statusSet) > 0 {
			if _, ok := statusSet[status]; !ok {
				continue
			}
		}
		if len(prioritySet) > 0 {
			if _, ok := prioritySet[row.Priority]; !ok {
				continue
			}
		}
		if normalizedKeyword != "" && !strings.Contains(strings.ToLower(row.Title+" "+row.RequirementNo), normalizedKeyword) {
			continue
		}
		if normalizedTitle != "" && !strings.Contains(strings.ToLower(row.Title), normalizedTitle) {
			continue
		}

		projectID := ""
		if row.ProjectId.Valid {
			projectID = strings.TrimSpace(row.ProjectId.String)
		}
		project := batch.projectsByID[projectID]
		if normalizedProjectName != "" && !strings.Contains(strings.ToLower(project.ProjectName), normalizedProjectName) {
			continue
		}

		if normalized.UserID != "" && !requirementMatchesMine(row, mineBatch, normalized.UserID) {
			continue
		}
		// 这四组日期在直连 SQL 路径由 WHERE 负责，在这条内存路径必须逐个复核一遍。
		// 2026-09-20 之前只复核了 expected_go_live：completed_at 与 released_at 传了也不生效，
		// 一旦查询退回这条路径（传了 user_id、scope 未注入、或直连结果被对象级过滤削减过），
		// 筛选就静默失效，返回一批根本不在区间里的需求。新增字段照这里加，别再各写一份。
		if !agentRequirementListTimestampInRange(row.ExpectedReleaseAt, normalized.ExpectedGoLiveFrom, normalized.ExpectedGoLiveTo) {
			continue
		}
		if !agentRequirementListTimestampInRange(row.CompletedAt, normalized.CompletedAtFrom, normalized.CompletedAtTo) {
			continue
		}
		if !agentRequirementListTimestampInRange(row.ReleasedAt, normalized.ReleasedAtFrom, normalized.ReleasedAtTo) {
			continue
		}
		if !agentRequirementListDateInRange(row.ReleasedDate, normalized.ReleasedDateFrom, normalized.ReleasedDateTo) {
			continue
		}
		if normalized.UpdatedAtFrom != nil || normalized.UpdatedAtTo != nil {
			updatedAt := row.UpdatedAt.UTC()
			if normalized.UpdatedAtFrom != nil && updatedAt.Before(*normalized.UpdatedAtFrom) {
				continue
			}
			if normalized.UpdatedAtTo != nil && updatedAt.After(normalized.UpdatedAtTo.Add(24*time.Hour-time.Nanosecond)) {
				continue
			}
		}

		item := types.AgentRequirementListItem{
			ID:               row.Id,
			RequirementNo:    row.RequirementNo,
			Title:            row.Title,
			Summary:          row.Summary.String,
			Status:           status,
			StatusLabel:      agentRequirementStatusLabel(status),
			Priority:         row.Priority,
			CurrentPhaseCode: row.CurrentPhaseCode,
			CurrentPhaseName: batch.phaseNamesByRequirementCode[agentRequirementPhaseKey(row.Id, row.CurrentPhaseCode)],
			UpdatedAt:        types.FormatTime(row.UpdatedAt),
		}
		if !row.CreatedAt.IsZero() {
			item.CreatedAt = row.CreatedAt.UTC().Format(time.RFC3339Nano)
		}
		if row.ExpectedReleaseAt.Valid {
			expectedGoLive := row.ExpectedReleaseAt.Time.UTC().Format(types.TimeFormatDate)
			item.ExpectedGoLive = &expectedGoLive
		}
		if row.PmUserId.Valid {
			ownerID := strings.TrimSpace(row.PmUserId.String)
			if owner := batch.usersByID[ownerID]; owner != nil {
				item.Owner = &types.AgentObjectRef{ID: owner.Id, Name: owner.Username}
			}
		}
		items = append(items, item)
	}

	updatedTimes := make(map[string]time.Time, len(rows))
	for _, row := range rows {
		if row != nil {
			updatedTimes[row.Id] = row.UpdatedAt
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		if updatedTimes[items[i].ID].Equal(updatedTimes[items[j].ID]) {
			return items[i].ID < items[j].ID
		}
		return updatedTimes[items[i].ID].After(updatedTimes[items[j].ID])
	})
	total := len(items)
	if totalDetermined {
		total = totalRows
	}
	if normalized.SummaryOnly {
		cells := make([]agentStatusPriorityCount, 0, len(items))
		for _, item := range items {
			cells = append(cells, agentStatusPriorityCount{Status: item.Status, Priority: item.Priority, Count: 1})
		}
		summary := agentRequirementListSummary(cells)
		return &types.AgentRequirementListResponse{Total: summary.Total, Requirements: []types.AgentRequirementListItem{}, Summary: summary}, nil
	}
	// 走内存路径（传了 user_id 时）时在这里应用游标：直查路径已经在 SQL 里裁过了，
	// 重复裁一次也无害——after() 对已经裁过的结果是恒真的。
	if normalized.Cursor != nil {
		filtered := items[:0]
		for _, item := range items {
			if normalized.Cursor.after(updatedTimes[item.ID].UTC().Format(time.RFC3339Nano), item.ID) {
				filtered = append(filtered, item)
			}
		}
		items = filtered
	}
	limit := normalized.Limit
	if limit <= 0 {
		limit = agentRequirementListDefaultLimit
	}
	hasMore := len(items) > limit
	if len(items) > limit {
		items = items[:limit]
	}
	nextCursor := ""
	if hasMore && len(items) > 0 {
		last := items[len(items)-1]
		nextCursor = encodeAgentRequirementListCursor(updatedTimes[last.ID], last.ID)
	}
	if req != nil && req.IncludeWorkflowStatus {
		if err := l.enrichAgentRequirementWorkflowStatus(items); err != nil {
			return nil, err
		}
	}
	return &types.AgentRequirementListResponse{
		Total:        total,
		Truncated:    hasMore,
		Requirements: items,
		NextCursor:   nextCursor,
	}, nil
}

// visibleAgentRequirementListRows applies the same list visibility union used
// by the requirement management page: authorized businesses OR requirements
// created by / participated in by the current user. Object-level readability
// remains a second, defensive check and is intentionally not weakened here.
func (l *AgentMCPLogic) visibleAgentRequirementListRows(normalized *normalizedAgentRequirementListRequest) ([]*model.Requirements, int, bool, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.RequirementsModel == nil {
		return nil, 0, false, fmt.Errorf("requirements model is not configured")
	}
	if rows, total, used, err := l.directAgentRequirementListRows(normalized); err != nil {
		return nil, 0, false, err
	} else if used {
		return rows, total, true, nil
	}
	filter := model.RequirementsFilter{
		ProjectID:           normalized.ProjectID,
		AvailableForProject: normalized.AvailableForProject,
		SpaceID:             normalized.SpaceID,
	}
	if scope, ok := ctxkey.GetListScope(l.ctx); ok {
		filter.BusinessIDs = make([]string, len(scope.BusinessIDs))
		copy(filter.BusinessIDs, scope.BusinessIDs)
		userID, err := GetUserIDFromCtx(l.ctx)
		if err != nil {
			return nil, 0, false, err
		}
		filter.CurrentUserID = strings.TrimSpace(userID)
	}
	total, err := l.svcCtx.RequirementsModel.Count(l.ctx, filter)
	if err != nil {
		return nil, 0, false, err
	}
	if total == 0 {
		return []*model.Requirements{}, 0, true, nil
	}
	rows, err := l.svcCtx.RequirementsModel.FindList(l.ctx, filter, 0, int(total))
	if err != nil {
		return nil, 0, false, err
	}
	// The requirement management page deliberately omits permission-scope SQL
	// when the local permission middleware is disabled. Keep the Agent list on
	// that same configured visibility contract; production still performs the
	// object-level defensive check below.
	if l.svcCtx.Conf().Auth.DisableMiddleware {
		return rows, len(rows), false, nil
	}
	visibleRows, err := l.filterReadableAgentRequirements(rows)
	if err != nil {
		return nil, 0, false, err
	}
	return visibleRows, len(visibleRows), false, nil
}

// agentRequirementListTimestampInRange 判断 timestamptz 列是否落在 [from, to] 内，上限含当天整天。
// 列为 NULL 时一律判为不匹配——传了时间区间就说明调用方只要有这个时间的需求。
func agentRequirementListTimestampInRange(value sql.NullTime, from, to *time.Time) bool {
	if from == nil && to == nil {
		return true
	}
	if !value.Valid {
		return false
	}
	moment := value.Time.UTC()
	if from != nil && moment.Before(*from) {
		return false
	}
	if to != nil && moment.After(to.Add(24*time.Hour-time.Nanosecond)) {
		return false
	}
	return true
}

// agentRequirementListDateInRange 判断 date 列（released_date）是否落在闭区间内。
// date 没有时刻，必须直接比年月日：转成 UTC 再比会让东八区的当天掉到前一天，两头各差一天。
func agentRequirementListDateInRange(value sql.NullTime, from, to *time.Time) bool {
	if from == nil && to == nil {
		return true
	}
	if !value.Valid {
		return false
	}
	dayOf := func(t time.Time) time.Time {
		return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	}
	day := dayOf(value.Time)
	if from != nil && day.Before(dayOf(*from)) {
		return false
	}
	if to != nil && day.After(dayOf(*to)) {
		return false
	}
	return true
}

func agentRequirementListValueSet(values []string) map[string]struct{} {
	if len(values) == 0 {
		return nil
	}
	set := make(map[string]struct{}, len(values))
	for _, value := range values {
		set[value] = struct{}{}
	}
	return set
}

// directAgentRequirementListQuery 直连路径的查询主体：过滤条件 + 权限范围。
// 行查询、总数、统计三处共用同一份，保证口径一致。
func (l *AgentMCPLogic) directAgentRequirementListQuery(normalized *normalizedAgentRequirementListRequest, db *gorm.DB) (*gorm.DB, error) {
	query := db.WithContext(l.ctx).Table("requirements AS r").Where("r.deleted_at IS NULL")
	if normalized.ProjectName != "" {
		query = query.Joins("JOIN projects p ON p.id = r.project_id AND p.deleted_at IS NULL")
	}
	if normalized.ProjectID != "" {
		query = query.Where("r.project_id = ?", normalized.ProjectID)
	}
	if normalized.AvailableForProject != "" {
		query = query.Where("r.project_id <> ?", normalized.AvailableForProject)
	}
	if normalized.SpaceID != "" {
		query = query.Where("r.project_id IN (SELECT id FROM projects WHERE deleted_at IS NULL AND space_id = ?)", normalized.SpaceID)
	}
	if len(normalized.SpaceIDs) > 0 {
		query = query.Where("r.project_id IN (SELECT id FROM projects WHERE deleted_at IS NULL AND space_id IN ?)", normalized.SpaceIDs)
	}
	if len(normalized.Statuses) > 0 {
		statusParts := make([]string, 0, len(normalized.Statuses))
		statusArgs := make([]any, 0, 1)
		dbStatuses := make([]string, 0, len(normalized.Statuses))
		for _, status := range normalized.Statuses {
			switch status {
			case "in_progress":
				statusParts = append(statusParts, "r.status NOT IN ('DONE', 'TERMINATED')")
			case "completed":
				dbStatuses = append(dbStatuses, "DONE")
			case "terminated":
				dbStatuses = append(dbStatuses, "TERMINATED")
			}
		}
		if len(dbStatuses) > 0 {
			statusParts = append(statusParts, "r.status IN ?")
			statusArgs = append(statusArgs, dbStatuses)
		}
		if len(statusParts) > 0 {
			query = query.Where("("+strings.Join(statusParts, " OR ")+")", statusArgs...)
		}
	}
	if len(normalized.Priorities) > 0 {
		query = query.Where("r.priority IN ?", normalized.Priorities)
	}
	if normalized.Keyword != "" {
		query = query.Where("COALESCE(r.title || ' ' || r.requirement_no, r.title) ILIKE ? ESCAPE '~'", "%"+modelEscapeILIKE(normalized.Keyword)+"%")
	}
	if normalized.Title != "" {
		query = query.Where("r.title ILIKE ? ESCAPE '~'", "%"+modelEscapeILIKE(normalized.Title)+"%")
	}
	if normalized.ProjectName != "" {
		query = query.Where("p.name ILIKE ? ESCAPE '~'", "%"+modelEscapeILIKE(normalized.ProjectName)+"%")
	}
	if normalized.UpdatedAtFrom != nil {
		query = query.Where("r.updated_at >= ?", normalized.UpdatedAtFrom.UTC())
	}
	if normalized.UpdatedAtTo != nil {
		query = query.Where("r.updated_at < ?", normalized.UpdatedAtTo.Add(24*time.Hour).UTC())
	}
	if normalized.ExpectedGoLiveFrom != nil {
		query = query.Where("r.expected_release_at >= ?", normalized.ExpectedGoLiveFrom.UTC())
	}
	if normalized.ExpectedGoLiveTo != nil {
		query = query.Where("r.expected_release_at < ?", normalized.ExpectedGoLiveTo.Add(24*time.Hour).UTC())
	}
	// 完成 / 上线时间：区间语义与上面几对完全一致（含当日、按平台时区 UTC+8 的日界），
	// 不另起一套，免得同一份 describe 里出现两种"to 含不含当天"。
	if normalized.CompletedAtFrom != nil {
		query = query.Where("r.completed_at >= ?", normalized.CompletedAtFrom.UTC())
	}
	if normalized.CompletedAtTo != nil {
		query = query.Where("r.completed_at < ?", normalized.CompletedAtTo.Add(24*time.Hour).UTC())
	}
	if normalized.ReleasedAtFrom != nil {
		query = query.Where("r.released_at >= ?", normalized.ReleasedAtFrom.UTC())
	}
	if normalized.ReleasedAtTo != nil {
		query = query.Where("r.released_at < ?", normalized.ReleasedAtTo.Add(24*time.Hour).UTC())
	}
	// released_date 是 date 列，不是 timestamptz，所以这里用闭区间的日期字面量比较，
	// 不能照抄上面几组「转 UTC + 上限加一天」的写法：把 date 和 UTC 时间戳比，
	// 东八区的当天会被算成前一天，区间两头各差一天。
	if normalized.ReleasedDateFrom != nil {
		query = query.Where("r.released_date >= ?", normalized.ReleasedDateFrom.Format("2006-01-02"))
	}
	if normalized.ReleasedDateTo != nil {
		query = query.Where("r.released_date <= ?", normalized.ReleasedDateTo.Format("2006-01-02"))
	}

	if !l.svcCtx.Conf().Auth.DisableMiddleware && !IsAdminFromCtx(l.ctx) {
		scope, _ := ctxkey.GetListScope(l.ctx)
		userID, err := GetUserIDFromCtx(l.ctx)
		if err != nil {
			return nil, err
		}
		permParts := make([]string, 0, 3)
		permArgs := make([]any, 0, 4)
		if len(scope.BusinessIDs) > 0 {
			// 与需求管理页同口径（query_search_logic.go buildAuthBusinessScopeFilter）：
			// 主业务线 business_id、主导业务线 lead_business_id、关联表 requirement_business 三者任一命中即可见。
			// 漏掉 lead_business_id 会让「business_id 为空、只有 lead_business_id」那批需求在 MCP 侧整体消失：
			// 这类需求占比三成左右，且它们基本不在 requirement_business 里，关联表兜不住。
			permParts = append(permParts, "(r.business_id IN ? OR r.lead_business_id IN ? OR EXISTS (SELECT 1 FROM requirement_business rb WHERE rb.requirement_id = r.id AND rb.business_id IN ?))")
			permArgs = append(permArgs, scope.BusinessIDs, scope.BusinessIDs, scope.BusinessIDs)
		}
		if strings.TrimSpace(userID) != "" {
			permParts = append(permParts, "r.created_by = ?")
			permArgs = append(permArgs, userID)
			permParts = append(permParts, "EXISTS (SELECT 1 FROM requirement_participants rp WHERE rp.requirement_id = r.id AND rp.deleted_at IS NULL AND rp.user_id = ?)")
			permArgs = append(permArgs, userID)
		}
		if len(permParts) == 0 {
			query = query.Where("1 = 0")
		} else {
			query = query.Where("("+strings.Join(permParts, " OR ")+")", permArgs...)
		}
	}
	return query, nil
}

// directAgentRequirementListEligible 直连 SQL 路径的前置条件，行查询与统计查询共用——
// 两边判据一旦不一致，summary 的 total 就会和列表的 total 对不上。
func (l *AgentMCPLogic) directAgentRequirementListEligible(normalized *normalizedAgentRequirementListRequest) bool {
	if normalized == nil || normalized.UserID != "" || l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return false
	}
	if !l.svcCtx.Conf().Auth.DisableMiddleware && !IsAdminFromCtx(l.ctx) {
		if _, ok := ctxkey.GetListScope(l.ctx); !ok {
			return false
		}
	}
	return true
}

// directAgentRequirementListSummary R8：同一套过滤与权限条件下按 状态 × 优先级 GROUP BY。
func (l *AgentMCPLogic) directAgentRequirementListSummary(normalized *normalizedAgentRequirementListRequest) (*types.AgentListSummary, bool, error) {
	if !l.directAgentRequirementListEligible(normalized) {
		return nil, false, nil
	}
	query, err := l.directAgentRequirementListQuery(normalized, l.svcCtx.DefaultDB)
	if err != nil {
		return nil, false, err
	}
	var cells []agentStatusPriorityCount
	if err := query.
		Select("r.status AS status, r.priority AS priority, COUNT(DISTINCT r.id) AS count").
		Group("r.status, r.priority").
		Scan(&cells).Error; err != nil {
		return nil, false, err
	}
	return agentRequirementListSummary(cells), true, nil
}

func (l *AgentMCPLogic) directAgentRequirementListRows(normalized *normalizedAgentRequirementListRequest) ([]*model.Requirements, int, bool, error) {
	if !l.directAgentRequirementListEligible(normalized) {
		return nil, 0, false, nil
	}

	buildQuery := func(db *gorm.DB) (*gorm.DB, error) {
		return l.directAgentRequirementListQuery(normalized, db)
	}

	countQuery, err := buildQuery(l.svcCtx.DefaultDB)
	if err != nil {
		return nil, 0, false, err
	}
	var total int64
	if err := countQuery.Distinct("r.id").Count(&total).Error; err != nil {
		return nil, 0, false, err
	}
	if total == 0 {
		return []*model.Requirements{}, 0, true, nil
	}

	fetchLimit := normalized.Limit
	if fetchLimit <= 0 {
		fetchLimit = agentRequirementListDefaultLimit
	}
	rowsQuery, err := buildQuery(l.svcCtx.DefaultDB)
	if err != nil {
		return nil, 0, false, err
	}
	if normalized.Cursor != nil {
		cursorTime, cursorErr := normalized.Cursor.Time()
		if cursorErr != nil {
			return nil, 0, false, cursorErr
		}
		// Compare the same full-precision tuple used by SQL ordering and the cursor.
		rowsQuery = rowsQuery.Where(
			`(r.updated_at < ? OR (r.updated_at = ? AND r.id::text > ?))`,
			cursorTime.UTC(), cursorTime.UTC(), normalized.Cursor.ID)
	}
	// 多取一条：**用它来判断"还有没有下一页"，而不是用 total**。
	// total 是不带游标条件的匹配总数，翻到最后一页时它依然大于本页条数，
	// 拿它判断会让 next_cursor 永远非空，调用方陷入死循环。
	var rawRows []model.Requirements
	if err := rowsQuery.Select("r.*").Order("r.updated_at DESC").Order("r.id ASC").Limit(fetchLimit + 1).Find(&rawRows).Error; err != nil {
		return nil, 0, false, err
	}
	rows := make([]*model.Requirements, 0, len(rawRows))
	for i := range rawRows {
		rows = append(rows, &rawRows[i])
	}
	if !l.svcCtx.Conf().Auth.DisableMiddleware && !IsAdminFromCtx(l.ctx) {
		visibleRows, err := l.filterReadableAgentRequirements(rows)
		if err != nil {
			return nil, 0, false, err
		}
		if len(visibleRows) != len(rows) {
			return nil, 0, false, nil
		}
		rows = visibleRows
	}
	return rows, int(total), true, nil
}

func modelEscapeILIKE(value string) string {
	replacer := strings.NewReplacer("~", "~~", "%", "~%", "_", "~_")
	return replacer.Replace(value)
}

func (l *AgentMCPLogic) loadAgentRequirementListBatch(rows []*model.Requirements, filterUserID string) (*agentRequirementListBatch, error) {
	batch := &agentRequirementListBatch{
		participantsByRequirement:   map[string][]*model.RequirementParticipants{},
		phaseNamesByRequirementCode: map[string]string{},
		projectsByID:                map[string]lifecycleRequirementProjectContext{},
		usersByID:                   map[string]*model.Users{},
	}
	if len(rows) == 0 {
		return batch, nil
	}

	requirementIDs := make([]string, 0, len(rows))
	visibleRequirementIDs := make(map[string]struct{}, len(rows))
	ownerIDs := make(map[string]struct{})
	projectIDs := make(map[string]struct{})
	for _, row := range rows {
		if row == nil {
			continue
		}
		requirementIDs = append(requirementIDs, row.Id)
		visibleRequirementIDs[row.Id] = struct{}{}
		if row.PmUserId.Valid && strings.TrimSpace(row.PmUserId.String) != "" {
			ownerIDs[strings.TrimSpace(row.PmUserId.String)] = struct{}{}
		}
		if row.ProjectId.Valid && strings.TrimSpace(row.ProjectId.String) != "" {
			projectIDs[strings.TrimSpace(row.ProjectId.String)] = struct{}{}
		}
	}

	if l.svcCtx.RequirementParticipantsModel != nil && len(requirementIDs) > 0 {
		participants, err := l.svcCtx.RequirementParticipantsModel.FindByRequirements(l.ctx, requirementIDs)
		if err != nil {
			return nil, err
		}
		for _, participant := range participants {
			if participant == nil {
				continue
			}
			if _, visible := visibleRequirementIDs[participant.RequirementId]; !visible {
				continue
			}
			batch.participantsByRequirement[participant.RequirementId] = append(batch.participantsByRequirement[participant.RequirementId], participant)
		}
	}

	if l.svcCtx.RequirementPhasesModel != nil && len(requirementIDs) > 0 {
		phases, err := l.svcCtx.RequirementPhasesModel.FindByRequirements(l.ctx, requirementIDs)
		if err != nil {
			return nil, err
		}
		for _, phase := range phases {
			if phase == nil {
				continue
			}
			if _, visible := visibleRequirementIDs[phase.RequirementId]; !visible {
				continue
			}
			batch.phaseNamesByRequirementCode[agentRequirementPhaseKey(phase.RequirementId, phase.PhaseCode)] = strings.TrimSpace(phase.PhaseName)
		}
	}

	filterUserID = strings.TrimSpace(filterUserID)
	if filterUserID != "" {
		ownerIDs[filterUserID] = struct{}{}
	}
	if l.svcCtx.UsersModel != nil && len(ownerIDs) > 0 {
		users, err := l.svcCtx.UsersModel.FindByIDs(l.ctx, mapKeys(ownerIDs))
		if err != nil {
			return nil, err
		}
		for _, user := range users {
			if user != nil {
				batch.usersByID[user.Id] = user
			}
		}
	}

	for _, projectID := range mapKeys(projectIDs) {
		project, err := l.lifecycle.resolveRequirementProjectContext(projectID)
		if err != nil {
			return nil, err
		}
		batch.projectsByID[projectID] = project
	}
	return batch, nil
}

func agentRequirementPhaseKey(requirementID string, phaseCode string) string {
	return strings.TrimSpace(requirementID) + "\x00" + strings.ToUpper(strings.TrimSpace(phaseCode))
}
