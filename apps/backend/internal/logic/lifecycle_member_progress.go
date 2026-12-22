package logic

import (
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type requirementNodeMemberRow struct {
	ID                string
	RequirementID     string
	RequirementNodeID string
	RoleID            string
	UserID            string
	PartStatus        string
	IsPrimary         bool
	SortOrder         int
	CompletedAt       sql.NullTime
	CompletedByUserID sql.NullString
	Remark            sql.NullString
	CreatedAt         time.Time
	UpdatedAt         time.Time
	CreatedBy         sql.NullString
	UpdatedBy         sql.NullString
	DeletedAt         sql.NullTime
	Extra             string
}

type lifecycleMemberTaskSummary struct {
	UserID           string
	TaskCount        int
	ActiveTaskCount  int
	LastTaskID       string
	LastActiveTaskID string
}

func (l *LifecycleAPILogic) syncNodeMembersFromSchedules(requirementID string, node *model.RequirementNodes, schedules []lifecycleNodeSchedule) error {
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil || node == nil {
		return nil
	}
	now := time.Now().UTC()
	members := uniqueScheduleMembers(schedules, node)
	active := make(map[string]struct{}, len(members))
	for _, member := range members {
		userID := strings.TrimSpace(member.AssigneeUserID)
		if userID == "" {
			continue
		}
		active[userID] = struct{}{}
		row := requirementNodeMemberRow{}
		err := l.svcCtx.DefaultDB.Table("requirement_node_members").
			Where("requirement_node_id = ? and user_id = ? and role_id = ? and deleted_at is null", node.Id, userID, node.RoleId).
			First(&row).Error
		if err == nil {
			updates := map[string]any{"is_primary": member.IsPrimary, "sort_order": member.SortOrder, "updated_at": now}
			if err := l.svcCtx.DefaultDB.Table("requirement_node_members").Where("id = ?", row.ID).Updates(updates).Error; err != nil {
				return err
			}
			continue
		}
		if err != nil && err != gorm.ErrRecordNotFound {
			return err
		}
		insert := map[string]any{
			"id":                  uuid.New().String(),
			"requirement_id":      firstNonEmpty(requirementID, node.RequirementId),
			"requirement_node_id": node.Id,
			"role_id":             node.RoleId,
			"user_id":             userID,
			"part_status":         "pending",
			"is_primary":          member.IsPrimary,
			"sort_order":          member.SortOrder,
			"created_at":          now,
			"updated_at":          now,
			"extra":               "{}",
		}
		if err := l.svcCtx.DefaultDB.Table("requirement_node_members").Create(insert).Error; err != nil {
			return err
		}
	}
	query := l.svcCtx.DefaultDB.Table("requirement_node_members").Where("requirement_node_id = ? and deleted_at is null", node.Id)
	if len(active) > 0 {
		query = query.Not("user_id IN ?", memberMapKeys(active))
	}
	return query.Updates(map[string]any{"deleted_at": now, "updated_at": now}).Error
}

func scheduleContainsAssignee(schedules []lifecycleNodeSchedule, node *model.RequirementNodes, userID string) bool {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return false
	}
	for _, schedule := range schedules {
		if strings.TrimSpace(schedule.AssigneeUserID) == userID {
			return true
		}
	}
	return len(schedules) == 0 && node != nil && node.AssigneeUserId.Valid && strings.TrimSpace(node.AssigneeUserId.String) == userID
}

// nodeRoleMatchesUserOnRequirement 节点所属角色须与用户在该需求下的参与角色一致（按 node.role_id，非阶段）。
// 例外：若节点的 assignee_user_id 直接指向该用户，则绕过角色检查——被明确指派即视为参与。
func nodeRoleMatchesUserOnRequirement(userID string, node *model.RequirementNodes, participants []*model.RequirementParticipants) bool {
	if node == nil {
		return false
	}
	userID = strings.TrimSpace(userID)
	if node.AssigneeUserId.Valid && strings.TrimSpace(node.AssigneeUserId.String) == userID {
		return true
	}
	nodeRoleID := strings.TrimSpace(node.RoleId)
	if nodeRoleID == "" {
		return true
	}
	for _, p := range participants {
		if p == nil {
			continue
		}
		if strings.TrimSpace(p.UserId) == userID && strings.TrimSpace(p.RoleId) == nodeRoleID {
			return true
		}
	}
	return false
}

