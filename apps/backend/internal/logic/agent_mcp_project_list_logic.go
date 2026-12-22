package logic

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"
)

var agentProjectListStatuses = map[string]struct{}{
	"planning":    {},
	"in_progress": {},
	"completed":   {},
}

type normalizedAgentProjectListRequest struct {
	View          string
	Statuses      []string
	Priorities    []string
	ProjectLevels []string
	Name          string
	ProjectID     string
	SpaceID       string
	BusinessID    string
	// CreatedFrom / CreatedTo 是校验过的 YYYY-MM-DD；空串表示不限。
	CreatedFrom    string
	CreatedTo      string
	HealthStatuses []string
	Keyword        string
	Sort           string
	// SpaceScope 是调用方显式给的范围："" / all / current。
	SpaceScope string
}

// agentProjectListLocation 是创建时间筛选的自然日口径，与排期类工具一致。
const agentProjectListTimeZone = "Asia/Shanghai"

// agentProjectDefaultHealthStatus 是库里 health_status 为空时的口径：
// 创建项目默认写 normal，进展帖全删后同步逻辑也回落到 normal（见 activity_timeline.go）。
const agentProjectDefaultHealthStatus = "normal"

// agentProjectHealthStatusExpr 把空值归一成 normal，筛选与返回必须用同一个表达式，
// 否则会出现"筛 normal 筛不到、返回里却显示 normal"。
const agentProjectHealthStatusExpr = "COALESCE(NULLIF(lower(trim(p.health_status)), ''), 'normal')"

// agentProjectListDescriptionRunes 是列表里描述摘要的长度上限。
const agentProjectListDescriptionRunes = 200

var agentProjectHealthStatusKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

func normalizeAgentProjectListDate(value *string, field string) (string, error) {
	if value == nil {
		return "", nil
	}
	normalized := strings.TrimSpace(*value)
	parsed, err := time.Parse("2006-01-02", normalized)
	if err != nil {
		return "", fmt.Errorf("%w: %s must be a YYYY-MM-DD date", ErrAgentValidation, field)
	}
	return parsed.Format("2006-01-02"), nil
}

func agentProjectDescriptionExcerpt(description string) string {
	description = strings.TrimSpace(description)
	if utf8.RuneCountInString(description) <= agentProjectListDescriptionRunes {
		return description
	}
	return string([]rune(description)[:agentProjectListDescriptionRunes]) + "…"
}

func agentProjectHealthStatusOrDefault(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		return agentProjectDefaultHealthStatus
	}
	return value
}

