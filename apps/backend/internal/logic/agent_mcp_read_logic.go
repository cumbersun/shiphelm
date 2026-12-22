package logic

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	agentRequirementContextSectionMembers             = "members"
	agentRequirementContextSectionNodes               = "nodes"
	agentRequirementContextSectionWorkItems           = "work_items"
	agentRequirementContextSectionBlockers            = "blockers"
	agentRequirementContextSectionRecentChanges       = "recent_changes"
	agentRequirementContextRecentChangesLimit         = 20
	agentRequirementContextMaxWorkItems               = 10_000
	agentEntityResolveDefaultLimit                    = 20
	agentEntityResolveMaxLimit                        = 20
	agentEntityResolveMinLimit                        = 2
	agentUserSearchDefaultPageSize                    = 20
	agentUserSearchMaxPageSize                        = 50
	agentWorkItemSearchDefaultPageSize                = 20
	agentWorkItemSearchMaxPageSize                    = 50
	agentAuditSearchDefaultPageSize                   = 20
	agentAuditSearchMaxPageSize                       = 50
	agentAuditSearchMaxRangeSeconds             int64 = 30 * 24 * 60 * 60
)

var ErrAgentResponseTooLarge = errors.New("agent response exceeds the safe result limit")

var agentWorkItemStatuses = map[string]struct{}{
	"pending": {}, "in_progress": {}, "completed": {}, "skipped": {},
}

var agentWorkItemPriorities = map[string]struct{}{
	"P0": {}, "P1": {}, "P2": {}, "P3": {},
}

var agentWorkItemSorts = map[string]struct{}{
	"created_at_asc": {}, "created_at_desc": {},
	"updated_at_asc": {}, "updated_at_desc": {},
	"planned_start_at_asc": {}, "planned_start_at_desc": {},
	"planned_end_at_asc": {}, "planned_end_at_desc": {},
	"status_asc": {}, "status_desc": {},
	"priority_asc": {}, "priority_desc": {},
	"title_asc": {}, "title_desc": {},
}

var agentEntityTypes = map[string]struct{}{
	"space":       {},
	"project":     {},
	"requirement": {},
	"business":    {},
	"bug":         {},
	"template":    {},
	"node":        {},
	"user":        {},
	"work_item":   {},
}

type agentMatchTier int

const (
	agentMatchNone agentMatchTier = iota
	agentMatchSubstring
	agentMatchExactName
	agentMatchExactNumber
	agentMatchExactID
)

type agentResolutionCandidate struct {
	value types.AgentEntityCandidate
	tier  agentMatchTier
}

type agentScopedUserCandidate struct {
	item    types.AgentUserSearchItem
	userKey string
}

var agentRequirementContextSectionNames = []string{
	agentRequirementContextSectionMembers,
	agentRequirementContextSectionNodes,
	agentRequirementContextSectionWorkItems,
	agentRequirementContextSectionBlockers,
	agentRequirementContextSectionRecentChanges,
}

// ResolveEntities resolves only after scope and object-level visibility have been applied.
func (l *AgentMCPLogic) ResolveEntities(req *types.AgentEntityResolveRequest) (*types.AgentEntityResolveResponse, error) {
	// P1a：模型没传 space_id 时用管道注入的当前空间收窄，避免跨全平台解析出一堆同名对象。
	// 放在统一入口而不是 resolveAgentSpaces 里——那里对 req 的就地修改会顺带影响
	// 同一次请求内的项目/业务线/人员解析器，语义取决于哪个先跑，不可靠。
	if req != nil && strings.TrimSpace(req.SpaceID) == "" {
		if piped := pipedSpaceIDForRead(l.ctx); piped != "" {
			req.SpaceID = piped
		}
	}
	query, entityTypes, limit, err := normalizeAgentEntityResolveRequest(req)
	if err != nil {
		return nil, err
	}
	requirements := []*model.Requirements{}
	requirementsByID := make(map[string]*model.Requirements, len(requirements))
	requirementIDs := make([]string, 0, len(requirements))
	if l.entityResolveNeedsRequirementPreload(req, entityTypes) {
		requirements, err = l.visibleAgentRequirements(req, entityTypes)
		if err != nil {
			return nil, err
		}
		for _, row := range requirements {
			if row == nil {
				continue
			}
			requirementsByID[row.Id] = row
			requirementIDs = append(requirementIDs, row.Id)
		}
	}

	candidates := make([]agentResolutionCandidate, 0)
	for _, resolver := range []struct {
		enabled bool
		resolve func() ([]agentResolutionCandidate, error)
	}{
		{entityTypes["space"], func() ([]agentResolutionCandidate, error) { return l.resolveAgentSpaces(query, req) }},
		{entityTypes["project"], func() ([]agentResolutionCandidate, error) { return l.resolveAgentProjects(query, req) }},
		{entityTypes["business"], func() ([]agentResolutionCandidate, error) { return l.resolveAgentBusinesses(query, req) }},
		{entityTypes["template"], func() ([]agentResolutionCandidate, error) { return l.resolveAgentTemplates(query) }},
		{entityTypes["bug"] && (strings.TrimSpace(req.RequirementID) == "" || requirementsByID[strings.TrimSpace(req.RequirementID)] != nil), func() ([]agentResolutionCandidate, error) {
			return l.resolveAgentBugs(query, req, limit)
		}},
	} {
		if !resolver.enabled {
			continue
		}
		resolved, err := resolver.resolve()
		if err != nil {
			return nil, err
		}
		candidates = append(candidates, resolved...)
	}
	if entityTypes["requirement"] {
		for _, row := range requirements {
			if row == nil {
				continue
			}
			tier := agentRequirementMatchTier(query, row)
			if tier == agentMatchNone {
				continue
			}
			candidate := types.AgentEntityCandidate{
				EntityType: "requirement", ID: row.Id, DisplayName: row.Title,
				SecondaryText: firstNonEmpty(strings.TrimSpace(row.RequirementNo), strings.TrimSpace(row.Status)),
			}
			if row.ProjectId.Valid && strings.TrimSpace(row.ProjectId.String) != "" {
				candidate.Parent = &types.AgentObjectRef{ID: strings.TrimSpace(row.ProjectId.String)}
			}
			candidates = append(candidates, agentResolutionCandidate{value: candidate, tier: tier})
		}
	}
	if entityTypes["node"] {
		resolved, used, err := l.directResolveAgentNodes(query, req, limit)
		if err != nil {
			return nil, err
		}
		if used {
			candidates = append(candidates, resolved...)
		} else if len(requirementIDs) > 0 {
			if l == nil || l.svcCtx == nil || l.svcCtx.RequirementNodesModel == nil {
				return nil, fmt.Errorf("requirement nodes model is not configured")
			}
			rows, err := l.svcCtx.RequirementNodesModel.FindByRequirements(l.ctx, requirementIDs)
			if err != nil {
				return nil, err
			}
			for _, row := range rows {
				if row == nil || requirementsByID[row.RequirementId] == nil {
					continue
				}
				tier := agentEntityMatchTier(query, row.Id, []string{row.NodeCode, row.Title}, nil)
				if tier == agentMatchNone {
					continue
				}
				parent := requirementsByID[row.RequirementId]
				candidate := types.AgentEntityCandidate{
					EntityType: "node", ID: row.Id, DisplayName: row.Title,
					SecondaryText: strings.TrimSpace(row.NodeCode),
					Parent:        &types.AgentObjectRef{ID: parent.Id, Name: parent.Title},
				}
				candidates = append(candidates, agentResolutionCandidate{value: candidate, tier: tier})
			}
		}
	}
	if entityTypes["work_item"] {
		resolved, used, err := l.directResolveAgentWorkItems(query, req, limit)
		if err != nil {
			return nil, err
		}
		if used {
			candidates = append(candidates, resolved...)
		} else if len(requirementIDs) > 0 {
			if l == nil || l.svcCtx == nil || l.svcCtx.WorkItemsModel == nil {
				return nil, fmt.Errorf("work items model is not configured")
			}
			rows, err := l.svcCtx.WorkItemsModel.FindList(l.ctx, model.WorkItemsFilter{
				RequirementIDs: requirementIDs,
				ResolveQuery:   query,
			}, 0, limit)
			if err != nil {
				return nil, err
			}
			// T101：任务跳转需要 node_code 锚点，work_items 表只存 requirement_node_id
			// （内部 UUID），批量查一次 requirement_nodes 换成 node_code。
			nodeIDs := make([]string, 0, len(rows))
			seenNodeIDs := map[string]struct{}{}
			for _, row := range rows {
				if row == nil {
					continue
				}
				nodeID := strings.TrimSpace(row.RequirementNodeId)
				if nodeID == "" {
					continue
				}
				if _, ok := seenNodeIDs[nodeID]; ok {
					continue
				}
				seenNodeIDs[nodeID] = struct{}{}
				nodeIDs = append(nodeIDs, nodeID)
			}
			nodeCodesByID := map[string]string{}
			if len(nodeIDs) > 0 && l.svcCtx.RequirementNodesModel != nil {
				nodes, err := l.svcCtx.RequirementNodesModel.FindByIDs(l.ctx, nodeIDs)
				if err != nil {
					return nil, err
				}
				for _, node := range nodes {
					if node != nil {
						nodeCodesByID[node.Id] = strings.TrimSpace(node.NodeCode)
					}
				}
			}
			// 可读编号走独立查询批量取：work_item_no **不在** go-zero 生成的
			// workItemsFieldNames 里，往那个列表加列会让所有按列位置硬编码的
			// 插入语句静默错位（见 reference_gozero_row_scan_positional）。
			workItemIDsForNo := make([]string, 0, len(rows))
			for _, row := range rows {
				if row != nil {
					workItemIDsForNo = append(workItemIDsForNo, row.Id)
				}
			}
			workItemNosByID := l.agentWorkItemNos(workItemIDsForNo)
			for _, row := range rows {
				if row == nil {
					continue
				}
				parent := requirementsByID[row.RequirementId]
				if parent == nil {
					continue
				}
				tier := agentWorkItemMatchTier(query, row.Id, workItemNosByID[row.Id], row.Title, row.Status)
				if tier == agentMatchNone {
					continue
				}
				candidate := types.AgentEntityCandidate{
					EntityType: "work_item", ID: row.Id, DisplayName: row.Title,
					SecondaryText: strings.TrimSpace(row.Status),
					Parent:        &types.AgentObjectRef{ID: parent.Id, Name: parent.Title},
					NodeCode:      nodeCodesByID[strings.TrimSpace(row.RequirementNodeId)],
				}
				candidates = append(candidates, agentResolutionCandidate{value: candidate, tier: tier})
			}
		}
	}
	if entityTypes["user"] {
		var scopedRequirement *model.Requirements
		if requirementID := strings.TrimSpace(req.RequirementID); requirementID != "" {
			scopedRequirement = requirementsByID[requirementID]
			if scopedRequirement == nil {
				return finalizeAgentEntityResolution(candidates, limit), nil
			}
		}
		userCandidates, err := l.resolveAgentUsers(query, req, scopedRequirement)
		if err != nil {
			return nil, err
		}
		candidates = append(candidates, userCandidates...)
	}
	return finalizeAgentEntityResolution(candidates, limit), nil
}

func (l *AgentMCPLogic) entityResolveNeedsRequirementPreload(req *types.AgentEntityResolveRequest, entityTypes map[string]bool) bool {
	if req == nil {
		return true
	}
	if strings.TrimSpace(req.RequirementID) != "" || entityTypes["requirement"] {
		return true
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return entityTypes["node"] || entityTypes["work_item"]
	}
	return false
}

func (l *AgentMCPLogic) directResolveAgentNodes(query string, req *types.AgentEntityResolveRequest, limit int) ([]agentResolutionCandidate, bool, error) {
	if req == nil || strings.TrimSpace(req.RequirementID) != "" || l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, false, nil
	}
	type directNodeRow struct {
		ID               string `gorm:"column:id"`
		RequirementID    string `gorm:"column:requirement_id"`
		RequirementTitle string `gorm:"column:requirement_title"`
		NodeCode         string `gorm:"column:node_code"`
		Title            string `gorm:"column:title"`
	}
	resolveQuery := strings.TrimSpace(req.Query)
	pattern := "%" + modelEscapeILIKE(resolveQuery) + "%"
	buildQuery := func(db *gorm.DB) (*gorm.DB, error) {
		result := db.WithContext(l.ctx).
			Table("requirement_nodes AS rn").
			Joins("JOIN requirements r ON r.id = rn.requirement_id AND r.deleted_at IS NULL").
			Where("rn.deleted_at IS NULL")
		if projectID := strings.TrimSpace(req.ProjectID); projectID != "" {
			result = result.Where("r.project_id = ?", projectID)
		}
		if spaceID := strings.TrimSpace(req.SpaceID); spaceID != "" {
			result = result.Where("EXISTS (SELECT 1 FROM projects p WHERE p.id = r.project_id AND p.space_id = ? AND p.deleted_at IS NULL)", spaceID)
		}
		readableWhere, readableArgs, err := l.directReadableRequirementCondition("r")
		if err != nil {
			return nil, err
		}
		result = result.Where(readableWhere, readableArgs...).Where(`(
			rn.id::text ILIKE ? ESCAPE '~'
			OR rn.node_code ILIKE ? ESCAPE '~'
			OR rn.title ILIKE ? ESCAPE '~'
		)`, pattern, pattern, pattern)
		return result, nil
	}
	rowsQuery, err := buildQuery(l.svcCtx.DefaultDB)
	if err != nil {
		return nil, false, err
	}
	selectColumns := `rn.id, rn.requirement_id, r.title AS requirement_title, rn.node_code, rn.title,
		case when lower(trim(rn.id::text)) = lower(trim(?)) then 3
			when lower(trim(rn.node_code)) = lower(trim(?)) then 2
			when lower(trim(rn.title)) = lower(trim(?)) then 2
			else 1
		end AS match_rank`
	ordered := rowsQuery.
		Select(selectColumns, resolveQuery, resolveQuery, resolveQuery).
		Order("match_rank desc").
		Order("lower(rn.title) asc").
		Order("rn.id asc").
		Limit(limit)
	var rows []directNodeRow
	if err := ordered.Scan(&rows).Error; err != nil {
		return nil, false, err
	}
	candidates := make([]agentResolutionCandidate, 0, len(rows))
	for _, row := range rows {
		tier := agentEntityMatchTier(query, row.ID, []string{row.NodeCode, row.Title}, nil)
		if tier == agentMatchNone {
			continue
		}
		candidate := types.AgentEntityCandidate{
			EntityType:    "node",
			ID:            row.ID,
			DisplayName:   row.Title,
			SecondaryText: strings.TrimSpace(row.NodeCode),
			Parent:        &types.AgentObjectRef{ID: row.RequirementID, Name: row.RequirementTitle},
		}
		candidates = append(candidates, agentResolutionCandidate{value: candidate, tier: tier})
	}
	return candidates, true, nil
}

