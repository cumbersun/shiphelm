package logic

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	permissionmiddleware "gateai_aicp/apps/backend/internal/middleware/permission"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	globalSearchSourceLimit      = 20
	globalSearchSourceFetchLimit = globalSearchSourceLimit + 1
	globalSearchMixedSourceLimit = 8
	globalSearchMixedFetchLimit  = globalSearchMixedSourceLimit + 1
	globalSearchSourceTimeout    = 1500 * time.Millisecond
	globalSearchOverallTimeout   = 2500 * time.Millisecond
)

type globalNavigationSource struct {
	name   string
	search func(context.Context) ([]types.GlobalSearchResult, error)
}

type globalNavigationSourceResult struct {
	name  string
	items []types.GlobalSearchResult
	err   error
}

func collectGlobalNavigationSources(
	ctx context.Context,
	perSourceTimeout time.Duration,
	overallTimeout time.Duration,
	sources []globalNavigationSource,
) ([]types.GlobalSearchResult, []string) {
	if len(sources) == 0 {
		return []types.GlobalSearchResult{}, nil
	}
	results := make(chan globalNavigationSourceResult, len(sources))
	pending := make(map[string]struct{}, len(sources))
	for _, source := range sources {
		source := source
		pending[source.name] = struct{}{}
		go func() {
			sourceCtx, cancel := context.WithTimeout(ctx, perSourceTimeout)
			defer cancel()
			items, err := source.search(sourceCtx)
			if err == nil && sourceCtx.Err() != nil {
				err = sourceCtx.Err()
			}
			results <- globalNavigationSourceResult{name: source.name, items: items, err: err}
		}()
	}

	overallCtx, cancel := context.WithTimeout(ctx, overallTimeout)
	defer cancel()
	items := make([]types.GlobalSearchResult, 0)
	unavailable := make([]string, 0)
	for len(pending) > 0 {
		select {
		case result := <-results:
			if _, ok := pending[result.name]; !ok {
				continue
			}
			delete(pending, result.name)
			if result.err != nil {
				unavailable = append(unavailable, result.name)
				continue
			}
			items = append(items, result.items...)
		case <-overallCtx.Done():
			for name := range pending {
				unavailable = append(unavailable, name)
			}
			pending = map[string]struct{}{}
		}
	}
	sort.Strings(unavailable)
	return items, unavailable
}

var (
	ErrGlobalSearchSpaceRequired    = errors.New("current space is required")
	ErrGlobalSearchSpaceUnavailable = errors.New("current space is unavailable")
)

var navigationFavoriteTypes = map[string]bool{
	"page": true, "space": true, "project": true, "requirement": true,
	"task": true, "bug": true, "query_view": true, "resource_calendar_view": true,
}

var navigationPageTitles = map[string]string{
	"/":                                "工作台",
	"/project-space/projects":          "项目管理",
	"/project-space/requirements-v2":   "需求管理",
	"/project-space/bugs":              "BUG 管理",
	"/project-space/resource-calendar": "资源日历",
	"/project-space/sprints":           "迭代管理",
	"/project-space/view-management":   "视图管理",
	"/project-space/space-management":  "空间配置",
	"/admin/spaces":                    "空间管理",
	"/admin/role-management":           "角色管理",
	"/metrics":                         "数据与度量",
	"/skills":                          "SkillHub",
	"/knowledge-bases":                 "上下文引擎",
	"/agent-management":                "AI 助手",
	"/mcp":                             "MCP&Skill配置",
}

type GlobalNavigationLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewGlobalNavigationLogic(ctx context.Context, svcCtx *svc.ServiceContext) *GlobalNavigationLogic {
	return &GlobalNavigationLogic{ctx: ctx, svcCtx: svcCtx}
}

func (l *GlobalNavigationLogic) Search(query, currentSpaceID string) (*types.GlobalSearchResponse, error) {
	return l.SearchWithRequest(types.GlobalSearchRequest{Query: query, CurrentSpaceID: currentSpaceID})
}

func (l *GlobalNavigationLogic) SearchWithRequest(req types.GlobalSearchRequest) (*types.GlobalSearchResponse, error) {
	query := strings.TrimSpace(req.Query)
	currentSpaceID := strings.TrimSpace(req.CurrentSpaceID)
	if query == "" && strings.TrimSpace(req.TargetType) == "" {
		return &types.GlobalSearchResponse{List: []types.GlobalSearchResult{}}, nil
	}
	if currentSpaceID == "" {
		return nil, ErrGlobalSearchSpaceRequired
	}
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("database not configured")
	}

	currentSpace, err := l.resolveCurrentActiveSpace(currentSpaceID)
	if err != nil {
		return nil, ErrGlobalSearchSpaceUnavailable
	}
	spaceNames := map[string]string{currentSpace.ID: currentSpace.Name}
	if strings.TrimSpace(req.TargetType) != "" {
		return l.searchScoped(req, currentSpace, spaceNames)
	}

	sources := []globalNavigationSource{
		{name: "projects", search: func(ctx context.Context) ([]types.GlobalSearchResult, error) {
			return NewGlobalNavigationLogic(ctx, l.svcCtx).searchProjects(query, currentSpaceID, globalSearchMixedFetchLimit, types.GlobalSearchFilter{})
		}},
		{name: "requirements", search: func(ctx context.Context) ([]types.GlobalSearchResult, error) {
			lifecycleLogic := NewLifecycleAPILogic(ctx, l.svcCtx)
			resp, err := lifecycleLogic.ListRequirements(&types.LifecycleRequirementsQuery{Page: 1, PageSize: globalSearchMixedFetchLimit, Title: query, SpaceID: currentSpaceID})
			if err != nil {
				return nil, err
			}
			items := make([]types.GlobalSearchResult, 0, min(len(resp.List), globalSearchMixedFetchLimit))
			seen := make(map[string]bool)
			for _, requirement := range resp.List {
				if !matchGlobalSearch(query, requirement.ID, requirement.RequirementNo, requirement.Title) {
					continue
				}
				items = append(items, requirementGlobalSearchResult(requirement))
				seen[requirement.ID] = true
				if len(items) >= globalSearchMixedFetchLimit {
					break
				}
			}
			// Title filtering is intentionally broad; exact ID/number resolution keeps direct navigation reliable.
			var exactID string
			if err := l.svcCtx.DefaultDB.WithContext(ctx).Raw(`
			SELECT r.id::text FROM requirements r
			JOIN projects p ON p.id = r.project_id AND p.deleted_at IS NULL
			WHERE r.deleted_at IS NULL AND p.space_id::text = ?
			  AND (lower(trim(r.id::text)) = lower(trim(?)) OR lower(trim(r.requirement_no)) = lower(trim(?)))
			LIMIT 1`, currentSpaceID, query, query).Scan(&exactID).Error; err == nil && exactID != "" && !seen[exactID] {
				if lifecycleLogic.EnsureRequirementReadable(exactID) == nil {
					if requirement, getErr := lifecycleLogic.GetRequirement(exactID); getErr == nil {
						items = append(items, requirementGlobalSearchResult(*requirement))
					}
				}
			}
			return items, nil
		}},
		{name: "bugs", search: func(ctx context.Context) ([]types.GlobalSearchResult, error) {
			return NewGlobalNavigationLogic(ctx, l.svcCtx).searchBugs(query, currentSpaceID, spaceNames)
		}},
		{name: "tasks", search: func(ctx context.Context) ([]types.GlobalSearchResult, error) {
			return NewGlobalNavigationLogic(ctx, l.svcCtx).searchTasks(query, currentSpaceID)
		}},
		{name: "views", search: func(ctx context.Context) ([]types.GlobalSearchResult, error) {
			items := make([]types.GlobalSearchResult, 0)
			resp, err := NewQueryViewLogic(ctx, l.svcCtx).List(&ListQueryViewsRequest{SpaceID: currentSpaceID, Keyword: query, Page: 1, PageSize: globalSearchMixedFetchLimit})
			if err != nil {
				return nil, err
			}
			for _, view := range resp.List {
				resultType := "query_view"
				if strings.EqualFold(view.Entity, "schedule") {
					resultType = "resource_calendar_view"
				}
				items = append(items, types.GlobalSearchResult{Type: resultType, TargetID: view.ID, Title: view.Name, SpaceID: currentSpaceID, SpaceName: currentSpace.Name, Entity: view.Entity})
			}
			return items, nil
		}},
	}
	found, unavailable := collectGlobalNavigationSources(l.ctx, globalSearchSourceTimeout, globalSearchOverallTimeout, sources)
	response := &types.GlobalSearchResponse{List: []types.GlobalSearchResult{}, UnavailableSources: unavailable}
	for _, item := range found {
		if item.SpaceID != currentSpaceID {
			continue
		}
		item.Score = scoreGlobalSearchResult(query, item)
		response.List = append(response.List, item)
	}
	sort.SliceStable(response.List, func(i, j int) bool {
		if response.List[i].Score == response.List[j].Score {
			if response.List[i].Type == response.List[j].Type {
				return strings.ToLower(response.List[i].Title) < strings.ToLower(response.List[j].Title)
			}
			return response.List[i].Type < response.List[j].Type
		}
		return response.List[i].Score > response.List[j].Score
	})
	response.Total = len(response.List)
	groupCounts := make(map[string]int)
	grouped := make([]types.GlobalSearchResult, 0, len(response.List))
	for _, item := range response.List {
		group := item.Type
		if item.Type == "query_view" || item.Type == "resource_calendar_view" {
			group = "views"
		}
		if groupCounts[group] >= globalSearchMixedSourceLimit {
			continue
		}
		groupCounts[group]++
		grouped = append(grouped, item)
	}
	response.List = grouped
	response.HasMore = response.Total > len(response.List)
	return response, nil
}

