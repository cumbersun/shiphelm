package logic

import (
	"database/sql"
	"fmt"
	"strings"
	"unicode/utf8"

	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"gorm.io/gorm"
)

const (
	agentRequirementNodeSearchDefaultPageSize = 20
	agentRequirementNodeSearchMaxPageSize     = 50
	agentRequirementNodeSearchMaxRoleKeys     = 10
	agentRequirementNodeSearchMaxNodeCode     = 128
	agentRequirementNodeVisibilityBatchSize   = 500
)

var agentRequirementNodeSearchStatuses = map[string]struct{}{
	"pending": {}, "in_progress": {}, "blocked": {},
}

type normalizedAgentRequirementNodeSearchRequest struct {
	AssigneeUserID string
	RoleKeys       []string
	Statuses       []string
	NodeCode       string
	Page           int
	PageSize       int
}

type agentRequirementNodeSearchRow struct {
	ID               string       `gorm:"column:id"`
	RequirementID    string       `gorm:"column:requirement_id"`
	RequirementNo    string       `gorm:"column:requirement_no"`
	RequirementTitle string       `gorm:"column:requirement_title"`
	NodeCode         string       `gorm:"column:node_code"`
	Title            string       `gorm:"column:title"`
	LogicalStatus    string       `gorm:"column:logical_status"`
	RoleKey          string       `gorm:"column:role_key"`
	PlannedStartAt   sql.NullTime `gorm:"column:planned_start_at"`
	PlannedEndAt     sql.NullTime `gorm:"column:planned_end_at"`
	StartedAt        sql.NullTime `gorm:"column:started_at"`
	UpdatedAt        sql.NullTime `gorm:"column:updated_at"`
}

const agentRequirementNodeBlockedExpression = `EXISTS (
	SELECT 1 FROM work_items wi
	WHERE wi.requirement_node_id = rn.id::text
	  AND wi.deleted_at IS NULL
	  AND wi.work_item_type <> 'bug'
	  AND lower(trim(wi.status)) = 'blocked'
)`

const agentRequirementNodeLogicalStatusExpression = `CASE
	WHEN ` + agentRequirementNodeBlockedExpression + ` THEN 'blocked'
	WHEN lower(trim(rn.status)) = 'active' THEN 'in_progress'
	ELSE 'pending'
END`

// 个人节点待办以节点下的实际任务归属为准，避免节点单负责人字段遗漏多人任务。
const agentRequirementNodeOwnershipExpression = `EXISTS (
	SELECT 1 FROM work_items wi
	WHERE wi.requirement_node_id = rn.id::text
	  AND wi.assignee_user_id = ?
	  AND wi.work_item_type <> 'bug'
	  AND wi.deleted_at IS NULL
	  AND lower(trim(wi.status)) NOT IN ('completed', 'skipped')
)`