func (l *AgentMCPLogic) directResolveAgentWorkItems(query string, req *types.AgentEntityResolveRequest, limit int) ([]agentResolutionCandidate, bool, error) {
	if req == nil || strings.TrimSpace(req.RequirementID) != "" || l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, false, nil
	}
	type directWorkItemRow struct {
		ID               string `gorm:"column:id"`
		RequirementID    string `gorm:"column:requirement_id"`
		RequirementTitle string `gorm:"column:requirement_title"`
		Title            string `gorm:"column:title"`
		Status           string `gorm:"column:status"`
		// NodeCode T101：任务跳转需要的锚点，来自 requirement_nodes.node_code（不是
		// wi.requirement_node_id 这个内部 UUID）。LEFT JOIN——理论上任务都挂在某个节点下，
		// 但节点被删/数据异常时不应该让整条候选查询失败，缺失时 NodeCode 留空。
		NodeCode sql.NullString `gorm:"column:node_code"`
		// WorkItemNo 可读编号（WI-xxxx）。这里是手写的 Select，**不是** go-zero 生成的
		// model 插入语句，所以取这一列不会引发按列位置硬编码的错位问题
		// （那条坑针对的是 workItemsFieldNames，见 reference_gozero_row_scan_positional）。
		WorkItemNo sql.NullString `gorm:"column:work_item_no"`
	}
	resolveQuery := strings.TrimSpace(req.Query)
	pattern := "%" + modelEscapeILIKE(resolveQuery) + "%"
	buildQuery := func(db *gorm.DB) (*gorm.DB, error) {
		result := db.WithContext(l.ctx).
			Table("work_items AS wi").
			Joins("JOIN requirements r ON r.id::text = wi.requirement_id AND r.deleted_at IS NULL").
			Joins("LEFT JOIN requirement_nodes rn ON rn.id::text = wi.requirement_node_id AND rn.deleted_at IS NULL").
			Where("wi.deleted_at IS NULL")
		if projectID := strings.TrimSpace(req.ProjectID); projectID != "" {
			result = result.Where("r.project_id = ?", projectID)
		}
		if spaceID := strings.TrimSpace(req.SpaceID); spaceID != "" {
			result = result.Where("EXISTS (SELECT 1 FROM projects p WHERE p.id = r.project_id AND p.space_id = ? AND p.deleted_at IS NULL)", spaceID)
		}
		readableWhere, readableArgs, err := l.directReadableRequirementCondition("r")
		if err != nil {
			return nil, err
		}
		// work_item_no 是预筛闸门的一部分：少了它，用 WI-38838 来解析时这一行
		// 根本不会被捞回来，后面 Go 侧判多准都没用（REQ-3774 收尾遗留缺陷）。
		result = result.Where(readableWhere, readableArgs...).Where(`(
			wi.id::text ILIKE ? ESCAPE '~'
			OR wi.title ILIKE ? ESCAPE '~'
			OR wi.status ILIKE ? ESCAPE '~'
			OR coalesce(wi.work_item_no, '') ILIKE ? ESCAPE '~'
		)`, pattern, pattern, pattern, pattern)
		return result, nil
	}
	rowsQuery, err := buildQuery(l.svcCtx.DefaultDB)
	if err != nil {
		return nil, false, err
	}
	selectColumns := `wi.id, wi.requirement_id, r.title AS requirement_title, wi.title, wi.status, rn.node_code, wi.work_item_no,
		case when lower(trim(wi.id::text)) = lower(trim(?)) then 4
			when lower(trim(coalesce(wi.work_item_no, ''))) = lower(trim(?)) then 3
			when lower(trim(wi.title)) = lower(trim(?)) then 2
			else 1
		end AS match_rank`
	ordered := rowsQuery.
		Select(selectColumns, resolveQuery, resolveQuery, resolveQuery).
		Order("match_rank desc").
		Order("lower(wi.title) asc").
		Order("wi.id asc").
		Limit(limit)
	var rows []directWorkItemRow
	if err := ordered.Scan(&rows).Error; err != nil {
		return nil, false, err
	}
	candidates := make([]agentResolutionCandidate, 0, len(rows))
	for _, row := range rows {
		tier := agentWorkItemMatchTier(query, row.ID, row.WorkItemNo.String, row.Title, row.Status)
		if tier == agentMatchNone {
			continue
		}
		candidate := types.AgentEntityCandidate{
			EntityType:    "work_item",
			ID:            row.ID,
			DisplayName:   row.Title,
			SecondaryText: strings.TrimSpace(row.Status),
			Parent:        &types.AgentObjectRef{ID: row.RequirementID, Name: row.RequirementTitle},
			NodeCode:      strings.TrimSpace(row.NodeCode.String),
		}
		candidates = append(candidates, agentResolutionCandidate{value: candidate, tier: tier})
	}
	return candidates, true, nil
}

func normalizeAgentEntityResolveRequest(req *types.AgentEntityResolveRequest) (string, map[string]bool, int, error) {
	if req == nil || strings.TrimSpace(req.Query) == "" {
		return "", nil, 0, fmt.Errorf("%w: query is required", ErrAgentValidation)
	}
	if len(req.EntityTypes) == 0 {
		return "", nil, 0, fmt.Errorf("%w: entity_types is required", ErrAgentValidation)
	}
	selected := make(map[string]bool, len(req.EntityTypes))
	for _, raw := range req.EntityTypes {
		entityType := strings.TrimSpace(raw)
		if _, ok := agentEntityTypes[entityType]; !ok {
			return "", nil, 0, fmt.Errorf("%w: unsupported entity_type %q", ErrAgentValidation, entityType)
		}
		selected[entityType] = true
	}
	limit := req.Limit
	if limit == 0 {
		limit = agentEntityResolveDefaultLimit
	}
	if limit < agentEntityResolveMinLimit || limit > agentEntityResolveMaxLimit {
		return "", nil, 0, fmt.Errorf("%w: limit must be between %d and %d", ErrAgentValidation, agentEntityResolveMinLimit, agentEntityResolveMaxLimit)
	}
	return strings.ToLower(strings.TrimSpace(req.Query)), selected, limit, nil
}

func (l *AgentMCPLogic) visibleAgentRequirements(req *types.AgentEntityResolveRequest, entityTypes map[string]bool) ([]*model.Requirements, error) {
	needsRequirements := entityTypes["requirement"] || entityTypes["node"] || entityTypes["work_item"] || strings.TrimSpace(req.RequirementID) != ""
	if !needsRequirements {
		return []*model.Requirements{}, nil
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.RequirementsModel == nil {
		return nil, fmt.Errorf("requirements model is not configured")
	}
	if rows, used, err := l.directVisibleAgentRequirements(req, entityTypes); err != nil {
		return nil, err
	} else if used {
		return rows, nil
	}
	requirementID := strings.TrimSpace(req.RequirementID)
	filter := model.RequirementsFilter{
		RequirementID: requirementID,
		ProjectID:     strings.TrimSpace(req.ProjectID),
		SpaceID:       strings.TrimSpace(req.SpaceID),
	}
	resolveRequirementOnly := requirementID == "" &&
		len(entityTypes) == 1 &&
		entityTypes["requirement"] &&
		strings.TrimSpace(req.Query) != ""
	if resolveRequirementOnly {
		filter.ResolveQuery = strings.TrimSpace(req.Query)
	}
	if scope, ok := ctxkey.GetListScope(l.ctx); ok {
		if len(scope.BusinessIDs) > 0 {
			filter.BusinessIDs = scope.BusinessIDs
		}
	}
	total, err := l.svcCtx.RequirementsModel.Count(l.ctx, filter)
	if err != nil {
		return nil, err
	}
	if total == 0 {
		return []*model.Requirements{}, nil
	}
	// Visibility is applied after the repository query. Load every textual
	// match so hidden high-ranked rows cannot push a visible exact/substring
	// match past an early SQL LIMIT; final MCP output is still capped later.
	rows, err := l.svcCtx.RequirementsModel.FindList(l.ctx, filter, 0, int(total))
	if err != nil {
		return nil, err
	}
	projectID := strings.TrimSpace(req.ProjectID)
	visibleRows, err := l.filterReadableAgentRequirements(rows)
	if err != nil {
		return nil, err
	}
	visible := make([]*model.Requirements, 0, len(visibleRows))
	for _, row := range visibleRows {
		if row == nil || (requirementID != "" && row.Id != requirementID) {
			continue
		}
		if projectID != "" && (!row.ProjectId.Valid || strings.TrimSpace(row.ProjectId.String) != projectID) {
			continue
		}
		visible = append(visible, row)
	}
	return visible, nil
}

func (l *AgentMCPLogic) directVisibleAgentRequirements(req *types.AgentEntityResolveRequest, entityTypes map[string]bool) ([]*model.Requirements, bool, error) {
	if req == nil || l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, false, nil
	}
	requirementID := strings.TrimSpace(req.RequirementID)
	resolveRequirementOnly := requirementID == "" &&
		len(entityTypes) == 1 &&
		entityTypes["requirement"] &&
		strings.TrimSpace(req.Query) != ""
	if !resolveRequirementOnly && requirementID == "" {
		return nil, false, nil
	}
	buildQuery := func(db *gorm.DB) (*gorm.DB, error) {
		query := db.WithContext(l.ctx).Table("requirements AS r").Where("r.deleted_at IS NULL")
		if projectID := strings.TrimSpace(req.ProjectID); projectID != "" {
			query = query.Where("r.project_id = ?", projectID)
		}
		if spaceID := strings.TrimSpace(req.SpaceID); spaceID != "" {
			query = query.Where("r.project_id IN (SELECT id FROM projects WHERE deleted_at IS NULL AND space_id = ?)", spaceID)
		}
		if requirementID != "" {
			query = query.Where("r.id = ?", requirementID)
		}
		if resolveRequirementOnly {
			resolveQuery := strings.TrimSpace(req.Query)
			pattern := "%" + modelEscapeILIKE(resolveQuery) + "%"
			query = query.Where(`(
				r.title ILIKE ? ESCAPE '~'
				OR lower(trim(r.id::text)) = lower(trim(?))
				OR r.requirement_no ILIKE ? ESCAPE '~'
			)`, pattern, resolveQuery, pattern)
		}
		readableWhere, readableArgs, err := l.directReadableRequirementCondition("r")
		if err != nil {
			return nil, err
		}
		query = query.Where(readableWhere, readableArgs...)
		return query, nil
	}
	query, err := buildQuery(l.svcCtx.DefaultDB)
	if err != nil {
		return nil, false, err
	}
	if resolveRequirementOnly {
		resolveQuery := strings.TrimSpace(req.Query)
		pattern := "%" + modelEscapeILIKE(resolveQuery) + "%"
		query = query.Select(`r.*, case when lower(trim(r.id::text)) = lower(trim(?)) then 4
			when r.requirement_no ILIKE ? ESCAPE '~' then 3
			when r.title ILIKE ? ESCAPE '~' then 2
			else 1
		end AS match_rank`, resolveQuery, pattern, pattern).
			Order("match_rank desc").
			Order("lower(r.title) asc").Order("r.id asc").Limit(agentEntityResolveMaxLimit)
	} else {
		query = query.Select("r.*")
		query = query.Limit(1)
	}
	var rawRows []model.Requirements
	if err := query.Find(&rawRows).Error; err != nil {
		return nil, false, err
	}
	rows := make([]*model.Requirements, 0, len(rawRows))
	for i := range rawRows {
		rows = append(rows, &rawRows[i])
	}
	return rows, true, nil
}

// filterReadableAgentRequirements applies the same creator/participant/
// business/space visibility rule as EnsureRequirementReadable in one batch.
// Tests and deliberately minimal service contexts retain the scalar fallback.
func (l *AgentMCPLogic) filterReadableAgentRequirements(rows []*model.Requirements) ([]*model.Requirements, error) {
	if len(rows) == 0 || IsAdminFromCtx(l.ctx) {
		return rows, nil
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		visible := make([]*model.Requirements, 0, len(rows))
		for _, row := range rows {
			if row == nil {
				continue
			}
			if err := l.lifecycle.EnsureRequirementReadable(row.Id); err == nil {
				visible = append(visible, row)
			} else if !errors.Is(err, ErrAgentRequirementPermissionDenied) && !errors.Is(err, model.ErrNotFound) {
				return nil, err
			}
		}
		return visible, nil
	}
	userID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return nil, err
	}
	readable := make(map[string]struct{}, len(rows))
	remainingIDs := make([]string, 0, len(rows))
	emptyBatch := &lifecycleRequirementBatchData{participantsByRequirement: map[string][]*model.RequirementParticipants{}}
	for _, row := range rows {
		if row == nil {
			continue
		}
		if requirementMatchesMine(row, emptyBatch, userID) {
			readable[row.Id] = struct{}{}
			continue
		}
		remainingIDs = append(remainingIDs, row.Id)
	}
	if len(remainingIDs) > 0 {
		conditions := []string{
			"EXISTS (SELECT 1 FROM requirement_participants rp WHERE rp.requirement_id = r.id AND rp.user_id = ? AND rp.deleted_at IS NULL)",
			"EXISTS (SELECT 1 FROM work_items wi WHERE wi.requirement_id = r.id::text AND wi.assignee_user_id = ? AND wi.deleted_at IS NULL)",
			"EXISTS (SELECT 1 FROM requirement_node_members rnm JOIN requirement_nodes rn ON rn.id = rnm.requirement_node_id AND rn.deleted_at IS NULL WHERE rn.requirement_id = r.id AND rnm.user_id = ? AND rnm.deleted_at IS NULL)",
		}
		arguments := []any{userID, userID, userID}
		if scope, ok := ctxkey.GetListScope(l.ctx); ok {
			if len(scope.BusinessIDs) > 0 {
				// 同上：必须带 lead_business_id，否则二次过滤会把列表 SQL 已经放行的行再滤掉一遍。
				conditions = append(conditions,
					"(r.business_id IN ? OR r.lead_business_id IN ? OR EXISTS (SELECT 1 FROM requirement_business rb WHERE rb.requirement_id = r.id AND rb.business_id IN ?))")
				arguments = append(arguments, scope.BusinessIDs, scope.BusinessIDs, scope.BusinessIDs)
			}
			if len(scope.SpaceIDs) > 0 {
				conditions = append(conditions,
					"EXISTS (SELECT 1 FROM projects p WHERE p.id = r.project_id AND p.space_id IN ? AND p.deleted_at IS NULL)")
				arguments = append(arguments, scope.SpaceIDs)
			}
		}
		var matchedIDs []string
		query := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("requirements AS r").
			Where("r.id IN ? AND r.deleted_at IS NULL", remainingIDs).
			Where("("+strings.Join(conditions, " OR ")+")", arguments...)
		if err := query.Pluck("r.id", &matchedIDs).Error; err != nil {
			return nil, err
		}
		for _, id := range matchedIDs {
			readable[id] = struct{}{}
		}
	}
	visible := make([]*model.Requirements, 0, len(readable))
	for _, row := range rows {
		if row != nil {
			if _, ok := readable[row.Id]; ok {
				visible = append(visible, row)
			}
		}
	}
	return visible, nil
}

