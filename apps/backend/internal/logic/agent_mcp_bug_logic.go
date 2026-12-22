package logic

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
	"unicode/utf16"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"gorm.io/gorm/clause"
)

var agentBugStatuses = map[string]struct{}{
	types.BugStatusNew: {}, types.BugStatusHandling: {}, types.BugStatusResolved: {},
	types.BugStatusClosed: {}, types.BugStatusReopened: {}, types.BugStatusSuspended: {},
}

var agentBugSeverities = map[string]struct{}{
	types.BugSeverityBlocker: {}, types.BugSeverityCritical: {}, types.BugSeverityMajor: {},
	types.BugSeverityMinor: {}, types.BugSeverityTrivial: {},
}

// agentBugEnumFieldKeys 是 bug 创建/更新时校验枚举值合法性要检查的字段范围（validateAgentBugEnumValues
// 专用）。这不是 codrive.enum.list 读工具的字段范围——读工具泛化后省略 keys 会返回该实体全部启用字段，
// 不再受限于这份写侧校验专用的固定列表。
var agentBugEnumFieldKeys = []string{
	"severity",
	"bugType",
	"clientType",
	"discoveryMethod",
	"discoveryPhase",
	"autoSource",
}

// agentBugOrderByOptions 是 codrive.bug.search 的 order_by 白名单：值本身就是"字段_方向"，
// 不接受任意拼接，避免模型编造后端 buildOrderBy 不认识的列名。
var agentBugOrderByOptions = map[string]struct{ sortBy, sortOrder string }{
	"created_at_desc": {"created_at", "desc"},
	"created_at_asc":  {"created_at", "asc"},
	"updated_at_desc": {"updated_at", "desc"},
	"updated_at_asc":  {"updated_at", "asc"},
}

// resolveAgentBugOrderBy 解析 order_by；留空时保持既有默认排序（updated_at desc），
// 不破坏未传这个新参数的既有调用行为。
func resolveAgentBugOrderBy(raw string) (sortBy, sortOrder string, err error) {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" {
		return "updated_at", "desc", nil
	}
	option, ok := agentBugOrderByOptions[trimmed]
	if !ok {
		supported := make([]string, 0, len(agentBugOrderByOptions))
		for key := range agentBugOrderByOptions {
			supported = append(supported, key)
		}
		sort.Strings(supported)
		return "", "", fmt.Errorf("%w: unsupported bug order_by %q; supported values: %s", ErrAgentValidation, raw, strings.Join(supported, ", "))
	}
	return option.sortBy, option.sortOrder, nil
}

// resolveAgentBugCreatedBy 解析 created_by：特殊值 "me"（大小写不敏感）取当前登录用户 ID，
// 其余原样透传为字面 user id 过滤值。
func (l *AgentMCPLogic) resolveAgentBugCreatedBy(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if strings.EqualFold(trimmed, "me") {
		return GetUserIDFromCtx(l.ctx)
	}
	return trimmed, nil
}

// parseAgentBugTimeBound 容错解析 created_at_start/created_at_end：优先按 RFC3339 完整时间戳解析，
// 解析失败再退化按纯日期 YYYY-MM-DD 解析（终止边界 endOfDay=true 时取当天 23:59:59 UTC）。
// 外部/模型输入格式不保证标准，不能假设一种格式就直接失败。
func parseAgentBugTimeBound(raw string, endOfDay bool) (int64, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, nil
	}
	if parsed, err := time.Parse(time.RFC3339, trimmed); err == nil {
		return parsed.Unix(), nil
	}
	if parsed, err := time.Parse("2006-01-02", trimmed); err == nil {
		if endOfDay {
			parsed = parsed.Add(24*time.Hour - time.Second)
		}
		return parsed.UTC().Unix(), nil
	}
	return 0, fmt.Errorf("%w: invalid time value %q; use RFC3339 (e.g. 2026-08-25T00:00:00Z) or date (e.g. 2026-08-25)", ErrAgentValidation, raw)
}

// agentBugSearchResolvedFilters 收拢 SearchBugs 里解析出的可选新参数，避免 directSearchBugs
// 的形参列表随字段增长无限膨胀。
type agentBugSearchResolvedFilters struct {
	createdBy        string
	createdAtFrom    int64
	createdAtTo      int64
	sortBy           string
	sortOrder        string
	spaceID          string
	spaceBusinessIDs []string
}

func (l *AgentMCPLogic) SearchBugs(req *types.AgentBugSearchRequest) (*types.AgentBugSearchResponse, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: request is required", ErrAgentValidation)
	}
	if req.Page < 0 || req.Page > 21474836 || req.PageSize < 0 || req.PageSize > 100 {
		return nil, fmt.Errorf("%w: invalid page or page_size", ErrAgentValidation)
	}
	// 与 requirement.context / activity.list 保持同一口径：requirement_id 也接受
	// REQ-XXXX 与纯数字。同一个字段名在不同工具里时灵时不灵，是模型最容易踩的坑——
	// 2026-09-02 实测这几个入口传编号会直接 500 并回显 SQL 错误。
	requirementID, err := l.resolveAgentRequirementRef(req.RequirementID)
	if err != nil {
		return nil, err
	}
	requirementID = strings.TrimSpace(requirementID)
	projectID := strings.TrimSpace(req.ProjectID)
	if requirementID != "" && !ctxkey.AgentBugReadAll(l.ctx) {
		if err := l.lifecycle.EnsureRequirementReadable(requirementID); err != nil {
			return nil, err
		}
	}
	statuses, err := normalizeAgentBugFilter(req.Statuses, agentBugStatuses, "status")
	if err != nil {
		return nil, err
	}
	severities, err := normalizeAgentBugFilter(req.Severities, agentBugSeverities, "severity")
	if err != nil {
		return nil, err
	}
	if req.OpenOnly {
		for _, status := range statuses {
			if status == types.BugStatusClosed {
				return nil, fmt.Errorf("%w: open_only cannot include closed status", ErrAgentValidation)
			}
		}
	}
	createdBy, err := l.resolveAgentBugCreatedBy(req.CreatedBy)
	if err != nil {
		return nil, err
	}
	createdAtFrom, err := parseAgentBugTimeBound(req.CreatedAtStart, false)
	if err != nil {
		return nil, err
	}
	createdAtTo, err := parseAgentBugTimeBound(req.CreatedAtEnd, true)
	if err != nil {
		return nil, err
	}
	if createdAtFrom != 0 && createdAtTo != 0 && createdAtFrom > createdAtTo {
		return nil, fmt.Errorf("%w: created_at_start must not be after created_at_end", ErrAgentValidation)
	}
	sortBy, sortOrder, err := resolveAgentBugOrderBy(req.OrderBy)
	if err != nil {
		return nil, err
	}
	resolved := agentBugSearchResolvedFilters{
		createdBy: createdBy, createdAtFrom: createdAtFrom, createdAtTo: createdAtTo,
		sortBy: sortBy, sortOrder: sortOrder,
	}
	resolved.spaceID, resolved.spaceBusinessIDs, err = l.resolveAgentBugSearchSpace()
	if err != nil {
		return nil, err
	}
	result, err := l.searchBugsInScope(req, requirementID, projectID, statuses, severities, resolved)
	if err != nil {
		return nil, err
	}
	result.AppliedScope = &types.AgentBugSearchScope{Kind: "credential_visible"}
	if resolved.spaceID != "" {
		result.AppliedScope = &types.AgentBugSearchScope{Kind: "current_space", SpaceID: resolved.spaceID}
	}
	return result, nil
}

func (l *AgentMCPLogic) searchBugsInScope(req *types.AgentBugSearchRequest, requirementID, projectID string, statuses, severities []string, resolved agentBugSearchResolvedFilters) (*types.AgentBugSearchResponse, error) {
	if ctxkey.AgentBugReadAll(l.ctx) || req.Page != 0 || req.PageSize != 0 {
		return l.searchBugsPage(req, requirementID, projectID, statuses, severities, resolved)
	}
	if response, used, err := l.directSearchBugs(req, requirementID, projectID, statuses, severities, resolved); err != nil {
		return nil, err
	} else if used {
		return response, nil
	}
	query := &types.BugsQuery{
		SpaceId:       resolved.spaceID,
		RequirementId: requirementID, ProjectId: projectID, Status: strings.Join(statuses, ","),
		Severity: strings.Join(severities, ","), AssigneeId: strings.TrimSpace(req.AssigneeID),
		Keyword: strings.TrimSpace(req.Keyword), SortBy: resolved.sortBy, SortOrder: resolved.sortOrder,
		CreatedById: resolved.createdBy, CreatedAtFrom: resolved.createdAtFrom, CreatedAtTo: resolved.createdAtTo,
		Page: 1, PageSize: 100,
	}
	if req.OpenOnly {
		query.NotInStatus = types.BugStatusClosed
	}
	items := make([]types.AgentBugListItem, 0)
	cells := make([]agentBugStatusSeverityCount, 0)
	openCount := 0
	bugLogic := NewBugLogic(l.ctx, l.svcCtx)
	bugLogic.strictRelatedReads = true
	for {
		page, err := bugLogic.List(query)
		if err != nil {
			return nil, err
		}
		for _, item := range page.List {
			if req.SummaryOnly {
				cells = append(cells, agentBugStatusSeverityCount{Status: item.Status, Severity: item.Severity, Count: 1})
				continue
			}
			items = append(items, toAgentBugListItem(item))
			if item.Status != types.BugStatusClosed {
				openCount++
			}
		}
		if !page.HasMore {
			break
		}
		query.Page++
	}
	if req.SummaryOnly {
		summary := agentBugListSummary(cells)
		return &types.AgentBugSearchResponse{Items: items, Total: summary.Total, OpenCount: *summary.OpenCount, Summary: summary}, nil
	}
	if err := l.enrichAgentBugRequirementTitles(items); err != nil {
		return nil, err
	}
	return &types.AgentBugSearchResponse{Items: items, Total: len(items), OpenCount: openCount}, nil
}