// userAssignedOnNode 用户在该节点上有明确指派（排期 / 负责人 / 节点成员表），与需求级成员无关。
// 一旦节点启用了多人排期，则以排期为准：没有当前用户的个人排期就不算作「我的任务」。
func userAssignedOnNode(userID string, node *model.RequirementNodes, nodeExtra lifecycleNodeExtra, memberUserIDs []string) bool {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return false
	}
	hasSchedules := len(nodeExtra.Schedules) > 0
	for _, schedule := range nodeExtra.Schedules {
		if strings.TrimSpace(schedule.AssigneeUserID) == userID {
			return true
		}
	}
	if hasSchedules {
		return false
	}
	if node != nil && node.AssigneeUserId.Valid && strings.TrimSpace(node.AssigneeUserId.String) == userID {
		return true
	}
	for _, memberID := range memberUserIDs {
		if strings.TrimSpace(memberID) == userID {
			return true
		}
	}
	return false
}

// nodeParticipatesUser 判断用户是否参与该节点：角色匹配 + 节点级指派。
func nodeParticipatesUser(userID string, node *model.RequirementNodes, nodeExtra lifecycleNodeExtra, memberUserIDs []string, participants []*model.RequirementParticipants) bool {
	if !nodeRoleMatchesUserOnRequirement(userID, node, participants) {
		return false
	}
	return userAssignedOnNode(userID, node, nodeExtra, memberUserIDs)
}

func (l *LifecycleAPILogic) setTaskAssignee(taskID, assigneeUserID string) error {
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil || strings.TrimSpace(taskID) == "" || strings.TrimSpace(assigneeUserID) == "" {
		return nil
	}
	return l.svcCtx.DefaultDB.Table("requirement_tasks").Where("id = ?", taskID).Updates(map[string]any{"assignee_user_id": strings.TrimSpace(assigneeUserID), "updated_at": time.Now().UTC()}).Error
}

func (l *LifecycleAPILogic) markNodeMemberRunning(requirementID string, node *model.RequirementNodes, userID string) error {
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil || node == nil || strings.TrimSpace(userID) == "" {
		return nil
	}
	if err := l.syncNodeMembersFromSchedules(requirementID, node, schedulesFromNode(node)); err != nil {
		return err
	}
	return l.svcCtx.DefaultDB.Table("requirement_node_members").
		Where("requirement_node_id = ? and user_id = ? and deleted_at is null and part_status <> ?", node.Id, strings.TrimSpace(userID), "completed").
		Updates(map[string]any{"part_status": "running", "updated_at": time.Now().UTC()}).Error
}

func schedulesFromNode(node *model.RequirementNodes) []lifecycleNodeSchedule {
	if node == nil {
		return nil
	}
	extra := lifecycleNodeExtra{}
	_, _ = parseExtraBucket(node.Extra, &extra)
	return extra.Schedules
}

type scheduleMember struct {
	AssigneeUserID string
	Schedule       lifecycleNodeSchedule
	IsPrimary      bool
	SortOrder      int
}

func uniqueScheduleMembers(schedules []lifecycleNodeSchedule, node *model.RequirementNodes) []scheduleMember {
	seen := map[string]struct{}{}
	result := make([]scheduleMember, 0, len(schedules))
	primaryUserID := ""
	if node != nil && node.AssigneeUserId.Valid {
		primaryUserID = strings.TrimSpace(node.AssigneeUserId.String)
	}
	for index, schedule := range schedules {
		userID := strings.TrimSpace(schedule.AssigneeUserID)
		if userID == "" {
			continue
		}
		if _, ok := seen[userID]; ok {
			continue
		}
		seen[userID] = struct{}{}
		result = append(result, scheduleMember{AssigneeUserID: userID, Schedule: schedule, IsPrimary: userID == primaryUserID || (primaryUserID == "" && index == 0), SortOrder: index})
	}
	if len(result) == 0 && primaryUserID != "" {
		result = append(result, scheduleMember{AssigneeUserID: primaryUserID, Schedule: lifecycleNodeSchedule{AssigneeUserID: primaryUserID}, IsPrimary: true, SortOrder: 0})
	}
	return result
}