func (l *GlobalNavigationLogic) resolveCurrentActiveSpace(spaceID string) (types.LifecycleSpace, error) {
	spaceID = strings.TrimSpace(spaceID)
	if l.svcCtx == nil || l.svcCtx.SpaceRepo == nil {
		return types.LifecycleSpace{}, fmt.Errorf("space repository not configured")
	}
	if scope, ok := ctxkey.GetListScope(l.ctx); ok && !containsFold(scope.SpaceIDs, spaceID) {
		return types.LifecycleSpace{}, ErrGlobalSearchSpaceUnavailable
	}
	row, err := l.svcCtx.SpaceRepo.Get(l.ctx, spaceID)
	if err != nil || !strings.EqualFold(strings.TrimSpace(row.Status), "ACTIVE") {
		return types.LifecycleSpace{}, ErrGlobalSearchSpaceUnavailable
	}
	return types.LifecycleSpace{ID: row.ID, Name: row.Name, Status: row.Status}, nil
}

func (l *GlobalNavigationLogic) listAllActiveSpaces() ([]types.LifecycleSpace, error) {
	const pageSize = 100
	items := make([]types.LifecycleSpace, 0, pageSize)
	for page := 1; ; page++ {
		response, err := NewLifecycleAPILogic(l.ctx, l.svcCtx).ListSpaces(&types.LifecycleSpacesQuery{Status: "ACTIVE", Page: page, PageSize: pageSize})
		if err != nil {
			return nil, err
		}
		items = append(items, response.List...)
		if len(response.List) == 0 || int64(len(items)) >= response.Total {
			return items, nil
		}
	}
}

func (l *GlobalNavigationLogic) searchScoped(req types.GlobalSearchRequest, currentSpace types.LifecycleSpace, spaceNames map[string]string) (*types.GlobalSearchResponse, error) {
	var source globalNavigationSource
	switch strings.ToLower(strings.TrimSpace(req.TargetType)) {
	case "project":
		source = globalNavigationSource{name: "projects", search: func(ctx context.Context) ([]types.GlobalSearchResult, error) {
			return NewGlobalNavigationLogic(ctx, l.svcCtx).searchScopedProjects(req.Query, currentSpace.ID, req.Filter)
		}}
	case "requirement":
		source = globalNavigationSource{name: "requirements", search: func(ctx context.Context) ([]types.GlobalSearchResult, error) {
			return NewGlobalNavigationLogic(ctx, l.svcCtx).searchScopedRequirements(req, currentSpace.ID)
		}}
	case "task":
		source = globalNavigationSource{name: "tasks", search: func(ctx context.Context) ([]types.GlobalSearchResult, error) {
			return NewGlobalNavigationLogic(ctx, l.svcCtx).searchScopedTasks(req, currentSpace.ID)
		}}
	case "bug":
		source = globalNavigationSource{name: "bugs", search: func(ctx context.Context) ([]types.GlobalSearchResult, error) {
			return NewGlobalNavigationLogic(ctx, l.svcCtx).searchScopedBugs(req, currentSpace.ID, spaceNames)
		}}
	case "query_view":
		source = globalNavigationSource{name: "views", search: func(ctx context.Context) ([]types.GlobalSearchResult, error) {
			return NewGlobalNavigationLogic(ctx, l.svcCtx).searchScopedViews(req.Query, currentSpace, false)
		}}
	case "resource_calendar_view":
		source = globalNavigationSource{name: "views", search: func(ctx context.Context) ([]types.GlobalSearchResult, error) {
			return NewGlobalNavigationLogic(ctx, l.svcCtx).searchScopedViews(req.Query, currentSpace, true)
		}}
	default:
		return nil, fmt.Errorf("unsupported search target type")
	}
	items, unavailable := collectGlobalNavigationSources(
		l.ctx, globalSearchSourceTimeout, globalSearchOverallTimeout, []globalNavigationSource{source},
	)
	if len(unavailable) > 0 {
		return &types.GlobalSearchResponse{List: []types.GlobalSearchResult{}, UnavailableSources: unavailable}, nil
	}
	for index := range items {
		items[index].Score = scoreGlobalSearchResult(req.Query, items[index])
	}
	var facets *types.GlobalSearchFacets
	filtered := make([]types.GlobalSearchResult, 0, len(items))
	for _, item := range items {
		if matchesGlobalSearchFilter(item, req.Filter) {
			filtered = append(filtered, item)
		}
	}
	return buildScopedGlobalSearchResponse(filtered, facets, globalSearchSourceLimit), nil
}

