package logic

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
)

func (l *LifecycleAPILogic) GetRequirementNodeSchedules(requirementID string) (*types.LifecycleRequirementNodeSchedulesResponse, error) {
	requirementID = strings.TrimSpace(requirementID)
	if requirementID == "" {
		return nil, fmt.Errorf("id is required")
	}
	if _, _, err := l.loadRequirementRow(requirementID); err != nil {
		return nil, err
	}
	if l.svcCtx == nil || l.svcCtx.RequirementNodesModel == nil || l.svcCtx.WorkItemsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}

	items, err := l.ListRequirementNodeSchedules(requirementID)
	if err != nil {
		return nil, err
	}
	return &types.LifecycleRequirementNodeSchedulesResponse{Items: items}, nil
}

func (l *LifecycleAPILogic) GetProjectSchedule(projectID string) (*types.LifecycleProjectScheduleResponse, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, fmt.Errorf("projectId is required")
	}
	if l.svcCtx == nil || l.svcCtx.RequirementsModel == nil || l.svcCtx.RequirementNodesModel == nil || l.svcCtx.WorkItemsModel == nil || l.svcCtx.ProjectRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	project, err := l.svcCtx.ProjectRepo.Get(l.ctx, projectID)
	if err != nil {
		return nil, mapProjectRepoLogicError(err)
	}
	if !callerMayReadSpace(l.ctx, project.SpaceID) {
		return nil, ErrPermSpaceRead
	}

	filter := model.RequirementsFilter{ProjectID: projectID}
	scope, hasScope := ctxkey.GetListScope(l.ctx)
	if hasScope {
		if len(scope.BusinessIDs) == 0 {
			return &types.LifecycleProjectScheduleResponse{Requirements: []types.LifecycleProjectScheduleRequirement{}}, nil
		}
		filter.BusinessIDs = scope.BusinessIDs
	}
	total, err := l.svcCtx.RequirementsModel.Count(l.ctx, filter)
	if err != nil {
		return nil, err
	}
	if total <= 0 {
		return &types.LifecycleProjectScheduleResponse{Requirements: []types.LifecycleProjectScheduleRequirement{}}, nil
	}
	requirements, err := l.svcCtx.RequirementsModel.FindList(l.ctx, filter, 0, int(total))
	if err != nil {
		return nil, err
	}

	requirementIDs := make([]string, 0, len(requirements))
	for _, requirement := range requirements {
		if requirement == nil {
			continue
		}
		if id := strings.TrimSpace(requirement.Id); id != "" {
			requirementIDs = append(requirementIDs, id)
		}
	}
	schedulesByRequirementID, err := l.ListProjectRequirementNodeSchedules(requirementIDs)
	if err != nil {
		return nil, err
	}

	respRequirements := make([]types.LifecycleProjectScheduleRequirement, 0, len(requirements))
	for _, requirement := range requirements {
		if requirement == nil {
			continue
		}
		requirementID := strings.TrimSpace(requirement.Id)
		nodeSchedules := schedulesByRequirementID[requirementID]
		if nodeSchedules == nil {
			nodeSchedules = []types.LifecycleRequirementNodeSchedule{}
		}
		requirementMin, requirementMax := projectScheduleBoundsFromNodes(nodeSchedules)

		respRequirements = append(respRequirements, types.LifecycleProjectScheduleRequirement{
			ID:             requirementID,
			Title:          strings.TrimSpace(requirement.Title),
			PlannedStartAt: formatRFC3339Ptr(requirementMin),
			PlannedEndAt:   formatRFC3339Ptr(requirementMax),
			NodeSchedules:  nodeSchedules,
		})
	}

	return &types.LifecycleProjectScheduleResponse{Requirements: respRequirements}, nil
}

// ListRequirementNodeSchedules 按单个需求 ID 返回全部节点排期。
func (l *LifecycleAPILogic) ListRequirementNodeSchedules(requirementID string) ([]types.LifecycleRequirementNodeSchedule, error) {
	schedulesByRequirementID, err := l.ListRequirementsNodeSchedules([]string{requirementID})
	if err != nil {
		return nil, err
	}
	requirementID = strings.TrimSpace(requirementID)
	items := schedulesByRequirementID[requirementID]
	if items == nil {
		return []types.LifecycleRequirementNodeSchedule{}, nil
	}
	return items, nil
}