func normalizeAgentRequirementNodeSearchRequest(req *types.AgentRequirementNodeSearchRequest) (*normalizedAgentRequirementNodeSearchRequest, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: request is required", ErrAgentValidation)
	}
	normalized := &normalizedAgentRequirementNodeSearchRequest{
		AssigneeUserID: strings.TrimSpace(req.AssigneeUserID),
		NodeCode:       strings.TrimSpace(req.NodeCode),
		Page:           req.Page,
		PageSize:       req.PageSize,
	}
	if normalized.AssigneeUserID == "" {
		return nil, fmt.Errorf("%w: assignee_user_id is required", ErrAgentValidation)
	}
	parsedAssigneeID, err := uuid.Parse(normalized.AssigneeUserID)
	if err != nil {
		return nil, fmt.Errorf("%w: assignee_user_id must be a valid UUID", ErrAgentValidation)
	}
	normalized.AssigneeUserID = parsedAssigneeID.String()
	if utf8.RuneCountInString(normalized.NodeCode) > agentRequirementNodeSearchMaxNodeCode {
		return nil, fmt.Errorf("%w: node_code must not exceed %d characters", ErrAgentValidation, agentRequirementNodeSearchMaxNodeCode)
	}
	normalized.RoleKeys, err = normalizeAgentRequirementNodeRoleKeys(req.RoleKeys)
	if err != nil {
		return nil, err
	}
	normalized.Statuses, err = normalizeAgentRequirementNodeStatuses(req.Statuses)
	if err != nil {
		return nil, err
	}
	if normalized.Page == 0 {
		normalized.Page = 1
	}
	if normalized.Page < 1 {
		return nil, fmt.Errorf("%w: page must be at least 1", ErrAgentValidation)
	}
	if normalized.PageSize == 0 {
		normalized.PageSize = agentRequirementNodeSearchDefaultPageSize
	}
	if normalized.PageSize < 1 || normalized.PageSize > agentRequirementNodeSearchMaxPageSize {
		return nil, fmt.Errorf("%w: page_size must be between 1 and %d", ErrAgentValidation, agentRequirementNodeSearchMaxPageSize)
	}
	return normalized, nil
}