func normalizeAgentProjectListRequest(req *types.AgentProjectListRequest) (*normalizedAgentProjectListRequest, error) {
	if req == nil {
		req = &types.AgentProjectListRequest{}
	}
	normalized := &normalizedAgentProjectListRequest{View: "all"}
	var err error
	if req.View != nil {
		normalized.View = strings.ToLower(strings.TrimSpace(*req.View))
		if normalized.View == "" {
			return nil, fmt.Errorf("%w: view must not be empty", ErrAgentValidation)
		}
	}
	switch normalized.View {
	case "all", "created", "participating", "watching":
	default:
		return nil, fmt.Errorf("%w: view contains an unsupported value", ErrAgentValidation)
	}
	normalized.Name, err = normalizeOptionalAgentRequirementListText(req.Name, 200, "name")
	if err != nil {
		return nil, err
	}
	normalized.ProjectID, err = normalizeOptionalAgentRequirementListText(req.ProjectID, 128, "project_id")
	if err != nil {
		return nil, err
	}
	normalized.SpaceID, err = normalizeOptionalAgentRequirementListText(req.SpaceID, 128, "space_id")
	if err != nil {
		return nil, err
	}
	normalized.BusinessID, err = normalizeOptionalAgentRequirementListText(req.BusinessID, 128, "business_id")
	if err != nil {
		return nil, err
	}
	normalized.Statuses, err = normalizeAgentRequirementListValues(req.Statuses, agentProjectListStatuses, 3, "statuses")
	if err != nil {
		return nil, err
	}
	normalized.Priorities, err = normalizeAgentRequirementListValues(req.Priorities, agentRequirementListPriorities, 4, "priorities")
	if err != nil {
		return nil, err
	}
	normalized.ProjectLevels, err = normalizeAgentRequirementListValues(req.ProjectLevels, map[string]struct{}{"S": {}, "A": {}, "B": {}, "C": {}}, 4, "project_levels")
	if err != nil {
		return nil, err
	}
	normalized.CreatedFrom, err = normalizeAgentProjectListDate(req.CreatedFrom, "created_from")
	if err != nil {
		return nil, err
	}
	normalized.CreatedTo, err = normalizeAgentProjectListDate(req.CreatedTo, "created_to")
	if err != nil {
		return nil, err
	}
	if normalized.CreatedFrom != "" && normalized.CreatedTo != "" && normalized.CreatedFrom > normalized.CreatedTo {
		return nil, fmt.Errorf("%w: created_from must not be later than created_to", ErrAgentValidation)
	}
	if req.HealthStatuses != nil {
		if len(req.HealthStatuses) == 0 || len(req.HealthStatuses) > 10 {
			return nil, fmt.Errorf("%w: health_statuses must contain between 1 and 10 items", ErrAgentValidation)
		}
		seen := make(map[string]struct{}, len(req.HealthStatuses))
		for _, value := range req.HealthStatuses {
			value = strings.ToLower(strings.TrimSpace(value))
			if !agentProjectHealthStatusKeyPattern.MatchString(value) {
				return nil, fmt.Errorf("%w: health_statuses contains an unsupported value", ErrAgentValidation)
			}
			if _, ok := seen[value]; ok {
				continue
			}
			seen[value] = struct{}{}
			normalized.HealthStatuses = append(normalized.HealthStatuses, value)
		}
	}
	normalized.Keyword, err = normalizeOptionalAgentRequirementListText(req.Keyword, 100, "keyword")
	if err != nil {
		return nil, err
	}
	normalized.Sort = "updated_at"
	if req.Sort != nil {
		normalized.Sort = strings.ToLower(strings.TrimSpace(*req.Sort))
	}
	switch normalized.Sort {
	case "updated_at", "created_at":
	default:
		return nil, fmt.Errorf("%w: sort must be updated_at or created_at", ErrAgentValidation)
	}
	if req.SpaceScope != nil {
		normalized.SpaceScope = strings.ToLower(strings.TrimSpace(*req.SpaceScope))
		switch normalized.SpaceScope {
		case "all", "current":
		default:
			return nil, fmt.Errorf("%w: space_scope must be all or current", ErrAgentValidation)
		}
		if normalized.SpaceScope == "all" && normalized.SpaceID != "" {
			return nil, fmt.Errorf("%w: space_id and space_scope=all cannot be combined; pass only one", ErrAgentValidation)
		}
	}
	return normalized, nil
}

// agentProjectScopeNotePageSpaceIgnored 随结果返回给模型，说明范围被改写以及怎么拿到另一种范围。
const agentProjectScopeNotePageSpaceIgnored = "传入的 space_id 就是用户当前页面所在的空间，且没有显式传 space_scope=\"current\"，" +
	"已按用户有权限的全部空间返回（这类问题默认跨空间）。如果用户明确说只看当前空间，请改传 space_scope=\"current\" 重新查询。"

// agentProjectListDefaultsToAllSpaces 判断调用方没说范围时，这次查询默认是不是跨空间。
//
// 口径来自提需求的 PMO：「最近新增 / 存在风险 / 和某主题相关」默认要把有权限的空间一起看，
// 只看某个空间时会明确说。所以带这三类筛选的查询默认跨空间；
// 按 project_id 精确查也不该被当前空间收窄——从跨空间列表里点名另一个空间的项目再问详情，
// 被收窄就成了"没找到"。
// 其余查询（如"进行中的项目"）保持原来的默认：当前空间。不收窄会一次拿回全平台几百条。
func agentProjectListDefaultsToAllSpaces(req *normalizedAgentProjectListRequest) bool {
	return req.ProjectID != "" || req.CreatedFrom != "" || req.CreatedTo != "" ||
		len(req.HealthStatuses) > 0 || req.Keyword != ""
}