// ListRequirementsNodeSchedules 批量按需求 ID 返回节点排期。
// 节点排期 = 该节点下属 work_item 的 planned_start_at 最早 / planned_end_at 最晚。
// Users = 该节点下属 work_item 经办人去重聚合。
// 返回 map[requirementID]nodeSchedules；入参中的每个有效 ID 都会有对应条目（无节点时为空切片）。
//
// 每个需求内的节点顺序（产品期望）：
//  1. 按 requirement_phases.phase_order 升序
//  2. 同一 phase 内再按 requirement_nodes.sort_order 升序
//
// 说明：不改公共 FindByRequirements（它只按 sort_order，无法跨表拿 phase_order），
// 这里额外批量查 phases 后在内存排序，避免污染其他调用方。
func (l *LifecycleAPILogic) ListRequirementsNodeSchedules(requirementIDs []string) (map[string][]types.LifecycleRequirementNodeSchedule, error) {
	return l.listRequirementsNodeSchedules(requirementIDs, false)
}

// ListProjectRequirementNodeSchedules projects the requirement's instantiated delivery stages.
// Bootstrap, review and scheduling controls are not delivery stages; skipped and deleted nodes
// must neither appear in the Gantt chart nor extend its date range.
func (l *LifecycleAPILogic) ListProjectRequirementNodeSchedules(requirementIDs []string) (map[string][]types.LifecycleRequirementNodeSchedule, error) {
	return l.listRequirementsNodeSchedules(requirementIDs, true)
}

func projectScheduleNodeVisible(node *model.RequirementNodes) bool {
	if node == nil || node.DeletedAt.Valid || strings.EqualFold(strings.TrimSpace(node.Status), "skipped") {
		return false
	}
	code := strings.ToLower(strings.TrimSpace(node.NodeCode))
	for _, prefix := range []string{"start", "review", "scheduling"} {
		if code == prefix || strings.HasPrefix(code, prefix+"_") {
			return false
		}
	}
	return true
}

func (l *LifecycleAPILogic) listRequirementsNodeSchedules(requirementIDs []string, projectOnly bool) (map[string][]types.LifecycleRequirementNodeSchedule, error) {
	ids := normalizeRequirementIDs(requirementIDs)
	result := make(map[string][]types.LifecycleRequirementNodeSchedule, len(ids))
	for _, id := range ids {
		result[id] = []types.LifecycleRequirementNodeSchedule{}
	}
	if len(ids) == 0 {
		return result, nil
	}
	if l.svcCtx == nil || l.svcCtx.RequirementNodesModel == nil || l.svcCtx.WorkItemsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}

	nodes, err := l.svcCtx.RequirementNodesModel.FindByRequirements(l.ctx, ids)
	if err != nil {
		return nil, err
	}
	// FindByRequirements 不含 phase_order；单独拉 phases 供后续内存排序。
	phaseOrderByID, err := l.loadPhaseOrderByID(ids)
	if err != nil {
		return nil, err
	}
	workItems, err := l.svcCtx.WorkItemsModel.FindByRequirementIDs(l.ctx, ids)
	if err != nil {
		return nil, err
	}
	usersByID, err := l.loadScheduleUsersByID(workItems)
	if err != nil {
		return nil, err
	}

	boundsByNodeID := collectNodeScheduleBounds(workItems)
	nodesByRequirementID := groupNodesByRequirementID(nodes)

	for _, requirementID := range ids {
		reqNodes := nodesByRequirementID[requirementID]
		// 保证返回给前端/PM 的节点顺序：phase_order -> sort_order
		sortRequirementNodesByPhaseAndSortOrder(reqNodes, phaseOrderByID)
		nodeSchedules := make([]types.LifecycleRequirementNodeSchedule, 0, len(reqNodes))
		for _, node := range reqNodes {
			if node == nil || (projectOnly && !projectScheduleNodeVisible(node)) {
				continue
			}
			nodeID := strings.TrimSpace(node.Id)
			b := boundsByNodeID[nodeID]
			nodeSchedules = append(nodeSchedules, types.LifecycleRequirementNodeSchedule{
				RequirementNodeID: nodeID,
				NodeTitle:         strings.TrimSpace(node.Title),
				PlannedStartAt:    formatRFC3339Ptr(b.minStart),
				PlannedEndAt:      formatRFC3339Ptr(b.maxEnd),
				Users:             resolveScheduleOwners(b.userIDs, usersByID),
			})
		}
		result[requirementID] = nodeSchedules
	}
	return result, nil
}