func agentRequirementMatchTier(normalizedQuery string, row *model.Requirements) agentMatchTier {
	if row == nil {
		return agentMatchNone
	}
	normalized := func(value string) string {
		return strings.ToLower(strings.TrimSpace(value))
	}
	if normalized(row.Id) == normalizedQuery {
		return agentMatchExactID
	}
	if normalized(row.RequirementNo) == normalizedQuery {
		return agentMatchExactNumber
	}
	// 用户只报数字时（"那 2256 呢"）同样按编号精确命中，见 agentBareNumberMatchesEntityNo。
	if agentBareNumberMatchesEntityNo(normalizedQuery, row.RequirementNo) {
		return agentMatchExactNumber
	}
	if normalized(row.Title) == normalizedQuery {
		return agentMatchExactName
	}
	if strings.Contains(normalized(row.Title), normalizedQuery) {
		return agentMatchSubstring
	}
	return agentMatchNone
}

func agentEntityMatchTier(normalizedQuery, stableID string, exactNames, fuzzyValues []string) agentMatchTier {
	if strings.ToLower(strings.TrimSpace(stableID)) == normalizedQuery {
		return agentMatchExactID
	}
	for _, value := range exactNames {
		if strings.ToLower(strings.TrimSpace(value)) == normalizedQuery {
			return agentMatchExactName
		}
	}
	values := make([]string, 0, 1+len(exactNames)+len(fuzzyValues))
	values = append(values, stableID)
	values = append(values, exactNames...)
	values = append(values, fuzzyValues...)
	for _, value := range values {
		if strings.Contains(strings.ToLower(strings.TrimSpace(value)), normalizedQuery) {
			return agentMatchSubstring
		}
	}
	return agentMatchNone
}

func finalizeAgentEntityResolution(candidates []agentResolutionCandidate, limit int) *types.AgentEntityResolveResponse {
	highestTier := agentMatchNone
	for _, candidate := range candidates {
		if candidate.tier > highestTier {
			highestTier = candidate.tier
		}
	}
	if highestTier == agentMatchNone {
		return &types.AgentEntityResolveResponse{Resolution: "not_found", Candidates: []types.AgentEntityCandidate{}}
	}
	highest := make([]types.AgentEntityCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		if candidate.tier == highestTier {
			highest = append(highest, candidate.value)
		}
	}
	sort.SliceStable(highest, func(i, j int) bool {
		if highest[i].EntityType != highest[j].EntityType {
			return highest[i].EntityType < highest[j].EntityType
		}
		left := strings.ToLower(highest[i].DisplayName) + "\x00" + highest[i].ID
		right := strings.ToLower(highest[j].DisplayName) + "\x00" + highest[j].ID
		return left < right
	})
	if len(highest) == 1 {
		entity := highest[0]
		return &types.AgentEntityResolveResponse{Resolution: "resolved", Entity: &entity, Candidates: []types.AgentEntityCandidate{}}
	}
	if len(highest) > limit {
		highest = highest[:limit]
	}
	return &types.AgentEntityResolveResponse{Resolution: "ambiguous", Candidates: highest}
}

// SearchUsers reuses the platform directory, validates optional object scope,
// then pages the visible directory. Project and requirement context must not
// shrink candidates to existing members because canonical writes allow adding
// any existing directory user.
func (l *AgentMCPLogic) SearchUsers(req *types.AgentUserSearchRequest) (*types.AgentUserSearchResponse, error) {
	// P1a：模型没传 space_id 时用管道注入的当前空间收窄，避免拿回全平台数据。
	// 模型显式传了就尊重它（可能确实要跨空间查），后续仍走原有授权校验。
	if req != nil && strings.TrimSpace(req.SpaceID) == "" {
		if piped := pipedSpaceIDForRead(l.ctx); piped != "" {
			req.SpaceID = piped
		}
	}
	normalized, err := normalizeAgentUserSearchRequest(req)
	if err != nil {
		return nil, err
	}
	if allowed, err := l.agentUserScopeAllowed(normalized.ProjectID, normalized.SpaceID); err != nil {
		return nil, err
	} else if !allowed {
		return &types.AgentUserSearchResponse{Items: []types.AgentUserSearchItem{}, Total: 0, Page: normalized.Page, PageSize: normalized.PageSize}, nil
	}
	directory, err := l.lifecycle.ListUsers(&types.LifecycleUsersQuery{
		Keyword: normalized.Keyword, RoleKey: normalized.RoleKey, Status: normalized.Status,
		Paginate: true, Page: normalized.Page, PageSize: normalized.PageSize,
	})
	if err != nil {
		return nil, err
	}
	items := make([]types.AgentUserSearchItem, 0, len(directory.List))
	for _, user := range directory.List {
		roles := make([]types.AgentUserRoleSummary, 0, len(user.Roles))
		for _, role := range user.Roles {
			roles = append(roles, types.AgentUserRoleSummary{RoleID: role.RoleID, RoleKey: role.RoleKey})
		}
		items = append(items, types.AgentUserSearchItem{
			ID:         user.ID,
			Name:       user.Username,
			Department: user.Department,
			Roles:      roles,
			Assignable: true,
		})
	}
	return &types.AgentUserSearchResponse{Items: items, Total: int(directory.Total), Page: normalized.Page, PageSize: normalized.PageSize}, nil
}

type agentWorkItemCandidate struct {
	row          *model.WorkItems
	requirement  *model.Requirements
	nodeName     string
	assigneeName string
}

// SearchWorkItems applies object visibility before totals, sorting, or pagination.
func (l *AgentMCPLogic) SearchWorkItems(req *types.AgentWorkItemSearchRequest) (*types.AgentWorkItemSearchResponse, error) {
	normalized, err := normalizeAgentWorkItemSearchRequest(req)
	if err != nil {
		return nil, err
	}
	// 与 requirement.context / activity.list 保持同一口径：requirement_id 也接受
	// REQ-XXXX 与纯数字。同一个字段名在不同工具里时灵时不灵，是模型最容易踩的坑——
	// 2026-09-02 实测这几个入口传编号会直接 500 并回显 SQL 错误。
	if resolved, resolveErr := l.resolveAgentRequirementRef(normalized.RequirementID); resolveErr != nil {
		return nil, resolveErr
	} else {
		normalized.RequirementID = resolved
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.RequirementsModel == nil {
		return nil, fmt.Errorf("requirements model is not configured")
	}
	plannedEndFrom, plannedEndTo, err := l.agentWorkItemSearchPlannedEndBounds(normalized)
	if err != nil {
		return nil, err
	}
	if response, used, err := l.directSearchWorkItems(normalized, plannedEndFrom, plannedEndTo); err != nil {
		return nil, err
	} else if used {
		return response, nil
	}
	requirements, node, err := l.agentWorkItemSearchRequirements(normalized)
	if err != nil {
		return nil, err
	}
	if l.svcCtx.WorkItemsModel == nil {
		return nil, fmt.Errorf("work items model is not configured")
	}
	requirementIDs := make([]string, 0, len(requirements))
	requirementsByID := make(map[string]*model.Requirements, len(requirements))
	for _, requirement := range requirements {
		if requirement != nil {
			requirementIDs = append(requirementIDs, requirement.Id)
			requirementsByID[requirement.Id] = requirement
		}
	}
	if len(requirementIDs) == 0 {
		return &types.AgentWorkItemSearchResponse{Items: []types.AgentWorkItemSearchItem{}, Total: 0, Page: normalized.Page, PageSize: normalized.PageSize}, nil
	}
	nodeNames := map[string]string{}
	if node != nil {
		nodeNames[node.Id] = node.Title
	} else if len(requirementIDs) > 0 && l.svcCtx.RequirementNodesModel != nil {
		nodes, err := l.svcCtx.RequirementNodesModel.FindByRequirements(l.ctx, requirementIDs)
		if err != nil {
			return nil, err
		}
		for _, current := range nodes {
			if current != nil {
				nodeNames[current.Id] = current.Title
			}
		}
	}

	sortField, sortOrder := normalized.Sort, "desc"
	if strings.HasSuffix(sortField, "_asc") {
		sortField = strings.TrimSuffix(sortField, "_asc")
		sortOrder = "asc"
	} else {
		sortField = strings.TrimSuffix(sortField, "_desc")
	}
	filter := model.WorkItemsFilter{
		RequirementIDs:    requirementIDs,
		RequirementNodeID: normalized.NodeID,
		AssigneeUserID:    normalized.AssigneeUserID,
		Status:            normalized.Status,
		AgentPriority:     normalized.Priority,
		AgentKeyword:      normalized.Keyword,
		AgentPrioritySort: true,
		IncompleteOnly:    normalized.OverdueOnly,
		SortBy:            sortField,
		SortOrder:         sortOrder,
		PlannedEndFrom:    plannedEndFrom,
		PlannedEndTo:      plannedEndTo,
	}
	if normalized.SummaryOnly {
		grouped, err := l.svcCtx.WorkItemsModel.CountGrouped(l.ctx, filter)
		if err != nil {
			return nil, err
		}
		cells := make([]agentStatusPriorityCount, 0, len(grouped))
		for _, row := range grouped {
			cells = append(cells, agentStatusPriorityCount{Status: row.Status, Priority: row.Priority, Count: int(row.Count)})
		}
		summary := agentWorkItemListSummary(cells)
		return &types.AgentWorkItemSearchResponse{Items: []types.AgentWorkItemSearchItem{}, Total: summary.Total, Page: normalized.Page, PageSize: normalized.PageSize, Summary: summary}, nil
	}
	total, err := l.svcCtx.WorkItemsModel.Count(l.ctx, filter)
	if err != nil {
		return nil, err
	}
	offset := (normalized.Page - 1) * normalized.PageSize
	rows, err := l.svcCtx.WorkItemsModel.FindList(l.ctx, filter, offset, normalized.PageSize)
	if err != nil {
		return nil, err
	}
	assigneeNames, err := l.agentWorkItemAssigneeNames(rows)
	if err != nil {
		return nil, err
	}
	items := make([]types.AgentWorkItemSearchItem, 0, len(rows))
	for _, row := range rows {
		if row == nil || requirementsByID[row.RequirementId] == nil {
			continue
		}
		candidate := agentWorkItemCandidate{
			row: row, requirement: requirementsByID[row.RequirementId],
			nodeName:     nodeNames[row.RequirementNodeId],
			assigneeName: assigneeNames[strings.TrimSpace(nullableString(row.AssigneeUserId))],
		}
		items = append(items, mapAgentWorkItemSearchItem(candidate))
	}
	l.fillAgentWorkItemSearchNos(items)
	return &types.AgentWorkItemSearchResponse{Items: items, Total: int(total), Page: normalized.Page, PageSize: normalized.PageSize}, nil
}

func (l *AgentMCPLogic) directSearchWorkItems(req *types.AgentWorkItemSearchRequest, plannedEndFrom, plannedEndTo *time.Time) (*types.AgentWorkItemSearchResponse, bool, error) {
	if req == nil || req.RequirementID != "" || req.NodeID != "" || l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, false, nil
	}
	if l.svcCtx.WorkItemsModel == nil || l.svcCtx.RequirementsModel == nil {
		return nil, false, nil
	}

	buildQuery := func(db *gorm.DB) (*gorm.DB, error) {
		query := db.WithContext(l.ctx).
			Table("work_items AS wi").
			Joins("JOIN requirements r ON r.id::text = wi.requirement_id AND r.deleted_at IS NULL").
			Where("wi.deleted_at IS NULL")

		if req.AssigneeUserID != "" {
			query = query.Where("wi.assignee_user_id = ?", req.AssigneeUserID)
		}
		if req.Status != "" {
			query = query.Where("wi.status = ?", req.Status)
		}
		if req.Priority != "" {
			query = query.Where("coalesce(nullif(wi.extra::jsonb #>> '{agent_fields,priority}', ''), r.priority) = ?", req.Priority)
		}
		if req.Keyword != "" {
			pattern := "%" + modelEscapeILIKE(req.Keyword) + "%"
			query = query.Where("(wi.title ILIKE ? ESCAPE '~' OR coalesce(nullif(wi.description, ''), wi.extra::jsonb #>> '{agent_fields,description}', '') ILIKE ? ESCAPE '~')", pattern, pattern)
		}
		if plannedEndFrom != nil {
			query = query.Where("wi.planned_end_at >= ?", plannedEndFrom.UTC())
		}
		if plannedEndTo != nil {
			query = query.Where("wi.planned_end_at <= ?", plannedEndTo.UTC())
		}
		if req.OverdueOnly {
			query = query.Where("wi.status NOT IN ('completed', 'skipped')")
		}

		if !IsAdminFromCtx(l.ctx) {
			readableWhere, readableArgs, err := l.directReadableRequirementCondition("r")
			if err != nil {
				return nil, err
			}
			query = query.Where(readableWhere, readableArgs...)
		}
		return query, nil
	}

	if req.SummaryOnly {
		// R8：同一份过滤与权限条件下按 状态 × 优先级 GROUP BY，不拉行。
		summaryQuery, err := buildQuery(l.svcCtx.DefaultDB)
		if err != nil {
			return nil, false, err
		}
		var cells []agentStatusPriorityCount
		if err := summaryQuery.
			Select("wi.status AS status, coalesce(nullif(wi.extra::jsonb #>> '{agent_fields,priority}', ''), r.priority, '') AS priority, COUNT(*) AS count").
			Group("wi.status, coalesce(nullif(wi.extra::jsonb #>> '{agent_fields,priority}', ''), r.priority, '')").
			Scan(&cells).Error; err != nil {
			return nil, false, err
		}
		summary := agentWorkItemListSummary(cells)
		return &types.AgentWorkItemSearchResponse{Items: []types.AgentWorkItemSearchItem{}, Total: summary.Total, Page: req.Page, PageSize: req.PageSize, Summary: summary}, true, nil
	}
	countQuery, err := buildQuery(l.svcCtx.DefaultDB)
	if err != nil {
		return nil, false, err
	}
	var total int64
	if err := countQuery.Count(&total).Error; err != nil {
		return nil, false, err
	}
	if total == 0 {
		return &types.AgentWorkItemSearchResponse{Items: []types.AgentWorkItemSearchItem{}, Total: 0, Page: req.Page, PageSize: req.PageSize}, true, nil
	}

	rowsQuery, err := buildQuery(l.svcCtx.DefaultDB)
	if err != nil {
		return nil, false, err
	}
	orderClauses := directAgentWorkItemSearchOrder(req.Sort)
	query := rowsQuery.Select("wi.*")
	for _, clause := range orderClauses {
		query = query.Order(clause)
	}
	offset := (req.Page - 1) * req.PageSize
	var rawRows []model.WorkItems
	if err := query.Offset(offset).Limit(req.PageSize).Find(&rawRows).Error; err != nil {
		return nil, false, err
	}
	rows := make([]*model.WorkItems, 0, len(rawRows))
	for i := range rawRows {
		rows = append(rows, &rawRows[i])
	}
	assigneeNames, err := l.agentWorkItemAssigneeNames(rows)
	if err != nil {
		return nil, false, err
	}
	requirementsByID, used, err := l.directWorkItemRequirementsByID(rows)
	if err != nil {
		return nil, false, err
	}
	if !used {
		return nil, false, nil
	}
	nodeNames, err := l.directWorkItemNodeNames(rows)
	if err != nil {
		return nil, false, err
	}
	items := make([]types.AgentWorkItemSearchItem, 0, len(rows))
	for _, row := range rows {
		if row == nil || requirementsByID[row.RequirementId] == nil {
			return nil, false, nil
		}
		items = append(items, mapAgentWorkItemSearchItem(agentWorkItemCandidate{
			row:          row,
			requirement:  requirementsByID[row.RequirementId],
			nodeName:     nodeNames[row.RequirementNodeId],
			assigneeName: assigneeNames[strings.TrimSpace(nullableString(row.AssigneeUserId))],
		}))
	}
	l.fillAgentWorkItemSearchNos(items)
	return &types.AgentWorkItemSearchResponse{Items: items, Total: int(total), Page: req.Page, PageSize: req.PageSize}, true, nil
}