// agentProjectAuthorizedSpaces 读出调用者有权访问的空间清单，用于跨空间查询时收口。
// 与页面 GET /api/projects 不带 spaceId 时的 RestrictProjectListToAuthorizedSpaces 同一口径：
// 系统管理员不限；其余人只看得到有权限空间里的项目。
// restricted=false 表示不需要收口（管理员，或权限数据里根本没有这份清单——
// 那种请求没经过空间范围计算，沿用原行为，不把"没算"当成"一个都没有"）。
func agentProjectAuthorizedSpaces(ctx context.Context) (spaceIDs []string, restricted bool) {
	if IsSystemAdminFromCtx(ctx) {
		return nil, false
	}
	data, ok := ctx.Value(ctxkey.PermissionDataKey).(map[string]interface{})
	if !ok {
		return nil, false
	}
	authorized, ok := data["authorized_space_ids"].([]string)
	if !ok {
		return nil, false
	}
	return uniqueTrimmedStrings(authorized), true
}

// validateAgentProjectHealthStatuses 用 enum_configs 里的在用健康度校验筛选值。
// 健康度是配置出来的枚举，写死一份名单迟早与配置漂开；而不校验的话，
// 拼错的值只会静默筛出空集，模型会据此回答"没有存在风险的项目"。
// 枚举模型未配置（单测、极简部署）时跳过，不因校验手段缺席而拒绝查询。
func (l *AgentMCPLogic) validateAgentProjectHealthStatuses(values []string) error {
	if len(values) == 0 || l == nil || l.svcCtx == nil || l.svcCtx.EnumConfigsModel == nil {
		return nil
	}
	rows, err := l.svcCtx.EnumConfigsModel.FindByEntityTypeAndKeys(l.ctx, "project", []string{"healthStatus"}, false)
	if err != nil {
		return fmt.Errorf("query healthStatus enum configs: %w", err)
	}
	allowed := make(map[string]struct{}, len(rows))
	supported := make([]string, 0, len(rows))
	for _, row := range rows {
		if row == nil {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(row.ItemKey))
		if key == "" {
			continue
		}
		if _, ok := allowed[key]; !ok {
			allowed[key] = struct{}{}
			supported = append(supported, key)
		}
	}
	if len(allowed) == 0 {
		return nil
	}
	sort.Strings(supported)
	for _, value := range values {
		if _, ok := allowed[value]; !ok {
			return fmt.Errorf("%w: unsupported health status %q; supported values: %s", ErrAgentValidation, value, strings.Join(supported, ", "))
		}
	}
	return nil
}