func (l *AgentMCPLogic) directSearchBugs(req *types.AgentBugSearchRequest, requirementID, projectID string, statuses, severities []string, resolved agentBugSearchResolvedFilters) (*types.AgentBugSearchResponse, bool, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.BugsModel == nil || l.svcCtx.BugWorkItemsModel == nil ||
		l.svcCtx.WorkItemsModel == nil || l.svcCtx.UsersModel == nil || l.svcCtx.RequirementsModel == nil ||
		l.svcCtx.ProjectsModel == nil {
		return nil, false, nil
	}
	filter := l.agentBugSearchFilter(req, requirementID, projectID, statuses, severities, resolved)
	if req.SummaryOnly {
		// R8：本工具不分页，命中量大时拉全量行只为数个数是真实的容量隐患——走 SQL GROUP BY。
		grouped, err := l.svcCtx.BugsModel.CountGrouped(l.ctx, filter)
		if err != nil {
			return nil, true, err
		}
		cells := make([]agentBugStatusSeverityCount, 0, len(grouped))
		for _, row := range grouped {
			cells = append(cells, agentBugStatusSeverityCount{Status: row.Status, Severity: row.Severity, Count: int(row.Count)})
		}
		summary := agentBugListSummary(cells)
		return &types.AgentBugSearchResponse{Items: []types.AgentBugListItem{}, Total: summary.Total, OpenCount: *summary.OpenCount, Summary: summary}, true, nil
	}
	rows, _, err := l.svcCtx.BugsModel.FindList(l.ctx, filter, 0, math.MaxInt32)
	if err != nil {
		return nil, true, err
	}
	items, openCount, err := l.buildAgentBugListItems(rows)
	if err != nil {
		return nil, true, err
	}
	return &types.AgentBugSearchResponse{Items: items, Total: len(items), OpenCount: openCount}, true, nil
}

func (l *AgentMCPLogic) buildAgentBugListItems(rows []*model.Bugs) ([]types.AgentBugListItem, int, error) {
	if len(rows) == 0 {
		return []types.AgentBugListItem{}, 0, nil
	}
	bugIDs := make([]string, 0, len(rows))
	requirementIDs := make([]string, 0, len(rows))
	projectIDs := make([]string, 0, len(rows))
	primaryBusinessIDs := make([]string, 0, len(rows))
	seenRequirementIDs := map[string]struct{}{}
	seenProjectIDs := map[string]struct{}{}
	seenBusinessIDs := map[string]struct{}{}
	for _, row := range rows {
		if row == nil {
			continue
		}
		bugIDs = append(bugIDs, row.Id)
		if row.RequirementId.Valid {
			requirementID := strings.TrimSpace(row.RequirementId.String)
			if requirementID != "" {
				if _, seen := seenRequirementIDs[requirementID]; !seen {
					seenRequirementIDs[requirementID] = struct{}{}
					requirementIDs = append(requirementIDs, requirementID)
				}
			}
		}
		if row.ProjectId.Valid {
			projectID := strings.TrimSpace(row.ProjectId.String)
			if projectID != "" {
				if _, seen := seenProjectIDs[projectID]; !seen {
					seenProjectIDs[projectID] = struct{}{}
					projectIDs = append(projectIDs, projectID)
				}
			}
		}
		businessID := strings.TrimSpace(row.PrimaryBusinessId)
		if businessID != "" {
			if _, seen := seenBusinessIDs[businessID]; !seen {
				seenBusinessIDs[businessID] = struct{}{}
				primaryBusinessIDs = append(primaryBusinessIDs, businessID)
			}
		}
	}
	workItemIDsByBugID, err := l.svcCtx.BugWorkItemsModel.BatchFindWorkItemIDs(l.ctx, bugIDs)
	if err != nil && !errors.Is(err, model.ErrNotFound) {
		return nil, 0, err
	}
	workItemIDs := make([]string, 0)
	seenWorkItemIDs := map[string]struct{}{}
	for _, ids := range workItemIDsByBugID {
		for _, workItemID := range ids {
			workItemID = strings.TrimSpace(workItemID)
			if workItemID == "" {
				continue
			}
			if _, seen := seenWorkItemIDs[workItemID]; seen {
				continue
			}
			seenWorkItemIDs[workItemID] = struct{}{}
			workItemIDs = append(workItemIDs, workItemID)
		}
	}
	workItemsByID := map[string]*model.WorkItems{}
	userIDs := make([]string, 0)
	seenUserIDs := map[string]struct{}{}
	if len(workItemIDs) > 0 {
		workItems, err := l.svcCtx.WorkItemsModel.FindByIDs(l.ctx, workItemIDs)
		if err != nil {
			return nil, 0, err
		}
		for _, workItem := range workItems {
			if workItem == nil {
				continue
			}
			workItemsByID[workItem.Id] = workItem
			if workItem.AssigneeUserId.Valid {
				userID := strings.TrimSpace(workItem.AssigneeUserId.String)
				if userID != "" {
					if _, seen := seenUserIDs[userID]; !seen {
						seenUserIDs[userID] = struct{}{}
						userIDs = append(userIDs, userID)
					}
				}
			}
		}
	}
	requirementsByID := map[string]*model.Requirements{}
	if len(requirementIDs) > 0 {
		requirements, err := l.svcCtx.RequirementsModel.FindByIDs(l.ctx, requirementIDs)
		if err != nil {
			return nil, 0, err
		}
		for _, requirement := range requirements {
			if requirement != nil {
				requirementsByID[requirement.Id] = requirement
			}
		}
	}
	projectsByID := map[string]*model.Projects{}
	if len(projectIDs) > 0 {
		projects, err := l.svcCtx.ProjectsModel.FindByIDs(l.ctx, projectIDs)
		if err != nil {
			return nil, 0, err
		}
		for _, project := range projects {
			if project != nil {
				projectsByID[project.Id] = project
			}
		}
	}
	usersByID := map[string]*model.Users{}
	if len(userIDs) > 0 {
		users, err := l.svcCtx.UsersModel.FindByIDs(l.ctx, userIDs)
		if err != nil {
			return nil, 0, err
		}
		for _, user := range users {
			if user != nil {
				usersByID[user.Id] = user
			}
		}
	}
	businessNamesByID, err := l.agentBugBusinessNames(primaryBusinessIDs)
	if err != nil {
		return nil, 0, err
	}
	items := make([]types.AgentBugListItem, 0, len(rows))
	openCount := 0
	for _, row := range rows {
		if row == nil {
			continue
		}
		item := toAgentBugListItem(types.BugListItemData{
			Id: row.Id, BugNo: row.BugNo, Title: row.Title,
			Severity: row.Severity, BugType: row.BugType, Status: row.Status,
			CreatedAt: row.CreatedAt.UTC().Format(time.RFC3339), UpdatedAt: row.UpdatedAt.UTC().Format(time.RFC3339),
			Note: noteString(row.Note),
		})
		if row.Status != types.BugStatusClosed {
			openCount++
		}
		if row.RequirementId.Valid {
			requirementID := strings.TrimSpace(row.RequirementId.String)
			item.RequirementID = requirementID
			if requirement := requirementsByID[requirementID]; requirement != nil {
				item.RequirementNo = strings.TrimSpace(requirement.RequirementNo)
				item.RequirementTitle = strings.TrimSpace(requirement.Title)
			}
		}
		if row.ProjectId.Valid {
			projectID := strings.TrimSpace(row.ProjectId.String)
			if project := projectsByID[projectID]; project != nil {
				item.ProjectName = strings.TrimSpace(project.Name)
			}
		}
		if businessID := strings.TrimSpace(row.PrimaryBusinessId); businessID != "" {
			item.PrimaryBusiness = strings.TrimSpace(businessNamesByID[businessID])
		}
		if workItemIDs := workItemIDsByBugID[row.Id]; len(workItemIDs) > 0 {
			assignees := make([]types.AssigneeInfo, 0, len(workItemIDs))
			seenAssigneeIDs := map[string]struct{}{}
			for _, workItemID := range workItemIDs {
				workItem := workItemsByID[strings.TrimSpace(workItemID)]
				if workItem == nil || !workItem.AssigneeUserId.Valid {
					continue
				}
				userID := strings.TrimSpace(workItem.AssigneeUserId.String)
				if userID == "" {
					continue
				}
				if _, seen := seenAssigneeIDs[userID]; seen {
					continue
				}
				seenAssigneeIDs[userID] = struct{}{}
				info := types.AssigneeInfo{UserId: userID}
				if user := usersByID[userID]; user != nil {
					info.UserName = strings.TrimSpace(user.Username)
					if user.AvatarURL.Valid {
						info.AvatarURL = strings.TrimSpace(user.AvatarURL.String)
					}
				}
				assignees = append(assignees, info)
			}
			item.Assignees = assignees
		}
		items = append(items, item)
	}
	return items, openCount, nil
}