func directAgentWorkItemSearchOrder(sortValue string) []string {
	sortField, sortOrder := sortValue, "desc"
	if strings.HasSuffix(sortField, "_asc") {
		sortField = strings.TrimSuffix(sortField, "_asc")
		sortOrder = "asc"
	} else {
		sortField = strings.TrimSuffix(sortField, "_desc")
	}
	column := "wi.updated_at"
	switch sortField {
	case "created_at":
		column = "wi.created_at"
	case "updated_at":
		column = "wi.updated_at"
	case "planned_start_at":
		column = "wi.planned_start_at"
	case "planned_end_at":
		column = "wi.planned_end_at"
	case "status":
		column = "wi.status"
	case "priority":
		column = "coalesce(nullif(wi.extra::jsonb #>> '{agent_fields,priority}', ''), r.priority)"
	case "title":
		column = "lower(wi.title)"
	}
	nulls := ""
	if sortField == "planned_start_at" || sortField == "planned_end_at" {
		if sortOrder == "asc" {
			nulls = " NULLS FIRST"
		} else {
			nulls = " NULLS LAST"
		}
	}
	return []string{fmt.Sprintf("%s %s%s", column, sortOrder, nulls), fmt.Sprintf("wi.id %s", sortOrder)}
}

func (l *AgentMCPLogic) directWorkItemRequirementsByID(rows []*model.WorkItems) (map[string]*model.Requirements, bool, error) {
	requirementsByID := map[string]*model.Requirements{}
	if len(rows) == 0 {
		return requirementsByID, true, nil
	}
	requirementIDs := map[string]struct{}{}
	for _, row := range rows {
		if row != nil && strings.TrimSpace(row.RequirementId) != "" {
			requirementIDs[strings.TrimSpace(row.RequirementId)] = struct{}{}
		}
	}
	requirements, err := l.svcCtx.RequirementsModel.FindByIDs(l.ctx, mapKeys(requirementIDs))
	if err != nil {
		return nil, false, err
	}
	visibleRows, err := l.filterReadableAgentRequirements(requirements)
	if err != nil {
		return nil, false, err
	}
	if len(visibleRows) != len(requirements) {
		return nil, false, nil
	}
	for _, requirement := range visibleRows {
		if requirement != nil {
			requirementsByID[requirement.Id] = requirement
		}
	}
	if len(requirementsByID) != len(requirementIDs) {
		return nil, false, nil
	}
	return requirementsByID, true, nil
}

func (l *AgentMCPLogic) directWorkItemNodeNames(rows []*model.WorkItems) (map[string]string, error) {
	nodeNames := map[string]string{}
	if len(rows) == 0 || l == nil || l.svcCtx == nil || l.svcCtx.RequirementNodesModel == nil {
		return nodeNames, nil
	}
	nodeIDs := map[string]struct{}{}
	for _, row := range rows {
		if row != nil && strings.TrimSpace(row.RequirementNodeId) != "" {
			nodeIDs[strings.TrimSpace(row.RequirementNodeId)] = struct{}{}
		}
	}
	nodes, err := l.svcCtx.RequirementNodesModel.FindByIDs(l.ctx, mapKeys(nodeIDs))
	if err != nil {
		return nil, err
	}
	for _, node := range nodes {
		if node != nil {
			nodeNames[node.Id] = node.Title
		}
	}
	return nodeNames, nil
}

func (l *AgentMCPLogic) agentWorkItemSearchPlannedEndBounds(req *types.AgentWorkItemSearchRequest) (*time.Time, *time.Time, error) {
	if req == nil {
		return nil, nil, nil
	}
	var plannedEndFrom *time.Time
	if req.PlannedEndFrom != "" {
		parsed, err := types.ParseTimeISO(req.PlannedEndFrom)
		if err != nil {
			return nil, nil, err
		}
		plannedEndFrom = &parsed
	}
	var plannedEndTo *time.Time
	if req.PlannedEndTo != "" {
		parsed, err := types.ParseTimeISO(req.PlannedEndTo)
		if err != nil {
			return nil, nil, err
		}
		plannedEndTo = &parsed
	}
	if req.OverdueOnly {
		now := time.Now().UTC()
		if l != nil && l.now != nil {
			now = l.now().UTC()
		}
		if plannedEndTo == nil || plannedEndTo.After(now) {
			plannedEndTo = &now
		}
	}
	return plannedEndFrom, plannedEndTo, nil
}

func (l *AgentMCPLogic) agentWorkItemAssigneeNames(rows []*model.WorkItems) (map[string]string, error) {
	if l == nil || l.svcCtx == nil {
		return map[string]string{}, nil
	}
	return workItemAssigneeNames(l.ctx, l.svcCtx.UsersModel, rows)
}

func normalizeAgentWorkItemSearchRequest(req *types.AgentWorkItemSearchRequest) (*types.AgentWorkItemSearchRequest, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: request is required", ErrAgentValidation)
	}
	normalized := *req
	normalized.RequirementID = strings.TrimSpace(req.RequirementID)
	normalized.NodeID = strings.TrimSpace(req.NodeID)
	normalized.AssigneeUserID = strings.TrimSpace(req.AssigneeUserID)
	normalized.Status = strings.ToLower(strings.TrimSpace(req.Status))
	normalized.Priority = strings.ToUpper(strings.TrimSpace(req.Priority))
	normalized.Keyword = strings.TrimSpace(req.Keyword)
	normalized.PlannedEndFrom = strings.TrimSpace(req.PlannedEndFrom)
	normalized.PlannedEndTo = strings.TrimSpace(req.PlannedEndTo)
	normalized.Sort = strings.ToLower(strings.TrimSpace(req.Sort))
	hasBoundedPlannedEndRange := normalized.PlannedEndFrom != "" && normalized.PlannedEndTo != ""
	if normalized.RequirementID == "" && normalized.NodeID == "" && normalized.AssigneeUserID == "" && !hasBoundedPlannedEndRange {
		return nil, fmt.Errorf("%w: an object/person scope or a complete planned-end range is required", ErrAgentValidation)
	}
	var plannedEndFrom, plannedEndTo time.Time
	if normalized.PlannedEndFrom != "" {
		var parseErr error
		plannedEndFrom, parseErr = time.Parse(types.TimeFormatDate, normalized.PlannedEndFrom)
		if parseErr != nil {
			return nil, fmt.Errorf("%w: planned_end_from must be a valid ISO date", ErrAgentValidation)
		}
		normalized.PlannedEndFrom = plannedEndFrom.UTC().Format(time.RFC3339)
	}
	if normalized.PlannedEndTo != "" {
		var parseErr error
		plannedEndTo, parseErr = time.Parse(types.TimeFormatDate, normalized.PlannedEndTo)
		if parseErr != nil {
			return nil, fmt.Errorf("%w: planned_end_to must be a valid ISO date", ErrAgentValidation)
		}
		plannedEndTo = plannedEndTo.Add(24*time.Hour - time.Microsecond)
		normalized.PlannedEndTo = plannedEndTo.UTC().Format(time.RFC3339Nano)
	}
	if !plannedEndFrom.IsZero() && !plannedEndTo.IsZero() && plannedEndFrom.After(plannedEndTo) {
		return nil, fmt.Errorf("%w: planned_end_from must not exceed planned_end_to", ErrAgentValidation)
	}
	if normalized.Status != "" {
		if _, ok := agentWorkItemStatuses[normalized.Status]; !ok {
			return nil, fmt.Errorf("%w: unsupported status %q", ErrAgentValidation, normalized.Status)
		}
	}
	if normalized.Priority != "" {
		if _, ok := agentWorkItemPriorities[normalized.Priority]; !ok {
			return nil, fmt.Errorf("%w: unsupported priority %q", ErrAgentValidation, normalized.Priority)
		}
	}
	if normalized.Sort == "" {
		normalized.Sort = "updated_at_desc"
	}
	if _, ok := agentWorkItemSorts[normalized.Sort]; !ok {
		return nil, fmt.Errorf("%w: unsupported sort %q", ErrAgentValidation, normalized.Sort)
	}
	if normalized.Page == 0 {
		normalized.Page = 1
	}
	if normalized.Page < 1 {
		return nil, fmt.Errorf("%w: page must be at least 1", ErrAgentValidation)
	}
	if normalized.PageSize == 0 {
		normalized.PageSize = agentWorkItemSearchDefaultPageSize
	}
	if normalized.PageSize < 1 || normalized.PageSize > agentWorkItemSearchMaxPageSize {
		return nil, fmt.Errorf("%w: page_size must be between 1 and %d", ErrAgentValidation, agentWorkItemSearchMaxPageSize)
	}
	return &normalized, nil
}

func (l *AgentMCPLogic) agentWorkItemSearchRequirements(req *types.AgentWorkItemSearchRequest) ([]*model.Requirements, *model.RequirementNodes, error) {
	if req.NodeID != "" {
		if l.svcCtx.RequirementNodesModel == nil {
			return nil, nil, fmt.Errorf("requirement nodes model is not configured")
		}
		node, err := l.svcCtx.RequirementNodesModel.FindOne(l.ctx, req.NodeID)
		if err != nil {
			return nil, nil, err
		}
		if req.RequirementID != "" && req.RequirementID != node.RequirementId {
			return nil, nil, fmt.Errorf("%w: node_id does not belong to requirement_id", ErrAgentValidation)
		}
		if err := l.lifecycle.EnsureRequirementReadable(node.RequirementId); err != nil {
			return nil, nil, err
		}
		requirement, err := l.svcCtx.RequirementsModel.FindOne(l.ctx, node.RequirementId)
		if err != nil {
			return nil, nil, err
		}
		return []*model.Requirements{requirement}, node, nil
	}
	if req.RequirementID != "" {
		if err := l.lifecycle.EnsureRequirementReadable(req.RequirementID); err != nil {
			return nil, nil, err
		}
		requirement, err := l.svcCtx.RequirementsModel.FindOne(l.ctx, req.RequirementID)
		if err != nil {
			return nil, nil, err
		}
		return []*model.Requirements{requirement}, nil, nil
	}
	requirements, err := l.visibleAgentRequirements(&types.AgentEntityResolveRequest{}, map[string]bool{"work_item": true})
	return requirements, nil, err
}

func mapAgentWorkItemSearchItem(candidate agentWorkItemCandidate) types.AgentWorkItemSearchItem {
	row := candidate.row
	if row == nil || candidate.requirement == nil {
		return types.AgentWorkItemSearchItem{}
	}
	var estimateDays *float64
	if row.EstimateDays.Valid {
		if value, err := strconv.ParseFloat(row.EstimateDays.String, 64); err == nil {
			estimateDays = &value
		}
	}
	priority := agentWorkItemFieldsFromExtra(row.Extra).Priority
	if priority == "" {
		priority = candidate.requirement.Priority
	}
	return types.AgentWorkItemSearchItem{
		ID: row.Id, Title: row.Title, Type: row.WorkItemType, Status: row.Status,
		Priority: priority, AssigneeUserID: nullableString(row.AssigneeUserId), AssigneeName: candidate.assigneeName,
		Requirement:    types.AgentObjectRef{ID: candidate.requirement.Id, Name: candidate.requirement.Title},
		Node:           types.AgentObjectRef{ID: row.RequirementNodeId, Name: candidate.nodeName},
		PlannedStartAt: types.FormatTimePtr(row.PlannedStartAt.Time), PlannedEndAt: types.FormatTimePtr(row.PlannedEndAt.Time),
		EstimateDays: estimateDays, StartedAt: types.FormatTimePtr(row.StartedAt.Time), CompletedAt: types.FormatTimePtr(row.CompletedAt.Time),
		UpdatedAt: types.FormatTime(row.UpdatedAt),
	}
}

type agentAuditContextAllowlist struct {
	Via             string `json:"via"`
	SourceApp       string `json:"sourceApp"`
	ExecutionStatus string `json:"executionStatus"`
	ResultSummary   string `json:"resultSummary"`
}

// SearchAuditLogs validates resource visibility before exposing audit totals or fields.
func (l *AgentMCPLogic) SearchAuditLogs(req *types.AgentAuditSearchRequest) (*types.AgentAuditSearchResponse, error) {
	normalized, err := normalizeAgentAuditSearchRequest(req)
	if err != nil {
		return nil, err
	}
	// 与 requirement.context / activity.list 保持同一口径：requirement_id 也接受
	// REQ-XXXX 与纯数字。同一个字段名在不同工具里时灵时不灵，是模型最容易踩的坑——
	// 2026-09-02 实测这几个入口传编号会直接 500 并回显 SQL 错误。
	if resolved, resolveErr := l.resolveAgentRequirementRef(normalized.RequirementID); resolveErr != nil {
		return nil, resolveErr
	} else {
		normalized.RequirementID = resolved
	}
	if l == nil || l.svcCtx == nil {
		return nil, fmt.Errorf("service context is not configured")
	}
	if normalized.RequirementID != "" {
		if err := l.lifecycle.EnsureRequirementReadable(normalized.RequirementID); err != nil {
			return nil, err
		}
	}
	if normalized.ActionID != "" {
		if l.svcCtx.AuditLogsModel == nil {
			return nil, fmt.Errorf("audit logs model is not configured")
		}
		located, err := l.svcCtx.AuditLogsModel.FindList(l.ctx, model.AuditLogsFilter{ActionID: normalized.ActionID}, 0, 1)
		if err != nil {
			return nil, err
		}
		if len(located) == 0 || located[0] == nil {
			return nil, ErrAgentActionNotFound
		}
		row := located[0]
		actorID, err := GetUserIDFromCtx(l.ctx)
		if err != nil {
			return nil, err
		}
		if err := l.ensureAgentActionResultReadable(row, actorID); err != nil {
			return nil, err
		}
		if normalized.RequirementID != "" {
			requirementID, relationErr := l.agentAuditRequirementID(row)
			if relationErr != nil {
				return nil, relationErr
			}
			if requirementID != normalized.RequirementID {
				return &types.AgentAuditSearchResponse{Items: []types.AgentAuditSearchItem{}, Total: 0, Page: normalized.Page, PageSize: normalized.PageSize}, nil
			}
		}
		if response, used, err := l.directActionScopedAuditSearchResponse(normalized, row); err != nil {
			return nil, err
		} else if used {
			return response, nil
		}
	}
	if response, used, err := l.directRequirementScopedAuditSearchResponse(normalized); err != nil {
		return nil, err
	} else if used {
		return response, nil
	}
	if l.svcCtx.AuditLogsModel == nil {
		return nil, fmt.Errorf("audit logs model is not configured")
	}
	filter := model.AuditLogsFilter{
		ActionID: normalized.ActionID, ActionType: normalized.Action, ActorID: normalized.OperatorUserID,
	}
	if normalized.TimeFrom != "" {
		parsed, _ := time.Parse(time.RFC3339, normalized.TimeFrom)
		filter.CreatedAtStart = parsed.Unix()
	}
	if normalized.TimeTo != "" {
		parsed, _ := time.Parse(time.RFC3339, normalized.TimeTo)
		filter.CreatedAtEnd = parsed.Unix()
	}
	if normalized.RequirementID != "" {
		filter.RequirementID = normalized.RequirementID
	}
	total, err := l.svcCtx.AuditLogsModel.Count(l.ctx, filter)
	if err != nil {
		return nil, err
	}
	offset := (normalized.Page - 1) * normalized.PageSize
	rows, err := l.svcCtx.AuditLogsModel.FindList(l.ctx, filter, offset, normalized.PageSize)
	if err != nil {
		return nil, err
	}
	items := make([]types.AgentAuditSearchItem, 0, len(rows))
	actorNames, err := l.agentAuditActorNames(rows)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		item := mapAgentAuditSearchItem(row)
		if item.Operator.Name == "" {
			item.Operator.Name = actorNames[item.Operator.ID]
		}
		items = append(items, item)
	}
	return &types.AgentAuditSearchResponse{Items: items, Total: int(total), Page: normalized.Page, PageSize: normalized.PageSize}, nil
}

