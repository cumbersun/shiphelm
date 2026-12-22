package logic

import (
	"fmt"
	"sort"
	"strings"

	"gateai_aicp/apps/backend/internal/types"
)

type lifecycleTaskManagementNodeInput struct {
	NodeID         string
	CardID         string
	Title          string
	Series         string
	Status         string
	PhaseName      string
	PhaseOrder     int
	SortOrder      int
	Role           *types.LifecycleRoleSummary
	Schedules      []types.LifecycleCardSchedule
	MemberProgress *types.LifecycleMemberProgress
	Tasks          []types.LifecycleTask
	Documents      []types.LifecycleDocumentOutput
}

type taskManagementMember struct {
	UserID         string
	UserKey        string
	Username       string
	AvatarURL      string
	PartStatus     string
	LastTaskID     string
	PlannedStartAt *int64
	PlannedEndAt   *int64
	EstimateDays   *float64
}

func (l *LifecycleAPILogic) GetRequirementTaskManagement(requirementID string) (*types.LifecycleTaskManagementResponse, error) {
	row, _, err := l.loadRequirementRow(requirementID)
	if err != nil {
		return nil, err
	}
	if l.svcCtx.RequirementPhasesModel == nil || l.svcCtx.RequirementNodesModel == nil {
		return nil, fmt.Errorf("database not configured")
	}
	phases, err := l.svcCtx.RequirementPhasesModel.FindByRequirement(l.ctx, requirementID)
	if err != nil {
		return nil, err
	}

	inputs := make([]lifecycleTaskManagementNodeInput, 0)
	for _, phase := range phases {
		nodes, err := l.svcCtx.RequirementNodesModel.FindByPhase(l.ctx, phase.Id)
		if err != nil {
			return nil, err
		}
		for _, node := range nodes {
			if node == nil {
				continue
			}
			nodeExtra := lifecycleNodeExtra{}
			if _, err := parseExtraBucket(node.Extra, &nodeExtra); err != nil {
				return nil, err
			}
			role, err := l.loadRoleSummary(node.RoleId)
			if err != nil {
				return nil, err
			}
			schedules, err := l.buildCardSchedules(node, nodeExtra)
			if err != nil {
				return nil, err
			}
			tasks, err := l.loadRequirementNodeTasks(requirementID, node.Id)
			if err != nil {
				return nil, err
			}
			memberProgress, err := l.buildMemberProgress(requirementID, node, role, schedules, tasks)
			if err != nil {
				return nil, err
			}
			documents, err := l.loadRequirementNodeDocuments(requirementID, node)
			if err != nil {
				return nil, err
			}
			inputs = append(inputs, lifecycleTaskManagementNodeInput{
				NodeID:         node.Id,
				CardID:         node.NodeCode,
				Title:          node.Title,
				Series:         firstNonEmpty(nodeExtra.Series, cardSeries(node.NodeCode)),
				Status:         node.Status,
				PhaseName:      phase.PhaseName,
				PhaseOrder:     int(phase.PhaseOrder),
				SortOrder:      int(node.SortOrder),
				Role:           role,
				Schedules:      schedules,
				MemberProgress: memberProgress,
				Tasks:          tasks,
				Documents:      documents,
			})
		}
	}
	return buildLifecycleTaskManagementResponse(row.Id, inputs, l.currentLifecycleMemberUserID()), nil
}

func buildLifecycleTaskManagementResponse(requirementID string, inputs []lifecycleTaskManagementNodeInput, currentUserID string) *types.LifecycleTaskManagementResponse {
	sortedInputs := append([]lifecycleTaskManagementNodeInput(nil), inputs...)
	sort.SliceStable(sortedInputs, func(i, j int) bool {
		if sortedInputs[i].PhaseOrder != sortedInputs[j].PhaseOrder {
			return sortedInputs[i].PhaseOrder < sortedInputs[j].PhaseOrder
		}
		if sortedInputs[i].SortOrder != sortedInputs[j].SortOrder {
			return sortedInputs[i].SortOrder < sortedInputs[j].SortOrder
		}
		return sortedInputs[i].CardID < sortedInputs[j].CardID
	})

	resp := &types.LifecycleTaskManagementResponse{
		RequirementID: requirementID,
		Cards:         []types.LifecycleTaskManagementCard{},
	}
	for _, input := range sortedInputs {
		if strings.TrimSpace(input.Status) == string(types.LifecycleCardStatusSkipped) {
			continue
		}
		rows := buildLifecycleTaskManagementRows(input, currentUserID)
		resp.Cards = append(resp.Cards, types.LifecycleTaskManagementCard{
			NodeID:     input.NodeID,
			CardID:     input.CardID,
			Title:      input.Title,
			Series:     input.Series,
			Status:     input.Status,
			StatusText: lifecycleCardStatusText(types.LifecycleCardStatus(input.Status)),
			PhaseName:  input.PhaseName,
			PhaseOrder: input.PhaseOrder,
			SortOrder:  input.SortOrder,
			Rows:       rows,
		})
		for _, task := range input.Tasks {
			if !isTerminalLifecycleTaskStatus(task.Status) {
				resp.HasRunningTask = true
			}
		}
	}
	return resp
}