func (l *AgentMCPLogic) agentBugBusinessNames(ids []string) (map[string]string, error) {
	result := make(map[string]string, len(ids))
	if len(ids) == 0 || l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return result, nil
	}
	type businessNameRow struct {
		ID   string `gorm:"column:id"`
		Name string `gorm:"column:name"`
	}
	rows := make([]businessNameRow, 0, len(ids))
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("business").
		Select("id, name").Where("id IN ? AND deleted_at IS NULL", ids).Find(&rows).Error; err != nil {
		return nil, err
	}
	missing := make([]string, 0)
	for _, row := range rows {
		result[strings.TrimSpace(row.ID)] = strings.TrimSpace(row.Name)
	}
	for _, id := range ids {
		trimmed := strings.TrimSpace(id)
		if trimmed != "" && result[trimmed] == "" {
			missing = append(missing, trimmed)
		}
	}
	if l.svcCtx.ParentBusinessInfoModel == nil {
		return result, nil
	}
	for _, id := range missing {
		row, err := l.svcCtx.ParentBusinessInfoModel.FindOneByBusinessId(l.ctx, id)
		if err != nil {
			if errors.Is(err, model.ErrNotFound) {
				continue
			}
			return nil, err
		}
		if row != nil {
			result[id] = strings.TrimSpace(row.BusinessName)
		}
	}
	return result, nil
}

func toAgentBugListItem(item types.BugListItemData) types.AgentBugListItem {
	return types.AgentBugListItem{
		ID: item.Id, BugNo: item.BugNo, Title: item.Title,
		Severity: item.Severity, SeverityLabel: agentBugSeverityLabel(item.Severity),
		BugType: item.BugType, BugTypeLabel: agentBugTypeLabel(item.BugType),
		Status: item.Status, StatusLabel: agentBugStatusLabel(item.Status),
		Assignees:     item.Assignees,
		RequirementID: item.RequirementId, RequirementNo: item.RequirementNo,
		ProjectName: item.ProjectName, PrimaryBusiness: item.PrimaryBusinessName,
		CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt,
	}
}

func (l *AgentMCPLogic) enrichAgentBugRequirementTitles(items []types.AgentBugListItem) error {
	requirementIDs := make([]string, 0)
	seen := make(map[string]struct{})
	for _, item := range items {
		requirementID := strings.TrimSpace(item.RequirementID)
		if requirementID == "" {
			continue
		}
		if _, ok := seen[requirementID]; ok {
			continue
		}
		seen[requirementID] = struct{}{}
		requirementIDs = append(requirementIDs, requirementID)
	}
	if len(requirementIDs) == 0 {
		return nil
	}
	sort.Strings(requirementIDs)
	requirements, err := l.svcCtx.RequirementsModel.FindByIDs(l.ctx, requirementIDs)
	if err != nil {
		return err
	}
	titlesByID := make(map[string]string, len(requirements))
	for _, requirement := range requirements {
		if requirement != nil {
			titlesByID[requirement.Id] = strings.TrimSpace(requirement.Title)
		}
	}
	for index := range items {
		items[index].RequirementTitle = titlesByID[items[index].RequirementID]
	}
	return nil
}