func (l *GlobalNavigationLogic) searchScopedProjects(query, spaceID string, filter types.GlobalSearchFilter) ([]types.GlobalSearchResult, error) {
	return l.searchProjects(query, spaceID, globalSearchSourceFetchLimit, filter)
}

func requirementGlobalSearchResult(requirement types.LifecycleRequirement) types.GlobalSearchResult {
	return types.GlobalSearchResult{
		Type: "requirement", TargetID: requirement.ID, Title: requirement.Title, Number: requirement.RequirementNo,
		SpaceID: requirement.SpaceID, SpaceName: requirement.SpaceName, ProjectID: requirement.ProjectID, ProjectName: requirement.ProjectName,
		Status: string(requirement.Status), StatusLabel: requirement.StatusText, Priority: requirement.Priority, UpdatedAt: requirement.UpdatedAt,
	}
}

func (l *GlobalNavigationLogic) searchProjects(query, spaceID string, limit int, filter types.GlobalSearchFilter) ([]types.GlobalSearchResult, error) {
	if l.svcCtx == nil || l.svcCtx.ProjectRepo == nil {
		return nil, fmt.Errorf("project repository not configured")
	}
	lifecycleLogic := NewLifecycleAPILogic(l.ctx, l.svcCtx)
	scope, _ := ctxkey.GetListScope(l.ctx)
	userID, _ := lifecycleLogic.ResolveLifecycleUserID("")
	rows, err := l.svcCtx.ProjectRepo.List(l.ctx, repo.ProjectListFilter{
		SpaceID:       strings.TrimSpace(spaceID),
		BusinessIDs:   scope.BusinessIDs,
		CurrentUserID: strings.TrimSpace(userID),
		Keyword:       strings.TrimSpace(query),
		Limit:         limit,
		Statuses:      filter.Statuses,
		Priorities:    filter.Priorities,
	})
	if err != nil {
		return nil, err
	}
	projects, err := lifecycleLogic.enrichProjectsWithMembers(rows)
	if err != nil {
		return nil, err
	}
	items := make([]types.GlobalSearchResult, 0, len(projects))
	for _, project := range projects {
		personID, personName := "", ""
		if project.Owner != nil {
			personID, personName = project.Owner.ID, project.Owner.Username
		} else if len(project.Owners) > 0 {
			personID, personName = project.Owners[0].ID, project.Owners[0].Username
		}
		items = append(items, types.GlobalSearchResult{
			Type: "project", TargetID: project.ID, Title: project.Name,
			Number: firstNotEmpty(project.ProjectNo, project.ProjectKey), SpaceID: project.SpaceID, SpaceName: project.SpaceName,
			Status: project.Status, Priority: project.Priority, PersonID: personID, PersonName: personName, UpdatedAt: project.UpdatedAt,
		})
	}
	return items, nil
}

func (l *GlobalNavigationLogic) searchScopedRequirements(req types.GlobalSearchRequest, spaceID string) ([]types.GlobalSearchResult, error) {
	query := strings.TrimSpace(req.Query)
	participantID := strings.TrimSpace(req.Filter.PersonID)
	type requirementRow struct {
		ID, Title, RequirementNo, RawStatus, Priority, ProjectID, ProjectName, SpaceID, SpaceName string
		PersonID, PersonName                                                                      string
		UpdatedAt                                                                                 time.Time
	}
	args := make([]any, 0)
	permission := ""
	if scope, ok := ctxkey.GetListScope(l.ctx); ok {
		userID, _ := NewLifecycleAPILogic(l.ctx, l.svcCtx).ResolveLifecycleUserID("")
		parts := make([]string, 0, 3)
		if len(scope.BusinessIDs) > 0 {
			parts = append(parts, "(r.business_id IN ? OR EXISTS (SELECT 1 FROM requirement_business rb WHERE rb.requirement_id = r.id AND rb.business_id IN ?))")
			args = append(args, scope.BusinessIDs, scope.BusinessIDs)
		}
		if strings.TrimSpace(userID) != "" {
			parts = append(parts, "r.created_by = ?", "EXISTS (SELECT 1 FROM requirement_participants visible_rp WHERE visible_rp.requirement_id = r.id AND visible_rp.deleted_at IS NULL AND visible_rp.user_id = ?)")
			args = append(args, userID, userID)
		}
		if len(parts) == 0 {
			permission = " AND 1 = 0"
		} else {
			permission = " AND (" + strings.Join(parts, " OR ") + ")"
		}
	}
	args = append(args, spaceID)
	participantJoin := ""
	if strings.TrimSpace(participantID) != "" {
		participantJoin = " AND EXISTS (SELECT 1 FROM requirement_participants selected_rp WHERE selected_rp.requirement_id = r.id AND selected_rp.deleted_at IS NULL AND selected_rp.user_id::text = ?)"
		args = append(args, strings.TrimSpace(participantID))
	}
	keywordFilter := ""
	if strings.TrimSpace(query) != "" {
		keywordFilter = " AND (r.title ILIKE ? OR r.requirement_no ILIKE ? OR r.id::text ILIKE ?)"
		pattern := "%" + strings.TrimSpace(query) + "%"
		args = append(args, pattern, pattern, pattern)
	}
	statusFilter := buildRequirementStatusSQL(req.Filter.Statuses)
	priorityFilter := ""
	if len(req.Filter.Priorities) > 0 {
		priorityFilter = " AND upper(COALESCE(r.priority, '')) IN ?"
		priorities := make([]string, 0, len(req.Filter.Priorities))
		for _, priority := range req.Filter.Priorities {
			priorities = append(priorities, strings.ToUpper(strings.TrimSpace(priority)))
		}
		args = append(args, priorities)
	}
	rows := make([]requirementRow, 0)
	statement := `
		SELECT r.id::text AS id, r.title, COALESCE(r.requirement_no, '') AS requirement_no,
		       COALESCE(r.status, '') AS raw_status, COALESCE(r.priority, '') AS priority,
		       p.id::text AS project_id, p.name AS project_name, s.id::text AS space_id, s.name AS space_name,
		       COALESCE(CASE WHEN ? <> '' THEN ? ELSE r.pm_user_id::text END, '') AS person_id,
		       COALESCE(selected_user.username, pm.username, '') AS person_name, r.updated_at
		FROM requirements r
		JOIN projects p ON p.id = r.project_id AND p.deleted_at IS NULL
		JOIN spaces s ON s.id = p.space_id AND s.deleted_at IS NULL
		LEFT JOIN users pm ON pm.id = r.pm_user_id AND pm.deleted_at IS NULL
		LEFT JOIN users selected_user ON selected_user.id::text = ? AND selected_user.deleted_at IS NULL
		WHERE r.deleted_at IS NULL` + permission + ` AND p.space_id::text = ?` + participantJoin + keywordFilter + statusFilter + priorityFilter + `
		ORDER BY r.updated_at DESC, r.id
		LIMIT ` + fmt.Sprint(globalSearchSourceFetchLimit)
	queryArgs := []any{strings.TrimSpace(participantID), strings.TrimSpace(participantID), strings.TrimSpace(participantID)}
	queryArgs = append(queryArgs, args...)
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(statement, queryArgs...).Scan(&rows).Error; err != nil {
		return nil, err
	}
	items := make([]types.GlobalSearchResult, 0, len(rows))
	for _, row := range rows {
		status := "in_progress"
		switch strings.ToUpper(strings.TrimSpace(row.RawStatus)) {
		case "DONE", "COMPLETED":
			status = "completed"
		case "TERMINATED":
			status = "terminated"
		}
		items = append(items, types.GlobalSearchResult{
			Type: "requirement", TargetID: row.ID, Title: row.Title, Number: row.RequirementNo,
			SpaceID: row.SpaceID, SpaceName: row.SpaceName, ProjectID: row.ProjectID, ProjectName: row.ProjectName,
			Status: status, Priority: row.Priority, PersonID: row.PersonID, PersonName: row.PersonName, UpdatedAt: row.UpdatedAt.Unix(),
		})
	}
	return items, nil
}

