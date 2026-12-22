package logic

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/types"
)

const (
	agentScheduleScopeMyNodes         = "my_nodes"
	agentScheduleScopeRequirementNode = "requirement_nodes"
	agentScheduleScopeUserBusy        = "user_busy"
)

// QueryAgentSchedules 统一三段排期查询（REQ-3774 G-2）。
//
// 平台侧这三件事是三个接口、三套返回体：我的节点日历、某需求的节点排期、某人的占用日期。
// 对模型来说它们是同一个问题的三个问法——"谁、在什么时候、要做什么"。
// 三套形状意味着三套字段名要记，而记错了不会报错，只会答错。所以统一成一个 items 数组。
//
// user_busy 是唯一的例外：它回答的是"这个人哪几天是满的"，本来就没有节点粒度，
// 硬塞进 items 反而要造假数据。它单独给 dates。
func (l *AgentMCPLogic) QueryAgentSchedules(request *types.AgentScheduleQueryRequest) (*types.AgentScheduleQueryResponse, error) {
	if request == nil {
		return nil, ErrAgentValidation
	}
	scope := strings.TrimSpace(request.Scope)
	switch scope {
	case "resource_calendar":
		return l.queryResourceCalendar(request)
	case agentScheduleScopeMyNodes:
		return l.queryAgentMyNodeSchedules()
	case agentScheduleScopeRequirementNode:
		if strings.TrimSpace(request.Requirement) == "" {
			return nil, fmt.Errorf("%w: scope=requirement_nodes requires requirement", ErrAgentValidation)
		}
		return l.queryAgentRequirementNodeSchedules(request.Requirement)
	case agentScheduleScopeUserBusy:
		if strings.TrimSpace(request.User) == "" {
			return nil, fmt.Errorf("%w: scope=user_busy requires user", ErrAgentValidation)
		}
		return l.queryAgentUserBusyDates(request)
	default:
		return nil, fmt.Errorf("%w: scope must be one of my_nodes, requirement_nodes, user_busy", ErrAgentValidation)
	}
}

func (l *AgentMCPLogic) queryResourceCalendar(req *types.AgentScheduleQueryRequest) (*types.AgentScheduleQueryResponse, error) {
	if !agentMissionUUID(req.ViewID) || req.Page < 0 || req.Page > 100000 || req.Limit < 0 || req.Limit > 100 {
		return nil, ErrAgentValidation
	}
	var filter QueryFilterNode
	if json.Unmarshal(req.Filter, &filter) != nil {
		return nil, ErrAgentValidation
	}
	view, err := NewQueryViewLogic(l.ctx, l.svcCtx).Get(req.ViewID)
	if err != nil {
		return nil, err
	}
	if view.Entity != "schedule" || view.SpaceID == "" {
		return nil, ErrAgentValidation
	}
	result, err := NewSearchQueryLogic(l.ctx, l.svcCtx).Search(&QuerySearchRequest{Entity: "schedule", SpaceID: view.SpaceID, Filter: filter, Page: 1, PageSize: 1000})
	if err != nil {
		return nil, err
	}
	if len(result.Items) != 1 {
		return nil, fmt.Errorf("invalid resource calendar response")
	}
	people, ok := result.Items[0]["people"].([]schedulePerson)
	if !ok {
		return nil, fmt.Errorf("invalid resource calendar people")
	}
	total := len(people)
	page := max(req.Page, 1)
	size := agentPageSize(req.Limit, 20, 100)
	start := min((page-1)*size, total)
	return &types.AgentScheduleQueryResponse{Scope: "resource_calendar", ViewID: view.ID, People: people[start:min(start+size, total)], Page: page, PageSize: size, Total: &total}, nil
}

// queryAgentMyNodeSchedules 「我的」由服务端按登录用户定，不接受调用方指定是谁。
func (l *AgentMCPLogic) queryAgentMyNodeSchedules() (*types.AgentScheduleQueryResponse, error) {
	calendar, err := l.lifecycle.ListMyNodeCalendar()
	if err != nil {
		return nil, err
	}
	response := &types.AgentScheduleQueryResponse{
		Scope: agentScheduleScopeMyNodes,
		Items: make([]types.AgentScheduleItem, 0, len(calendar.List)),
		Dates: []string{},
	}
	for _, item := range calendar.List {
		statusLabel := strings.TrimSpace(item.StatusText)
		if statusLabel == "" {
			statusLabel = agentNodeStatusLabel(item.Status)
		}
		response.Items = append(response.Items, types.AgentScheduleItem{
			Requirement:  agentTitledRef(item.RequirementID, "", item.RequirementTitle),
			Node:         agentNodeRefOf("", item.CardID, item.NodeTitle),
			Status:       strings.TrimSpace(item.Status),
			StatusLabel:  statusLabel,
			PlannedStart: agentScheduleUnix(item.PlannedStartAt),
			PlannedEnd:   agentScheduleUnix(item.PlannedEndAt),
		})
	}
	return response, nil
}