func normalizeAgentBugFilter(values []string, allowed map[string]struct{}, name string) ([]string, error) {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, raw := range values {
		value := strings.ToLower(strings.TrimSpace(raw))
		if _, ok := allowed[value]; !ok {
			return nil, fmt.Errorf("%w: unsupported bug %s %q", ErrAgentValidation, name, raw)
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	sort.Strings(out)
	return out, nil
}

func decodeAgentBugCreateArguments(raw []byte) (types.AgentBugCreateArguments, error) {
	var arguments types.AgentBugCreateArguments
	if err := decodeAgentArguments(raw, &arguments); err != nil {
		return arguments, err
	}
	arguments.RequirementID = strings.TrimSpace(arguments.RequirementID)
	arguments.SpaceID = strings.TrimSpace(arguments.SpaceID)
	arguments.Title = strings.TrimSpace(arguments.Title)
	arguments.Description = strings.TrimSpace(arguments.Description)
	arguments.Severity = strings.ToLower(strings.TrimSpace(arguments.Severity))
	arguments.BugType = strings.TrimSpace(arguments.BugType)
	arguments.DiscoveryMethod = strings.TrimSpace(arguments.DiscoveryMethod)
	arguments.DiscoveryPhase = strings.TrimSpace(arguments.DiscoveryPhase)
	arguments.PrimaryBusinessID = strings.TrimSpace(arguments.PrimaryBusinessID)
	arguments.Reproducible = strings.ToLower(strings.TrimSpace(arguments.Reproducible))
	arguments.AutoSource = strings.TrimSpace(arguments.AutoSource)
	// primary_business_id 自 F11 起不再必填（推翻 T131 的回归必填）。
	// T131 当初收紧是因为留空只能落到全局共享的占位业务线，而 Bug 的空间可见性以业务线为锚，
	// 一条占位业务线挂在多个空间就让 Bug 到处可见（P0）。现在 Bug 有了自己的 space_id，
	// 空间归属不再依赖业务线反推，占位业务线也已退役，收紧的前提消失。
	//
	// 留空后的兜底在 BugLogic.Create：业务线为空时要求 space_id 可解析且可见性开关已打开，
	// 否则拒绝创建——不会产生"建了却谁都看不见"的数据。这里不再重复拦截。
	// 这里只校验**对用户必填**的字段：标题和描述——它们是这条 Bug 的全部信息来源。
	//
	// 分类字段对工具**选填**（2026-09-22 放开，此前是必填）：模型应当从描述推断并带上值，
	// 推不出就留空，由 applyAgentBugEnumDefaults 补 enum_configs 里 is_default 的项，
	// 任何情况下都不追问用户。兜完还为空才由枚举校验拦下——那说明运营没配默认值，
	// 是配置问题，报错要指向配置。
	// 放开的理由：规则原先只写在 Abee 的系统提示词里，没有系统提示词的通用 MCP 客户端
	// （Claude Code / Codex 等）只看 schema，"只给标题和描述建一条 Bug"会被工具层挡死。
	if arguments.Title == "" || arguments.Description == "" {
		return arguments, fmt.Errorf("%w: title and description are required", ErrAgentValidation)
	}
	// T113（PD 拍板 2026-08-26，推翻 T71.1 的 minor 拍板）：severity 是唯一取值固定、可安全
	// 硬编码默认值的分类字段（5 档 blocker/critical/major/minor/trivial，不像 bug_type/
	// discovery_method/discovery_phase 是按空间自定义配置的动态枚举）。留空时按 major
	// （对应 P2 语义）处理，让 Bug 创建有机会只用一次 ask_user_input 追问就完成，不必为了
	// 填满这一个字段单独打断用户。
	if arguments.Severity == "" {
		arguments.Severity = types.BugSeverityMajor
	}
	if len(utf16.Encode([]rune(arguments.Title))) > 120 {
		return arguments, fmt.Errorf("%w: title must not exceed 120 characters", ErrAgentValidation)
	}
	// client_types 与其余分类字段同属"选填但应尽量推断"：解码层不拦空值，
	// 由 applyAgentBugEnumDefaults 补 enum_configs 里 is_default 的项，
	// 补完仍为空才由枚举校验报错（那是运营没配默认值，属配置问题）。
	// 这里若拦下，兜底就永远不会被执行——分类字段的空值会在到达兜底之前就被打回。
	// assignee_user_ids 不强制：Agent 建单时不一定能确定经办人，允许留空建成未分配状态，
	// 交给人工审核时在页面上补（2026-08-14 拍板，对齐 Linear save_issue 的 assignee 可选设计）。
	for index, raw := range arguments.ClientTypes {
		value := strings.TrimSpace(raw)
		if value == "" {
			return arguments, fmt.Errorf("%w: client_types must not contain blank values", ErrAgentValidation)
		}
		arguments.ClientTypes[index] = value
	}
	for index, raw := range arguments.AssigneeUserIDs {
		value := strings.TrimSpace(raw)
		if value == "" {
			return arguments, fmt.Errorf("%w: assignee_user_ids must not contain blank values", ErrAgentValidation)
		}
		arguments.AssigneeUserIDs[index] = value
	}
	for index, raw := range arguments.CollaborationBusinessIDs {
		value := strings.TrimSpace(raw)
		if value == "" {
			return arguments, fmt.Errorf("%w: collaboration_business_ids must not contain blank values", ErrAgentValidation)
		}
		arguments.CollaborationBusinessIDs[index] = value
	}
	// reproducible 对齐手工建 Bug 表单（CreateBugReq.Reproducible 本就是 optional）：
	// 不再强制必填，仅在传值时校验取值合法（2026-08-17 T17-1 拍板）。
	if arguments.Reproducible != "" && arguments.Reproducible != "consistent" && arguments.Reproducible != "occasional" {
		return arguments, fmt.Errorf("%w: reproducible must be consistent or occasional", ErrAgentValidation)
	}
	var err error
	arguments.AttachmentUploadIDs, err = normalizeAgentBugAttachmentUploadIDs(arguments.AttachmentUploadIDs)
	return arguments, err
}

func buildAgentBugCreateRequest(arguments types.AgentBugCreateArguments, requirementID string) *types.CreateBugReq {
	return &types.CreateBugReq{
		Title: arguments.Title, Description: arguments.Description, Severity: arguments.Severity,
		BugType: arguments.BugType, ClientType: arguments.ClientTypes,
		DiscoveryMethod: arguments.DiscoveryMethod, DiscoveryPhase: arguments.DiscoveryPhase,
		Reproducible: arguments.Reproducible, AutoSource: arguments.AutoSource,
		PrimaryBusinessId:        arguments.PrimaryBusinessID,
		CollaborationBusinessIds: arguments.CollaborationBusinessIDs, RequirementId: requirementID,
		AssigneeUserIds: arguments.AssigneeUserIDs,
		// F8：模型从会话上下文信封的 space.id 取（T129 起入参已有），直接透传，
		// 让 BugLogic 无需再去猜空间——猜错就是把 Bug 放进别人的空间。
		SpaceId: arguments.SpaceID,
	}
}

// applyAgentBugEnumDefaults 给留空的分类字段补兜底值（F13）。
//
// 兜底值来自 enum_configs.is_default，不写死在代码里——运营调整默认值不必改代码发版，
// 这也是把它放进数据库而不是提示词的理由（提示词里那份是给模型做推断参考的，
// 两者角色不同：模型优先按描述推断，推不出来才落到这里）。
//
// 顺序上"模型给了就用模型的"：模型能从描述里判断出类型时，它的结论比全局兜底值准得多。
// 兜底只负责"实在推不出来"的那部分，让建单不至于卡在一个填不出的字段上。
//
// 没有配 is_default 的字段保持为空，交给后面的枚举校验去报错——
// 这里不猜、不挑第一个凑数，否则会把"配置缺失"悄悄变成"值填错了"。
func (l *AgentMCPLogic) applyAgentBugEnumDefaults(arguments *types.AgentBugCreateArguments) error {
	if arguments == nil || l == nil || l.svcCtx == nil || l.svcCtx.EnumConfigsModel == nil {
		return nil
	}
	needed := map[string]*string{}
	if strings.TrimSpace(arguments.BugType) == "" {
		needed["bugType"] = &arguments.BugType
	}
	if strings.TrimSpace(arguments.DiscoveryMethod) == "" {
		needed["discoveryMethod"] = &arguments.DiscoveryMethod
	}
	if strings.TrimSpace(arguments.DiscoveryPhase) == "" {
		needed["discoveryPhase"] = &arguments.DiscoveryPhase
	}
	fillClientTypes := len(arguments.ClientTypes) == 0
	if fillClientTypes {
		needed["clientType"] = nil
	}
	if len(needed) == 0 {
		return nil
	}
	keys := make([]string, 0, len(needed))
	for k := range needed {
		keys = append(keys, k)
	}
	rows, err := l.svcCtx.EnumConfigsModel.FindByEntityTypeAndKeys(l.ctx, "bug", keys, false)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if row == nil || !row.IsDefault {
			continue
		}
		if row.FieldKey == "clientType" {
			if fillClientTypes {
				arguments.ClientTypes = []string{row.ItemKey}
				fillClientTypes = false
			}
			continue
		}
		if target, ok := needed[row.FieldKey]; ok && target != nil && strings.TrimSpace(*target) == "" {
			*target = row.ItemKey
		}
	}
	return nil
}

// validateAgentBugCreateEnumValues 使用前端同源的 enum_configs active item_key 校验动态 Bug 分类字段。
func (l *AgentMCPLogic) validateAgentBugCreateEnumValues(arguments types.AgentBugCreateArguments) error {
	values := []agentBugEnumValues{
		{configKey: "severity", inputName: "severity", values: []string{arguments.Severity}},
		{configKey: "bugType", inputName: "bug_type", values: []string{arguments.BugType}},
		{configKey: "clientType", inputName: "client_types", values: arguments.ClientTypes},
		{configKey: "discoveryMethod", inputName: "discovery_method", values: []string{arguments.DiscoveryMethod}},
		{configKey: "discoveryPhase", inputName: "discovery_phase", values: []string{arguments.DiscoveryPhase}},
	}
	if arguments.AutoSource != "" {
		values = append(values, agentBugEnumValues{configKey: "autoSource", inputName: "auto_source", values: []string{arguments.AutoSource}})
	}
	return l.validateAgentBugEnumValues(values)
}

type agentBugEnumValues struct {
	configKey string
	inputName string
	values    []string
}

func (l *AgentMCPLogic) validateAgentBugUpdateEnumValues(arguments types.AgentBugUpdateArguments) error {
	patch := arguments.Patch
	values := make([]agentBugEnumValues, 0, 6)
	for _, field := range []agentBugEnumValues{
		{configKey: "severity", inputName: "severity", values: []string{patch.Severity}},
		{configKey: "bugType", inputName: "bug_type", values: []string{patch.BugType}},
		{configKey: "clientType", inputName: "client_types", values: patch.ClientTypes},
		{configKey: "discoveryMethod", inputName: "discovery_method", values: []string{patch.DiscoveryMethod}},
		{configKey: "discoveryPhase", inputName: "discovery_phase", values: []string{patch.DiscoveryPhase}},
		{configKey: "autoSource", inputName: "auto_source", values: []string{patch.AutoSource}},
	} {
		if len(field.values) == 0 || (len(field.values) == 1 && field.values[0] == "") {
			continue
		}
		values = append(values, field)
	}
	if len(values) == 0 {
		return nil
	}
	return l.validateAgentBugEnumValues(values)
}

func (l *AgentMCPLogic) validateAgentBugEnumValues(valuesByField []agentBugEnumValues) error {
	if l == nil || l.svcCtx == nil || l.svcCtx.EnumConfigsModel == nil {
		return fmt.Errorf("bug enum config model is not configured")
	}
	rows, err := l.svcCtx.EnumConfigsModel.FindByEntityTypeAndKeys(l.ctx, "bug", agentBugEnumFieldKeys, false)
	if err != nil {
		return err
	}
	allowedByField := make(map[string]map[string]struct{}, len(agentBugEnumFieldKeys))
	for _, row := range rows {
		if row == nil {
			continue
		}
		if _, ok := allowedByField[row.FieldKey]; !ok {
			allowedByField[row.FieldKey] = make(map[string]struct{})
		}
		allowedByField[row.FieldKey][row.ItemKey] = struct{}{}
	}
	for _, field := range valuesByField {
		allowed := allowedByField[field.configKey]
		if len(allowed) == 0 {
			return fmt.Errorf("%w: active Bug options are unavailable for %s", ErrAgentValidation, field.inputName)
		}
		for _, value := range field.values {
			if _, ok := allowed[value]; ok {
				continue
			}
			supported := make([]string, 0, len(allowed))
			for itemKey := range allowed {
				supported = append(supported, itemKey)
			}
			sort.Strings(supported)
			return fmt.Errorf(
				"%w: unsupported %s %q; supported active values: %s",
				ErrAgentValidation,
				field.inputName,
				value,
				strings.Join(supported, ", "),
			)
		}
	}
	return nil
}

func decodeAgentBugUpdateArguments(raw []byte) (types.AgentBugUpdateArguments, error) {
	var arguments types.AgentBugUpdateArguments
	if err := decodeAgentArguments(raw, &arguments); err != nil {
		return arguments, err
	}
	arguments.BugID = strings.TrimSpace(arguments.BugID)
	arguments.Patch.Title = strings.TrimSpace(arguments.Patch.Title)
	arguments.Patch.Description = strings.TrimSpace(arguments.Patch.Description)
	arguments.Patch.Severity = strings.ToLower(strings.TrimSpace(arguments.Patch.Severity))
	arguments.Patch.BugType = strings.TrimSpace(arguments.Patch.BugType)
	arguments.Patch.DiscoveryMethod = strings.TrimSpace(arguments.Patch.DiscoveryMethod)
	arguments.Patch.DiscoveryPhase = strings.TrimSpace(arguments.Patch.DiscoveryPhase)
	arguments.Patch.Reproducible = strings.ToLower(strings.TrimSpace(arguments.Patch.Reproducible))
	arguments.Patch.AutoSource = strings.TrimSpace(arguments.Patch.AutoSource)
	arguments.Patch.ExpectedResult = strings.TrimSpace(arguments.Patch.ExpectedResult)
	arguments.Patch.ActualResult = strings.TrimSpace(arguments.Patch.ActualResult)
	arguments.Patch.PrimaryBusinessID = strings.TrimSpace(arguments.Patch.PrimaryBusinessID)
	arguments.Patch.Status = strings.ToLower(strings.TrimSpace(arguments.Patch.Status))
	if arguments.BugID == "" {
		return arguments, fmt.Errorf("%w: bug_id is required", ErrAgentValidation)
	}
	if len(utf16.Encode([]rune(arguments.Patch.Title))) > 120 {
		return arguments, fmt.Errorf("%w: title must not exceed 120 characters", ErrAgentValidation)
	}
	var err error
	if arguments.Patch.ClientTypes != nil {
		arguments.Patch.ClientTypes, err = normalizeAgentBugStringValues(arguments.Patch.ClientTypes, "client_types", false)
		if err != nil {
			return arguments, err
		}
	}
	if arguments.Patch.RequirementID != nil {
		normalized := strings.TrimSpace(*arguments.Patch.RequirementID)
		arguments.Patch.RequirementID = &normalized
	}
	if arguments.Patch.CollaborationBusinessIDs != nil {
		normalized, normalizeErr := normalizeAgentBugStringValues(*arguments.Patch.CollaborationBusinessIDs, "collaboration_business_ids", true)
		if normalizeErr != nil {
			return arguments, normalizeErr
		}
		arguments.Patch.CollaborationBusinessIDs = &normalized
	}
	if arguments.Patch.Reproducible != "" && arguments.Patch.Reproducible != "consistent" && arguments.Patch.Reproducible != "occasional" {
		return arguments, fmt.Errorf("%w: reproducible must be consistent or occasional", ErrAgentValidation)
	}
	if arguments.Patch.Status != "" {
		if _, ok := agentBugStatuses[arguments.Patch.Status]; !ok || arguments.Patch.Status == types.BugStatusNew {
			return arguments, fmt.Errorf("%w: unsupported target status; supported target statuses: handling, resolved, closed, reopened, suspended", ErrAgentValidation)
		}
		requiresResolution := arguments.Patch.Status == types.BugStatusResolved
		allowsResolution := requiresResolution || arguments.Patch.Status == types.BugStatusClosed
		if requiresResolution && arguments.Patch.Resolution == nil {
			return arguments, fmt.Errorf("%w: resolution is required when resolving a bug", ErrAgentValidation)
		}
		if !allowsResolution && arguments.Patch.Resolution != nil {
			return arguments, fmt.Errorf("%w: resolution is only allowed when resolving or closing a bug", ErrAgentValidation)
		}
	} else if arguments.Patch.Resolution != nil {
		return arguments, fmt.Errorf("%w: resolution requires a status update", ErrAgentValidation)
	}
	if arguments.Patch.Resolution != nil && strings.TrimSpace(arguments.Patch.Resolution.Reason) == "" && strings.TrimSpace(arguments.Patch.Resolution.Version) == "" && strings.TrimSpace(arguments.Patch.Resolution.Note) == "" {
		return arguments, fmt.Errorf("%w: resolution must contain at least one field", ErrAgentValidation)
	}
	if arguments.Patch.AssigneeChange != nil {
		if err := normalizeAgentBugAssigneeChange(arguments.Patch.AssigneeChange); err != nil {
			return arguments, err
		}
	}
	if arguments.Patch.WatcherChange != nil {
		if err := normalizeAgentBugWatcherChange(arguments.Patch.WatcherChange); err != nil {
			return arguments, err
		}
	}
	arguments.Patch.AttachmentUploadIDs, err = normalizeAgentBugAttachmentUploadIDs(arguments.Patch.AttachmentUploadIDs)
	if err != nil {
		return arguments, err
	}
	if !hasAgentBugUpdatePatch(arguments.Patch) {
		return arguments, fmt.Errorf("%w: patch must contain at least one supported update field", ErrAgentValidation)
	}
	return arguments, nil
}

func normalizeAgentBugStringValues(values []string, field string, allowEmpty bool) ([]string, error) {
	if len(values) == 0 {
		if allowEmpty {
			return []string{}, nil
		}
		return nil, fmt.Errorf("%w: %s must not be empty", ErrAgentValidation, field)
	}
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, raw := range values {
		value := strings.TrimSpace(raw)
		if value == "" {
			return nil, fmt.Errorf("%w: %s must not contain blank values", ErrAgentValidation, field)
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	sort.Strings(result)
	return result, nil
}

func hasAgentBugUpdatePatch(patch types.AgentBugUpdatePatch) bool {
	return patch.Title != "" || patch.Description != "" || patch.Severity != "" ||
		patch.BugType != "" || len(patch.ClientTypes) > 0 || patch.DiscoveryMethod != "" ||
		patch.DiscoveryPhase != "" || patch.Reproducible != "" || patch.AutoSource != "" ||
		patch.ExpectedResult != "" || patch.ActualResult != "" || patch.RequirementID != nil ||
		patch.PrimaryBusinessID != "" || patch.CollaborationBusinessIDs != nil || patch.Status != "" ||
		patch.AssigneeChange != nil || patch.WatcherChange != nil ||
		// tag_changes 也是一次有效更新。漏掉它的后果不是报错不清楚，而是**只打标签**
		// 这件事整个做不成：确认票照发、用户点了确认，带票重发却被这里判成"空更新"。
		// 2026-09-22 test e2e 实测撞上，单测覆盖不到——它在解码层，不在 apply 层。
		patch.TagChanges != nil || len(patch.AttachmentUploadIDs) > 0
}

func normalizeAgentBugAssigneeChange(change *types.AgentBugAssigneeChange) error {
	return normalizeAgentBugUserChange(change, "assignee_change", false)
}

func normalizeAgentBugWatcherChange(change *types.AgentBugAssigneeChange) error {
	return normalizeAgentBugUserChange(change, "watcher_change", true)
}

func normalizeAgentBugUserChange(change *types.AgentBugAssigneeChange, field string, allowEmptyReplaceAll bool) error {
	change.Operation = strings.ToLower(strings.TrimSpace(change.Operation))
	var err error
	change.UserIDs, err = normalizeAgentBugUserIDs(change.UserIDs, field)
	if err != nil {
		return err
	}
	change.RemoveUserIDs, err = normalizeAgentBugUserIDs(change.RemoveUserIDs, field)
	if err != nil {
		return err
	}
	change.AddUserIDs, err = normalizeAgentBugUserIDs(change.AddUserIDs, field)
	if err != nil {
		return err
	}
	switch change.Operation {
	case "add", "remove":
		if len(change.UserIDs) == 0 || len(change.RemoveUserIDs) > 0 || len(change.AddUserIDs) > 0 {
			return fmt.Errorf("%w: %s requires only non-empty user_ids", ErrAgentValidation, change.Operation)
		}
	case "replace_all":
		if (!allowEmptyReplaceAll && len(change.UserIDs) == 0) || len(change.RemoveUserIDs) > 0 || len(change.AddUserIDs) > 0 {
			return fmt.Errorf("%w: replace_all requires only user_ids", ErrAgentValidation)
		}
	case "replace":
		if len(change.RemoveUserIDs) == 0 || len(change.AddUserIDs) == 0 || len(change.UserIDs) > 0 {
			return fmt.Errorf("%w: replace requires remove_user_ids and add_user_ids", ErrAgentValidation)
		}
	default:
		return fmt.Errorf("%w: unsupported %s operation", ErrAgentValidation, field)
	}
	return nil
}

func normalizeAgentBugUserIDs(values []string, field string) ([]string, error) {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, raw := range values {
		parsed, err := uuid.Parse(strings.TrimSpace(raw))
		if err != nil {
			return nil, fmt.Errorf("%w: %s user id must be a UUID", ErrAgentValidation, field)
		}
		id := parsed.String()
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		result = append(result, id)
	}
	sort.Strings(result)
	return result, nil
}

func applyAgentBugAssigneeChange(current []string, change *types.AgentBugAssigneeChange) ([]string, error) {
	return applyAgentBugUserChange(current, change, "assignee_change", false)
}

func applyAgentBugWatcherChange(current []string, change *types.AgentBugAssigneeChange) ([]string, error) {
	return applyAgentBugUserChange(current, change, "watcher_change", true)
}

func applyAgentBugUserChange(current []string, change *types.AgentBugAssigneeChange, field string, allowEmpty bool) ([]string, error) {
	if change == nil {
		return append([]string(nil), current...), nil
	}
	result := make(map[string]struct{}, len(current)+len(change.UserIDs)+len(change.AddUserIDs))
	for _, id := range current {
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			result[trimmed] = struct{}{}
		}
	}
	switch change.Operation {
	case "add":
		for _, id := range change.UserIDs {
			result[id] = struct{}{}
		}
	case "remove":
		for _, id := range change.UserIDs {
			delete(result, id)
		}
	case "replace":
		for _, id := range change.RemoveUserIDs {
			delete(result, id)
		}
		for _, id := range change.AddUserIDs {
			result[id] = struct{}{}
		}
	case "replace_all":
		clear(result)
		for _, id := range change.UserIDs {
			result[id] = struct{}{}
		}
	default:
		return nil, fmt.Errorf("%w: unsupported %s operation", ErrAgentValidation, field)
	}
	if !allowEmpty && len(result) == 0 {
		return nil, fmt.Errorf("%w: bug must keep at least one assignee", ErrAgentValidation)
	}
	ids := make([]string, 0, len(result))
	for id := range result {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids, nil
}

func (l *AgentMCPLogic) CreateBug(req *types.AgentBugCreateRequest) (*types.AgentActionResponse, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: request is required", ErrAgentValidation)
	}
	arguments, err := decodeAgentBugCreateArguments(req.Arguments)
	if err != nil {
		return nil, err
	}
	// 与读工具同口径：requirement_id 也接受 REQ-XXXX 与纯数字。
	// 必须在构造审计元数据之前——AgentAuditMeta.RequirementID 会写进 audit_logs 的
	// uuid 列，拿编号去写会在事务收尾时炸 SQLSTATE 22P02（实测 AUDIT_WRITE_FAILED）。
	if resolved, resolveErr := l.resolveAgentRequirementRef(arguments.RequirementID); resolveErr != nil {
		return nil, resolveErr
	} else {
		arguments.RequirementID = resolved
	}
	// P1a：管道注入的当前空间优先于模型入参。
	// 值本来就在会话上下文信封里（page_context.space.id），让模型抄 36 位 UUID
	// 只会引入抄错的机会（2026-08-30 实测抄错过一位，整轮 E2E 白跑）。
	// 放在解码之后、校验之前：取不到管道值就沿用模型入参，前端未生效时行为不变。
	if piped := ctxkey.GetCallerSpaceID(l.ctx); piped != "" {
		arguments.SpaceID = piped
	}
	actorID, err := l.validateAgentWrite(req, "codrive.bug.create")
	if err != nil {
		return nil, err
	}
	// 这里曾调用 applyAgentBugCreateBusinessDefault：业务线留空时补该空间的「无归属」占位业务线（T126）。
	// F11 之后这一步不但多余，而且有害：
	//   - 多余：业务线现在可以真的为空，Bug 靠自己的 space_id 定位空间，不需要占位业务线顶位；
	//   - 有害：占位业务线是一期 P0 跨空间泄漏的根源，已于 2026-08-29 连同占位项目一并清理。
	//     数据没了，这个函数只会抛出"当前空间还没有启用「无归属」默认项目，
	//     请管理员执行 manual__t32_requirement_placeholder_owner.sql"——
	//     一条指向需求侧占位脚本的错误，出现在建 Bug 路径上，指向完全错误的方向。
	//     真机 E2E 为此绕了三轮：查代码、查镜像、查 limen 同步都正常，
	//     最后从 trace 里读到服务端原始返回才定位到这里。
	// 直接去掉：业务线为空就让它为空，BugLogic.Create 会校验 space_id 可解析。
	// F13：分类字段留空时补 enum_configs 里标了 is_default 的兜底值。
	// 必须在枚举校验之前——校验只认 active 集合内的值，空值过不去。
	if err := l.applyAgentBugEnumDefaults(&arguments); err != nil {
		return nil, err
	}
	if err := l.validateAgentBugCreateEnumValues(arguments); err != nil {
		return nil, err
	}
	meta := AgentAuditMeta{ActionID: req.MCPContext.ActionID, Tool: "codrive.bug.create", Intent: "bug.create", ResourceType: "BUG", RequirementID: arguments.RequirementID, ActionType: "AGENT_BUG_CREATE", SourceApp: req.MCPContext.SourceApp, MCPClientID: req.MCPContext.MCPClientID, ConfirmationMode: req.MCPContext.ConfirmationMode, AuthorizationNote: req.MCPContext.AuthorizationNote, IdempotencyKey: req.MCPContext.IdempotencyKey, BatchToken: req.MCPContext.BatchToken, TurnID: req.MCPContext.TurnID}
	return l.withAgentActionTransaction(meta, func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
		requirementID := ""
		if arguments.RequirementID != "" {
			row, err := findRequirementForUpdate(tx.ctx, tx.svcCtx, arguments.RequirementID)
			if err != nil {
				return nil, err
			}
			if err := tx.lifecycle.ensureRequirementModifiableRow(arguments.RequirementID, row); err != nil {
				return nil, err
			}
			requirementID = row.Id
		}
		bugLogic := NewBugLogic(tx.ctx, tx.svcCtx)
		// T69.1（PD 拍板 2026-08-25）：单条创建未指定经办人时，服务端默认挂发起人本人，
		// 与单条建需求 PD 组默认创建人（T66c）、批量建 Bug 经办人恒创建人（T63）口径一致。
		// 放服务端而不是只靠 prompt 引导模型调 codrive.user.me——这是"嘴上答应、动手漏掉"类
		// 执行动作，必须有服务端兜底。
		if len(arguments.AssigneeUserIDs) == 0 {
			arguments.AssigneeUserIDs = []string{actorID}
		}
		if err := validateAgentAssignableUsers(tx.ctx, tx.svcCtx, arguments.AssigneeUserIDs); err != nil {
			return nil, err
		}
		bugLogic.afterCommit = tx.lifecycle.afterCommit
		// requireAssignee=false：自动化建单先建成未分配状态，人工审核时在页面补经办人（2026-08-14 拍板）。
		// T69.1 起该状态默认不再出现——除非 actorID 本身校验不通过（理论上不会），走到这里的经办人
		// 至少是发起人。
		// F28：批次内的逐条建单不各发一条飞书——整批只在最后一条上发一条汇总。
		// 判据是 agent-mcp 透传过来的批次票（subagent 逐条建单时本来就带着它当 confirm_token），
		// 不依赖任何提示词约定。批次外的单条建单 batchToken 为空，行为与改动前完全一致。
		batchToken := strings.TrimSpace(req.MCPContext.BatchToken)
		inBatch := batchToken != ""
		bug, err := bugLogic.Create(buildAgentBugCreateRequest(arguments, requirementID), false, inBatch)
		if err != nil {
			return nil, err
		}
		attached, err := tx.attachAgentBugScreenshots(bug.Id, actorID, arguments.AttachmentUploadIDs)
		if err != nil {
			return nil, err
		}
		meta.ResourceID = bug.Id
		if inBatch && req.MCPContext.BatchFinal {
			// 复用批量工具那条已验证的汇总通知，不另起一套（T17 D-3 同一口径）。
			// 前面几条从审计里回捞——它们各自的审计已在自己的事务里提交，这里查得到；
			// 当前这条还在本事务内，手工补进清单末尾。
			created := tx.collectAgentBugBatchCreatedByToken(batchToken)
			created = append(created, types.AgentBugBatchCreatedItem{ID: bug.Id, BugNo: bug.BugNo, Title: bug.Title})
			sendAgentBugBatchSummaryNotification(tx.svcCtx, bugLogic, actorID, created)
		}
		result := map[string]any{"id": bug.Id, "bug_no": bug.BugNo, "title": bug.Title, "status": bug.Status, "severity": bug.Severity, "requirement_id": bug.RequirementId, "created_by_user_id": actorID}
		changes := []types.AgentChangeRecord{{Field: "bug.status", Before: nil, After: bug.Status}}
		if len(attached) > 0 {
			result["attachments"] = attached
			changes = append(changes, types.AgentChangeRecord{Field: "bug.attachments", After: attached})
		}
		return &types.AgentActionResponse{OK: true, Status: "succeeded", ActionID: req.MCPContext.ActionID,
			Result: result, ResultRef: fmt.Sprintf("/api/agent/actions/%s/result", req.MCPContext.ActionID), ChangeRecords: changes}, nil
	})
}

// collectAgentBugBatchCreatedByToken F28：按批次票把这一批**已落库**的建单捞回来，
// 供整批收口时凑汇总通知的清单（当前这条还在事务里，由调用方补在末尾）。
func (l *AgentMCPLogic) collectAgentBugBatchCreatedByToken(batchToken string) []types.AgentBugBatchCreatedItem {
	rows := l.collectAgentBatchCreatedRowsByToken(batchToken, "bug.create")
	items := make([]types.AgentBugBatchCreatedItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, types.AgentBugBatchCreatedItem{ID: row.ID, BugNo: row.No, Title: row.Title})
	}
	return items
}