func (l *LifecycleAPILogic) buildMemberProgress(requirementID string, node *model.RequirementNodes, role *types.LifecycleRoleSummary, schedules []types.LifecycleCardSchedule, tasks []types.LifecycleTask) (*types.LifecycleMemberProgress, error) {
	if node == nil {
		return nil, nil
	}
	members := membersFromCardSchedules(schedules, node)
	if err := l.ensureProgressRows(requirementID, node, members); err != nil {
		return nil, err
	}
	progressRows, err := l.loadNodeMemberRows(node.Id)
	if err != nil {
		return nil, err
	}
	progressByUser := map[string]requirementNodeMemberRow{}
	for _, row := range progressRows {
		progressByUser[row.UserID] = row
	}
	taskSummary := taskSummaryByAssignee(tasks)
	currentUserID := l.currentLifecycleMemberUserID()
	resp := &types.LifecycleMemberProgress{Mode: "member_progress", Members: []types.LifecycleMemberProgressMember{}, ClosedAt: nil}
	if closed, err := l.loadNodeClosedInfo(node.Id); err == nil {
		resp.ClosedAt = closed.closedAt
		resp.ClosedBy = closed.closedBy
	}
	for _, member := range members {
		user, err := l.loadUserSummary(member.AssigneeUserID)
		if err != nil {
			return nil, err
		}
		row, ok := progressByUser[member.AssigneeUserID]
		partStatus := "pending"
		var completedAt *int64
		var completedBy *string
		if ok {
			partStatus = strings.TrimSpace(row.PartStatus)
			if partStatus == "" {
				partStatus = "pending"
			}
			completedAt = nullableTimeToUnixTimestamp(row.CompletedAt.Time, row.CompletedAt.Valid)
			if row.CompletedByUserID.Valid {
				completedBy = stringPtr(row.CompletedByUserID.String)
			}
		}
		if partStatus == "pending" && taskSummary[member.AssigneeUserID].ActiveTaskCount > 0 {
			partStatus = "running"
		}
		if partStatus == "completed" {
			resp.CompletedAssignees++
		}
		if member.AssigneeUserID == currentUserID {
			resp.CurrentUserPartStatus = partStatus
		}
		summary := taskSummary[member.AssigneeUserID]
		entry := types.LifecycleMemberProgressMember{
			UserID:         member.AssigneeUserID,
			PartStatus:     partStatus,
			TaskCount:      summary.TaskCount,
			LastTaskID:     optionalString(summary.LastTaskID),
			PlannedStartAt: member.PlannedStartAt,
			PlannedEndAt:   member.PlannedEndAt,
			EstimateDays:   member.EstimateDays,
			CompletedAt:    completedAt,
			CompletedBy:    completedBy,
		}
		if user != nil {
			entry.UserKey = user.UserKey
			entry.Username = user.Username
			entry.AvatarURL = user.AvatarURL
		}
		if role != nil {
			entry.RoleID = role.ID
			entry.RoleKey = role.Key
			entry.RoleName = role.Name
		}
		resp.Members = append(resp.Members, entry)
	}
	resp.TotalAssignees = len(resp.Members)
	resp.ProgressText = fmt.Sprintf("%d/%d 人已完成", resp.CompletedAssignees, resp.TotalAssignees)
	resp.PendingMembersText = pendingMembersText(resp.Members, resp.ClosedAt != nil)
	closed := node.Status == string(types.LifecycleCardStatusDone) || node.Status == string(types.LifecycleCardStatusSkipped)
	inMembers := currentUserID != "" && containsMember(resp.Members, currentUserID)
	artifactBlockReason, err := l.nodeArtifactBlocksCompleteOwnPart(node.Id)
	if err != nil {
		return nil, err
	}
	resp.CanCurrentUserExecute = inMembers && !closed
	resp.CanCurrentUserCompleteOwnPart = inMembers && !closed && resp.CurrentUserPartStatus != "completed" && artifactBlockReason == ""
	resp.CanCurrentUserCompleteNode = (inMembers || currentUserID != "") && !closed
	if !resp.CanCurrentUserExecute {
		resp.ExecuteDisabledReason = disabledReason(inMembers, closed, "not_node_member")
	}
	if !resp.CanCurrentUserCompleteOwnPart {
		if resp.CurrentUserPartStatus == "completed" {
			resp.CompleteOwnPartDisabledReason = "already_completed"
		} else if artifactBlockReason != "" {
			resp.CompleteOwnPartDisabledReason = artifactBlockReason
		} else {
			resp.CompleteOwnPartDisabledReason = disabledReason(inMembers, closed, "not_node_member")
		}
	}
	if !resp.CanCurrentUserCompleteNode {
		resp.CompleteNodeDisabledReason = disabledReason(currentUserID != "", closed, "no_card_edit_permission")
	}
	return resp, nil
}