func (l *AgentMCPLogic) directActionScopedAuditSearchResponse(req *types.AgentAuditSearchRequest, row *model.AuditLogs) (*types.AgentAuditSearchResponse, bool, error) {
	if req == nil || row == nil || strings.TrimSpace(req.ActionID) == "" {
		return nil, false, nil
	}
	if req.Action != "" && strings.TrimSpace(row.ActionType) != req.Action {
		return &types.AgentAuditSearchResponse{Items: []types.AgentAuditSearchItem{}, Total: 0, Page: req.Page, PageSize: req.PageSize}, true, nil
	}
	if req.OperatorUserID != "" && nullableString(row.ActorId) != req.OperatorUserID {
		return &types.AgentAuditSearchResponse{Items: []types.AgentAuditSearchItem{}, Total: 0, Page: req.Page, PageSize: req.PageSize}, true, nil
	}
	if req.TimeFrom != "" {
		parsed, err := time.Parse(time.RFC3339, req.TimeFrom)
		if err != nil {
			return nil, false, err
		}
		if row.CreatedAt.Before(parsed) {
			return &types.AgentAuditSearchResponse{Items: []types.AgentAuditSearchItem{}, Total: 0, Page: req.Page, PageSize: req.PageSize}, true, nil
		}
	}
	if req.TimeTo != "" {
		parsed, err := time.Parse(time.RFC3339, req.TimeTo)
		if err != nil {
			return nil, false, err
		}
		if row.CreatedAt.After(parsed) {
			return &types.AgentAuditSearchResponse{Items: []types.AgentAuditSearchItem{}, Total: 0, Page: req.Page, PageSize: req.PageSize}, true, nil
		}
	}
	if req.Page > 1 {
		return &types.AgentAuditSearchResponse{Items: []types.AgentAuditSearchItem{}, Total: 1, Page: req.Page, PageSize: req.PageSize}, true, nil
	}
	actorNames, err := l.agentAuditActorNames([]*model.AuditLogs{row})
	if err != nil {
		return nil, false, err
	}
	item := mapAgentAuditSearchItem(row)
	if item.Operator.Name == "" {
		item.Operator.Name = actorNames[item.Operator.ID]
	}
	return &types.AgentAuditSearchResponse{Items: []types.AgentAuditSearchItem{item}, Total: 1, Page: req.Page, PageSize: req.PageSize}, true, nil
}

func (l *AgentMCPLogic) directRequirementScopedAuditSearchResponse(req *types.AgentAuditSearchRequest) (*types.AgentAuditSearchResponse, bool, error) {
	if req == nil || strings.TrimSpace(req.RequirementID) == "" || l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, false, nil
	}
	buildQuery := func(db *gorm.DB) (*gorm.DB, error) {
		query := db.WithContext(l.ctx).
			Table("audit_logs AS al").
			Where(`(
				al.context ->> 'requirementId' = ?
				OR (al.resource_type = 'REQUIREMENT' AND al.resource_id::text = ?)
				OR (al.resource_type = 'NODE' AND EXISTS (
					SELECT 1 FROM requirement_nodes rn
					WHERE rn.id::text = al.resource_id::text
						AND rn.requirement_id::text = ?
						AND rn.deleted_at IS NULL
				))
				OR (al.resource_type = 'WORK_ITEM' AND EXISTS (
					SELECT 1 FROM work_items wi
					WHERE wi.id::text = al.resource_id::text
						AND wi.requirement_id::text = ?
						AND wi.deleted_at IS NULL
				))
				OR (al.resource_type = 'BUG' AND EXISTS (
					SELECT 1 FROM bugs b
					WHERE b.id::text = al.resource_id::text
						AND b.requirement_id::text = ?
						AND b.deleted_at IS NULL
				))
			)`, req.RequirementID, req.RequirementID, req.RequirementID, req.RequirementID, req.RequirementID)
		if req.Action != "" {
			query = query.Where("al.action_type = ?", req.Action)
		}
		if req.OperatorUserID != "" {
			query = query.Where("al.actor_id = ?", req.OperatorUserID)
		}
		if req.TimeFrom != "" {
			parsed, err := time.Parse(time.RFC3339, req.TimeFrom)
			if err != nil {
				return nil, err
			}
			query = query.Where("al.created_at >= ?", parsed)
		}
		if req.TimeTo != "" {
			parsed, err := time.Parse(time.RFC3339, req.TimeTo)
			if err != nil {
				return nil, err
			}
			query = query.Where("al.created_at <= ?", parsed)
		}
		return query, nil
	}

	countQuery, err := buildQuery(l.svcCtx.DefaultDB)
	if err != nil {
		return nil, false, err
	}
	var total int64
	if err := countQuery.Count(&total).Error; err != nil {
		return nil, false, err
	}
	if total == 0 {
		return &types.AgentAuditSearchResponse{Items: []types.AgentAuditSearchItem{}, Total: 0, Page: req.Page, PageSize: req.PageSize}, true, nil
	}

	rowsQuery, err := buildQuery(l.svcCtx.DefaultDB)
	if err != nil {
		return nil, false, err
	}
	offset := (req.Page - 1) * req.PageSize
	var rawRows []model.AuditLogs
	if err := rowsQuery.Select("al.*").Order("al.created_at desc").Offset(offset).Limit(req.PageSize).Find(&rawRows).Error; err != nil {
		return nil, false, err
	}
	rows := make([]*model.AuditLogs, 0, len(rawRows))
	for i := range rawRows {
		rows = append(rows, &rawRows[i])
	}
	items := make([]types.AgentAuditSearchItem, 0, len(rows))
	actorNames, err := l.agentAuditActorNames(rows)
	if err != nil {
		return nil, false, err
	}
	for _, row := range rows {
		item := mapAgentAuditSearchItem(row)
		if item.Operator.Name == "" {
			item.Operator.Name = actorNames[item.Operator.ID]
		}
		items = append(items, item)
	}
	return &types.AgentAuditSearchResponse{Items: items, Total: int(total), Page: req.Page, PageSize: req.PageSize}, true, nil
}

func normalizeAgentAuditSearchRequest(req *types.AgentAuditSearchRequest) (*types.AgentAuditSearchRequest, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: request is required", ErrAgentValidation)
	}
	normalized := *req
	normalized.RequirementID = strings.TrimSpace(req.RequirementID)
	normalized.ActionID = strings.TrimSpace(req.ActionID)
	normalized.OperatorUserID = strings.TrimSpace(req.OperatorUserID)
	if normalized.OperatorUserID != "" {
		if _, err := uuid.Parse(normalized.OperatorUserID); err != nil {
			return nil, fmt.Errorf("%w: operator_user_id must be a UUID", ErrAgentValidation)
		}
	}
	normalized.Action = strings.TrimSpace(req.Action)
	if normalized.RequirementID == "" && normalized.ActionID == "" {
		return nil, fmt.Errorf("%w: requirement_id or action_id is required", ErrAgentValidation)
	}
	normalized.TimeFrom = strings.TrimSpace(req.TimeFrom)
	normalized.TimeTo = strings.TrimSpace(req.TimeTo)
	var timeFrom, timeTo time.Time
	if normalized.TimeFrom != "" {
		parsed, parseErr := time.Parse(time.RFC3339, normalized.TimeFrom)
		if parseErr != nil {
			return nil, fmt.Errorf("%w: time_from must be RFC3339", ErrAgentValidation)
		}
		timeFrom = parsed
		normalized.TimeFrom = timeFrom.UTC().Format(time.RFC3339)
	}
	if normalized.TimeTo != "" {
		parsed, parseErr := time.Parse(time.RFC3339, normalized.TimeTo)
		if parseErr != nil {
			return nil, fmt.Errorf("%w: time_to must be RFC3339", ErrAgentValidation)
		}
		timeTo = parsed
		normalized.TimeTo = timeTo.UTC().Format(time.RFC3339)
	}
	if !timeFrom.IsZero() && !timeTo.IsZero() {
		if timeFrom.After(timeTo) {
			return nil, fmt.Errorf("%w: time_from must not exceed time_to", ErrAgentValidation)
		}
		if timeTo.Sub(timeFrom) > time.Duration(agentAuditSearchMaxRangeSeconds)*time.Second {
			return nil, fmt.Errorf("%w: audit time range must not exceed 30 days", ErrAgentValidation)
		}
	}
	if normalized.Page == 0 {
		normalized.Page = 1
	}
	if normalized.Page < 1 {
		return nil, fmt.Errorf("%w: page must be at least 1", ErrAgentValidation)
	}
	if normalized.PageSize == 0 {
		normalized.PageSize = agentAuditSearchDefaultPageSize
	}
	if normalized.PageSize < 1 || normalized.PageSize > agentAuditSearchMaxPageSize {
		return nil, fmt.Errorf("%w: page_size must be between 1 and %d", ErrAgentValidation, agentAuditSearchMaxPageSize)
	}
	return &normalized, nil
}

func mapAgentAuditSearchItem(row *model.AuditLogs) types.AgentAuditSearchItem {
	if row == nil {
		return types.AgentAuditSearchItem{ChangeRecords: []types.AgentChangeRecord{}}
	}
	contextData := agentAuditContextAllowlist{}
	_ = json.Unmarshal([]byte(row.Context), &contextData)
	var rawContext map[string]interface{}
	if json.Unmarshal([]byte(row.Context), &rawContext) != nil {
		rawContext = map[string]interface{}{}
	}
	changeRecords := sanitizeAgentAuditChangeRecords(decodeStoredAgentChangeRecords(rawContext))
	source := strings.TrimSpace(contextData.SourceApp)
	if source == "" {
		source = strings.TrimSpace(contextData.Via)
	}
	return types.AgentAuditSearchItem{
		ID: row.Id, Resource: types.AgentAuditResourceRef{Type: strings.ToLower(strings.TrimSpace(row.ResourceType)), ID: nullableString(row.ResourceId)},
		Operator: types.AgentUserSummary{ID: nullableString(row.ActorId), Name: nullableString(row.ActorName)},
		Action:   row.ActionType, Time: types.FormatTime(row.CreatedAt), Source: source,
		ExecutionStatus: contextData.ExecutionStatus, ResultSummary: contextData.ResultSummary, ChangeRecords: changeRecords,
	}
}

func sanitizeAgentAuditChangeRecords(records []types.AgentChangeRecord) []types.AgentChangeRecord {
	result := make([]types.AgentChangeRecord, 0, len(records))
	for _, record := range records {
		if isSensitiveAgentAuditName(record.Field) {
			continue
		}
		record.Before = sanitizeAgentAuditValue(record.Before)
		record.After = sanitizeAgentAuditValue(record.After)
		result = append(result, record)
	}
	return result
}

func sanitizeAgentAuditValue(value any) any {
	switch current := value.(type) {
	case map[string]any:
		result := make(map[string]any, len(current))
		for key, nested := range current {
			if isSensitiveAgentAuditName(key) {
				continue
			}
			result[key] = sanitizeAgentAuditValue(nested)
		}
		return result
	case []any:
		result := make([]any, 0, len(current))
		for _, nested := range current {
			result = append(result, sanitizeAgentAuditValue(nested))
		}
		return result
	default:
		return value
	}
}

func isSensitiveAgentAuditName(name string) bool {
	parts := canonicalAgentAuditNameParts(name)
	if len(parts) == 0 {
		return false
	}
	last := parts[len(parts)-1]
	switch last {
	case "authorization", "token", "header", "headers",
		"accesstoken", "refreshtoken", "authtoken", "bearertoken", "xtoken", "confirmationtoken", "servicetoken",
		"permissionrule", "permissionrules", "rawcontext", "prevstate":
		return true
	}
	return hasAgentAuditNameSuffix(parts, "permission", "rule") ||
		hasAgentAuditNameSuffix(parts, "permission", "rules") ||
		hasAgentAuditNameSuffix(parts, "raw", "context") ||
		hasAgentAuditNameSuffix(parts, "prev", "state")
}

func canonicalAgentAuditNameParts(name string) []string {
	runes := []rune(strings.TrimSpace(name))
	parts := make([]string, 0, 4)
	current := make([]rune, 0, len(runes))
	flush := func() {
		if len(current) == 0 {
			return
		}
		parts = append(parts, string(current))
		current = current[:0]
	}
	for index, currentRune := range runes {
		if !unicode.IsLetter(currentRune) && !unicode.IsDigit(currentRune) {
			flush()
			continue
		}
		if unicode.IsUpper(currentRune) && len(current) > 0 {
			previousRune := runes[index-1]
			nextIsLower := index+1 < len(runes) && unicode.IsLower(runes[index+1])
			if unicode.IsLower(previousRune) || unicode.IsDigit(previousRune) || (unicode.IsUpper(previousRune) && nextIsLower) {
				flush()
			}
		}
		current = append(current, unicode.ToLower(currentRune))
	}
	flush()
	return parts
}

func hasAgentAuditNameSuffix(parts []string, suffix ...string) bool {
	if len(parts) < len(suffix) {
		return false
	}
	start := len(parts) - len(suffix)
	for index := range suffix {
		if parts[start+index] != suffix[index] {
			return false
		}
	}
	return true
}