// SearchProjects returns every visible matching project using the same
// platform permission scope and project repository as GET /api/projects.
func (l *AgentMCPLogic) SearchProjects(req *types.AgentProjectListRequest) (*types.AgentProjectListResponse, error) {
	// 空串的 space_id 等同没传（模型偶尔会带一个空值），不因此报错。
	if req != nil && req.SpaceID != nil && strings.TrimSpace(*req.SpaceID) == "" {
		req.SpaceID = nil
	}
	normalized, err := normalizeAgentProjectListRequest(req)
	if err != nil {
		return nil, err
	}
	// 模型会把页面上下文里的当前空间 ID 顺手填进 space_id（test 实测 5 次里有 1 次），
	// 把本该跨空间的查询悄悄收窄成当前空间，答出"0 条"。说明文字管不住这种概率性行为，
	// 所以在这里定死：跨空间类查询里，space_id 等于当前页面空间、又没有显式 space_scope=current，
	// 就当作没点名空间。真要只看当前空间，用 space_scope=current 明说。
	// 没有页面空间的调用方（Lark、通用 MCP 客户端）不受影响：它们传的 space_id 一律照办。
	scopeNote := ""
	if pageSpace := strings.TrimSpace(ctxkey.GetCallerSpaceID(l.ctx)); pageSpace != "" &&
		normalized.SpaceID == pageSpace && normalized.SpaceScope == "" &&
		agentProjectListDefaultsToAllSpaces(normalized) {
		normalized.SpaceID = ""
		scopeNote = agentProjectScopeNotePageSpaceIgnored
	}
	// 没点名空间时决定查哪：显式 space_scope 优先，否则按查询类型取默认。
	// 收窄到当前空间用的是管道注入的页面空间，不依赖模型记得带 space_id
	//（P1a：不收窄会拿回全平台几百条，模型没法选）。
	if normalized.SpaceID == "" {
		wantCurrent := normalized.SpaceScope == "current" ||
			(normalized.SpaceScope == "" && !agentProjectListDefaultsToAllSpaces(normalized))
		if wantCurrent {
			piped := pipedSpaceIDForRead(l.ctx)
			if piped == "" && normalized.SpaceScope == "current" {
				// 调用方明确要"当前空间"，但这次调用没有页面空间（Lark、通用 MCP 客户端）。
				// 悄悄退成跨空间会让人以为拿到的是当前空间的结果。
				return nil, fmt.Errorf("%w: space_scope=current needs a page space; pass space_id instead", ErrAgentValidation)
			}
			normalized.SpaceID = piped
		}
	}
	if err := l.validateAgentProjectHealthStatuses(normalized.HealthStatuses); err != nil {
		return nil, err
	}
	empty := func() *types.AgentProjectListResponse {
		return &types.AgentProjectListResponse{Projects: []types.AgentProjectListItem{}}
	}
	if l == nil || l.svcCtx == nil {
		return nil, fmt.Errorf("project repository is not configured")
	}

	scope, hasScope := ctxkey.GetListScope(l.ctx)
	actorID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return nil, err
	}
	spaceScope := "space"
	if normalized.SpaceID == "" {
		spaceScope = "all"
	}
	authorizedSpaces, restrictSpaces := agentProjectAuthorizedSpaces(l.ctx)
	if normalized.SpaceID != "" {
		restrictSpaces = false
	}
	if restrictSpaces && len(authorizedSpaces) == 0 {
		response := empty()
		response.SpaceScope = spaceScope
		response.ScopeNote = scopeNote
		return response, nil
	}
	if response, used, err := l.directSearchProjects(normalized, actorID, scope.BusinessIDs, hasScope, authorizedSpaces, restrictSpaces); err != nil {
		return nil, err
	} else if used {
		response.SpaceScope = spaceScope
		response.ScopeNote = scopeNote
		return response, nil
	}
	if l.svcCtx.ProjectRepo == nil {
		return nil, fmt.Errorf("project repository is not configured")
	}
	filter := repo.ProjectListFilter{
		SpaceID:       normalized.SpaceID,
		View:          normalized.View,
		CurrentUserID: actorID,
	}
	if normalized.BusinessID != "" {
		if hasScope && !containsAgentID(scope.BusinessIDs, normalized.BusinessID) {
			response := empty()
			response.SpaceScope = spaceScope
			return response, nil
		}
		filter.BusinessIDs = []string{normalized.BusinessID}
	} else if hasScope {
		filter.BusinessIDs = scope.BusinessIDs
	}
	rows, err := l.svcCtx.ProjectRepo.List(l.ctx, filter)
	if err != nil {
		return nil, err
	}
	businessNames, projectBusinessIDs, err := l.agentProjectListBusinessProjection(rows)
	if err != nil {
		return nil, err
	}

	statusSet := agentRequirementListValueSet(normalized.Statuses)
	prioritySet := agentRequirementListValueSet(normalized.Priorities)
	levelSet := agentRequirementListValueSet(normalized.ProjectLevels)
	name := strings.ToLower(normalized.Name)
	healthSet := agentRequirementListValueSet(normalized.HealthStatuses)
	keyword := strings.ToLower(normalized.Keyword)
	location := time.FixedZone(agentProjectListTimeZone, 8*60*60)
	items := make([]types.AgentProjectListItem, 0, len(rows))
	createdAtByID := make(map[string]time.Time, len(rows))
	authorizedSpaceSet := agentRequirementListValueSet(authorizedSpaces)
	for _, row := range rows {
		if restrictSpaces {
			if _, ok := authorizedSpaceSet[strings.TrimSpace(row.SpaceID)]; !ok {
				continue
			}
		}
		healthStatus := agentProjectHealthStatusOrDefault(row.HealthStatus)
		if len(healthSet) > 0 {
			if _, ok := healthSet[healthStatus]; !ok {
				continue
			}
		}
		if keyword != "" {
			haystack := strings.ToLower(row.Name + "\n" + row.Description + "\n" + row.Background + "\n" + row.BusinessGoal)
			if !strings.Contains(haystack, keyword) {
				continue
			}
		}
		if normalized.CreatedFrom != "" || normalized.CreatedTo != "" {
			createdDate := row.CreatedAt.In(location).Format("2006-01-02")
			if normalized.CreatedFrom != "" && createdDate < normalized.CreatedFrom {
				continue
			}
			if normalized.CreatedTo != "" && createdDate > normalized.CreatedTo {
				continue
			}
		}
		if normalized.ProjectID != "" && row.ID != normalized.ProjectID {
			continue
		}
		status := mapProjectStatusForResponse(row.Status)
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
		if len(levelSet) > 0 {
			if _, ok := levelSet[row.ProjectLevel]; !ok {
				continue
			}
		}
		if name != "" && !strings.Contains(strings.ToLower(row.Name), name) {
			continue
		}

		item := types.AgentProjectListItem{
			ID: row.ID, ProjectKey: row.ProjectKey, ProjectCode: row.ProjectCode,
			Name: row.Name, Status: status, Priority: row.Priority, ProjectLevel: row.ProjectLevel, ProjectType: row.ProjectType,
			Space:     agentProjectSpaceRef(row.SpaceID, row.SpaceName),
			UpdatedAt: types.FormatTime(row.UpdatedAt),
			CreatedAt: types.FormatTime(row.CreatedAt), HealthStatus: healthStatus,
			BenefitAchievement: strings.TrimSpace(row.BenefitAchievement),
			Description:        agentProjectDescriptionExcerpt(row.Description),
		}
		createdAtByID[row.ID] = row.CreatedAt
		if row.BusinessID != "" {
			name := businessNames[row.BusinessID]
			if name == "" {
				name = row.BusinessName
			}
			item.Business = &types.AgentObjectRef{ID: row.BusinessID, Name: name}
			item.InitiatingBusiness = &types.AgentObjectRef{ID: row.BusinessID, Name: name}
		}
		if row.LeadBusinessID != "" {
			item.LeadBusiness = &types.AgentObjectRef{
				ID: row.LeadBusinessID, Name: businessNames[row.LeadBusinessID],
			}
		}
		item.CollaborationBusinesses = make([]types.AgentObjectRef, 0)
		for _, businessID := range filterCollaborativeBusinessIDs(
			projectBusinessIDs[row.ID], row.BusinessID, row.LeadBusinessID,
		) {
			item.CollaborationBusinesses = append(item.CollaborationBusinesses, types.AgentObjectRef{
				ID: businessID, Name: businessNames[businessID],
			})
		}
		if row.OwnerUserID != "" {
			ownerUserID := row.OwnerUserID
			item.OwnerUserID = &ownerUserID
		}
		if row.PlannedDeliveryDate != "" {
			plannedDeliveryDate := row.PlannedDeliveryDate
			item.PlannedDeliveryDate = &plannedDeliveryDate
		}
		items = append(items, item)
	}

	sort.SliceStable(items, func(i, j int) bool {
		if normalized.Sort == "created_at" {
			left, right := createdAtByID[items[i].ID], createdAtByID[items[j].ID]
			if left.Equal(right) {
				return items[i].ID < items[j].ID
			}
			return left.After(right)
		}
		if items[i].UpdatedAt == items[j].UpdatedAt {
			return items[i].ID < items[j].ID
		}
		return items[i].UpdatedAt > items[j].UpdatedAt
	})
	return &types.AgentProjectListResponse{Total: len(items), Projects: items, SpaceScope: spaceScope, ScopeNote: scopeNote}, nil
}