func membersFromCardSchedules(schedules []types.LifecycleCardSchedule, node *model.RequirementNodes) []types.LifecycleCardSchedule {
	seen := map[string]struct{}{}
	result := make([]types.LifecycleCardSchedule, 0, len(schedules))
	for _, schedule := range schedules {
		userID := strings.TrimSpace(schedule.AssigneeUserID)
		if userID == "" {
			continue
		}
		if _, ok := seen[userID]; ok {
			continue
		}
		seen[userID] = struct{}{}
		result = append(result, schedule)
	}
	if len(result) == 0 && node != nil && node.AssigneeUserId.Valid {
		result = append(result, types.LifecycleCardSchedule{AssigneeUserID: node.AssigneeUserId.String})
	}
	return result
}

func (l *LifecycleAPILogic) currentLifecycleMemberUserID() string {
	userID := strings.TrimSpace(l.resolveActorUserID(""))
	if userID == "" || l == nil || l.svcCtx == nil || l.svcCtx.UsersModel == nil {
		return userID
	}
	if row, err := l.svcCtx.UsersModel.FindOne(l.ctx, userID); err == nil && row != nil {
		return row.Id
	}
	if row, err := l.svcCtx.UsersModel.FindOneByUserKey(l.ctx, userID); err == nil && row != nil {
		return row.Id
	}
	return userID
}

func (l *LifecycleAPILogic) ensureProgressRows(requirementID string, node *model.RequirementNodes, members []types.LifecycleCardSchedule) error {
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil || node == nil {
		return nil
	}
	schedules := make([]lifecycleNodeSchedule, 0, len(members))
	for _, member := range members {
		schedules = append(schedules, lifecycleNodeSchedule{AssigneeUserID: member.AssigneeUserID, EstimateDays: member.EstimateDays})
	}
	return l.syncNodeMembersFromSchedules(requirementID, node, schedules)
}

func (l *LifecycleAPILogic) loadNodeMemberRows(nodeID string) ([]requirementNodeMemberRow, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return []requirementNodeMemberRow{}, nil
	}
	var rows []requirementNodeMemberRow
	err := l.svcCtx.DefaultDB.Table("requirement_node_members").Where("requirement_node_id = ? and deleted_at is null", nodeID).Order("sort_order asc, created_at asc").Find(&rows).Error
	return rows, err
}

func taskSummaryByAssignee(tasks []types.LifecycleTask) map[string]lifecycleMemberTaskSummary {
	result := map[string]lifecycleMemberTaskSummary{}
	for _, task := range tasks {
		userID := strings.TrimSpace(task.AssigneeUserID)
		if userID == "" {
			continue
		}
		summary := result[userID]
		summary.UserID = userID
		summary.TaskCount++
		if summary.LastTaskID == "" || task.CreatedAt >= 0 {
			summary.LastTaskID = task.ID
		}
		if !isTerminalLifecycleTaskStatus(task.Status) {
			summary.ActiveTaskCount++
			if summary.LastActiveTaskID == "" || task.CreatedAt >= 0 {
				summary.LastActiveTaskID = task.ID
			}
		}
		result[userID] = summary
	}
	return result
}

func isTerminalLifecycleTaskStatus(status string) bool {
	switch strings.TrimSpace(status) {
	case "success", "failed", "error", "cancelled", "stopped":
		return true
	default:
		return false
	}
}

type nodeClosedInfo struct {
	closedBy *types.LifecycleUserSummary
	closedAt *int64
}