// loadScopedAgentUserCandidates deliberately returns an unpaged set. Object
// scope protects visibility only; it is not an assignment-membership policy.
func (l *AgentMCPLogic) loadScopedAgentUserCandidates(req *types.AgentUserSearchRequest, applyDirectoryKeyword, keywordContains, keywordExact bool) ([]agentScopedUserCandidate, error) {
	if allowed, err := l.agentUserScopeAllowed(req.ProjectID, req.SpaceID); err != nil {
		return nil, err
	} else if !allowed {
		return []agentScopedUserCandidate{}, nil
	}
	keyword := ""
	if applyDirectoryKeyword {
		keyword = req.Keyword
	}
	directory, err := l.lifecycle.ListUsers(&types.LifecycleUsersQuery{
		Keyword: keyword, KeywordContains: keywordContains, KeywordExact: keywordExact, RoleKey: req.RoleKey, Status: req.Status,
	})
	if err != nil {
		return nil, err
	}
	candidates := make([]agentScopedUserCandidate, 0, len(directory.List))
	for _, user := range directory.List {
		roles := make([]types.AgentUserRoleSummary, 0, len(user.Roles))
		for _, role := range user.Roles {
			roles = append(roles, types.AgentUserRoleSummary{RoleID: role.RoleID, RoleKey: role.RoleKey})
		}
		candidates = append(candidates, agentScopedUserCandidate{
			userKey: user.UserKey,
			item: types.AgentUserSearchItem{
				ID: user.ID, Name: user.Username, Department: user.Department,
				Roles: roles, Assignable: true,
			},
		})
	}
	return candidates, nil
}

func normalizeAgentUserSearchRequest(req *types.AgentUserSearchRequest) (*types.AgentUserSearchRequest, error) {
	if req == nil || strings.TrimSpace(req.Keyword) == "" {
		return nil, fmt.Errorf("%w: keyword is required", ErrAgentValidation)
	}
	normalized := *req
	normalized.Keyword = strings.TrimSpace(req.Keyword)
	normalized.ProjectID = strings.TrimSpace(req.ProjectID)
	normalized.SpaceID = strings.TrimSpace(req.SpaceID)
	normalized.RoleKey = strings.TrimSpace(req.RoleKey)
	normalized.Status = strings.ToUpper(strings.TrimSpace(req.Status))
	if normalized.Status == "" {
		normalized.Status = "ACTIVE"
	}
	if normalized.Status != "ACTIVE" && normalized.Status != "INACTIVE" {
		return nil, fmt.Errorf("%w: status must be ACTIVE or INACTIVE", ErrAgentValidation)
	}
	if normalized.Page == 0 {
		normalized.Page = 1
	}
	if normalized.Page < 1 {
		return nil, fmt.Errorf("%w: page must be at least 1", ErrAgentValidation)
	}
	if normalized.PageSize == 0 {
		normalized.PageSize = agentUserSearchDefaultPageSize
	}
	if normalized.PageSize < 1 || normalized.PageSize > agentUserSearchMaxPageSize {
		return nil, fmt.Errorf("%w: page_size must be between 1 and %d", ErrAgentValidation, agentUserSearchMaxPageSize)
	}
	return &normalized, nil
}

func (l *AgentMCPLogic) agentUserScopeAllowed(projectID, spaceID string) (bool, error) {
	if projectID == "" && spaceID == "" {
		return true, nil
	}
	requestedSpaceID := spaceID
	if projectID != "" {
		if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
			return false, fmt.Errorf("database not configured")
		}
		var projectSpaceID string
		result := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("projects").Select("space_id").Where("id = ? AND deleted_at IS NULL", projectID).Scan(&projectSpaceID)
		if result.Error != nil {
			return false, result.Error
		}
		if strings.TrimSpace(projectSpaceID) == "" || (spaceID != "" && projectSpaceID != spaceID) {
			return false, nil
		}
		requestedSpaceID = projectSpaceID
	}
	if scope, ok := ctxkey.GetListScope(l.ctx); ok && requestedSpaceID != "" {
		for _, allowedSpaceID := range scope.SpaceIDs {
			if strings.TrimSpace(allowedSpaceID) == requestedSpaceID {
				return true, nil
			}
		}
		return false, nil
	}
	return true, nil
}

func (l *AgentMCPLogic) resolveAgentUsers(query string, req *types.AgentEntityResolveRequest, scopedRequirement *model.Requirements) ([]agentResolutionCandidate, error) {
	if candidates, used, err := l.directResolveAgentUsers(query, req, scopedRequirement); err != nil {
		return nil, err
	} else if used {
		return candidates, nil
	}
	users, err := l.loadScopedAgentUserCandidates(&types.AgentUserSearchRequest{
		Keyword: query, ProjectID: strings.TrimSpace(req.ProjectID), SpaceID: strings.TrimSpace(req.SpaceID),
		Status: "ACTIVE", Page: 1, PageSize: agentUserSearchMaxPageSize,
	}, true, false, true)
	if err != nil {
		return nil, err
	}
	if len(users) == 0 {
		users, err = l.loadScopedAgentUserCandidates(&types.AgentUserSearchRequest{
			Keyword: query, ProjectID: strings.TrimSpace(req.ProjectID), SpaceID: strings.TrimSpace(req.SpaceID),
			Status: "ACTIVE", Page: 1, PageSize: agentUserSearchMaxPageSize,
		}, true, true, false)
		if err != nil {
			return nil, err
		}
	}
	candidates := make([]agentResolutionCandidate, 0, len(users))
	for _, user := range users {
		tier := agentEntityMatchTier(query, user.item.ID, []string{user.userKey, user.item.Name}, []string{user.item.Department})
		if tier == agentMatchNone {
			continue
		}
		candidate := types.AgentEntityCandidate{
			EntityType: "user", ID: user.item.ID, DisplayName: user.item.Name, SecondaryText: user.item.Department,
		}
		if scopedRequirement != nil {
			candidate.Parent = &types.AgentObjectRef{ID: scopedRequirement.Id, Name: scopedRequirement.Title}
		} else if projectID := strings.TrimSpace(req.ProjectID); projectID != "" {
			candidate.Parent = &types.AgentObjectRef{ID: projectID}
		} else if spaceID := strings.TrimSpace(req.SpaceID); spaceID != "" {
			candidate.Parent = &types.AgentObjectRef{ID: spaceID}
		}
		candidates = append(candidates, agentResolutionCandidate{value: candidate, tier: tier})
	}
	return candidates, nil
}

func (l *AgentMCPLogic) agentRequirementMemberIDs(requirement *model.Requirements) (map[string]struct{}, error) {
	if l.requirementMemberIDsLoader != nil {
		return l.requirementMemberIDsLoader(requirement)
	}
	contextResult, err := l.GetRequirementContext(requirement.Id, []string{"members"})
	if err != nil {
		return nil, err
	}
	memberIDs := map[string]struct{}{}
	for _, group := range contextResult.Members {
		for _, user := range group.Users {
			memberIDs[user.ID] = struct{}{}
		}
	}
	return memberIDs, nil
}

// agentRequirementContextOptInSections 是"要显式点名才给"的需求级分段。
// 它们**不进** agentRequirementContextSectionNames——那份清单在 include_sections
// 留空时会被整体选中，把按需分段放进去等于让每次调用都多付一份上下文。
var agentRequirementContextOptInSections = map[string]struct{}{
	agentRequirementContextSectionExtended: {},
}

func normalizeAgentRequirementContextSections(sections []string) (map[string]bool, error) {
	selected := make(map[string]bool, len(agentRequirementContextSectionNames))
	if len(sections) == 0 {
		for _, section := range agentRequirementContextSectionNames {
			selected[section] = true
		}
		return selected, nil
	}
	allowed := make(map[string]struct{}, len(agentRequirementContextSectionNames)+len(agentRequirementContextOptInSections))
	for _, section := range agentRequirementContextSectionNames {
		allowed[section] = struct{}{}
	}
	for section := range agentRequirementContextOptInSections {
		allowed[section] = struct{}{}
	}
	for _, raw := range sections {
		section := strings.TrimSpace(raw)
		if _, ok := allowed[section]; !ok {
			return nil, fmt.Errorf("%w: include_sections contains unsupported section %q", ErrAgentValidation, section)
		}
		selected[section] = true
	}
	return selected, nil
}

func (l *AgentMCPLogic) loadRequirementContextSections(requirementID string, sections []string, result *types.AgentRequirementContextResponse) error {
	selected, err := normalizeAgentRequirementContextSections(sections)
	if err != nil {
		return err
	}
	if l == nil || l.svcCtx == nil || result == nil {
		return fmt.Errorf("requirement context reader is not configured")
	}

	if selected[agentRequirementContextSectionNodes] {
		rows, used, err := l.directRequirementContextNodes(requirementID)
		if err != nil {
			return err
		}
		if !used {
			if l.svcCtx.RequirementNodesModel == nil {
				return fmt.Errorf("requirement nodes model is not configured")
			}
			rows, err = l.svcCtx.RequirementNodesModel.FindByRequirement(l.ctx, requirementID)
			if err != nil {
				return err
			}
		}
		result.Nodes = make([]types.AgentNodeSummary, 0, len(rows))
		phaseCodes := make(map[string]string, len(result.Phases))
		for _, phase := range result.Phases {
			phaseCodes[phase.ID] = phase.Code
		}
		// T38 补漏：nodes[] 与 phases[].cards 用同一份可见性规则过滤（!193 只过滤了 cards，
		// 漏了这条供数路径，导致数据修好后模型仍能从 nodes[] 看到未启用角色的节点）。
		// activeRoleKeys 取不到时退化为不过滤，与 cards 的容错取向一致。
		activeRoleKeys := loadRequirementActiveRoleKeys(l.ctx, l.svcCtx.DefaultDB, requirementID)
		roleKeyByID := loadRoleKeysByID(l.ctx, l.svcCtx.DefaultDB, requirementNodeRoleIDs(rows))
		for _, row := range rows {
			if activeRoleKeys != nil &&
				!ShouldShowFlowCardByRoleKeys(row.SkipTaskGeneration, requirementNodeRoleKeys(row, roleKeyByID), activeRoleKeys) {
				continue
			}
			result.Nodes = append(result.Nodes, mapAgentNodeSummary(row, phaseCodes[row.RequirementPhaseId]))
		}
	}

	var workItems []*model.WorkItems
	if selected[agentRequirementContextSectionWorkItems] || selected[agentRequirementContextSectionBlockers] {
		used := false
		workItems, used, err = l.directRequirementContextWorkItems(requirementID)
		if err != nil {
			return err
		}
		if !used {
			if l.svcCtx.WorkItemsModel == nil {
				return fmt.Errorf("work items model is not configured")
			}
			workItems, err = l.svcCtx.WorkItemsModel.FindList(l.ctx, model.WorkItemsFilter{RequirementID: requirementID}, 0, agentRequirementContextMaxWorkItems+1)
			if err != nil {
				return err
			}
		}
		if len(workItems) > agentRequirementContextMaxWorkItems {
			return fmt.Errorf("%w: requirement context contains more than %d work items", ErrAgentResponseTooLarge, agentRequirementContextMaxWorkItems)
		}
	}
	if selected[agentRequirementContextSectionWorkItems] {
		names, err := l.agentWorkItemAssigneeNames(workItems)
		if err != nil {
			return err
		}
		result.WorkItems = make([]types.AgentWorkItemSummary, 0, len(workItems))
		for _, row := range workItems {
			item := mapAgentWorkItemSummary(row)
			item.AssigneeName = names[item.AssigneeUserID]
			result.WorkItems = append(result.WorkItems, item)
		}
		l.fillAgentWorkItemSummaryNos(result.WorkItems)
	}
	if selected[agentRequirementContextSectionBlockers] {
		result.Blockers, err = l.loadAgentRequirementBlockers(requirementID, workItems)
		if err != nil {
			return err
		}
	}

	if selected[agentRequirementContextSectionRecentChanges] {
		rows, used, err := l.directRequirementContextRecentChanges(requirementID)
		if err != nil {
			return err
		}
		if !used {
			if l.svcCtx.AuditLogsModel == nil {
				return fmt.Errorf("audit logs model is not configured")
			}
			rows, err = l.svcCtx.AuditLogsModel.FindList(l.ctx, model.AuditLogsFilter{
				RequirementID: requirementID,
			}, 0, agentRequirementContextRecentChangesLimit)
			if err != nil {
				return err
			}
		}
		if len(rows) > agentRequirementContextRecentChangesLimit {
			rows = rows[:agentRequirementContextRecentChangesLimit]
		}
		result.RecentChanges = make([]types.AgentAuditSummary, 0, len(rows))
		actorNames, err := l.agentAuditActorNames(rows)
		if err != nil {
			return err
		}
		for _, row := range rows {
			summary := mapAgentAuditSummary(row)
			if summary.ActorName == "" {
				summary.ActorName = actorNames[summary.ActorID]
			}
			result.RecentChanges = append(result.RecentChanges, summary)
		}
	}
	return nil
}