func (l *GlobalNavigationLogic) searchScopedBugs(req types.GlobalSearchRequest, spaceID string, spaceNames map[string]string) ([]types.GlobalSearchResult, error) {
	resp, err := NewBugLogic(l.ctx, l.svcCtx).List(&types.BugsQuery{
		SpaceId: spaceID, Keyword: strings.TrimSpace(req.Query), Status: strings.Join(req.Filter.Statuses, ","),
		Severity: strings.Join(req.Filter.Priorities, ","), AssigneeId: strings.TrimSpace(req.Filter.PersonID),
		Page: 1, PageSize: globalSearchSourceFetchLimit, SortBy: "updated_at", SortOrder: "desc",
	})
	if err != nil {
		return nil, err
	}
	items := make([]types.GlobalSearchResult, 0, len(resp.List))
	for _, bug := range resp.List {
		personID, personName := "", ""
		if len(bug.Assignees) > 0 {
			personID, personName = bug.Assignees[0].UserId, bug.Assignees[0].UserName
			for _, assignee := range bug.Assignees {
				if strings.EqualFold(assignee.UserId, req.Filter.PersonID) {
					personID, personName = assignee.UserId, assignee.UserName
					break
				}
			}
		}
		item := bugGlobalSearchResult(bug, spaceID, spaceNames[spaceID], "")
		item.PersonID, item.PersonName = personID, personName
		items = append(items, item)
	}
	return items, nil
}

func (l *GlobalNavigationLogic) searchScopedViews(query string, currentSpace types.LifecycleSpace, resourceCalendar bool) ([]types.GlobalSearchResult, error) {
	req := &ListQueryViewsRequest{
		SpaceID: currentSpace.ID, Keyword: strings.TrimSpace(query), Page: 1, PageSize: globalSearchSourceFetchLimit,
	}
	resultType := "query_view"
	if resourceCalendar {
		req.Entity = "schedule"
		resultType = "resource_calendar_view"
	} else {
		req.ExcludedEntity = "schedule"
	}
	resp, err := NewQueryViewLogic(l.ctx, l.svcCtx).List(req)
	if err != nil {
		return nil, err
	}
	items := make([]types.GlobalSearchResult, 0, len(resp.List))
	for _, view := range resp.List {
		items = append(items, types.GlobalSearchResult{
			Type: resultType, TargetID: view.ID, Title: view.Name, SpaceID: currentSpace.ID,
			SpaceName: currentSpace.Name, Entity: view.Entity, UpdatedAt: view.UpdatedAt.Unix(),
		})
	}
	return items, nil
}

func (l *GlobalNavigationLogic) searchScopedTasks(req types.GlobalSearchRequest, spaceID string) ([]types.GlobalSearchResult, error) {
	query := strings.TrimSpace(req.Query)
	type taskRow struct {
		ID, Title, RequirementID, RequirementName, RequirementNo, CardID string
		ProjectID, ProjectName, SpaceID, SpaceName, Status, Priority     string
		PersonID, PersonName                                             string
		UpdatedAt                                                        time.Time
	}
	args := make([]any, 0)
	permission := ""
	if scope, ok := ctxkey.GetListScope(l.ctx); ok {
		userID, _ := NewLifecycleAPILogic(l.ctx, l.svcCtx).ResolveLifecycleUserID("")
		parts := make([]string, 0, 3)
		if len(scope.BusinessIDs) > 0 {
			parts = append(parts, "(r.business_id IN ? OR EXISTS (SELECT 1 FROM requirement_business rb WHERE rb.requirement_id = r.id AND rb.business_id IN ?))")
			args = append(args, scope.BusinessIDs, scope.BusinessIDs)
		}
		if strings.TrimSpace(userID) != "" {
			parts = append(parts, "r.created_by = ?", "EXISTS (SELECT 1 FROM requirement_participants rp WHERE rp.requirement_id = r.id AND rp.deleted_at IS NULL AND rp.user_id = ?)")
			args = append(args, userID, userID)
		}
		if len(parts) == 0 {
			permission = " AND 1 = 0"
		} else {
			permission = " AND (" + strings.Join(parts, " OR ") + ")"
		}
	}
	args = append(args, spaceID)
	keywordFilter := ""
	if query != "" {
		keywordFilter = " AND (wi.title ILIKE ? OR wi.id::text ILIKE ? OR r.title ILIKE ? OR r.requirement_no ILIKE ?)"
		pattern := "%" + query + "%"
		args = append(args, pattern, pattern, pattern, pattern)
	}
	statusFilter := ""
	if len(req.Filter.Statuses) > 0 {
		statusFilter = " AND lower(COALESCE(wi.status, '')) IN ?"
		statuses := make([]string, 0, len(req.Filter.Statuses))
		for _, status := range req.Filter.Statuses {
			statuses = append(statuses, strings.ToLower(strings.TrimSpace(status)))
		}
		args = append(args, statuses)
	}
	priorityFilter := ""
	if len(req.Filter.Priorities) > 0 {
		priorityFilter = " AND upper(COALESCE(NULLIF(wi.extra::jsonb #>> '{agent_fields,priority}', ''), r.priority, '')) IN ?"
		priorities := make([]string, 0, len(req.Filter.Priorities))
		for _, priority := range req.Filter.Priorities {
			priorities = append(priorities, strings.ToUpper(strings.TrimSpace(priority)))
		}
		args = append(args, priorities)
	}
	personFilter := ""
	if personID := strings.TrimSpace(req.Filter.PersonID); personID != "" {
		personFilter = " AND wi.assignee_user_id::text = ?"
		args = append(args, personID)
	}
	rows := make([]taskRow, 0)
	statement := `
		SELECT wi.id::text AS id, wi.title, r.id::text AS requirement_id, r.title AS requirement_name, r.requirement_no,
		       COALESCE(rn.node_code, rn.id::text, '') AS card_id,
		       COALESCE(p.id::text, '') AS project_id, COALESCE(p.name, '') AS project_name,
		       COALESCE(s.id::text, '') AS space_id, COALESCE(s.name, '') AS space_name,
		       COALESCE(wi.status, '') AS status,
		       COALESCE(NULLIF(wi.extra::jsonb #>> '{agent_fields,priority}', ''), r.priority, '') AS priority,
		       COALESCE(wi.assignee_user_id::text, '') AS person_id, COALESCE(u.username, '') AS person_name,
		       wi.updated_at
		FROM work_items wi
		JOIN requirements r ON r.id::text = wi.requirement_id AND r.deleted_at IS NULL
		LEFT JOIN requirement_nodes rn ON rn.id::text = wi.requirement_node_id AND rn.deleted_at IS NULL
		LEFT JOIN projects p ON p.id::text = r.project_id::text AND p.deleted_at IS NULL
		LEFT JOIN spaces s ON s.id = p.space_id AND s.deleted_at IS NULL
		LEFT JOIN users u ON u.id::text = wi.assignee_user_id::text AND u.deleted_at IS NULL
		WHERE wi.deleted_at IS NULL AND COALESCE(wi.work_item_type, '') <> 'bug'` + permission + ` AND p.space_id::text = ?` + keywordFilter + statusFilter + priorityFilter + personFilter + `
		ORDER BY wi.updated_at DESC, wi.id
		LIMIT ` + fmt.Sprint(globalSearchSourceFetchLimit)
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(statement, args...).Scan(&rows).Error; err != nil {
		return nil, err
	}
	items := make([]types.GlobalSearchResult, 0, len(rows))
	for _, row := range rows {
		items = append(items, types.GlobalSearchResult{
			Type: "task", TargetID: row.ID, Title: row.Title, Number: row.RequirementNo, SpaceID: row.SpaceID, SpaceName: row.SpaceName,
			ProjectID: row.ProjectID, ProjectName: row.ProjectName, RequirementID: row.RequirementID, RequirementName: row.RequirementName, CardID: row.CardID,
			Status: row.Status, Priority: row.Priority, PersonID: row.PersonID, PersonName: row.PersonName, UpdatedAt: row.UpdatedAt.Unix(),
		})
	}
	return items, nil
}