func normalizeAgentRequirementNodeRoleKeys(values []string) ([]string, error) {
	if values == nil {
		return nil, nil
	}
	if len(values) == 0 || len(values) > agentRequirementNodeSearchMaxRoleKeys {
		return nil, fmt.Errorf("%w: role_keys must contain between 1 and %d items", ErrAgentValidation, agentRequirementNodeSearchMaxRoleKeys)
	}
	result := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		value = strings.ToUpper(strings.TrimSpace(value))
		if value == "" || utf8.RuneCountInString(value) > 64 {
			return nil, fmt.Errorf("%w: role_keys contains an invalid value", ErrAgentValidation)
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result, nil
}

func normalizeAgentRequirementNodeStatuses(values []string) ([]string, error) {
	if values == nil {
		return []string{"pending", "in_progress", "blocked"}, nil
	}
	if len(values) == 0 || len(values) > len(agentRequirementNodeSearchStatuses) {
		return nil, fmt.Errorf("%w: statuses must contain between 1 and %d items", ErrAgentValidation, len(agentRequirementNodeSearchStatuses))
	}
	result := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		value = strings.ToLower(strings.TrimSpace(value))
		if _, ok := agentRequirementNodeSearchStatuses[value]; !ok {
			return nil, fmt.Errorf("%w: statuses supports only pending, in_progress and blocked", ErrAgentValidation)
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result, nil
}

// SearchRequirementNodes returns owned, non-terminal nodes inside requirements
// readable by the authenticated user. Ownership requires a non-terminal work
// item assigned to that user. A blocked node is derived from a blocked work item.
func (l *AgentMCPLogic) SearchRequirementNodes(req *types.AgentRequirementNodeSearchRequest) (*types.AgentRequirementNodeSearchResponse, error) {
	normalized, err := normalizeAgentRequirementNodeSearchRequest(req)
	if err != nil {
		return nil, err
	}
	empty := func() *types.AgentRequirementNodeSearchResponse {
		return &types.AgentRequirementNodeSearchResponse{Items: []types.AgentRequirementNodeSearchItem{}, Total: 0, Page: normalized.Page, PageSize: normalized.PageSize}
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil || l.svcCtx.RequirementsModel == nil {
		return nil, fmt.Errorf("requirement node search dependencies are not configured")
	}
	if response, used, err := l.directSearchRequirementNodes(normalized); err != nil {
		return nil, err
	} else if used {
		return response, nil
	}
	db := l.svcCtx.DefaultDB.WithContext(l.ctx)
	candidateRequirementIDs, err := findAgentRequirementNodeCandidateRequirementIDs(db, normalized)
	if err != nil {
		return nil, err
	}
	if len(candidateRequirementIDs) == 0 {
		return empty(), nil
	}
	visibleRequirementIDs := make([]string, 0, len(candidateRequirementIDs))
	for start := 0; start < len(candidateRequirementIDs); start += agentRequirementNodeVisibilityBatchSize {
		end := start + agentRequirementNodeVisibilityBatchSize
		if end > len(candidateRequirementIDs) {
			end = len(candidateRequirementIDs)
		}
		rows, loadErr := l.svcCtx.RequirementsModel.FindByIDs(l.ctx, candidateRequirementIDs[start:end])
		if loadErr != nil {
			return nil, loadErr
		}
		visibleRows, visibilityErr := l.filterReadableAgentRequirements(rows)
		if visibilityErr != nil {
			return nil, visibilityErr
		}
		for _, requirement := range visibleRows {
			if requirement != nil {
				visibleRequirementIDs = append(visibleRequirementIDs, requirement.Id)
			}
		}
	}
	if len(visibleRequirementIDs) == 0 {
		return empty(), nil
	}
	return searchVisibleAgentRequirementNodes(db, normalized, visibleRequirementIDs)
}

func (l *AgentMCPLogic) directSearchRequirementNodes(req *normalizedAgentRequirementNodeSearchRequest) (*types.AgentRequirementNodeSearchResponse, bool, error) {
	if req == nil || l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, false, nil
	}
	readableWhere, readableArgs, err := l.directReadableRequirementCondition("req")
	if err != nil {
		return nil, false, err
	}
	base := agentRequirementNodeSearchBase(l.svcCtx.DefaultDB.WithContext(l.ctx), req).
		Where(readableWhere, readableArgs...)
	var total int64
	if err := base.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, false, err
	}
	if total == 0 {
		return &types.AgentRequirementNodeSearchResponse{Items: []types.AgentRequirementNodeSearchItem{}, Total: 0, Page: req.Page, PageSize: req.PageSize}, true, nil
	}
	rows := []agentRequirementNodeSearchRow{}
	offset := (req.Page - 1) * req.PageSize
	selectColumns := `rn.id, rn.requirement_id, req.requirement_no, req.title AS requirement_title,
		rn.node_code, rn.title, ` + agentRequirementNodeLogicalStatusExpression + ` AS logical_status,
		upper(trim(ro.role_key)) AS role_key,
		rn.planned_start_at, rn.planned_end_at, rn.started_at, rn.updated_at`
	if err := base.Session(&gorm.Session{}).
		Select(selectColumns).
		Order("rn.planned_end_at ASC NULLS LAST, rn.updated_at DESC, rn.id ASC").
		Offset(offset).Limit(req.PageSize).Scan(&rows).Error; err != nil {
		return nil, false, err
	}
	items := make([]types.AgentRequirementNodeSearchItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, types.AgentRequirementNodeSearchItem{
			ID: row.ID, NodeCode: row.NodeCode, Title: row.Title, Status: row.LogicalStatus,
			RoleKey: row.RoleKey, AssigneeUserID: req.AssigneeUserID,
			Requirement:    types.AgentObjectRef{ID: row.RequirementID, Name: row.RequirementTitle},
			RequirementNo:  row.RequirementNo,
			PlannedStartAt: types.FormatTimePtr(row.PlannedStartAt.Time), PlannedEndAt: types.FormatTimePtr(row.PlannedEndAt.Time),
			StartedAt: types.FormatTimePtr(row.StartedAt.Time), UpdatedAt: types.FormatTime(row.UpdatedAt.Time),
		})
	}
	return &types.AgentRequirementNodeSearchResponse{Items: items, Total: int(total), Page: req.Page, PageSize: req.PageSize}, true, nil
}