func (l *AgentMCPLogic) queryAgentRequirementNodeSchedules(requirementRef string) (*types.AgentScheduleQueryResponse, error) {
	// 与读工具同口径：需求引用也接受 REQ-XXXX 与纯数字。
	requirementID, err := l.resolveAgentRequirementRef(strings.TrimSpace(requirementRef))
	if err != nil {
		return nil, err
	}
	if err := l.lifecycle.EnsureRequirementReadable(requirementID); err != nil {
		return nil, err
	}
	if l.svcCtx == nil || l.svcCtx.RequirementNodesModel == nil || l.svcCtx.WorkItemsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}
	// 复用页面的任务源与节点排序，但不能把公共节点汇总区间复制给每个人。
	// 一次批量取全需求任务，保留原“一节点一负责人一行”及逐任务明细。
	nodes, err := l.svcCtx.RequirementNodesModel.FindByRequirements(l.ctx, []string{requirementID})
	if err != nil {
		return nil, err
	}
	phaseOrder, err := l.lifecycle.loadPhaseOrderByID([]string{requirementID})
	if err != nil {
		return nil, err
	}
	sortRequirementNodesByPhaseAndSortOrder(nodes, phaseOrder)
	rows, err := l.svcCtx.WorkItemsModel.FindByRequirementIDs(l.ctx, []string{requirementID})
	if err != nil {
		return nil, err
	}
	validNodes := make(map[string]bool, len(nodes))
	for _, node := range nodes {
		if node != nil && !node.DeletedAt.Valid && node.RequirementId == requirementID {
			validNodes[node.Id] = true
		}
	}
	groups := map[string]map[string][]*model.WorkItems{}
	ownerOrder := map[string][]string{}
	tasks := make([]*model.WorkItems, 0, len(rows))
	for _, row := range rows {
		if row == nil || row.DeletedAt.Valid || row.RequirementId != requirementID || row.WorkItemType == review.WorkItemTypeReview || !validNodes[row.RequirementNodeId] {
			continue
		}
		tasks = append(tasks, row)
		nodeID := row.RequirementNodeId
		ownerID := strings.TrimSpace(nullableString(row.AssigneeUserId))
		if groups[nodeID] == nil {
			groups[nodeID] = map[string][]*model.WorkItems{}
		}
		if _, exists := groups[nodeID][ownerID]; !exists {
			ownerOrder[nodeID] = append(ownerOrder[nodeID], ownerID)
		}
		groups[nodeID][ownerID] = append(groups[nodeID][ownerID], row)
	}
	names, err := l.agentWorkItemAssigneeNames(tasks)
	if err != nil {
		return nil, err
	}
	requirement := l.requirementRefFor(requirementID)
	response := &types.AgentScheduleQueryResponse{
		Scope: agentScheduleScopeRequirementNode,
		Items: make([]types.AgentScheduleItem, 0, len(nodes)),
		Dates: []string{},
	}
	for _, node := range nodes {
		if node == nil || !validNodes[node.Id] {
			continue
		}
		nodeRef := agentNodeRefOf(node.Id, node.NodeCode, node.Title)
		if len(ownerOrder[node.Id]) == 0 {
			response.Items = append(response.Items, types.AgentScheduleItem{
				Requirement: requirement, Node: nodeRef,
			})
			continue
		}
		for _, ownerID := range ownerOrder[node.Id] {
			ownerTasks := groups[node.Id][ownerID]
			bounds := collectNodeScheduleBounds(ownerTasks)[node.Id]
			item := types.AgentScheduleItem{
				Requirement: requirement, Node: nodeRef,
				Assignee:     agentUserRef(ownerID, names[ownerID]),
				PlannedStart: agentStringValue(formatRFC3339Ptr(bounds.minStart)),
				PlannedEnd:   agentStringValue(formatRFC3339Ptr(bounds.maxEnd)),
				Tasks:        make([]types.AgentNodeScheduleTask, 0, len(ownerTasks)),
			}
			if bounds.minStart != nil {
				item.PlannedStartDate = bounds.minStart.In(agentScheduleLocation).Format(types.TimeFormatDate)
			}
			if bounds.maxEnd != nil {
				item.PlannedEndDate = bounds.maxEnd.In(agentScheduleLocation).Format(types.TimeFormatDate)
			}
			for _, task := range ownerTasks {
				item.Tasks = append(item.Tasks, types.AgentNodeScheduleTask{
					ID: task.Id, Title: task.Title, Status: task.Status,
					AssigneeUserID: ownerID, AssigneeName: names[ownerID],
					PlannedStart: agentWorkItemScheduleDate(task.PlannedStartAt),
					PlannedEnd:   agentWorkItemScheduleDate(task.PlannedEndAt),
				})
			}
			response.Items = append(response.Items, item)
		}
	}
	return response, nil
}