func (l *AgentMCPLogic) directSearchProjects(req *normalizedAgentProjectListRequest, actorID string, businessScope []string, hasScope bool, authorizedSpaces []string, restrictSpaces bool) (*types.AgentProjectListResponse, bool, error) {
	if req == nil || l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, false, nil
	}
	empty := &types.AgentProjectListResponse{Total: 0, Projects: []types.AgentProjectListItem{}}
	query := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("projects AS p").
		Select(`p.id, p.project_key, p.project_code, p.name, p.status, p.priority, p.project_type, p.project_level,
			p.space_id, s.name AS space_name, p.business_id, b.name AS business_name, p.lead_business_id,
			p.owner_user_id, p.planned_delivery_date, p.updated_at,
			p.created_at, ` + agentProjectHealthStatusExpr + ` AS health_status, p.benefit_achievement, p.description`).
		Joins("LEFT JOIN spaces AS s ON s.id = p.space_id AND s.deleted_at IS NULL").
		Joins("LEFT JOIN business AS b ON b.id = p.business_id AND b.deleted_at IS NULL").
		Where("p.deleted_at IS NULL")

	if req.SpaceID != "" {
		query = query.Where("p.space_id = ?", req.SpaceID)
	} else if restrictSpaces {
		// 跨空间查询只落在调用者有权限的空间里，与页面不带 spaceId 的项目列表同口径。
		// 空间 ID 按文本比：p.space_id 是 uuid 列，清单是字符串。
		query = query.Where("p.space_id::text IN ?", authorizedSpaces)
	}
	if req.ProjectID != "" {
		query = query.Where("p.id = ?", req.ProjectID)
	}
	if len(req.Statuses) > 0 {
		query = query.Where("upper(trim(p.status)) IN ?", directAgentProjectStatusAliases(req.Statuses))
	}
	if len(req.Priorities) > 0 {
		query = query.Where("p.priority IN ?", req.Priorities)
	}
	if len(req.ProjectLevels) > 0 {
		query = query.Where("p.project_level IN ?", req.ProjectLevels)
	}
	if req.Name != "" {
		query = query.Where("p.name ILIKE ? ESCAPE '~'", "%"+modelEscapeILIKE(req.Name)+"%")
	}
	if req.Keyword != "" {
		pattern := "%" + modelEscapeILIKE(req.Keyword) + "%"
		query = query.Where(`(p.name ILIKE ? ESCAPE '~' OR p.description ILIKE ? ESCAPE '~'
			OR p.background ILIKE ? ESCAPE '~' OR p.business_goal ILIKE ? ESCAPE '~')`, pattern, pattern, pattern, pattern)
	}
	if len(req.HealthStatuses) > 0 {
		query = query.Where(agentProjectHealthStatusExpr+" IN ?", req.HealthStatuses)
	}
	// 创建时间按上海自然日比较：用户说"最近两周"指的是日历日，不是 UTC 时刻。
	if req.CreatedFrom != "" {
		query = query.Where("(p.created_at AT TIME ZONE '"+agentProjectListTimeZone+"')::date >= ?::date", req.CreatedFrom)
	}
	if req.CreatedTo != "" {
		query = query.Where("(p.created_at AT TIME ZONE '"+agentProjectListTimeZone+"')::date <= ?::date", req.CreatedTo)
	}

	switch req.View {
	case "created":
		if strings.TrimSpace(actorID) == "" {
			return empty, true, nil
		}
		query = query.Where("p.created_by = ?", actorID)
	case "participating":
		if strings.TrimSpace(actorID) == "" {
			return empty, true, nil
		}
		query = query.Where(`EXISTS (
			SELECT 1 FROM project_members pmv
			WHERE pmv.project_id = p.id
				AND pmv.deleted_at IS NULL
				AND pmv.user_id = ?
				AND pmv.member_type IN ('PARTICIPANT', 'OWNER')
		)`, actorID)
	case "watching":
		if strings.TrimSpace(actorID) == "" {
			return empty, true, nil
		}
		query = query.Where(`EXISTS (
			SELECT 1 FROM project_members pmv
			WHERE pmv.project_id = p.id
				AND pmv.deleted_at IS NULL
				AND pmv.user_id = ?
				AND pmv.member_type = 'WATCHER'
		)`, actorID)
	}

	if req.BusinessID != "" {
		if hasScope && !containsAgentID(businessScope, req.BusinessID) {
			return empty, true, nil
		}
		if hasScope {
			businessScope = []string{req.BusinessID}
		}
	}
	if hasScope {
		permParts := make([]string, 0, 4)
		args := make([]any, 0, 5)
		if len(businessScope) > 0 {
			permParts = append(permParts, `(p.business_id IN ? OR EXISTS (
				SELECT 1 FROM project_business pb_auth
				WHERE pb_auth.project_id = p.id AND pb_auth.business_id IN ?
			))`)
			args = append(args, businessScope, businessScope)
		}
		if strings.TrimSpace(actorID) != "" {
			permParts = append(permParts,
				"p.created_by = ?",
				`EXISTS (
					SELECT 1 FROM project_members pm_auth_part
					WHERE pm_auth_part.project_id = p.id
						AND pm_auth_part.deleted_at IS NULL
						AND pm_auth_part.member_type IN ('PARTICIPANT', 'OWNER')
						AND pm_auth_part.user_id = ?
				)`,
				`EXISTS (
					SELECT 1 FROM project_members pm_auth_watch
					WHERE pm_auth_watch.project_id = p.id
						AND pm_auth_watch.deleted_at IS NULL
						AND pm_auth_watch.member_type = 'WATCHER'
						AND pm_auth_watch.user_id = ?
				)`,
			)
			args = append(args, actorID, actorID, actorID)
		}
		if len(permParts) == 0 {
			return empty, true, nil
		}
		query = query.Where("("+strings.Join(permParts, " OR ")+")", args...)
	}

	type projectRow struct {
		ID                  string         `gorm:"column:id"`
		ProjectKey          string         `gorm:"column:project_key"`
		ProjectCode         sql.NullString `gorm:"column:project_code"`
		Name                string         `gorm:"column:name"`
		Status              string         `gorm:"column:status"`
		Priority            string         `gorm:"column:priority"`
		ProjectLevel        sql.NullString `gorm:"column:project_level"`
		ProjectType         string         `gorm:"column:project_type"`
		SpaceID             sql.NullString `gorm:"column:space_id"`
		SpaceName           sql.NullString `gorm:"column:space_name"`
		BusinessID          sql.NullString `gorm:"column:business_id"`
		BusinessName        sql.NullString `gorm:"column:business_name"`
		LeadBusinessID      sql.NullString `gorm:"column:lead_business_id"`
		OwnerUserID         sql.NullString `gorm:"column:owner_user_id"`
		PlannedDeliveryDate sql.NullTime   `gorm:"column:planned_delivery_date"`
		UpdatedAt           time.Time      `gorm:"column:updated_at"`
		CreatedAt           sql.NullTime   `gorm:"column:created_at"`
		HealthStatus        sql.NullString `gorm:"column:health_status"`
		BenefitAchievement  sql.NullString `gorm:"column:benefit_achievement"`
		Description         sql.NullString `gorm:"column:description"`
	}
	order := "p.updated_at DESC, p.id ASC"
	if req.Sort == "created_at" {
		order = "p.created_at DESC, p.id ASC"
	}
	var rows []projectRow
	if err := query.Order(order).Find(&rows).Error; err != nil {
		return nil, false, err
	}
	projectionRows := make([]repo.ProjectRecord, 0, len(rows))
	for _, row := range rows {
		projectionRows = append(projectionRows, repo.ProjectRecord{
			ID:             row.ID,
			SpaceID:        strings.TrimSpace(row.SpaceID.String),
			BusinessID:     strings.TrimSpace(row.BusinessID.String),
			BusinessName:   strings.TrimSpace(row.BusinessName.String),
			LeadBusinessID: strings.TrimSpace(row.LeadBusinessID.String),
		})
	}
	businessNames, projectBusinessIDs, err := l.agentProjectListBusinessProjection(projectionRows)
	if err != nil {
		return nil, false, err
	}
	items := make([]types.AgentProjectListItem, 0, len(rows))
	for _, row := range rows {
		businessID := strings.TrimSpace(row.BusinessID.String)
		businessName := businessNames[businessID]
		if businessName == "" {
			businessName = strings.TrimSpace(row.BusinessName.String)
		}
		leadBusinessID := strings.TrimSpace(row.LeadBusinessID.String)
		item := types.AgentProjectListItem{
			ID:           row.ID,
			ProjectKey:   row.ProjectKey,
			ProjectCode:  strings.TrimSpace(row.ProjectCode.String),
			Name:         row.Name,
			Status:       mapProjectStatusForResponse(row.Status),
			Priority:     row.Priority,
			ProjectLevel: row.ProjectLevel.String,
			ProjectType:  row.ProjectType,
			Space:        agentProjectSpaceRef(row.SpaceID.String, row.SpaceName.String),
			UpdatedAt:    types.FormatTime(row.UpdatedAt),

			HealthStatus:       agentProjectHealthStatusOrDefault(row.HealthStatus.String),
			BenefitAchievement: strings.TrimSpace(row.BenefitAchievement.String),
			Description:        agentProjectDescriptionExcerpt(row.Description.String),
		}
		if row.CreatedAt.Valid {
			item.CreatedAt = types.FormatTime(row.CreatedAt.Time)
		}
		if businessID != "" {
			item.Business = &types.AgentObjectRef{ID: businessID, Name: businessName}
			item.InitiatingBusiness = &types.AgentObjectRef{ID: businessID, Name: businessName}
		}
		if leadBusinessID != "" {
			item.LeadBusiness = &types.AgentObjectRef{
				ID: leadBusinessID, Name: businessNames[leadBusinessID],
			}
		}
		item.CollaborationBusinesses = make([]types.AgentObjectRef, 0)
		for _, collaborationBusinessID := range filterCollaborativeBusinessIDs(
			projectBusinessIDs[row.ID], businessID, leadBusinessID,
		) {
			item.CollaborationBusinesses = append(
				item.CollaborationBusinesses,
				types.AgentObjectRef{
					ID:   collaborationBusinessID,
					Name: businessNames[collaborationBusinessID],
				},
			)
		}
		if ownerUserID := strings.TrimSpace(row.OwnerUserID.String); ownerUserID != "" {
			item.OwnerUserID = &ownerUserID
		}
		if row.PlannedDeliveryDate.Valid {
			plannedDeliveryDate := row.PlannedDeliveryDate.Time.UTC().Format("2006-01-02")
			item.PlannedDeliveryDate = &plannedDeliveryDate
		}
		items = append(items, item)
	}
	return &types.AgentProjectListResponse{Total: len(items), Projects: items}, true, nil
}