func agentRequirementNodeSearchBase(db *gorm.DB, req *normalizedAgentRequirementNodeSearchRequest) *gorm.DB {
	base := db.Table("requirement_nodes AS rn").
		Joins("JOIN requirements req ON req.id = rn.requirement_id AND req.deleted_at IS NULL").
		Joins("JOIN roles ro ON ro.id = rn.role_id AND ro.deleted_at IS NULL AND upper(trim(ro.status)) = 'ACTIVE'").
		Where("rn.deleted_at IS NULL").
		Where(
			agentRequirementNodeOwnershipExpression,
			req.AssigneeUserID,
		).
		Where("lower(trim(rn.status)) NOT IN ?", []string{"done", "completed", "skipped", "cancelled", "terminated"}).
		Where("upper(trim(req.status)) NOT IN ?", []string{"DONE", "TERMINATED", "COMPLETED", "CANCELLED", "SKIPPED"}).
		Where(agentRequirementNodeLogicalStatusExpression+" IN ?", req.Statuses)
	if len(req.RoleKeys) > 0 {
		base = base.Where("upper(trim(ro.role_key)) IN ?", req.RoleKeys)
	}
	if req.NodeCode != "" {
		base = base.Where("rn.node_code = ?", req.NodeCode)
	}
	return base
}

func findAgentRequirementNodeCandidateRequirementIDs(db *gorm.DB, req *normalizedAgentRequirementNodeSearchRequest) ([]string, error) {
	if db == nil || req == nil {
		return nil, fmt.Errorf("requirement node candidate search dependencies are not configured")
	}
	requirementIDs := []string{}
	if err := agentRequirementNodeSearchBase(db, req).
		Distinct("rn.requirement_id").
		Pluck("rn.requirement_id", &requirementIDs).Error; err != nil {
		return nil, err
	}
	return requirementIDs, nil
}

func searchVisibleAgentRequirementNodes(db *gorm.DB, req *normalizedAgentRequirementNodeSearchRequest, requirementIDs []string) (*types.AgentRequirementNodeSearchResponse, error) {
	if db == nil || req == nil {
		return nil, fmt.Errorf("requirement node search dependencies are not configured")
	}
	base := agentRequirementNodeSearchBase(db, req).
		Where("rn.requirement_id = ANY(?::uuid[])", pq.Array(requirementIDs))
	var total int64
	if err := base.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, err
	}
	rows := []agentRequirementNodeSearchRow{}
	offset := (req.Page - 1) * req.PageSize
	selectColumns := `rn.id, rn.requirement_id, req.requirement_no, req.title AS requirement_title,
		rn.node_code, rn.title, ` + agentRequirementNodeLogicalStatusExpression + ` AS logical_status,
		upper(trim(ro.role_key)) AS role_key,
		rn.planned_start_at, rn.planned_end_at, rn.started_at, rn.updated_at`
	if err := base.Session(&gorm.Session{}).
		Select(selectColumns).
		Order("rn.planned_end_at ASC NULLS LAST, rn.updated_at DESC, rn.id ASC").
		Offset(offset).Limit(req.PageSize).Scan(&rows).Error; err != nil {
		return nil, err
	}
	items := make([]types.AgentRequirementNodeSearchItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, types.AgentRequirementNodeSearchItem{
			ID: row.ID, NodeCode: row.NodeCode, Title: row.Title, Status: row.LogicalStatus,
			RoleKey: row.RoleKey, AssigneeUserID: req.AssigneeUserID,
			Requirement:    types.AgentObjectRef{ID: row.RequirementID, Name: row.RequirementTitle},
			RequirementNo:  row.RequirementNo,
			PlannedStartAt: types.FormatTimePtr(row.PlannedStartAt.Time), PlannedEndAt: types.FormatTimePtr(row.PlannedEndAt.Time),
			StartedAt: types.FormatTimePtr(row.StartedAt.Time), UpdatedAt: types.FormatTime(row.UpdatedAt.Time),
		})
	}
	return &types.AgentRequirementNodeSearchResponse{Items: items, Total: int(total), Page: req.Page, PageSize: req.PageSize}, nil
}