// agentUserBusyDefaultWindowDays user_busy 不给日期范围时的缺省窗口：从今天起两周。
// "某人下周排满了吗"这种问法模型多半不会主动带日期；底层接口却把起止日期当必填，
// 2026-09-11 test 实测直接吐了一个 5xx。缺省窗口让这类问法一次就能问对。
const agentUserBusyDefaultWindowDays = 14

// agentUserBusyDateRange 给 user_busy 的日期范围补缺省值并校验格式；
// 格式不对在这里就报参数错误，不让它以平台 5xx 的面目出现。
func (l *AgentMCPLogic) agentUserBusyDateRange(from, to string) (string, string, error) {
	from = strings.TrimSpace(from)
	to = strings.TrimSpace(to)
	today := l.nowFunc().UTC().Truncate(24 * time.Hour)
	var start time.Time
	if from == "" {
		start = today
		from = start.Format(types.TimeFormatDate)
	} else {
		parsed, err := time.Parse(types.TimeFormatDate, from)
		if err != nil {
			return "", "", fmt.Errorf("%w: from must be a date in YYYY-MM-DD", ErrAgentValidation)
		}
		start = parsed
	}
	if to == "" {
		to = start.AddDate(0, 0, agentUserBusyDefaultWindowDays).Format(types.TimeFormatDate)
	} else {
		end, err := time.Parse(types.TimeFormatDate, to)
		if err != nil {
			return "", "", fmt.Errorf("%w: to must be a date in YYYY-MM-DD", ErrAgentValidation)
		}
		if end.Before(start) {
			return "", "", fmt.Errorf("%w: to must not be earlier than from", ErrAgentValidation)
		}
	}
	return from, to, nil
}

func (l *AgentMCPLogic) queryAgentUserBusyDates(request *types.AgentScheduleQueryRequest) (*types.AgentScheduleQueryResponse, error) {
	from, to, err := l.agentUserBusyDateRange(request.From, request.To)
	if err != nil {
		return nil, err
	}
	busy, err := l.lifecycle.GetUserScheduleBusyDates(strings.TrimSpace(request.User), from, to)
	if err != nil {
		return nil, err
	}
	response := &types.AgentScheduleQueryResponse{
		Scope: agentScheduleScopeUserBusy,
		Items: make([]types.AgentScheduleItem, 0, len(busy.Tasks)),
		Dates: append([]string{}, busy.BusyDays...),
	}
	for _, task := range busy.Tasks {
		// canView=false 的行只贡献"这天是满的"，不带出标题——
		// 占用日期是排期需要的公共信息，需求标题不是。
		if !task.CanView {
			continue
		}
		response.Items = append(response.Items, types.AgentScheduleItem{
			Requirement:  agentTitledRef(task.RequirementID, "", task.RequirementName),
			Node:         agentNodeRefOf(task.WorkItemID, "", task.Title),
			PlannedStart: strings.TrimSpace(task.PlannedStart),
			PlannedEnd:   strings.TrimSpace(task.PlannedEnd),
		})
	}
	return response, nil
}

func agentScheduleUnix(value *int64) string {
	if value == nil || *value <= 0 {
		return ""
	}
	return time.Unix(*value, 0).UTC().Format(time.RFC3339)
}

// agentRequirementNodeCodes 节点 id → node_code。排期底层接口只带节点 id 与标题，
// 而 node.assign 等写工具认的是 node_code，这里补上让模型能顺着排期结果直接改派。
func (l *AgentMCPLogic) agentRequirementNodeCodes(requirementID string) map[string]string {
	codes := map[string]string{}
	if l == nil || l.svcCtx == nil || l.svcCtx.RequirementNodesModel == nil || strings.TrimSpace(requirementID) == "" {
		return codes
	}
	nodes, err := l.svcCtx.RequirementNodesModel.FindByRequirements(l.ctx, []string{requirementID})
	if err != nil {
		return codes
	}
	for _, node := range nodes {
		if node != nil {
			codes[node.Id] = strings.TrimSpace(node.NodeCode)
		}
	}
	return codes
}