func (l *AgentMCPLogic) directRequirementContextMembers(requirementID string) ([]types.AgentRoleMembers, bool, error) {
	if strings.TrimSpace(requirementID) == "" || l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, false, nil
	}

	type memberRow struct {
		RoleID     string `gorm:"column:role_id"`
		RoleKey    string `gorm:"column:role_key"`
		RoleName   string `gorm:"column:role_name"`
		MemberType string `gorm:"column:member_type"`
		Department string `gorm:"column:department"`
		UserID     string `gorm:"column:user_id"`
		Username   string `gorm:"column:username"`
	}
	var rows []memberRow
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("requirement_participants AS rp").
		Select(`r.id AS role_id, r.role_key, r.name AS role_name,
			coalesce(rp.member_type, '') AS member_type,
			coalesce(u.department, '') AS department,
			u.id AS user_id, u.username,
			r.sort_order AS role_sort_order,
			rp.sort_order AS participant_sort_order`).
		Joins("JOIN roles r ON r.id = rp.role_id AND r.deleted_at IS NULL").
		Joins("JOIN users u ON u.id = rp.user_id AND u.deleted_at IS NULL").
		Where("rp.requirement_id = ? AND rp.deleted_at IS NULL", requirementID).
		Order("r.sort_order asc, r.role_key asc, upper(coalesce(rp.member_type, '')) asc, rp.sort_order asc, rp.created_at asc").
		Find(&rows).Error
	if err != nil {
		return nil, false, err
	}

	type groupData struct {
		item types.AgentRoleMembers
	}
	groups := make(map[string]*groupData)
	ordered := make([]*groupData, 0, len(rows))
	for _, row := range rows {
		groupKey := strings.ToUpper(strings.TrimSpace(row.RoleKey)) + "|" + normalizeRequirementMemberType(row.MemberType)
		group := groups[groupKey]
		if group == nil {
			group = &groupData{item: types.AgentRoleMembers{
				RoleID:   row.RoleID,
				RoleKey:  row.RoleKey,
				RoleName: row.RoleName,
				Users:    []types.AgentUserSummary{},
			}}
			groups[groupKey] = group
			ordered = append(ordered, group)
		}
		group.item.Users = append(group.item.Users, types.AgentUserSummary{
			ID:         row.UserID,
			Name:       row.Username,
			Department: row.Department,
		})
	}

	var extraRow struct {
		Extra string `gorm:"column:extra"`
	}
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("requirements").
		Select("extra").
		Where("id = ? AND deleted_at IS NULL", requirementID).
		Take(&extraRow).Error; err != nil {
		return nil, false, err
	}

	extra := lifecycleRequirementExtra{Members: defaultLifecycleMembers(), Cards: defaultLifecycleCards()}
	if _, err := parseExtraBucket(extraRow.Extra, &extra); err != nil {
		// requirement_participants is the canonical member source. Legacy extra is
		// only a compatibility fallback, so malformed legacy data must not make an
		// otherwise valid member context unreadable. When no canonical members
		// exist, preserve the legacy path's parse-error behavior.
		if len(ordered) == 0 {
			return nil, false, err
		}
		result := make([]types.AgentRoleMembers, 0, len(ordered))
		for _, group := range ordered {
			if group != nil {
				result = append(result, group.item)
			}
		}
		return result, true, nil
	}
	extra = normalizeLifecycleRequirementExtra(extra, false)
	if len(extra.Members) > 0 {
		extraMembers := make(map[string][]string, len(extra.Members))
		for _, member := range extra.Members {
			roleKey := strings.ToUpper(strings.TrimSpace(member.RoleKey))
			if roleKey == "" {
				continue
			}
			userIDs := make([]string, 0, len(member.Users))
			for _, userID := range member.Users {
				userID = strings.TrimSpace(userID)
				if userID != "" {
					userIDs = append(userIDs, userID)
				}
			}
			extraMembers[roleKey] = userIDs
		}
		for _, group := range ordered {
			roleKey := strings.ToUpper(strings.TrimSpace(group.item.RoleKey))
			if len(group.item.Users) == 0 && len(extraMembers[roleKey]) > 0 {
				group.item.Users = make([]types.AgentUserSummary, 0, len(extraMembers[roleKey]))
				for _, userID := range extraMembers[roleKey] {
					group.item.Users = append(group.item.Users, types.AgentUserSummary{ID: userID})
				}
			}
			delete(extraMembers, roleKey)
		}
		for _, member := range extra.Members {
			roleKey := strings.ToUpper(strings.TrimSpace(member.RoleKey))
			if roleKey == "" {
				continue
			}
			userIDs, ok := extraMembers[roleKey]
			if !ok {
				continue
			}
			users := make([]types.AgentUserSummary, 0, len(userIDs))
			for _, userID := range userIDs {
				users = append(users, types.AgentUserSummary{ID: userID})
			}
			ordered = append(ordered, &groupData{item: types.AgentRoleMembers{
				RoleKey: member.RoleKey,
				Users:   users,
			}})
			delete(extraMembers, roleKey)
		}
	}

	result := make([]types.AgentRoleMembers, 0, len(ordered))
	for _, group := range ordered {
		if group == nil {
			continue
		}
		result = append(result, group.item)
	}
	return result, true, nil
}

// resolveAgentRequirementBusiness（T49，BUG-1774）：需求的"业务线"对 Agent 来说以主导业务线
// （lead_business_id）为准，发起业务线（business_id）是另一个独立字段（T22 时代辨析过）。
// Agent 建需求时会把两者同时写成同一个值（见 CreateRequirement），但产品页面手工建的需求
// 两者可能不同——REQ-1870 即如此：主导=技术基建、发起=空。改之前这里一直读的是发起业务线，
// 主导业务线有值也会被判定成"业务线为空"，模型因此对已有主导业务线的需求误发确认追问
// （BUG-1774）。主导为空时退回发起，兼容两者不一致的历史数据与只填了发起的边缘情况。
func resolveAgentRequirementBusiness(businessID, businessName, leadBusinessID, leadBusinessName string) types.AgentObjectRef {
	if strings.TrimSpace(leadBusinessID) != "" {
		return types.AgentObjectRef{ID: leadBusinessID, Name: leadBusinessName}
	}
	return types.AgentObjectRef{ID: businessID, Name: businessName}
}

func (l *AgentMCPLogic) directRequirementContextBase(requirementID string) (*types.AgentRequirementContextResponse, bool, error) {
	if strings.TrimSpace(requirementID) == "" || l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, false, nil
	}

	type summaryRow struct {
		ID               string       `gorm:"column:id"`
		RequirementNo    string       `gorm:"column:requirement_no"`
		Title            string       `gorm:"column:title"`
		Description      string       `gorm:"column:description"`
		Summary          string       `gorm:"column:summary"`
		Priority         string       `gorm:"column:priority"`
		Status           string       `gorm:"column:status"`
		CurrentPhase     string       `gorm:"column:current_phase_code"`
		ProjectID        string       `gorm:"column:project_id"`
		ProjectName      string       `gorm:"column:project_name"`
		SpaceID          string       `gorm:"column:space_id"`
		SpaceName        string       `gorm:"column:space_name"`
		BusinessID       string       `gorm:"column:business_id"`
		BusinessName     string       `gorm:"column:business_name"`
		LeadBusinessID   string       `gorm:"column:lead_business_id"`
		LeadBusinessName string       `gorm:"column:lead_business_name"`
		OwnerUserID      string       `gorm:"column:owner_user_id"`
		ExpectedGoLive   sql.NullTime `gorm:"column:expected_go_live"`
		CreatorID        string       `gorm:"column:creator_id"`
		CreatorName      string       `gorm:"column:creator_name"`
		UpdatedAt        time.Time    `gorm:"column:updated_at"`
	}
	var summary summaryRow
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("requirements AS r").
		Select(`r.id, r.requirement_no, r.title, coalesce(r.description, '') AS description, coalesce(r.summary, '') AS summary,
			r.priority, r.status, r.current_phase_code,
			coalesce(r.project_id::text, '') AS project_id,
			coalesce(p.name, '') AS project_name,
			coalesce(p.space_id::text, '') AS space_id,
			coalesce(s.name, '') AS space_name,
			coalesce(r.business_id::text, '') AS business_id,
			coalesce(br.name, '') AS business_name,
			coalesce(r.lead_business_id::text, '') AS lead_business_id,
			coalesce(lb.name, '') AS lead_business_name,
			coalesce(r.pm_user_id::text, '') AS owner_user_id,
			r.expected_release_at AS expected_go_live,
			coalesce(uc.id::text, upm.id::text, '') AS creator_id,
			coalesce(uc.username, upm.username, '') AS creator_name,
			r.updated_at`).
		Joins("LEFT JOIN projects p ON p.id = r.project_id AND p.deleted_at IS NULL").
		Joins("LEFT JOIN spaces s ON s.id = p.space_id AND s.deleted_at IS NULL").
		Joins("LEFT JOIN business br ON br.id = r.business_id AND br.deleted_at IS NULL").
		Joins("LEFT JOIN business lb ON lb.id = r.lead_business_id AND lb.deleted_at IS NULL").
		Joins("LEFT JOIN users uc ON uc.id = r.created_by AND uc.deleted_at IS NULL").
		Joins("LEFT JOIN users upm ON upm.id = r.pm_user_id AND upm.deleted_at IS NULL").
		Where("r.id = ? AND r.deleted_at IS NULL", requirementID).
		Take(&summary).Error; err != nil {
		return nil, false, err
	}

	type phaseRow struct {
		ID              string  `gorm:"column:id"`
		PhaseCode       string  `gorm:"column:phase_code"`
		PhaseName       string  `gorm:"column:phase_name"`
		Status          string  `gorm:"column:status"`
		ProgressPercent float64 `gorm:"column:progress_percent"`
	}
	var phaseRows []phaseRow
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("requirement_phases AS rp").
		Select("rp.id, rp.phase_code, rp.phase_name, rp.status, rp.progress_percent").
		Where("rp.requirement_id = ? AND rp.deleted_at IS NULL", requirementID).
		Order("rp.phase_order asc, rp.id asc").
		Find(&phaseRows).Error; err != nil {
		return nil, false, err
	}

	expectedGoLive := ""
	if value := nullableTimeToDateString(summary.ExpectedGoLive.Time, summary.ExpectedGoLive.Valid); value != nil {
		expectedGoLive = strings.TrimSpace(*value)
	}
	result := &types.AgentRequirementContextResponse{
		Requirement: types.AgentRequirementSummary{
			ID:               summary.ID,
			RequirementNo:    summary.RequirementNo,
			Title:            summary.Title,
			Description:      summary.Description,
			Summary:          summary.Summary,
			Priority:         summary.Priority,
			Status:           string(requirementStatusToLifecycle(summary.Status)),
			CurrentPhaseCode: summary.CurrentPhase,
			Project:          types.AgentObjectRef{ID: summary.ProjectID, Name: summary.ProjectName},
			Space:            types.AgentObjectRef{ID: summary.SpaceID, Name: summary.SpaceName},
			Business:         resolveAgentRequirementBusiness(summary.BusinessID, summary.BusinessName, summary.LeadBusinessID, summary.LeadBusinessName),
			OwnerUserID:      summary.OwnerUserID,
			ExpectedGoLive:   expectedGoLive,
			Creator:          types.AgentObjectRef{ID: summary.CreatorID, Name: summary.CreatorName},
			UpdatedAt:        types.FormatTime(summary.UpdatedAt),
			Version:          summary.UpdatedAt.UTC().Format(time.RFC3339Nano),
		},
		Members:       []types.AgentRoleMembers{},
		Phases:        make([]types.AgentPhaseSummary, 0, len(phaseRows)),
		Nodes:         []types.AgentNodeSummary{},
		WorkItems:     []types.AgentWorkItemSummary{},
		Blockers:      []types.AgentBlocker{},
		RecentChanges: []types.AgentAuditSummary{},
	}
	phaseIndex := make(map[string]int, len(phaseRows))
	for _, row := range phaseRows {
		phaseIndex[row.ID] = len(result.Phases)
		result.Phases = append(result.Phases, types.AgentPhaseSummary{
			ID:              row.ID,
			Code:            row.PhaseCode,
			Name:            row.PhaseName,
			Status:          strings.ToLower(strings.TrimSpace(row.Status)),
			ProgressPercent: row.ProgressPercent,
			Cards:           []types.AgentCardSummary{},
		})
	}

	type cardRow struct {
		ID                 string `gorm:"column:id"`
		RequirementPhase   string `gorm:"column:requirement_phase_id"`
		NodeCode           string `gorm:"column:node_code"`
		Title              string `gorm:"column:title"`
		Status             string `gorm:"column:status"`
		RoleKey            string `gorm:"column:role_key"`
		SkipTaskGeneration bool   `gorm:"column:skip_task_generation"`
		HasTaskRules       bool   `gorm:"column:has_task_rules"`
	}
	// 多取 role_key 与 skip_task_generation 两列，是为了在这一层就按需求实际启用的角色
	// 过滤掉不适用的节点——判定规则见 requirement_flow_visibility.go。
	// LEFT JOIN 而不是 INNER：节点的 role_id 可能为空，那种卡片按规则 4 会被判不可见，
	// 用 INNER 会让它直接从结果里消失，两者结果一样但 LEFT JOIN 更好排查。
	var cardRows []cardRow
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("requirement_nodes AS rn").
		Select("rn.id, rn.requirement_phase_id, rn.node_code, rn.title, rn.status, rn.skip_task_generation, (rn.default_task_rules IS NOT NULL AND rn.default_task_rules <> 'null'::jsonb) AS has_task_rules, COALESCE(ro.role_key, '') AS role_key").
		Joins("LEFT JOIN roles ro ON ro.id = rn.role_id").
		Where("rn.requirement_id = ? AND rn.deleted_at IS NULL", requirementID).
		Order("rn.requirement_phase_id asc, rn.sort_order asc, rn.id asc").
		Find(&cardRows).Error; err != nil {
		return nil, false, err
	}

	// 需求的活跃角色集合：Agent 链路与前端页面共用同一份判定（见 requirement_flow_visibility.go）。
	// 取不到就退化成"不过滤"——宁可多给模型几个节点，也不能因为一次查询失败就把整条流程藏空。
	activeRoleKeys := loadRequirementActiveRoleKeys(l.ctx, l.svcCtx.DefaultDB, requirementID)
	for _, row := range cardRows {
		index, ok := phaseIndex[row.RequirementPhase]
		if !ok {
			continue
		}
		// 用户没启用的角色对应的节点不进 payload：模型看不到它，就不会把卡点算到
		// 一个这条需求上根本不存在的节点上（2026-08-20 REQ-1861 实测踩过）。
		if activeRoleKeys != nil && !row.HasTaskRules &&
			!ShouldShowFlowCardByRoleKeys(row.SkipTaskGeneration, []string{row.RoleKey}, activeRoleKeys) {
			continue
		}
		code := strings.TrimSpace(row.NodeCode)
		if code == "" {
			code = row.ID
		}
		result.Phases[index].Cards = append(result.Phases[index].Cards, types.AgentCardSummary{
			ID:     row.ID,
			Code:   code,
			Name:   row.Title,
			Status: string(requirementNodeStatusToLifecycle(row.Status)),
		})
	}
	// requirement_phases.status 是建需求时写一次的死字段（永远停在 phase_order=1 → ACTIVE、
	// 其余 PENDING），直接吐给 agent 会让模型把早已完成的阶段说成"进行中"、把当前阶段说成
	// "待开始"，并据此算错卡点。T34 已在 lifecycle_detail 那条链路按卡片实际状态派生，但这条
	// 直连快路径当时没被覆盖到，于是同一份 payload 里 phases[].status 与 cards[].status 自相
	// 矛盾。这里复用同一份派生规则补齐。phaseRows 已按 phase_order 升序取出，可顺序推进。
	sawUnfinishedPhase := false
	for i := range result.Phases {
		cardStatuses := make([]string, 0, len(result.Phases[i].Cards))
		for _, card := range result.Phases[i].Cards {
			cardStatuses = append(cardStatuses, card.Status)
		}
		result.Phases[i].Status = strings.ToLower(derivePhaseStatusFromCardStatuses(cardStatuses, &sawUnfinishedPhase))
	}
	return result, true, nil
}

// agentRequirementTags 读这条需求当前挂着的标签。
//
// **读不到就返回空切片，不让整个 context 失败**：标签是补充信息，为它把一次
// 需求详情读崩，比少一个字段糟得多。仓库未配置时同理（部分单测不注入 TagRepo）。
func (l *AgentMCPLogic) agentRequirementTags(requirementID string) []types.AgentRequirementTag {
	out := make([]types.AgentRequirementTag, 0)
	if l == nil || l.svcCtx == nil || l.svcCtx.RequirementTagRepo == nil {
		return out
	}
	rows, err := l.svcCtx.RequirementTagRepo.ListByRequirementID(l.ctx, requirementID)
	if err != nil {
		return out
	}
	for _, row := range rows {
		out = append(out, types.AgentRequirementTag{
			Name: row.Name,
			Code: row.Code,
			Kind: row.Kind,
		})
	}
	return out
}