func buildLifecycleTaskManagementRows(input lifecycleTaskManagementNodeInput, currentUserID string) []types.LifecycleTaskManagementRow {
	members := taskManagementMembers(input)
	documents := taskManagementDocuments(input.Documents)
	if len(members) == 0 {
		return []types.LifecycleTaskManagementRow{
			newTaskManagementRow(input, taskManagementMember{Username: "未分配"}, input.Title, false, documents, currentUserID, 0),
		}
	}

	rows := make([]types.LifecycleTaskManagementRow, 0, len(members)+2)
	if defaultName := defaultTaskManagementRowName(input); defaultName != "" {
		rows = append(rows, newTaskManagementRow(input, members[0], defaultName, false, documents, currentUserID, len(rows)))
	}
	for _, member := range members {
		rows = append(rows, newTaskManagementRow(input, member, input.Title, false, documents, currentUserID, len(rows)))
	}
	if isTaskManagementDevNode(input) && len(members) > 1 {
		rows = append(rows, newTaskManagementRow(input, members[0], input.Title+"·联调", true, documents, currentUserID, len(rows)))
	}
	return rows
}

func taskManagementMembers(input lifecycleTaskManagementNodeInput) []taskManagementMember {
	membersByUser := map[string]taskManagementMember{}
	order := make([]string, 0)
	for _, schedule := range input.Schedules {
		userID := strings.TrimSpace(schedule.AssigneeUserID)
		if userID == "" {
			continue
		}
		if _, ok := membersByUser[userID]; !ok {
			order = append(order, userID)
		}
		member := membersByUser[userID]
		member.UserID = userID
		member.PlannedStartAt = schedule.PlannedStartAt
		member.PlannedEndAt = schedule.PlannedEndAt
		member.EstimateDays = schedule.EstimateDays
		if schedule.Assignee != nil {
			member.UserKey = schedule.Assignee.UserKey
			member.Username = schedule.Assignee.Username
			member.AvatarURL = schedule.Assignee.AvatarURL
		}
		membersByUser[userID] = member
	}
	if input.MemberProgress != nil {
		for _, progressMember := range input.MemberProgress.Members {
			userID := strings.TrimSpace(progressMember.UserID)
			if userID == "" {
				continue
			}
			if _, ok := membersByUser[userID]; !ok {
				order = append(order, userID)
			}
			member := membersByUser[userID]
			member.UserID = userID
			member.UserKey = firstNonEmpty(member.UserKey, progressMember.UserKey)
			member.Username = firstNonEmpty(member.Username, progressMember.Username, progressMember.UserKey, userID)
			member.PartStatus = strings.TrimSpace(progressMember.PartStatus)
			if progressMember.LastTaskID != nil {
				member.LastTaskID = strings.TrimSpace(*progressMember.LastTaskID)
			}
			if member.PlannedStartAt == nil {
				member.PlannedStartAt = progressMember.PlannedStartAt
			}
			if member.PlannedEndAt == nil {
				member.PlannedEndAt = progressMember.PlannedEndAt
			}
			if member.EstimateDays == nil {
				member.EstimateDays = progressMember.EstimateDays
			}
			membersByUser[userID] = member
		}
	}
	members := make([]taskManagementMember, 0, len(order))
	for _, userID := range order {
		member := membersByUser[userID]
		member.Username = firstNonEmpty(member.Username, member.UserKey, member.UserID, "未分配")
		members = append(members, member)
	}
	return members
}