func normalizeRequirementIDs(requirementIDs []string) []string {
	ids := make([]string, 0, len(requirementIDs))
	seen := make(map[string]struct{}, len(requirementIDs))
	for _, id := range requirementIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	return ids
}

func groupNodesByRequirementID(nodes []*model.RequirementNodes) map[string][]*model.RequirementNodes {
	grouped := make(map[string][]*model.RequirementNodes, len(nodes))
	for _, node := range nodes {
		if node == nil {
			continue
		}
		requirementID := strings.TrimSpace(node.RequirementId)
		if requirementID == "" {
			continue
		}
		grouped[requirementID] = append(grouped[requirementID], node)
	}
	return grouped
}

// loadPhaseOrderByID 批量加载 phase_id -> phase_order。
// requirement_nodes.requirement_phase_id 关联 requirement_phases.id，
// 排序键取自 phases.phase_order，避免改动公共 FindByRequirements。
func (l *LifecycleAPILogic) loadPhaseOrderByID(requirementIDs []string) (map[string]int64, error) {
	if l.svcCtx == nil || l.svcCtx.RequirementPhasesModel == nil || len(requirementIDs) == 0 {
		return map[string]int64{}, nil
	}
	phases, err := l.svcCtx.RequirementPhasesModel.FindByRequirements(l.ctx, requirementIDs)
	if err != nil {
		return nil, err
	}
	phaseOrderByID := make(map[string]int64, len(phases))
	for _, phase := range phases {
		if phase == nil {
			continue
		}
		phaseID := strings.TrimSpace(phase.Id)
		if phaseID == "" {
			continue
		}
		phaseOrderByID[phaseID] = phase.PhaseOrder
	}
	return phaseOrderByID, nil
}

// sortRequirementNodesByPhaseAndSortOrder 对单个需求内的节点做展示排序：
//  1. requirement_phases.phase_order 升序
//  2. 同 phase 时 requirement_nodes.sort_order 升序
//  3. 仍相同则按 node.id 稳定排序
//
// 找不到对应 phase 的节点排在最后（数据异常兜底，不影响正常流程节点顺序）。
func sortRequirementNodesByPhaseAndSortOrder(nodes []*model.RequirementNodes, phaseOrderByID map[string]int64) {
	if len(nodes) <= 1 {
		return
	}
	sort.SliceStable(nodes, func(i, j int) bool {
		left := nodes[i]
		right := nodes[j]
		if left == nil && right == nil {
			return false
		}
		if left == nil {
			return false
		}
		if right == nil {
			return true
		}
		leftPhaseOrder, leftOK := phaseOrderByID[strings.TrimSpace(left.RequirementPhaseId)]
		rightPhaseOrder, rightOK := phaseOrderByID[strings.TrimSpace(right.RequirementPhaseId)]
		if leftOK != rightOK {
			return leftOK
		}
		if leftOK && leftPhaseOrder != rightPhaseOrder {
			return leftPhaseOrder < rightPhaseOrder
		}
		if left.SortOrder != right.SortOrder {
			return left.SortOrder < right.SortOrder
		}
		return left.Id < right.Id
	})
}

func formatRFC3339Ptr(value *time.Time) *string {
	if value == nil {
		return nil
	}
	text := value.UTC().Format(time.RFC3339)
	return &text
}

type scheduleBound struct {
	minStart *time.Time
	maxEnd   *time.Time
	userIDs  []string
}