func (l *AgentMCPLogic) UpdateBug(id string, req *types.AgentBugUpdateRequest) (*types.AgentActionResponse, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: request is required", ErrAgentValidation)
	}
	arguments, err := decodeAgentBugUpdateArguments(req.Arguments)
	if err != nil {
		return nil, err
	}
	// 解析 + 路径比对一起走统一入口；顺序为什么要这样，见该函数的注释。
	// 这一行必须留在审计 meta 之前——ResourceID 那一列存的是稳定 ID，不是 BUG-101。
	resolvedBugID, _, resolveErr := l.resolveAgentBugWriteRef(id, arguments.BugID)
	if resolveErr != nil {
		return nil, resolveErr
	}
	arguments.BugID = resolvedBugID
	actorID, err := l.validateAgentWrite(req, "codrive.bug.update")
	if err != nil {
		return nil, err
	}
	// T43：resolution.reason 先走同义词映射兼容层（中文/口语/臆造英文 → item_key），
	// 映射不中才校验拒绝——describe 措辞已到极致仍拦不住便宜模型，强制层落在这里。
	if err := l.normalizeAgentBugResolutionReason(&arguments); err != nil {
		return nil, err
	}
	if err := validateAgentTagChanges(arguments.Patch.TagChanges); err != nil {
		return nil, err
	}
	if err := l.validateAgentBugUpdateEnumValues(arguments); err != nil {
		return nil, err
	}
	meta := AgentAuditMeta{ActionID: req.MCPContext.ActionID, Tool: "codrive.bug.update", Intent: "bug.update", ResourceType: "BUG", ResourceID: arguments.BugID, ActionType: "AGENT_BUG_UPDATE", SourceApp: req.MCPContext.SourceApp, MCPClientID: req.MCPContext.MCPClientID, ConfirmationMode: req.MCPContext.ConfirmationMode, AuthorizationNote: req.MCPContext.AuthorizationNote, IdempotencyKey: req.MCPContext.IdempotencyKey, TurnID: req.MCPContext.TurnID}
	return l.withAgentActionTransaction(meta, func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
		var rows []model.Bugs
		if err := tx.svcCtx.DefaultDB.WithContext(tx.ctx).Table("bugs").Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND deleted_at IS NULL", arguments.BugID).Find(&rows).Error; err != nil {
			return nil, err
		}
		if len(rows) != 1 {
			return nil, model.ErrNotFound
		}
		before := rows[0]
		if len(arguments.Patch.AttachmentUploadIDs) > 0 {
			if err := tx.lifecycle.EnsureBugReadable(arguments.BugID); err != nil {
				return nil, tx.hideAgentArtifactVisibilityError(err)
			}
		}
		statusRequested := arguments.Patch.Status != ""
		if statusRequested && !types.IsValidBugStatusTransition(before.Status, arguments.Patch.Status) {
			return nil, fmt.Errorf(
				"%w: invalid bug status transition from %s to %s; allowed next statuses: %s",
				ErrAgentBusinessRule,
				before.Status,
				arguments.Patch.Status,
				strings.Join(types.AllowedBugStatusTransitions(before.Status), ", "),
			)
		}
		workItemIDs, err := tx.svcCtx.BugWorkItemsModel.FindWorkItemIDs(tx.ctx, arguments.BugID)
		if err != nil {
			return nil, err
		}
		beforeWorkItemStatuses := make(map[string]string, len(workItemIDs))
		currentAssignees := make([]string, 0, len(workItemIDs))
		for _, workItemID := range workItemIDs {
			item, findErr := tx.svcCtx.WorkItemsModel.FindOne(tx.ctx, workItemID)
			if findErr != nil {
				return nil, findErr
			}
			beforeWorkItemStatuses[workItemID] = item.Status
			if item.AssigneeUserId.Valid && strings.TrimSpace(item.AssigneeUserId.String) != "" {
				currentAssignees = append(currentAssignees, strings.TrimSpace(item.AssigneeUserId.String))
			}
		}
		bugLogic := NewBugLogic(tx.ctx, tx.svcCtx)
		bugLogic.afterCommit = tx.lifecycle.afterCommit
		bugLogic.strictRelatedWrites = true
		var bug *types.BugData
		changeRecords := make([]types.AgentChangeRecord, 0, 18)
		updateRequest := buildAgentBugUpdateRequest(arguments.Patch)
		var targetAssignees []string
		if arguments.Patch.AssigneeChange != nil {
			targetAssignees, err = applyAgentBugAssigneeChange(currentAssignees, arguments.Patch.AssigneeChange)
			if err != nil {
				return nil, err
			}
			newAssignees := agentBugAddedAssignees(currentAssignees, targetAssignees)
			if validateErr := validateAgentAssignableUsers(tx.ctx, tx.svcCtx, newAssignees); validateErr != nil {
				return nil, validateErr
			}
			updateRequest.AssigneeUserIds = targetAssignees
		}
		var currentWatchers []string
		var targetWatchers []string
		if arguments.Patch.WatcherChange != nil {
			currentWatchers, err = decodeAgentBugWatcherIDs(before.Watchers.String)
			if err != nil {
				return nil, err
			}
			targetWatchers, err = applyAgentBugWatcherChange(currentWatchers, arguments.Patch.WatcherChange)
			if err != nil {
				return nil, err
			}
			newWatchers := agentBugAddedAssignees(currentWatchers, targetWatchers)
			if validateErr := validateAgentAssignableUsers(tx.ctx, tx.svcCtx, newWatchers); validateErr != nil {
				return nil, validateErr
			}
			updateRequest.Watchers = &targetWatchers
		}
		var beforeCollaborationBusinessIDs []string
		if arguments.Patch.CollaborationBusinessIDs != nil {
			beforeCollaborationBusinessIDs, err = tx.svcCtx.BugBusinessModel.FindBusinessIDs(tx.ctx, arguments.BugID)
			if err != nil {
				return nil, err
			}
		}
		if hasAgentBugOrdinaryUpdateRequest(updateRequest) {
			bug, err = bugLogic.Update(arguments.BugID, updateRequest)
			if err != nil {
				return nil, err
			}
			changeRecords = appendAgentBugUpdateChangeRecords(
				changeRecords,
				before,
				arguments.Patch,
				beforeCollaborationBusinessIDs,
				currentAssignees,
				targetAssignees,
				currentWatchers,
				targetWatchers,
			)
		}
		if statusRequested {
			bug, err = bugLogic.UpdateStatus(arguments.BugID, buildAgentBugUpdateStatusReq(arguments.Patch))
			if err != nil {
				return nil, err
			}
			changeRecords = append(changeRecords, types.AgentChangeRecord{Field: "bug.status", Before: before.Status, After: bug.Status})
		}
		if bug == nil && (arguments.Patch.TagChanges != nil || len(arguments.Patch.AttachmentUploadIDs) > 0) {
			// 只改标签：Bug 主记录本身没动，上面两条更新路径都不会跑，bug 自然是 nil。
			// 但这**是**一次有效更新——标签在独立的 bug_tags 表里。回读一次拿到
			// 返回体要的那几个字段（id/bug_no/title/status/severity/...），
			// 而不是把它当成空更新拒掉。
			// 2026-09-22 test e2e：前三层都放行了，卡在这第四层，"只打标签"整个做不成。
			bug, err = bugLogic.Get(arguments.BugID)
			if err != nil {
				return nil, err
			}
		}
		if bug == nil {
			return nil, fmt.Errorf("%w: patch did not produce an update", ErrAgentValidation)
		}
		if arguments.Patch.Resolution != nil {
			var previousResolution *types.BugResolution
			if before.Resolution.Valid && strings.TrimSpace(before.Resolution.String) != "" {
				var decoded types.BugResolution
				if json.Unmarshal([]byte(before.Resolution.String), &decoded) == nil {
					previousResolution = &decoded
				}
			}
			changeRecords = append(changeRecords, types.AgentChangeRecord{Field: "bug.resolution", Before: previousResolution, After: arguments.Patch.Resolution})
		}
		workItemIDs, err = tx.svcCtx.BugWorkItemsModel.FindWorkItemIDs(tx.ctx, arguments.BugID)
		if err != nil {
			return nil, err
		}
		workItems := make([]map[string]any, 0, len(workItemIDs))
		for _, workItemID := range workItemIDs {
			item, findErr := tx.svcCtx.WorkItemsModel.FindOne(tx.ctx, workItemID)
			if findErr != nil {
				return nil, findErr
			}
			workItems = append(workItems, map[string]any{"id": item.Id, "status": item.Status})
			if beforeWorkItemStatuses[workItemID] != item.Status {
				changeRecords = append(changeRecords, types.AgentChangeRecord{Field: "work_items." + workItemID + ".status", Before: beforeWorkItemStatuses[workItemID], After: item.Status})
			}
		}
		result := map[string]any{"id": bug.Id, "bug_no": bug.BugNo, "title": bug.Title, "status": bug.Status, "severity": bug.Severity, "requirement_id": bug.RequirementId, "updated_by_user_id": actorID, "resolution": bug.Resolution, "work_items": workItems}
		attached, err := tx.attachAgentBugScreenshots(bug.Id, actorID, arguments.Patch.AttachmentUploadIDs)
		if err != nil {
			return nil, err
		}
		if len(attached) > 0 {
			result["attachments"] = attached
			changeRecords = append(changeRecords, types.AgentChangeRecord{Field: "bug.attachments", After: attached})
		}
		// 标签走独立的 bug_tags 表，人工接口本身也是单独一次 PUT（tagApi.ts 的 replaceBugTags），
		// 这里保持同样的边界：先改 Bug 主记录，再改标签；标签失败照常报错，
		// 调用方能从 change_records 看出哪一半生效了。与需求侧同一口径。
		if arguments.Patch.TagChanges != nil {
			tags, tagsBefore, err := tx.applyAgentBugTagChanges(arguments.BugID, *arguments.Patch.TagChanges)
			if err != nil {
				return nil, err
			}
			// 用 agent 侧形状（name/code/kind），不要把 types.Tag 直接吐出去：
			// 那个结构带 spaceId 驼峰键（MCP 契约全是蛇形）且这里恒为空串。
			result["tags"] = agentTagsOf(tags)
			changeRecords = append(changeRecords, types.AgentChangeRecord{Field: "tags", Before: tagsBefore, After: tagNamesOf(tags)})
		}
		return &types.AgentActionResponse{OK: true, Status: "succeeded", ActionID: req.MCPContext.ActionID,
			Result:        result,
			ResultRef:     fmt.Sprintf("/api/agent/actions/%s/result", req.MCPContext.ActionID),
			ChangeRecords: changeRecords}, nil
	})
}