func buildRequirementStatusSQL(statuses []string) string {
	parts := make([]string, 0, len(statuses))
	for _, status := range statuses {
		switch strings.ToLower(strings.TrimSpace(status)) {
		case "in_progress":
			parts = append(parts, "upper(COALESCE(r.status, '')) NOT IN ('DONE', 'COMPLETED', 'TERMINATED')")
		case "completed":
			parts = append(parts, "upper(COALESCE(r.status, '')) IN ('DONE', 'COMPLETED')")
		case "terminated":
			parts = append(parts, "upper(COALESCE(r.status, '')) = 'TERMINATED'")
		}
	}
	if len(parts) == 0 {
		if len(statuses) > 0 {
			return " AND 1 = 0"
		}
		return ""
	}
	return " AND (" + strings.Join(parts, " OR ") + ")"
}

func parseNavigationTime(value string) int64 {
	parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(value))
	if err != nil {
		return 0
	}
	return parsed.Unix()
}

func bugGlobalSearchResult(bug types.BugListItemData, spaceID, spaceName, projectID string) types.GlobalSearchResult {
	return types.GlobalSearchResult{
		Type: "bug", TargetID: bug.Id, Title: bug.Title, Number: bug.BugNo,
		SpaceID: spaceID, SpaceName: spaceName, ProjectID: projectID, ProjectName: bug.ProjectName,
		RequirementID: bug.RequirementId, RequirementName: bug.RequirementNo,
		Status: bug.Status, Priority: bug.Severity, UpdatedAt: parseNavigationTime(bug.UpdatedAt),
	}
}

func buildGlobalSearchFacets(items []types.GlobalSearchResult, filter types.GlobalSearchFilter) *types.GlobalSearchFacets {
	statusCounts := make(map[string]int)
	priorityCounts := make(map[string]int)
	for _, item := range items {
		if matchesGlobalSearchFilter(item, types.GlobalSearchFilter{Priorities: filter.Priorities, PersonID: filter.PersonID}) && item.Status != "" {
			statusCounts[item.Status]++
		}
		if matchesGlobalSearchFilter(item, types.GlobalSearchFilter{Statuses: filter.Statuses, PersonID: filter.PersonID}) && item.Priority != "" {
			priorityCounts[item.Priority]++
		}
	}
	facets := &types.GlobalSearchFacets{}
	for value, count := range statusCounts {
		facets.Statuses = append(facets.Statuses, types.GlobalSearchFacetOption{Value: value, Label: value, Count: count})
	}
	for value, count := range priorityCounts {
		facets.Priorities = append(facets.Priorities, types.GlobalSearchFacetOption{Value: value, Label: value, Count: count})
	}
	sort.Slice(facets.Statuses, func(i, j int) bool { return facets.Statuses[i].Value < facets.Statuses[j].Value })
	sort.Slice(facets.Priorities, func(i, j int) bool { return facets.Priorities[i].Value < facets.Priorities[j].Value })
	return facets
}