func directAgentProjectStatusAliases(statuses []string) []string {
	seen := make(map[string]struct{}, len(statuses)*2)
	result := make([]string, 0, len(statuses)*2)
	appendAlias := func(values ...string) {
		for _, value := range values {
			value = strings.ToUpper(strings.TrimSpace(value))
			if value == "" {
				continue
			}
			if _, ok := seen[value]; ok {
				continue
			}
			seen[value] = struct{}{}
			result = append(result, value)
		}
	}
	for _, status := range statuses {
		switch strings.ToLower(strings.TrimSpace(status)) {
		case "planning":
			appendAlias("planning", "todo", "design")
		case "in_progress":
			appendAlias("in_progress", "doing")
		case "completed":
			appendAlias("completed", "done")
		default:
			appendAlias(status)
		}
	}
	return result
}

/** 一次性补齐项目三类业务线名称，避免列表结果逐项目查询。 */
func (l *AgentMCPLogic) agentProjectListBusinessProjection(rows []repo.ProjectRecord) (map[string]string, map[string][]string, error) {
	names := make(map[string]string)
	projectBusinessIDs := make(map[string][]string)
	if len(rows) == 0 || l == nil || l.svcCtx == nil {
		return names, projectBusinessIDs, nil
	}
	projectIDs := make([]string, 0, len(rows))
	spaceIDs := make([]string, 0, len(rows))
	businessIDs := make([]string, 0, len(rows)*2)
	for _, row := range rows {
		projectIDs = append(projectIDs, row.ID)
		spaceIDs = append(spaceIDs, row.SpaceID)
		businessIDs = append(businessIDs, row.BusinessID, row.LeadBusinessID)
		if row.BusinessID != "" && row.BusinessName != "" {
			names[row.BusinessID] = row.BusinessName
		}
	}
	if l.svcCtx.BusinessLinkRepo != nil {
		linked, err := l.svcCtx.BusinessLinkRepo.BatchGetProjectBusinessIDs(l.ctx, uniqueTrimmedStrings(projectIDs))
		if err != nil {
			return nil, nil, err
		}
		projectBusinessIDs = linked
		for _, ids := range linked {
			businessIDs = append(businessIDs, ids...)
		}
	}
	if l.svcCtx.BusinessRepo == nil {
		return names, projectBusinessIDs, nil
	}
	businessIDs = uniqueTrimmedStrings(businessIDs)
	if len(businessIDs) == 0 {
		return names, projectBusinessIDs, nil
	}
	businesses, _, err := l.svcCtx.BusinessRepo.List(l.ctx, repo.BusinessListFilter{
		SpaceIDs:    uniqueTrimmedStrings(spaceIDs),
		BusinessIDs: businessIDs,
	})
	if err != nil {
		return nil, nil, err
	}
	for _, business := range businesses {
		names[business.ID] = business.Name
	}
	return names, projectBusinessIDs, nil
}

// agentProjectSpaceRef 把空的 space_id 表达成 null 而不是 {"id":""}。
// 空 id 对调用方毫无用处，却会让整份列表在契约校验上全军覆没。
func agentProjectSpaceRef(spaceID, spaceName string) *types.AgentObjectRef {
	id := strings.TrimSpace(spaceID)
	if id == "" {
		return nil
	}
	return &types.AgentObjectRef{ID: id, Name: strings.TrimSpace(spaceName)}
}