// buildAgentBugUpdateStatusReq 组装状态流转请求。T105（页面"缺陷根因"不显示）：
// 页面所有展示位置（详情页/列表/动态时间线）读的是顶层 bugs.note 列，不是 resolution.note——
// 人工路径本来就是把这段自由文本当顶层 note 单独传的（resolution 只装 reason/时长）。
// Agent 路径的 resolution.note 是工具 schema 里唯一能装自由文本描述的地方，这里必须同步
// 搬到顶层 Note，否则用户说的话进了 resolution JSON blob 却没人读。
func buildAgentBugUpdateStatusReq(patch types.AgentBugUpdatePatch) *types.UpdateBugStatusReq {
	req := &types.UpdateBugStatusReq{Status: patch.Status, Resolution: patch.Resolution}
	if patch.Resolution != nil {
		req.Note = patch.Resolution.Note
	}
	return req
}

func buildAgentBugUpdateRequest(patch types.AgentBugUpdatePatch) *types.UpdateBugReq {
	return &types.UpdateBugReq{
		Title:                    patch.Title,
		Description:              patch.Description,
		Severity:                 patch.Severity,
		BugType:                  patch.BugType,
		ClientType:               append([]string(nil), patch.ClientTypes...),
		DiscoveryMethod:          patch.DiscoveryMethod,
		DiscoveryPhase:           patch.DiscoveryPhase,
		Reproducible:             patch.Reproducible,
		AutoSource:               patch.AutoSource,
		ExpectedResult:           patch.ExpectedResult,
		ActualResult:             patch.ActualResult,
		RequirementId:            patch.RequirementID,
		PrimaryBusinessId:        patch.PrimaryBusinessID,
		CollaborationBusinessIds: patch.CollaborationBusinessIDs,
	}
}