func (l *AgentMCPLogic) directRequirementContextNodes(requirementID string) ([]*model.RequirementNodes, bool, error) {
	if strings.TrimSpace(requirementID) == "" || l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, false, nil
	}
	var rawRows []model.RequirementNodes
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("requirement_nodes AS rn").
		Select(`rn.id, rn.requirement_id, rn.requirement_phase_id, rn.role_id, rn.assignee_user_id,
			rn.node_code, rn.title, rn.description, rn.status, rn.sort_order, rn.can_skip,
			rn.planned_start_at, rn.planned_end_at, rn.started_at, rn.completed_at, rn.updated_at`).
		Where("rn.requirement_id = ? AND rn.deleted_at IS NULL", requirementID).
		Order("rn.requirement_phase_id asc, rn.sort_order asc").
		Find(&rawRows).Error
	if err != nil {
		return nil, false, err
	}
	rows := make([]*model.RequirementNodes, 0, len(rawRows))
	for i := range rawRows {
		rows = append(rows, &rawRows[i])
	}
	return rows, true, nil
}

func (l *AgentMCPLogic) directRequirementContextWorkItems(requirementID string) ([]*model.WorkItems, bool, error) {
	if strings.TrimSpace(requirementID) == "" || l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, false, nil
	}
	var rawRows []model.WorkItems
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("work_items AS wi").
		Select(`wi.id, wi.requirement_id, wi.requirement_node_id, wi.work_item_type, wi.title,
			wi.assignee_user_id, wi.status, wi.planned_start_at, wi.planned_end_at,
			wi.estimate_days, wi.started_at, wi.completed_at, wi.updated_at`).
		Where("wi.requirement_id = ? AND wi.deleted_at IS NULL", requirementID).
		Order("wi.created_at asc, wi.id asc").
		Limit(agentRequirementContextMaxWorkItems + 1).
		Find(&rawRows).Error
	if err != nil {
		return nil, false, err
	}
	rows := make([]*model.WorkItems, 0, len(rawRows))
	for i := range rawRows {
		rows = append(rows, &rawRows[i])
	}
	return rows, true, nil
}

func (l *AgentMCPLogic) directRequirementContextRecentChanges(requirementID string) ([]*model.AuditLogs, bool, error) {
	if strings.TrimSpace(requirementID) == "" || l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, false, nil
	}
	query := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("audit_logs AS al").
		Where(`(
			al.context ->> 'requirementId' = ?
			OR (al.resource_type = 'REQUIREMENT' AND al.resource_id::text = ?)
			OR (al.resource_type = 'NODE' AND EXISTS (
				SELECT 1 FROM requirement_nodes rn
				WHERE rn.id::text = al.resource_id::text
					AND rn.requirement_id::text = ?
					AND rn.deleted_at IS NULL
			))
			OR (al.resource_type = 'WORK_ITEM' AND EXISTS (
				SELECT 1 FROM work_items wi
				WHERE wi.id::text = al.resource_id::text
					AND wi.requirement_id::text = ?
					AND wi.deleted_at IS NULL
			))
			OR (al.resource_type = 'BUG' AND EXISTS (
				SELECT 1 FROM bugs b
				WHERE b.id::text = al.resource_id::text
					AND b.requirement_id::text = ?
					AND b.deleted_at IS NULL
			))
		)`, requirementID, requirementID, requirementID, requirementID, requirementID).
		Order("al.created_at desc").
		Limit(agentRequirementContextRecentChangesLimit)
	var rawRows []model.AuditLogs
	if err := query.Select("al.*").Find(&rawRows).Error; err != nil {
		return nil, false, err
	}
	rows := make([]*model.AuditLogs, 0, len(rawRows))
	for i := range rawRows {
		rows = append(rows, &rawRows[i])
	}
	return rows, true, nil
}

func mapAgentNodeSummary(row *model.RequirementNodes, phaseCode string) types.AgentNodeSummary {
	if row == nil {
		return types.AgentNodeSummary{}
	}
	return types.AgentNodeSummary{
		ID:             row.Id,
		Code:           row.NodeCode,
		Title:          row.Title,
		Description:    nullableString(row.Description),
		PhaseID:        row.RequirementPhaseId,
		PhaseCode:      phaseCode,
		RoleID:         row.RoleId,
		AssigneeUserID: nullableString(row.AssigneeUserId),
		Status:         row.Status,
		StatusLabel:    agentNodeStatusLabel(row.Status),
		SortOrder:      row.SortOrder,
		CanSkip:        row.CanSkip,
		PlannedStartAt: types.FormatTimePtr(row.PlannedStartAt.Time),
		PlannedEndAt:   types.FormatTimePtr(row.PlannedEndAt.Time),
		StartedAt:      types.FormatTimePtr(row.StartedAt.Time),
		CompletedAt:    types.FormatTimePtr(row.CompletedAt.Time),
		UpdatedAt:      types.FormatTime(row.UpdatedAt),
	}
}

func mapAgentWorkItemSummary(row *model.WorkItems) types.AgentWorkItemSummary {
	if row == nil {
		return types.AgentWorkItemSummary{}
	}
	var estimateDays *float64
	if row.EstimateDays.Valid {
		if value, err := strconv.ParseFloat(row.EstimateDays.String, 64); err == nil {
			estimateDays = &value
		}
	}
	return types.AgentWorkItemSummary{
		ID:               row.Id,
		RequirementID:    row.RequirementId,
		NodeID:           row.RequirementNodeId,
		Type:             row.WorkItemType,
		Title:            row.Title,
		AssigneeUserID:   nullableString(row.AssigneeUserId),
		Status:           row.Status,
		StatusLabel:      agentWorkItemStatusLabel(row.Status),
		PlannedStartAt:   types.FormatTimePtr(row.PlannedStartAt.Time),
		PlannedEndAt:     types.FormatTimePtr(row.PlannedEndAt.Time),
		PlannedStartDate: agentWorkItemScheduleDate(row.PlannedStartAt),
		PlannedEndDate:   agentWorkItemScheduleDate(row.PlannedEndAt),
		EstimateDays:     estimateDays,
		StartedAt:        types.FormatTimePtr(row.StartedAt.Time),
		CompletedAt:      types.FormatTimePtr(row.CompletedAt.Time),
		UpdatedAt:        types.FormatTime(row.UpdatedAt),
	}
}

func mapAgentAuditSummary(row *model.AuditLogs) types.AgentAuditSummary {
	if row == nil {
		return types.AgentAuditSummary{}
	}
	return types.AgentAuditSummary{
		ID:         row.Id,
		ActionType: row.ActionType,
		ActorID:    nullableString(row.ActorId),
		ActorName:  nullableString(row.ActorName),
		CreatedAt:  types.FormatTime(row.CreatedAt),
	}
}

func (l *AgentMCPLogic) agentAuditActorNames(rows []*model.AuditLogs) (map[string]string, error) {
	names := map[string]string{}
	if l == nil || l.svcCtx == nil || l.svcCtx.UsersModel == nil {
		return names, nil
	}
	missing := map[string]struct{}{}
	for _, row := range rows {
		if row == nil || strings.TrimSpace(nullableString(row.ActorName)) != "" {
			continue
		}
		if actorID := strings.TrimSpace(nullableString(row.ActorId)); actorID != "" {
			missing[actorID] = struct{}{}
		}
	}
	if len(missing) == 0 {
		return names, nil
	}
	users, err := l.svcCtx.UsersModel.FindByIDs(l.ctx, mapKeys(missing))
	if err != nil {
		return nil, err
	}
	for _, user := range users {
		if user != nil {
			names[strings.TrimSpace(user.Id)] = strings.TrimSpace(user.Username)
		}
	}
	return names, nil
}

func (l *AgentMCPLogic) loadAgentRequirementBlockers(requirementID string, workItems []*model.WorkItems) ([]types.AgentBlocker, error) {
	if blockers, used, err := l.directRequirementContextBlockers(requirementID, workItems); err != nil {
		return nil, err
	} else if used {
		return blockers, nil
	}
	result := []types.AgentBlocker{}
	seen := map[string]struct{}{}
	workItemService := NewWorkItemService(l.ctx, l.svcCtx)
	for _, workItem := range workItems {
		if workItem == nil {
			continue
		}
		if workItem.WorkItemType == "bug" || workItem.Status == "completed" || workItem.Status == "skipped" {
			continue
		}
		_, blockedBy, err := workItemService.ComputeReadiness(workItem)
		if err != nil {
			return nil, err
		}
		for _, blocker := range mapAgentBlockers(workItem, blockedBy) {
			result = appendUniqueAgentBlocker(result, seen, blocker)
		}
	}
	return result, nil
}

func (l *AgentMCPLogic) directRequirementContextBlockers(requirementID string, workItems []*model.WorkItems) ([]types.AgentBlocker, bool, error) {
	if strings.TrimSpace(requirementID) == "" || len(workItems) == 0 || l == nil || l.svcCtx == nil || l.svcCtx.RequirementNodesModel == nil || l.svcCtx.RequirementPhasesModel == nil {
		return nil, false, nil
	}
	phaseRows, err := l.svcCtx.RequirementPhasesModel.FindByRequirement(l.ctx, requirementID)
	if err != nil {
		return nil, false, err
	}
	nodeRows, err := l.svcCtx.RequirementNodesModel.FindByRequirement(l.ctx, requirementID)
	if err != nil {
		return nil, false, err
	}
	phasesByID := make(map[string]*model.RequirementPhases, len(phaseRows))
	orderedPhases := make([]*model.RequirementPhases, 0, len(phaseRows))
	for _, phase := range phaseRows {
		if phase == nil {
			continue
		}
		phasesByID[phase.Id] = phase
		orderedPhases = append(orderedPhases, phase)
	}
	sort.SliceStable(orderedPhases, func(i, j int) bool {
		if orderedPhases[i].PhaseOrder == orderedPhases[j].PhaseOrder {
			return orderedPhases[i].Id < orderedPhases[j].Id
		}
		return orderedPhases[i].PhaseOrder < orderedPhases[j].PhaseOrder
	})
	nodesByID := make(map[string]*model.RequirementNodes, len(nodeRows))
	nodesByPhase := make(map[string][]*model.RequirementNodes, len(nodeRows))
	for _, node := range nodeRows {
		if node == nil {
			continue
		}
		nodesByID[node.Id] = node
		nodesByPhase[node.RequirementPhaseId] = append(nodesByPhase[node.RequirementPhaseId], node)
	}
	for phaseID := range nodesByPhase {
		sort.SliceStable(nodesByPhase[phaseID], func(i, j int) bool {
			if nodesByPhase[phaseID][i].SortOrder == nodesByPhase[phaseID][j].SortOrder {
				return nodesByPhase[phaseID][i].Id < nodesByPhase[phaseID][j].Id
			}
			return nodesByPhase[phaseID][i].SortOrder < nodesByPhase[phaseID][j].SortOrder
		})
	}
	result := []types.AgentBlocker{}
	seen := map[string]struct{}{}
	for _, workItem := range workItems {
		if workItem == nil {
			continue
		}
		if workItem.WorkItemType == "bug" || workItem.Status == "completed" || workItem.Status == "skipped" {
			continue
		}
		currentNode := nodesByID[workItem.RequirementNodeId]
		if currentNode == nil {
			return nil, false, model.ErrNotFound
		}
		currentPhase := phasesByID[currentNode.RequirementPhaseId]
		if currentPhase == nil {
			return nil, false, model.ErrNotFound
		}
		blockedBy := make([]types.BlockedByNode, 0)
		for _, node := range nodesByPhase[currentNode.RequirementPhaseId] {
			if node == nil || node.SortOrder >= currentNode.SortOrder {
				break
			}
			if !nodeStatusAllowsDownstreamWork(node.Status) {
				blockedBy = append(blockedBy, types.BlockedByNode{NodeId: node.Id, NodeName: node.Title, Status: node.Status})
			}
		}
		for _, phase := range orderedPhases {
			if phase == nil || phase.PhaseOrder >= currentPhase.PhaseOrder {
				break
			}
			for _, node := range nodesByPhase[phase.Id] {
				if node != nil && !nodeStatusAllowsDownstreamWork(node.Status) {
					blockedBy = append(blockedBy, types.BlockedByNode{NodeId: node.Id, NodeName: node.Title, Status: node.Status})
				}
			}
		}
		for _, blocker := range mapAgentBlockers(workItem, blockedBy) {
			result = appendUniqueAgentBlocker(result, seen, blocker)
		}
	}
	return result, true, nil
}

func mapAgentBlockers(workItem *model.WorkItems, blockedBy []types.BlockedByNode) []types.AgentBlocker {
	result := make([]types.AgentBlocker, 0, len(blockedBy))
	for _, blocker := range blockedBy {
		result = append(result, types.AgentBlocker{
			Type:            "node",
			ID:              blocker.NodeId,
			Title:           blocker.NodeName,
			Reason:          fmt.Sprintf("work item %s is blocked by node status %s", workItem.Id, blocker.Status),
			SuggestedAction: "resolve the blocking node before continuing the work item",
		})
	}
	return result
}

func appendUniqueAgentBlocker(result []types.AgentBlocker, seen map[string]struct{}, blocker types.AgentBlocker) []types.AgentBlocker {
	key := blocker.Type + ":" + blocker.ID
	if _, ok := seen[key]; ok {
		return result
	}
	seen[key] = struct{}{}
	return append(result, blocker)
}

// agentWorkItemMatchTier 工作项的匹配等级。
//
// 结构照 agentRequirementMatchTier：id 精确 → 编号精确 → 只给数字 → 名称精确 → 子串。
//
// 为什么编号要落在 agentMatchExactNumber（tier 3）而不是 agentMatchExactName（tier 2）：
// finalizeAgentEntityResolution **只保留最高 tier 的候选**。用 WI-38838 解析时，
// 如果恰好另有一个工作项标题就叫 "WI-38838"，tier 给错会让本该唯一命中的查询
// 变成 ambiguous，模型就得回头问用户"你说的是哪一个"。
func agentWorkItemMatchTier(normalizedQuery string, id string, workItemNo string, title string, status string) agentMatchTier {
	normalized := func(value string) string {
		return strings.ToLower(strings.TrimSpace(value))
	}
	query := normalized(normalizedQuery)
	if query == "" {
		return agentMatchNone
	}
	if normalized(id) == query {
		return agentMatchExactID
	}
	if no := normalized(workItemNo); no != "" && no == query {
		return agentMatchExactNumber
	}
	// 用户只报数字时（"38838 这条呢"）同样按编号精确命中。
	if agentBareNumberMatchesEntityNo(query, workItemNo) {
		return agentMatchExactNumber
	}
	if normalized(title) == query {
		return agentMatchExactName
	}
	if strings.Contains(normalized(title), query) || strings.Contains(normalized(status), query) {
		return agentMatchSubstring
	}
	return agentMatchNone
}