func taskManagementDocuments(documents []types.LifecycleDocumentOutput) []types.LifecycleTaskManagementDocument {
	if len(documents) == 0 {
		return []types.LifecycleTaskManagementDocument{}
	}
	result := make([]types.LifecycleTaskManagementDocument, 0, len(documents))
	for _, doc := range documents {
		result = append(result, types.LifecycleTaskManagementDocument{
			ID:            doc.ID,
			DocumentID:    doc.DocumentID,
			ArtifactID:    doc.ArtifactID,
			TaskID:        doc.TaskID,
			Name:          doc.Name,
			FileName:      doc.FileName,
			Format:        doc.Format,
			MimeType:      doc.MimeType,
			PreviewSource: doc.PreviewSource,
			UpdatedAt:     doc.UpdatedAt,
		})
	}
	return result
}

func newTaskManagementRow(
	input lifecycleTaskManagementNodeInput,
	member taskManagementMember,
	name string,
	isLink bool,
	documents []types.LifecycleTaskManagementDocument,
	currentUserID string,
	index int,
) types.LifecycleTaskManagementRow {
	status, statusText := taskManagementRowStatus(member.PartStatus)
	canExecute, disabledReason := taskManagementExecuteState(input, member.UserID, currentUserID)
	row := types.LifecycleTaskManagementRow{
		ID:                    fmt.Sprintf("%s:%d:%s", input.CardID, index, member.UserID),
		CardID:                input.CardID,
		RequirementNodeID:     input.NodeID,
		Name:                  name,
		Status:                status,
		StatusText:            statusText,
		AssigneeUserID:        member.UserID,
		AssigneeUserKey:       member.UserKey,
		AssigneeName:          firstNonEmpty(member.Username, "未分配"),
		AssigneeAvatarURL:     member.AvatarURL,
		PlannedStartAt:        member.PlannedStartAt,
		PlannedEndAt:          member.PlannedEndAt,
		EstimateDays:          member.EstimateDays,
		TaskID:                member.LastTaskID,
		IsLink:                isLink,
		CanExecute:            canExecute,
		ExecuteDisabledReason: disabledReason,
		Documents:             append([]types.LifecycleTaskManagementDocument{}, documents...),
	}
	if strings.TrimSpace(row.AssigneeUserID) == "" {
		row.ID = fmt.Sprintf("%s:%d:unassigned", input.CardID, index)
	}
	return row
}

func taskManagementRowStatus(partStatus string) (string, string) {
	switch strings.TrimSpace(partStatus) {
	case "completed":
		return "completed", "已完成"
	case "running", "in_progress":
		return "running", "执行中"
	default:
		return "pending", "待开始"
	}
}

func taskManagementTaskStatus(status string) (string, string) {
	switch strings.TrimSpace(status) {
	case "success", "completed", "done":
		return "completed", "已完成"
	case "running", "in_progress":
		return "running", "执行中"
	case "failed", "error":
		return "failed", "执行失败"
	case "cancelled", "stopped":
		return "stopped", "已取消"
	default:
		return "pending", "待开始"
	}
}

func taskManagementExecuteState(input lifecycleTaskManagementNodeInput, assigneeUserID, currentUserID string) (bool, string) {
	assigneeUserID = strings.TrimSpace(assigneeUserID)
	currentUserID = strings.TrimSpace(currentUserID)
	if assigneeUserID == "" {
		return false, "未分配负责人"
	}
	if input.Status == string(types.LifecycleCardStatusDone) {
		return false, "节点已完成"
	}
	if input.Status == string(types.LifecycleCardStatusSkipped) {
		return false, "节点已跳过"
	}
	if currentUserID == "" {
		return false, "当前用户未登录"
	}
	if assigneeUserID != currentUserID {
		return false, "非本人任务"
	}
	if input.MemberProgress != nil && !input.MemberProgress.CanCurrentUserExecute {
		return false, firstNonEmpty(input.MemberProgress.ExecuteDisabledReason, "当前用户暂无执行权限")
	}
	return true, ""
}

func defaultTaskManagementRowName(input lifecycleTaskManagementNodeInput) string {
	if isTaskManagementDevNode(input) {
		return "技术方案设计"
	}
	if isTaskManagementQCNode(input) {
		return "测试用例编写"
	}
	return ""
}

func isTaskManagementDevNode(input lifecycleTaskManagementNodeInput) bool {
	return strings.EqualFold(input.Series, "V") || roleMatches(input.Role, "DEV")
}

func isTaskManagementQCNode(input lifecycleTaskManagementNodeInput) bool {
	return strings.EqualFold(input.Series, "T") || roleMatches(input.Role, "QC")
}

func roleMatches(role *types.LifecycleRoleSummary, key string) bool {
	if role == nil {
		return false
	}
	return strings.EqualFold(role.Key, key) || strings.EqualFold(role.Name, key)
}