func hasAgentBugOrdinaryUpdateRequest(req *types.UpdateBugReq) bool {
	return req != nil && (req.Title != "" || req.Description != "" || req.Severity != "" ||
		req.BugType != "" || len(req.ClientType) > 0 || req.DiscoveryMethod != "" ||
		req.DiscoveryPhase != "" || req.Reproducible != "" || req.AutoSource != "" ||
		req.ExpectedResult != "" || req.ActualResult != "" || req.RequirementId != nil ||
		req.PrimaryBusinessId != "" || req.CollaborationBusinessIds != nil ||
		len(req.AssigneeUserIds) > 0 || req.Watchers != nil)
}

func decodeAgentBugWatcherIDs(raw string) ([]string, error) {
	if strings.TrimSpace(raw) == "" {
		return []string{}, nil
	}
	var ids []string
	if err := json.Unmarshal([]byte(raw), &ids); err != nil {
		return nil, fmt.Errorf("%w: stored Bug watchers are invalid", ErrAgentValidation)
	}
	return normalizeAgentBugUserIDs(ids, "watcher_change")
}

func appendAgentBugUpdateChangeRecords(
	records []types.AgentChangeRecord,
	before model.Bugs,
	patch types.AgentBugUpdatePatch,
	beforeCollaborationBusinessIDs []string,
	beforeAssignees []string,
	afterAssignees []string,
	beforeWatchers []string,
	afterWatchers []string,
) []types.AgentChangeRecord {
	appendRecord := func(field string, previous, next any) {
		records = append(records, types.AgentChangeRecord{Field: field, Before: previous, After: next})
	}
	if patch.Title != "" {
		appendRecord("bug.title", before.Title, patch.Title)
	}
	if patch.Description != "" {
		appendRecord("bug.description", before.Description, patch.Description)
	}
	if patch.Severity != "" {
		appendRecord("bug.severity", before.Severity, patch.Severity)
	}
	if patch.BugType != "" {
		appendRecord("bug.bug_type", before.BugType, patch.BugType)
	}
	if len(patch.ClientTypes) > 0 {
		appendRecord("bug.client_types", splitAgentBugClientTypes(before.ClientType), patch.ClientTypes)
	}
	if patch.DiscoveryMethod != "" {
		appendRecord("bug.discovery_method", before.DiscoveryMethod, patch.DiscoveryMethod)
	}
	if patch.DiscoveryPhase != "" {
		appendRecord("bug.discovery_phase", before.DiscoveryPhase, patch.DiscoveryPhase)
	}
	if patch.Reproducible != "" {
		appendRecord("bug.reproducible", before.Reproducible, patch.Reproducible)
	}
	if patch.AutoSource != "" {
		appendRecord("bug.auto_source", before.AutoSource, patch.AutoSource)
	}
	if patch.ExpectedResult != "" {
		appendRecord("bug.expected_result", before.ExpectedResult, patch.ExpectedResult)
	}
	if patch.ActualResult != "" {
		appendRecord("bug.actual_result", before.ActualResult, patch.ActualResult)
	}
	if patch.RequirementID != nil {
		var previous any
		if before.RequirementId.Valid {
			previous = before.RequirementId.String
		}
		appendRecord("bug.requirement_id", previous, *patch.RequirementID)
	}
	if patch.PrimaryBusinessID != "" {
		appendRecord("bug.primary_business_id", before.PrimaryBusinessId, patch.PrimaryBusinessID)
	}
	if patch.CollaborationBusinessIDs != nil {
		appendRecord("bug.collaboration_business_ids", beforeCollaborationBusinessIDs, *patch.CollaborationBusinessIDs)
	}
	if patch.AssigneeChange != nil {
		appendRecord("bug.assignee_user_ids", beforeAssignees, afterAssignees)
	}
	if patch.WatcherChange != nil {
		appendRecord("bug.watcher_user_ids", beforeWatchers, afterWatchers)
	}
	return records
}