func collectNodeScheduleBounds(workItems []*model.WorkItems) map[string]scheduleBound {
	boundsByNodeID := make(map[string]scheduleBound, len(workItems))
	userSeenByNode := make(map[string]map[string]struct{}, len(workItems))
	for _, item := range workItems {
		if item == nil {
			continue
		}
		nodeID := strings.TrimSpace(item.RequirementNodeId)
		if nodeID == "" {
			continue
		}
		b := boundsByNodeID[nodeID]
		if item.PlannedStartAt.Valid {
			start := item.PlannedStartAt.Time.UTC()
			if b.minStart == nil || start.Before(*b.minStart) {
				b.minStart = &start
			}
		}
		if item.PlannedEndAt.Valid {
			end := item.PlannedEndAt.Time.UTC()
			if b.maxEnd == nil || end.After(*b.maxEnd) {
				b.maxEnd = &end
			}
		}
		if item.AssigneeUserId.Valid {
			userID := strings.TrimSpace(item.AssigneeUserId.String)
			if userID != "" {
				seen := userSeenByNode[nodeID]
				if seen == nil {
					seen = make(map[string]struct{})
					userSeenByNode[nodeID] = seen
				}
				if _, ok := seen[userID]; !ok {
					seen[userID] = struct{}{}
					b.userIDs = append(b.userIDs, userID)
				}
			}
		}
		boundsByNodeID[nodeID] = b
	}
	return boundsByNodeID
}

func (l *LifecycleAPILogic) loadScheduleUsersByID(workItems []*model.WorkItems) (map[string]*model.Users, error) {
	if l.svcCtx == nil || l.svcCtx.UsersModel == nil {
		return map[string]*model.Users{}, nil
	}
	seen := make(map[string]struct{})
	ids := make([]string, 0)
	for _, item := range workItems {
		if item == nil || !item.AssigneeUserId.Valid {
			continue
		}
		userID := strings.TrimSpace(item.AssigneeUserId.String)
		if userID == "" {
			continue
		}
		// 校验一下 userID 是否是 UUID 格式，历史造数据时可能会有问题
		if _, err := uuid.Parse(userID); err != nil {
			continue
		}
		if _, ok := seen[userID]; ok {
			continue
		}
		seen[userID] = struct{}{}
		ids = append(ids, userID)
	}
	if len(ids) == 0 {
		return map[string]*model.Users{}, nil
	}
	rows, err := l.svcCtx.UsersModel.FindByIDs(l.ctx, ids)
	if err != nil {
		return nil, err
	}
	usersByID := make(map[string]*model.Users, len(rows))
	for _, row := range rows {
		if row == nil {
			continue
		}
		usersByID[row.Id] = row
	}
	return usersByID, nil
}

func resolveScheduleOwners(userIDs []string, usersByID map[string]*model.Users) []types.LifecycleProjectOwner {
	if len(userIDs) == 0 {
		return []types.LifecycleProjectOwner{}
	}
	owners := make([]types.LifecycleProjectOwner, 0, len(userIDs))
	for _, userID := range userIDs {
		user, ok := usersByID[userID]
		if !ok || user == nil {
			continue
		}
		avatarURL := ""
		if user.AvatarURL.Valid {
			avatarURL = strings.TrimSpace(user.AvatarURL.String)
		}
		owners = append(owners, types.LifecycleProjectOwner{
			ID:         user.Id,
			UserKey:    user.UserKey,
			Username:   user.Username,
			AvatarURL:  avatarURL,
			Department: nullableStringOrEmpty(user.Department),
		})
	}
	return owners
}

func projectScheduleBoundsFromNodes(nodes []types.LifecycleRequirementNodeSchedule) (*time.Time, *time.Time) {
	var minStart *time.Time
	var maxEnd *time.Time
	for _, node := range nodes {
		if node.PlannedStartAt != nil {
			if t, err := time.Parse(time.RFC3339, *node.PlannedStartAt); err == nil {
				start := t.UTC()
				if minStart == nil || start.Before(*minStart) {
					minStart = &start
				}
			}
		}
		if node.PlannedEndAt != nil {
			if t, err := time.Parse(time.RFC3339, *node.PlannedEndAt); err == nil {
				end := t.UTC()
				if maxEnd == nil || end.After(*maxEnd) {
					maxEnd = &end
				}
			}
		}
	}
	return minStart, maxEnd
}