func (l *GlobalNavigationLogic) searchBugs(query, spaceID string, spaceNames map[string]string) ([]types.GlobalSearchResult, error) {
	resp, err := NewBugLogic(l.ctx, l.svcCtx).List(&types.BugsQuery{SpaceId: spaceID, Keyword: query, Page: 1, PageSize: globalSearchMixedFetchLimit})
	if err != nil {
		return nil, err
	}
	type bugLink struct {
		ID        string
		ProjectID string
		SpaceID   string
	}
	ids := make([]string, 0, len(resp.List))
	for _, bug := range resp.List {
		ids = append(ids, bug.Id)
	}
	links := make([]bugLink, 0)
	if len(ids) > 0 {
		if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
			SELECT b.id::text AS id, COALESCE(b.project_id::text, '') AS project_id,
			       COALESCE(p.space_id::text, '') AS space_id
			FROM bugs b LEFT JOIN projects p ON p.id = b.project_id AND p.deleted_at IS NULL
			WHERE b.id IN ? AND b.deleted_at IS NULL`, ids).Scan(&links).Error; err != nil {
			return nil, err
		}
	}
	linkMap := make(map[string]bugLink, len(links))
	for _, link := range links {
		linkMap[link.ID] = link
	}
	items := make([]types.GlobalSearchResult, 0, len(resp.List))
	for _, bug := range resp.List {
		link := linkMap[bug.Id]
		resolvedSpaceID := link.SpaceID
		if spaceID != "" {
			resolvedSpaceID = spaceID
		}
		items = append(items, bugGlobalSearchResult(bug, resolvedSpaceID, spaceNames[resolvedSpaceID], link.ProjectID))
	}
	return items, nil
}

func (l *GlobalNavigationLogic) searchTasks(query, spaceID string) ([]types.GlobalSearchResult, error) {
	type taskRow struct {
		ID              string
		Title           string
		RequirementID   string
		RequirementName string
		RequirementNo   string
		CardID          string
		ProjectID       string
		ProjectName     string
		SpaceID         string
		SpaceName       string
		Status          string
		Priority        string
	}
	pattern := "%" + query + "%"
	args := []any{pattern, query, pattern, query}
	spaceFilter := ""
	if strings.TrimSpace(spaceID) != "" {
		spaceFilter = " AND p.space_id::text = ?"
		args = append(args, strings.TrimSpace(spaceID))
	}
	permission := ""
	if scope, ok := ctxkey.GetListScope(l.ctx); ok {
		userID, _ := NewLifecycleAPILogic(l.ctx, l.svcCtx).ResolveLifecycleUserID("")
		parts := make([]string, 0, 3)
		if len(scope.BusinessIDs) > 0 {
			parts = append(parts, "(r.business_id IN ? OR EXISTS (SELECT 1 FROM requirement_business rb WHERE rb.requirement_id = r.id AND rb.business_id IN ?))")
			args = append(args, scope.BusinessIDs, scope.BusinessIDs)
		}
		if strings.TrimSpace(userID) != "" {
			parts = append(parts, "r.created_by = ?", "EXISTS (SELECT 1 FROM requirement_participants rp WHERE rp.requirement_id = r.id AND rp.deleted_at IS NULL AND rp.user_id = ?)")
			args = append(args, userID, userID)
		}
		if len(parts) == 0 {
			permission = " AND 1 = 0"
		} else {
			permission = " AND (" + strings.Join(parts, " OR ") + ")"
		}
	}
	rows := make([]taskRow, 0)
	statement := `
		SELECT wi.id::text AS id, wi.title,
		       r.id::text AS requirement_id, r.title AS requirement_name, r.requirement_no,
		       COALESCE(rn.node_code, rn.id::text, '') AS card_id,
		       COALESCE(p.id::text, '') AS project_id, COALESCE(p.name, '') AS project_name,
		       COALESCE(s.id::text, '') AS space_id, COALESCE(s.name, '') AS space_name,
		       COALESCE(wi.status, '') AS status,
		       COALESCE(NULLIF(wi.extra::jsonb #>> '{agent_fields,priority}', ''), r.priority, '') AS priority
		FROM work_items wi
		JOIN requirements r ON r.id::text = wi.requirement_id AND r.deleted_at IS NULL
		LEFT JOIN requirement_nodes rn ON rn.id::text = wi.requirement_node_id AND rn.deleted_at IS NULL
		LEFT JOIN projects p ON p.id::text = r.project_id::text AND p.deleted_at IS NULL
		LEFT JOIN spaces s ON s.id = p.space_id AND s.deleted_at IS NULL
		WHERE wi.deleted_at IS NULL AND COALESCE(wi.work_item_type, '') <> 'bug'
			  AND (wi.title ILIKE ? OR lower(trim(wi.id::text)) = lower(trim(?))
			       OR r.title ILIKE ? OR lower(trim(r.requirement_no)) = lower(trim(?)))` + spaceFilter + permission + `
			ORDER BY CASE WHEN lower(trim(wi.id::text)) = lower(trim(?)) THEN 0 ELSE 1 END,
			         wi.updated_at DESC, wi.id
			LIMIT ` + fmt.Sprint(globalSearchMixedFetchLimit)
	args = append(args, query)
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(statement, args...).Scan(&rows).Error; err != nil {
		return nil, err
	}
	items := make([]types.GlobalSearchResult, 0, len(rows))
	for _, row := range rows {
		items = append(items, types.GlobalSearchResult{
			Type: "task", TargetID: row.ID, Title: row.Title, SpaceID: row.SpaceID, SpaceName: row.SpaceName,
			ProjectID: row.ProjectID, ProjectName: row.ProjectName, RequirementID: row.RequirementID, RequirementName: row.RequirementName,
			Number: row.RequirementNo, CardID: row.CardID, Status: row.Status, Priority: row.Priority,
		})
	}
	return items, nil
}

func matchGlobalSearch(query string, values ...string) bool {
	query = strings.ToLower(strings.TrimSpace(query))
	for _, value := range values {
		if strings.Contains(strings.ToLower(strings.TrimSpace(value)), query) {
			return true
		}
	}
	return false
}

func scoreGlobalSearchResult(query string, item types.GlobalSearchResult) float64 {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return 0
	}
	score := float64(100)
	for _, value := range []string{item.TargetID, item.Number} {
		if strings.EqualFold(strings.TrimSpace(value), query) && value != "" {
			score = 1000
		}
	}
	if strings.EqualFold(strings.TrimSpace(item.Title), query) {
		score = max(score, 900)
	} else if strings.HasPrefix(strings.ToLower(item.Title), query) {
		score = max(score, 700)
	} else if strings.Contains(strings.ToLower(item.Title), query) {
		score = max(score, 500)
	} else if strings.Contains(strings.ToLower(item.RequirementName), query) || strings.Contains(strings.ToLower(item.Number), query) {
		score = max(score, 400)
	}
	return score
}

func containsFold(values []string, target string) bool {
	for _, value := range values {
		if strings.EqualFold(strings.TrimSpace(value), strings.TrimSpace(target)) {
			return true
		}
	}
	return false
}

func matchesGlobalSearchFilter(item types.GlobalSearchResult, filter types.GlobalSearchFilter) bool {
	if len(filter.Statuses) > 0 && !containsFold(filter.Statuses, item.Status) {
		return false
	}
	if len(filter.Priorities) > 0 && !containsFold(filter.Priorities, item.Priority) {
		return false
	}
	return strings.TrimSpace(filter.PersonID) == "" || strings.EqualFold(strings.TrimSpace(filter.PersonID), strings.TrimSpace(item.PersonID))
}

func buildScopedGlobalSearchResponse(items []types.GlobalSearchResult, facets *types.GlobalSearchFacets, limit int) *types.GlobalSearchResponse {
	if limit <= 0 {
		limit = globalSearchSourceLimit
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Score != items[j].Score {
			return items[i].Score > items[j].Score
		}
		if items[i].UpdatedAt != items[j].UpdatedAt {
			return items[i].UpdatedAt > items[j].UpdatedAt
		}
		return strings.ToLower(items[i].Title) < strings.ToLower(items[j].Title)
	})
	total := len(items)
	if len(items) > limit {
		items = items[:limit]
	}
	return &types.GlobalSearchResponse{List: items, Total: total, HasMore: total > len(items), Facets: facets}
}

func firstNotEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

type navigationFavoriteRow struct {
	ID            string
	UserID        string
	TargetType    string
	TargetID      *string
	PageKey       *string
	SpaceID       *string
	TitleSnapshot string
	CreatedAt     time.Time
	UpdatedAt     time.Time
	LastUsedAt    time.Time
}

func (navigationFavoriteRow) TableName() string { return "navigation_favorites" }

func (l *GlobalNavigationLogic) Capabilities(spaceID string) (*types.NavigationCapabilities, error) {
	spaceID = strings.TrimSpace(spaceID)
	response := &types.NavigationCapabilities{}
	// 用例管理能力位与空间无关（§4.0-5：授权业务线 ∩ 灰度白名单，不依赖空间），
	// 先于空间校验计算——前端侧边栏入口不必等空间解析，spaceId 缺失/未知也能拿到。
	userID, _ := l.ctx.Value(ctxkey.UserIDKey).(string)
	if caps := CaseAgentCapabilities(l.ctx, l.svcCtx, userID); caps.Enabled {
		response.TestCaseAccess = caps
	}
	if spaceID == "" {
		return response, nil
	}
	allowed, err := callerMayCreateInSpace(l.ctx, l.svcCtx, spaceID)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return response, nil
	}
	// 空间可见性用单点查询：此前为做一次包含判断分页拉取全量空间
	//（与 /api/spaces 同一条慢路径，实测 5s+），能力位接口被拖成页面级瓶颈。
	// ListSpaces(Status=ACTIVE) 本就无按人过滤，点查 + 状态判断语义等价。
	space, err := l.svcCtx.SpaceRepo.Get(l.ctx, spaceID)
	if err != nil {
		if errors.Is(err, repo.ErrSpaceNotFound) {
			return response, nil
		}
		return nil, err
	}
	if !strings.EqualFold(strings.TrimSpace(space.Status), "ACTIVE") {
		return response, nil
	}

	permissionData := make(map[string]interface{})
	if existing, ok := l.ctx.Value(ctxkey.PermissionDataKey).(map[string]interface{}); ok {
		for key, value := range existing {
			permissionData[key] = value
		}
	}
	permissionData["space_id"] = spaceID
	validator := permissionmiddleware.NewAPIPermissionValidator(l.svcCtx)
	check := func(path string) (bool, error) {
		req, err := http.NewRequestWithContext(l.ctx, http.MethodPost, "http://navigation.local"+path, nil)
		if err != nil {
			return false, err
		}
		data := make(map[string]interface{}, len(permissionData))
		for key, value := range permissionData {
			data[key] = value
		}
		return validator.Validate(l.ctx, req, userID, &permissionmiddleware.ValidatorContext{Data: data})
	}
	if response.CanCreateRequirement, err = check("/api/requirements"); err != nil {
		return nil, err
	}
	if response.CanCreateBug, err = check("/api/bugs"); err != nil {
		return nil, err
	}
	return response, nil
}

func (l *GlobalNavigationLogic) ListFavorites() (*types.NavigationFavoritesResponse, error) {
	userID, err := l.currentUserID()
	if err != nil {
		return nil, err
	}
	rows := make([]navigationFavoriteRow, 0)
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Where("user_id = ?", userID).Order("last_used_at DESC, created_at DESC").Find(&rows).Error; err != nil {
		return nil, err
	}
	spaces, err := l.listAllActiveSpaces()
	if err != nil {
		return nil, err
	}
	allowedSpaces := make(map[string]types.LifecycleSpace, len(spaces))
	for _, space := range spaces {
		allowedSpaces[space.ID] = space
	}
	items := make([]types.NavigationFavorite, 0, len(rows))
	for _, row := range rows {
		resolved, exists := l.resolveFavoriteTarget(row, allowedSpaces)
		if !exists {
			continue
		}
		items = append(items, navigationFavoriteFromResult(row, resolved))
	}
	return &types.NavigationFavoritesResponse{List: items}, nil
}

func (l *GlobalNavigationLogic) PutFavorite(req *types.PutNavigationFavoriteRequest) (*types.NavigationFavorite, error) {
	if req == nil || !navigationFavoriteTypes[strings.TrimSpace(req.TargetType)] {
		return nil, fmt.Errorf("unsupported favorite target")
	}
	req.TargetID = strings.TrimSpace(req.TargetID)
	req.PageKey = strings.TrimSpace(req.PageKey)
	req.SpaceID = strings.TrimSpace(req.SpaceID)
	if req.TargetType == "page" {
		if req.PageKey == "" || req.TargetID != "" {
			return nil, fmt.Errorf("page key is required")
		}
	} else if req.TargetID == "" || req.PageKey != "" {
		return nil, fmt.Errorf("favorite target is required")
	}
	spaces, err := l.listAllActiveSpaces()
	if err != nil {
		return nil, err
	}
	allowedSpaces := make(map[string]types.LifecycleSpace, len(spaces))
	for _, space := range spaces {
		allowedSpaces[space.ID] = space
	}
	requestedRow := navigationFavoriteRow{TargetType: req.TargetType, TargetID: navigationNullableString(req.TargetID), PageKey: navigationNullableString(req.PageKey), SpaceID: navigationNullableString(req.SpaceID)}
	resolved, exists := l.resolveFavoriteTarget(requestedRow, allowedSpaces)
	if !exists {
		return nil, fmt.Errorf("favorite target is unavailable")
	}
	req.TargetID = resolved.TargetID
	req.SpaceID = resolved.SpaceID
	req.Title = resolved.Title
	userID, err := l.currentUserID()
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	var row navigationFavoriteRow
	db := l.svcCtx.DefaultDB.WithContext(l.ctx)
	lookup := db.Where("user_id = ? AND target_type = ? AND COALESCE(target_id, '') = ? AND COALESCE(page_key, '') = ? AND COALESCE(space_id::text, '') = ?", userID, req.TargetType, req.TargetID, req.PageKey, req.SpaceID).First(&row)
	if lookup.Error != nil && !errors.Is(lookup.Error, gorm.ErrRecordNotFound) {
		return nil, lookup.Error
	}
	if errors.Is(lookup.Error, gorm.ErrRecordNotFound) {
		row = navigationFavoriteRow{ID: uuid.NewString(), UserID: userID, TargetType: req.TargetType, TargetID: navigationNullableString(req.TargetID), PageKey: navigationNullableString(req.PageKey), SpaceID: navigationNullableString(req.SpaceID), TitleSnapshot: req.Title, CreatedAt: now, UpdatedAt: now, LastUsedAt: now}
		if err := db.Create(&row).Error; err != nil {
			return nil, err
		}
	} else {
		row.TitleSnapshot = req.Title
		row.UpdatedAt = now
		row.LastUsedAt = now
		if err := db.Model(&navigationFavoriteRow{}).Where("id = ? AND user_id = ?", row.ID, userID).Updates(map[string]any{"title_snapshot": req.Title, "updated_at": now, "last_used_at": now}).Error; err != nil {
			return nil, err
		}
	}
	favorite := navigationFavoriteFromResult(row, resolved)
	return &favorite, nil
}

func (l *GlobalNavigationLogic) DeleteFavorite(id string) error {
	userID, err := l.currentUserID()
	if err != nil {
		return err
	}
	return l.svcCtx.DefaultDB.WithContext(l.ctx).Where("id = ? AND user_id = ?", strings.TrimSpace(id), userID).Delete(&navigationFavoriteRow{}).Error
}

func (l *GlobalNavigationLogic) TouchFavorite(id string) error {
	userID, err := l.currentUserID()
	if err != nil {
		return err
	}
	db := l.svcCtx.DefaultDB.WithContext(l.ctx)
	var row navigationFavoriteRow
	if err := db.Where("id = ? AND user_id = ?", strings.TrimSpace(id), userID).First(&row).Error; err != nil {
		return err
	}
	spaces, err := l.listAllActiveSpaces()
	if err != nil {
		return err
	}
	allowedSpaces := make(map[string]types.LifecycleSpace, len(spaces))
	for _, space := range spaces {
		allowedSpaces[space.ID] = space
	}
	if _, exists := l.resolveFavoriteTarget(row, allowedSpaces); !exists {
		return fmt.Errorf("favorite target is unavailable")
	}
	return db.Model(&navigationFavoriteRow{}).Where("id = ? AND user_id = ?", row.ID, userID).Update("last_used_at", time.Now().UTC()).Error
}

func (l *GlobalNavigationLogic) currentUserID() (string, error) {
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return "", fmt.Errorf("database not configured")
	}
	return NewLifecycleAPILogic(l.ctx, l.svcCtx).ResolveLifecycleUserID("")
}

func (l *GlobalNavigationLogic) currentUserOwnsSpace(spaceID string) bool {
	if l.svcCtx == nil || l.svcCtx.RoleAssignmentsModel == nil {
		return false
	}
	userID, _ := l.ctx.Value(ctxkey.UserIDKey).(string)
	userID = strings.TrimSpace(userID)
	if userID == "" {
		resolvedUserID, err := l.currentUserID()
		if err != nil {
			return false
		}
		userID = strings.TrimSpace(resolvedUserID)
	}
	if userID == "" {
		return false
	}
	isOwner, err := l.svcCtx.RoleAssignmentsModel.IsSpaceOwner(l.ctx, userID, strings.TrimSpace(spaceID))
	return err == nil && isOwner
}

func (l *GlobalNavigationLogic) resolveFavoriteTarget(row navigationFavoriteRow, spaces map[string]types.LifecycleSpace) (types.GlobalSearchResult, bool) {
	targetID := navigationStringValue(row.TargetID)
	if row.TargetType == "page" {
		pageKey := navigationStringValue(row.PageKey)
		title, ok := navigationPageTitles[pageKey]
		if !ok {
			return types.GlobalSearchResult{}, false
		}
		spaceID := navigationStringValue(row.SpaceID)
		switch {
		case pageKey == "/admin/role-management":
			space, visible := spaces[spaceID]
			if !visible || (!IsSystemAdminFromCtx(l.ctx) && !space.IsSpaceAdmin) {
				return types.GlobalSearchResult{}, false
			}
		case pageKey == "/project-space/space-management":
			space, visible := spaces[spaceID]
			if !visible || (!IsSystemAdminFromCtx(l.ctx) && !space.IsSpaceAdmin && !l.currentUserOwnsSpace(spaceID)) {
				return types.GlobalSearchResult{}, false
			}
		case strings.HasPrefix(pageKey, "/project-space/"):
			if _, visible := spaces[spaceID]; !visible {
				return types.GlobalSearchResult{}, false
			}
		case strings.HasPrefix(pageKey, "/admin/") || pageKey == "/metrics":
			if !IsSystemAdminFromCtx(l.ctx) {
				return types.GlobalSearchResult{}, false
			}
			spaceID = ""
		default:
			spaceID = ""
		}
		return types.GlobalSearchResult{Type: "page", Title: title, SpaceID: spaceID}, true
	}
	if row.TargetType == "space" {
		space, ok := spaces[targetID]
		return types.GlobalSearchResult{Type: "space", TargetID: targetID, Title: space.Name, SpaceID: targetID, SpaceName: space.Name}, ok
	}
	switch row.TargetType {
	case "project":
		projects, err := NewLifecycleAPILogic(l.ctx, l.svcCtx).ListProjectsV2("", "", "", "", "updatedAt", "desc", nil, 0, 0, "", "", "")
		if err != nil {
			return types.GlobalSearchResult{}, false
		}
		for _, project := range projects.List {
			if project.ID == targetID {
				return types.GlobalSearchResult{Type: "project", TargetID: project.ID, Title: project.Name, Number: firstNotEmpty(project.ProjectNo, project.ProjectKey), SpaceID: project.SpaceID, SpaceName: project.SpaceName}, true
			}
		}
	case "requirement":
		lifecycleLogic := NewLifecycleAPILogic(l.ctx, l.svcCtx)
		if lifecycleLogic.EnsureRequirementReadable(targetID) != nil {
			return types.GlobalSearchResult{}, false
		}
		if requirement, err := lifecycleLogic.GetRequirement(targetID); err == nil {
			return types.GlobalSearchResult{Type: "requirement", TargetID: requirement.ID, Title: requirement.Title, Number: requirement.RequirementNo, SpaceID: requirement.SpaceID, SpaceName: requirement.SpaceName, ProjectID: requirement.ProjectID, ProjectName: requirement.ProjectName}, true
		}
	case "bug":
		spaceNames := make(map[string]string, len(spaces))
		for id, space := range spaces {
			spaceNames[id] = space.Name
		}
		if bugs, err := l.searchBugs(targetID, "", spaceNames); err == nil {
			for _, bug := range bugs {
				if bug.TargetID == targetID {
					return bug, true
				}
			}
		}
	case "task":
		if tasks, err := l.searchTasks(targetID, ""); err == nil {
			for _, task := range tasks {
				if task.TargetID == targetID {
					return task, true
				}
			}
		}
	case "query_view", "resource_calendar_view":
		if view, err := NewQueryViewLogic(l.ctx, l.svcCtx).Get(targetID); err == nil {
			isSchedule := strings.EqualFold(view.Entity, "schedule")
			if (row.TargetType == "resource_calendar_view") == isSchedule {
				spaceName := ""
				if space, ok := spaces[view.SpaceID]; ok {
					spaceName = space.Name
				} else if view.SpaceID != "" {
					return types.GlobalSearchResult{}, false
				}
				return types.GlobalSearchResult{Type: row.TargetType, TargetID: view.ID, Title: view.Name, SpaceID: view.SpaceID, SpaceName: spaceName, Entity: view.Entity}, true
			}
		}
	}
	return types.GlobalSearchResult{}, false
}

func navigationFavoriteFromResult(row navigationFavoriteRow, result types.GlobalSearchResult) types.NavigationFavorite {
	return types.NavigationFavorite{
		ID: row.ID, TargetType: row.TargetType, TargetID: result.TargetID, PageKey: navigationStringValue(row.PageKey),
		SpaceID: result.SpaceID, SpaceName: result.SpaceName, ProjectID: result.ProjectID, ProjectName: result.ProjectName,
		RequirementID: result.RequirementID, RequirementName: result.RequirementName, CardID: result.CardID, Entity: result.Entity,
		Number: result.Number, Title: result.Title, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, LastUsedAt: row.LastUsedAt,
	}
}

func navigationNullableString(value string) *string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	value = strings.TrimSpace(value)
	return &value
}

func navigationStringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