func splitAgentBugClientTypes(raw string) []string {
	values := strings.Split(raw, ",")
	result := make([]string, 0, len(values))
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}

func agentBugAddedAssignees(current, target []string) []string {
	existing := make(map[string]struct{}, len(current))
	for _, id := range current {
		existing[strings.TrimSpace(id)] = struct{}{}
	}
	added := make([]string, 0, len(target))
	for _, id := range target {
		if _, ok := existing[id]; !ok {
			added = append(added, id)
		}
	}
	return added
}

func (l *AgentMCPLogic) validateAgentWrite(req *types.AgentWriteRequest, tool string) (string, error) {
	if err := validateAgentWriteRequest(req, tool); err != nil {
		return "", err
	}
	actorID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return "", err
	}
	return actorID, nil
}

func (l *AgentMCPLogic) agentBugSearchFilter(req *types.AgentBugSearchRequest, requirementID, projectID string, statuses, severities []string, resolved agentBugSearchResolvedFilters) model.BugsFilter {
	filter := model.BugsFilter{
		RequirementId: requirementID,
		ProjectId:     projectID,
		Status:        strings.Join(statuses, ","),
		Severity:      strings.Join(severities, ","),
		AssigneeId:    strings.TrimSpace(req.AssigneeID),
		Keyword:       strings.TrimSpace(req.Keyword),
		CreatedById:   resolved.createdBy,
		CreatedAtFrom: resolved.createdAtFrom,
		CreatedAtTo:   resolved.createdAtTo,
		SortBy:        resolved.sortBy,
		SortOrder:     resolved.sortOrder,
	}
	if req.OpenOnly {
		filter.NotInStatus = types.BugStatusClosed
	}
	if resolved.spaceID != "" {
		// 复用 Bug 列表的 space_id 优先、NULL 回退业务线语义（F9/F11）。
		filter.SpaceID = resolved.spaceID
		filter.SpaceBusinessIDs = resolved.spaceBusinessIDs
		filter.SpaceFilterEnabled = true
	}
	if scope, hasScope := ctxkey.GetListScope(l.ctx); hasScope && !ctxkey.AgentBugReadAll(l.ctx) {
		filter.BusinessIDs = scope.BusinessIDs
		filter.CurrentUserID, _ = l.ctx.Value(ctxkey.UserIDKey).(string)
		filter.UnassignedSpaceVisible = spaceInAuthorizedScope(scope, resolved.spaceID)
	}
	return filter
}