func (l *LifecycleAPILogic) loadNodeClosedInfo(nodeID string) (nodeClosedInfo, error) {
	info := nodeClosedInfo{}
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return info, nil
	}
	var row struct {
		ClosedByUserID sql.NullString `gorm:"column:closed_by_user_id"`
		ClosedAt       sql.NullTime   `gorm:"column:closed_at"`
	}
	if err := l.svcCtx.DefaultDB.Table("requirement_nodes").Select("closed_by_user_id, closed_at").Where("id = ?", nodeID).Scan(&row).Error; err != nil {
		return info, err
	}
	info.closedAt = nullableTimeToUnixTimestamp(row.ClosedAt.Time, row.ClosedAt.Valid)
	if row.ClosedByUserID.Valid {
		user, err := l.loadUserSummary(row.ClosedByUserID.String)
		if err != nil {
			return info, err
		}
		info.closedBy = user
	}
	return info, nil
}

func pendingMembersText(members []types.LifecycleMemberProgressMember, closed bool) string {
	pending := make([]string, 0)
	for _, member := range members {
		if member.PartStatus != "completed" {
			pending = append(pending, firstNonEmpty(member.Username, member.UserKey, member.UserID))
		}
	}
	if len(pending) == 0 {
		return ""
	}
	if closed {
		return strings.Join(pending, "、") + " 未标记完成，节点已收口完成"
	}
	return strings.Join(pending, "、") + " 尚未标记完成，有权限成员仍可完成节点"
}

func containsMember(members []types.LifecycleMemberProgressMember, userID string) bool {
	for _, member := range members {
		if member.UserID == userID {
			return true
		}
	}
	return false
}

func disabledReason(allowed bool, closed bool, fallback string) string {
	if closed {
		return "card_closed"
	}
	if !allowed {
		return fallback
	}
	return ""
}

// nodeArtifactBlocksCompleteOwnPart 校验 node 下 artifact 是否允许完成个人部分。
// 无物料可直接完成；存在 DRAFT 且无 FINAL 时返回禁用原因。
func (l *LifecycleAPILogic) nodeArtifactBlocksCompleteOwnPart(nodeID string) (string, error) {
	if l.svcCtx == nil || l.svcCtx.TaskArtifactsModel == nil {
		return "", nil
	}
	artifacts, err := l.svcCtx.TaskArtifactsModel.FindActiveByNode(l.ctx, strings.TrimSpace(nodeID))
	if err != nil {
		return "", err
	}
	if len(artifacts) == 0 {
		return "", nil
	}
	types := make([]string, 0, len(artifacts))
	for _, artifact := range artifacts {
		if artifact == nil {
			continue
		}
		types = append(types, artifact.ArtifactType)
	}
	return nodeArtifactCompletionBlockReason(types), nil
}

// nodeArtifactCompletionBlockReason is the canonical artifact gate shared by
// lifecycle completion and Agent blocker rendering.
func nodeArtifactCompletionBlockReason(artifactTypes []string) string {
	hasDraft := false
	hasFinal := false
	for _, artifactType := range artifactTypes {
		if strings.EqualFold(strings.TrimSpace(artifactType), "FINAL") {
			hasFinal = true
		} else {
			hasDraft = true
		}
	}
	if hasDraft && !hasFinal {
		return "draft_without_final"
	}
	return ""
}

// nodeWorkItemsBlockComplete 校验 node 下关联的 work_item 是否都已完成。
// 无 work_item 或全部 completed 时返回空字符串（允许完成节点）；
// 存在未完成的 work_item 时返回阻止原因和文案。
func (l *LifecycleAPILogic) nodeWorkItemsBlockComplete(nodeID string) (string, error) {
	if l.svcCtx == nil || l.svcCtx.WorkItemsModel == nil {
		return "", nil
	}
	count, err := l.svcCtx.WorkItemsModel.CountIncompleteByNode(l.ctx, nodeID)
	if err != nil {
		return "", err
	}
	if count > 0 {
		return fmt.Sprintf("该节点还有 %d 个工作项未完成，请先完成所有工作项后再完成节点", count), nil
	}
	return "", nil
}

func memberMapKeys(values map[string]struct{}) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func optionalString(value string) *string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return &value
}

func stringPtr(value string) *string {
	return &value
}
