package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
)

// syncTasksFromMembersDelta 对比旧/新成员，联动任务创建/删除
// - 新增用户：为该角色所有节点创建 work_item
// - 删除用户：检查产物/状态后删除 work_item 或阻断
func (l *LifecycleAPILogic) syncTasksFromMembersDelta(
	requirementID string,
	oldMembers, newMembers []types.CreateLifecycleProjectMemberRoleGroup,
) error {
	if err := l.syncRuleTasksFromMembersDelta(requirementID, oldMembers, newMembers); err != nil {
		return err
	}
	oldMap := membersToRoleUserMap(oldMembers)
	newMap := membersToRoleUserMap(newMembers)

	// 收集所有 roleKey
	allRoleKeys := make(map[string]bool)
	for k := range oldMap {
		allRoleKeys[k] = true
	}
	for k := range newMap {
		allRoleKeys[k] = true
	}

	// 查询该需求下所有节点（按 roleKey 分组）
	nodesByRole, err := l.loadNodesByRoleKey(requirementID)
	if err != nil {
		return err
	}

	mutated := false
	for roleKey := range allRoleKeys {
		if requirementMemberSkipsTaskSync(roleKey) {
			continue
		}
		oldUsers := oldMap[roleKey]
		newUsers := newMap[roleKey]

		// 如果整个角色被删除，检查该角色下是否有已完成的任务
		if len(oldUsers) > 0 && len(newUsers) == 0 {
			if err := l.isRoleDeletionProtected(requirementID, roleKey); err != nil {
				return err
			}
		}

		// 找出新增和删除的用户
		added, removed := diffUsers(oldUsers, newUsers)
		if len(added) > 0 || len(removed) > 0 {
			mutated = true
		}

		// 新增用户 → 创建任务
		for _, userID := range added {
			if err := l.createTasksForUser(requirementID, userID, roleKey, nodesByRole[roleKey]); err != nil {
				return err
			}
		}

		// 删除用户 → 检查保护后删除任务
		for _, userID := range removed {
			protected, reason, err := l.isUserTasksProtected(requirementID, userID, roleKey)
			if err != nil {
				return err
			}
			if protected {
				return fmt.Errorf("无法移除角色 %s 的成员：%s", roleKey, reason)
			}
			if err := l.deleteTasksForUser(requirementID, userID, roleKey, nodesByRole[roleKey]); err != nil {
				return err
			}
		}
	}

	if mutated {
		l.syncRequirementReleasedDateByRequirementID(requirementID)
	}
	return nil
}

func (l *LifecycleAPILogic) syncRequirementReleasedDateByRequirementID(requirementID string) {
	if l == nil {
		return
	}
	NewWorkItemService(l.ctx, l.svcCtx).syncRequirementReleasedDate(&model.WorkItems{
		RequirementId: strings.TrimSpace(requirementID),
		WorkItemType:  "requirement",
	})
}

// membersToRoleUserMap 将 members 数组转为 roleKey -> []userID 映射
func membersToRoleUserMap(members []types.CreateLifecycleProjectMemberRoleGroup) map[string][]string {
	result := make(map[string][]string)
	seen := make(map[string]map[string]bool)
	for _, m := range members {
		rk := strings.ToUpper(strings.TrimSpace(m.RoleKey))
		if rk == "" || strings.EqualFold(strings.TrimSpace(m.MemberType), "WATCHER") {
			continue
		}
		if seen[rk] == nil {
			seen[rk] = make(map[string]bool)
			result[rk] = make([]string, 0, len(m.Users))
		}
		for _, u := range m.Users {
			u = strings.TrimSpace(u)
			if u != "" && !seen[rk][u] {
				seen[rk][u] = true
				result[rk] = append(result[rk], u)
			}
		}
	}
	return result
}

// diffUsers 对比旧/新用户，返回 added 和 removed
func diffUsers(oldUsers, newUsers []string) (added, removed []string) {
	newSet := make(map[string]bool)
	for _, u := range newUsers {
		newSet[u] = true
	}
	oldSet := make(map[string]bool)
	for _, u := range oldUsers {
		oldSet[u] = true
	}
	for _, u := range newUsers {
		if !oldSet[u] {
			added = append(added, u)
		}
	}
	for _, u := range oldUsers {
		if !newSet[u] {
			removed = append(removed, u)
		}
	}
	return
}

// loadNodesByRoleKey 查询需求下所有节点，按 roleKey 分组
func (l *LifecycleAPILogic) loadNodesByRoleKey(requirementID string) (map[string][]*model.RequirementNodes, error) {
	if l.svcCtx.DefaultDB == nil {
		return nil, nil
	}
	type nodeRow struct {
		NodeID             string `db:"node_id"`
		RoleKey            string `db:"role_key"`
		NodeCode           string `db:"node_code"`
		Title              string `db:"title"`
		Status             string `db:"status"`
		Requirement        string `db:"requirement_id"`
		SkipTaskGeneration bool   `db:"skip_task_generation"`
	}
	var rows []nodeRow
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
		SELECT rn.id as node_id, r.role_key, rn.node_code, rn.title, rn.status, rn.requirement_id, rn.skip_task_generation
		FROM requirement_nodes rn
		JOIN roles r ON r.id = rn.role_id AND r.deleted_at IS NULL
		WHERE rn.requirement_id = ? AND rn.deleted_at IS NULL AND (rn.default_task_rules IS NULL OR rn.default_task_rules = 'null'::jsonb)
	`, requirementID).Scan(&rows).Error
	if err != nil {
		return nil, err
	}

	result := make(map[string][]*model.RequirementNodes)
	for _, row := range rows {
		rk := strings.ToUpper(strings.TrimSpace(row.RoleKey))
		node := &model.RequirementNodes{
			Id:                 row.NodeID,
			RequirementId:      row.Requirement,
			NodeCode:           row.NodeCode,
			Title:              row.Title,
			Status:             row.Status,
			SkipTaskGeneration: row.SkipTaskGeneration,
		}
		result[rk] = append(result[rk], node)
	}
	return result, nil
}

// createTasksForUser 为某用户在该角色所有节点下创建 work_item
func (l *LifecycleAPILogic) createTasksForUser(
	requirementID, userID, roleKey string,
	nodes []*model.RequirementNodes,
) error {
	_ = roleKey
	if l.svcCtx.WorkItemsModel == nil || l.svcCtx.DefaultDB == nil {
		return nil
	}
	now := time.Now().UTC()

	for _, node := range nodes {
		if node == nil {
			continue
		}
		// 跳过不需生成子任务的节点
		if node.SkipTaskGeneration {
			continue
		}
		// 去重：检查该节点是否已有该用户的 work_item
		var count int64
		err := l.svcCtx.DefaultDB.Table("work_items").
			Where("requirement_id = ? AND requirement_node_id = ? AND assignee_user_id = ? AND work_item_type <> 'review' AND deleted_at IS NULL",
				requirementID, node.Id, userID).
			Count(&count).Error
		if err != nil {
			logx.WithContext(l.ctx).Errorf("createTasksForUser: count failed: %v", err)
			continue
		}
		if count > 0 {
			continue // 已存在，跳过
		}

		releaseTag := resolveWorkItemReleaseTagForAssignee(l.ctx, l.svcCtx, node.Title, userID)
		wi := &model.WorkItems{
			Id:                uuid.New().String(),
			RequirementId:     requirementID,
			RequirementNodeId: node.Id,
			WorkItemType:      "requirement",
			Title:             node.Title,
			AssigneeUserId:    sql.NullString{String: userID, Valid: true},
			Status:            "pending",
			ReleaseTag:        releaseTag,
			Extra:             "{}",
			CreatedAt:         now,
			UpdatedAt:         now,
		}
		var releaseTagArg interface{}
		if releaseTag.Valid {
			releaseTagArg = releaseTag.String
		}
		// 使用 DefaultDB（事务连接）插入，避免与 go-zero sqlx 模型混用连接
		err = l.svcCtx.DefaultDB.Exec(
			"INSERT INTO work_items (id, requirement_id, requirement_node_id, work_item_type, title, assignee_user_id, status, extra, created_at, updated_at, release_tag) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
			wi.Id, wi.RequirementId, wi.RequirementNodeId, wi.WorkItemType, wi.Title,
			userID, wi.Status, wi.Extra, wi.CreatedAt, wi.UpdatedAt, releaseTagArg,
		).Error
		if err != nil {
			logx.WithContext(l.ctx).Errorf("createTasksForUser: insert failed for node %s user %s: %v", node.Id, userID, err)
			return err
		}
		workItemService := NewWorkItemService(l.ctx, l.svcCtx)
		workItemService.afterCommit = l.afterCommit
		workItemService.webhookInTransaction = true
		if strings.EqualFold(strings.TrimSpace(node.NodeCode), review.QualityNodeCode) {
			if _, err := workItemService.ensureQualityReviewWorkItemForSourceInTx(wi); err != nil {
				return err
			}
		}
		if err := workItemService.enqueueTaskProgressPatch(wi, []string{"STATUS"}); err != nil {
			return err
		}
	}

	return nil
}

// isRoleDeletionProtected 检查删除角色是否受保护（该角色下任意用户有已完成任务）
func (l *LifecycleAPILogic) isRoleDeletionProtected(requirementID, roleKey string) error {
	if l.svcCtx.DefaultDB == nil {
		return nil
	}

	// 查该角色下是否有任何已完成状态的 work_items（不含 skipped 节点）
	var completedCount int64
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
		SELECT COUNT(*)
		FROM work_items wi
		JOIN requirement_nodes rn ON rn.id::text = wi.requirement_node_id AND rn.deleted_at IS NULL
		JOIN roles r ON r.id = rn.role_id AND r.deleted_at IS NULL
		WHERE wi.requirement_id = ?
		  AND upper(trim(r.role_key)) = ?
		  AND (rn.default_task_rules IS NULL OR rn.default_task_rules = 'null'::jsonb)
		  AND lower(trim(wi.status)) IN ('success', 'completed', 'done')
		  AND wi.work_item_type <> 'review'
		  AND wi.deleted_at IS NULL
		  AND rn.status != 'skipped'
	`, requirementID, strings.ToUpper(strings.TrimSpace(roleKey))).Scan(&completedCount).Error
	if err != nil {
		return err
	}
	if completedCount > 0 {
		return fmt.Errorf("角色 %s 下存在已完成的任务，无法移除", roleKey)
	}
	return nil
}

// isUserTasksProtected 检查用户在指定角色的任务是否受保护（有终稿产物或任务已完成）
func (l *LifecycleAPILogic) isUserTasksProtected(
	requirementID, userID, roleKey string,
) (bool, string, error) {
	if l.svcCtx.DefaultDB == nil {
		return false, "", nil
	}

	// 查该角色下的所有未 skipped 节点 ID
	var nodeIDs []string
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
		SELECT rn.id
		FROM requirement_nodes rn
		JOIN roles r ON r.id = rn.role_id AND r.deleted_at IS NULL
		WHERE rn.requirement_id = ? AND upper(trim(r.role_key)) = ? AND rn.deleted_at IS NULL AND rn.status != 'skipped' AND (rn.default_task_rules IS NULL OR rn.default_task_rules = 'null'::jsonb)
	`, requirementID, strings.ToUpper(strings.TrimSpace(roleKey))).Scan(&nodeIDs).Error
	if err != nil || len(nodeIDs) == 0 {
		return false, "", err
	}

	// 构建 IN 占位符
	placeholders := make([]string, len(nodeIDs))
	args := make([]interface{}, 0, 2+len(nodeIDs))
	args = append(args, userID)
	for i, id := range nodeIDs {
		placeholders[i] = "?"
		args = append(args, id)
	}

	type taskCheck struct {
		TaskID           string `db:"task_id"`
		TaskStatus       string `db:"task_status"`
		HasFinalArtifact int64  `db:"has_final_artifact"`
		HasAssets        int64  `db:"has_assets"`
	}

	var tasks []taskCheck
	err = l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(
		fmt.Sprintf(`
			SELECT
				wi.id as task_id,
				wi.status as task_status,
				COUNT(CASE WHEN ta.id IS NOT NULL AND ta.deleted_at IS NULL AND ta.status = 'ACTIVE' AND ta.artifact_type = 'FINAL' THEN 1 END) as has_final_artifact,
				COUNT(CASE WHEN ra.id IS NOT NULL AND ra.deleted_at IS NULL THEN 1 END) as has_assets
			FROM work_items wi
			LEFT JOIN task_artifacts ta ON ta.work_item_id = wi.id::text AND ta.deleted_at IS NULL AND ta.status = 'ACTIVE' AND ta.artifact_type = 'FINAL'
			LEFT JOIN requirement_tasks rt ON rt.work_item_id = wi.id::text AND rt.deleted_at IS NULL
			LEFT JOIN requirement_assets ra ON ra.requirement_task_id = rt.id AND ra.deleted_at IS NULL
			WHERE wi.assignee_user_id = ?
			  AND wi.requirement_node_id IN (%s)
			  AND wi.work_item_type <> 'review'
			  AND wi.deleted_at IS NULL
			GROUP BY wi.id, wi.status
		`, strings.Join(placeholders, ",")),
		args...,
	).Scan(&tasks).Error
	if err != nil {
		return false, "", err
	}

	for _, t := range tasks {
		status := strings.ToLower(strings.TrimSpace(t.TaskStatus))
		if t.HasFinalArtifact > 0 {
			return true, "该成员已有终稿产出物，请先到任务页面处理", nil
		}
		if t.HasAssets > 0 {
			return true, "该成员已有产出物，请先到任务页面处理", nil
		}
		// 只拦截已完成状态
		if status == "success" || status == "completed" || status == "done" {
			return true, "该成员的任务已完成，请先到任务页面处理", nil
		}
	}

	return false, "", nil
}

func requirementMemberSkipsTaskSync(roleKey string) bool {
	switch strings.ToUpper(strings.TrimSpace(roleKey)) {
	case "PM", "PMO":
		return true
	default:
		return false
	}
}

func requirementMemberParticipatesInTaskSync(roleKey, memberType string) bool {
	if strings.EqualFold(strings.TrimSpace(memberType), "WATCHER") {
		return false
	}
	return !requirementMemberSkipsTaskSync(roleKey)
}

func (l *LifecycleAPILogic) errIfRequirementMemberRemovalBlocked(requirementID, userID, roleKey, memberType string) error {
	if !requirementMemberParticipatesInTaskSync(roleKey, memberType) {
		return nil
	}
	protected, reason, err := l.isUserTasksProtected(requirementID, userID, roleKey)
	if err != nil {
		return err
	}
	if protected {
		return fmt.Errorf("无法移除角色 %s 的成员：%s", roleKey, reason)
	}
	return nil
}

func (l *LifecycleAPILogic) deleteTasksAfterRequirementMemberRemoved(requirementID, userID, roleKey, memberType string) error {
	if !requirementMemberParticipatesInTaskSync(roleKey, memberType) {
		return nil
	}
	nodesByRole, err := l.loadNodesByRoleKey(requirementID)
	if err != nil {
		return err
	}
	return l.deleteTasksForUser(requirementID, userID, roleKey, nodesByRole[strings.ToUpper(strings.TrimSpace(roleKey))])
}

// deleteTasksForUser 软删除某用户在该角色所有节点下的 work_items（复用 WorkItemService 的保护检查）
func (l *LifecycleAPILogic) deleteTasksForUser(
	requirementID, userID, roleKey string,
	nodes []*model.RequirementNodes,
) error {
	if l.svcCtx.DefaultDB == nil || l.svcCtx.WorkItemsModel == nil {
		return nil
	}

	// 收集该用户在该角色下的所有普通任务；节点编码用于限制质量审查联动范围。
	type linkedWorkItem struct {
		ID                string `gorm:"column:id"`
		RequirementNodeID string `gorm:"column:requirement_node_id"`
		NodeCode          string `gorm:"column:node_code"`
	}
	var workItems []linkedWorkItem
	nodeIDs := make([]string, 0, len(nodes))
	qualityNodeIDs := make(map[string]struct{})
	for _, n := range nodes {
		if n != nil {
			nodeIDs = append(nodeIDs, n.Id)
			if strings.EqualFold(strings.TrimSpace(n.NodeCode), review.QualityNodeCode) {
				qualityNodeIDs[n.Id] = struct{}{}
			}
		}
	}
	if len(nodeIDs) > 0 {
		if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
			SELECT wi.id, wi.requirement_node_id FROM work_items wi
			WHERE wi.requirement_id = ? AND wi.assignee_user_id = ? AND wi.requirement_node_id IN (?)
			  AND wi.work_item_type <> 'review' AND wi.deleted_at IS NULL
		`, requirementID, userID, nodeIDs).Scan(&workItems).Error; err != nil {
			return err
		}
	}

	// Rule-generated tasks are removed by syncRuleTasksFromMembersDelta; manual tasks use the node role.
	var manualRuleItems []linkedWorkItem
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
		SELECT wi.id, wi.requirement_node_id, rn.node_code FROM work_items wi
		JOIN requirement_nodes rn ON rn.id::text = wi.requirement_node_id::text AND rn.deleted_at IS NULL
		JOIN roles r ON r.id = rn.role_id AND r.deleted_at IS NULL
		WHERE wi.requirement_id = ? AND wi.assignee_user_id = ? AND upper(trim(r.role_key)) = ?
		  AND jsonb_typeof(rn.default_task_rules) = 'array' AND wi.source_task_rule_key IS NULL
		  AND wi.work_item_type <> 'review' AND wi.deleted_at IS NULL
	`, requirementID, userID, strings.ToUpper(strings.TrimSpace(roleKey))).Scan(&manualRuleItems).Error
	if err != nil {
		return err
	}
	workItems = append(workItems, manualRuleItems...)
	if len(workItems) == 0 {
		return nil
	}

	// 复用 WorkItemService 的保护检查逻辑
	wiSvc := NewWorkItemService(l.ctx, l.svcCtx)
	wiSvc.afterCommit = l.afterCommit
	workItemIDs := make([]string, 0, len(workItems))
	for _, item := range workItems {
		workItemIDs = append(workItemIDs, item.ID)
		if err := wiSvc.CheckWorkItemDeletion(item.ID); err != nil {
			return fmt.Errorf("无法移除角色 %s 的成员：%s", roleKey, err.Error())
		}
		_, isQualitySource := qualityNodeIDs[item.RequirementNodeID]
		if !isQualitySource && !strings.EqualFold(item.NodeCode, review.QualityNodeCode) {
			continue
		}
		reviewWorkItemID, err := wiSvc.softDeleteQualityReviewForSourceInTx(&model.WorkItems{Id: item.ID})
		if err != nil {
			return err
		}
		if reviewWorkItemID == "" {
			continue
		}
		reviewID := reviewWorkItemID
		run := func(committed *LifecycleAPILogic) {
			if committed != nil {
				DeleteQualityReviewAfterCommit(committed.svcCtx, reviewID)
			}
		}
		if l.afterCommit != nil {
			*l.afterCommit = append(*l.afterCommit, run)
		} else {
			run(NewLifecycleAPILogic(l.ctx, l.svcCtx))
		}
	}

	// 批量软删除
	now := time.Now().UTC()
	placeholders := make([]string, len(workItemIDs))
	args := make([]interface{}, 0, 3+len(workItemIDs))
	args = append(args, now, now, requirementID, userID)
	for i, id := range workItemIDs {
		placeholders[i] = "?"
		args = append(args, id)
	}

	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Exec(
		fmt.Sprintf(
			"UPDATE work_items SET deleted_at = ?, updated_at = ? WHERE requirement_id = ? AND assignee_user_id = ? AND id IN (%s)",
			strings.Join(placeholders, ","),
		),
		args...,
	).Error; err != nil {
		return err
	}
	affectedNodes := make([]string, 0, len(workItems))
	for _, item := range workItems {
		affectedNodes = append(affectedNodes, item.RequirementNodeID)
	}
	l.syncNodeStatusesAfterMemberTaskDeletion(requirementID, affectedNodes)
	return nil
}

// 等成员及其任务全部提交后再汇总，避免替换成员时先删后增导致节点提前完成，
// 也避免需求 PATCH 随后写回旧的 extra.Cards 覆盖节点联动结果。
func (l *LifecycleAPILogic) syncNodeStatusesAfterMemberTaskDeletion(requirementID string, nodeIDs []string) {
	seen := make(map[string]bool)
	for _, nodeID := range nodeIDs {
		nodeID = strings.TrimSpace(nodeID)
		if nodeID == "" || seen[nodeID] {
			continue
		}
		seen[nodeID] = true
		l.afterCommitOrRun(func(run *LifecycleAPILogic) {
			service := NewWorkItemService(asyncWebhookContext(run.ctx), run.svcCtx)
			if err := service.syncNodeStatusFromWorkItems(&model.WorkItems{
				RequirementId: requirementID, RequirementNodeId: nodeID, WorkItemType: "requirement",
			}); err != nil {
				logx.WithContext(run.ctx).Errorf("sync node after member task deletion: req=%s node=%s err=%v", requirementID, nodeID, err)
			}
		})
	}
}

// syncMembersFromTasks 全局扫描某需求的所有 work_items，与 members 对比同步
// 用于任务创建/删除/修改负责人后，自动更新需求成员
func (l *LifecycleAPILogic) syncMembersFromTasks(requirementID string) {
	if l.svcCtx.DefaultDB == nil || l.svcCtx.RequirementsModel == nil {
		return
	}
	// 查询该需求所有未删除的 work_items 的 assignee_user_id + roleKey
	type taskUser struct {
		UserID  string `db:"user_id"`
		RoleKey string `db:"role_key"`
	}
	var taskUsers []taskUser
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
		SELECT DISTINCT wi.assignee_user_id as user_id, r.role_key
		FROM work_items wi
		JOIN requirement_nodes rn ON rn.id::text = wi.requirement_node_id AND rn.deleted_at IS NULL
		JOIN roles r ON r.id::text = `+taskRoleIDSQL+` AND r.deleted_at IS NULL
		WHERE wi.requirement_id = ?
		  AND wi.work_item_type <> 'review'
		  AND wi.assignee_user_id IS NOT NULL
		  AND wi.assignee_user_id <> ''
		  AND wi.deleted_at IS NULL
	`, requirementID).Scan(&taskUsers).Error
	if err != nil {
		logx.WithContext(l.ctx).Errorf("syncMembersFromTasks: query failed: %v", err)
		return
	}

	// 构建 taskUserMap: roleKey -> set of userIDs
	taskUserMap := make(map[string]map[string]bool)
	for _, tu := range taskUsers {
		rk := strings.ToUpper(strings.TrimSpace(tu.RoleKey))
		uid := strings.TrimSpace(tu.UserID)
		if rk == "" || uid == "" {
			continue
		}
		if taskUserMap[rk] == nil {
			taskUserMap[rk] = make(map[string]bool)
		}
		taskUserMap[rk][uid] = true
	}

	// 读取当前 members
	row, err := l.svcCtx.RequirementsModel.FindOne(l.ctx, requirementID)
	if err != nil {
		return
	}
	var extra lifecycleRequirementExtra
	if _, err := parseExtraBucket(row.Extra, &extra); err != nil {
		return
	}

	// 对比并更新 members
	changed := false
	newMembers := make([]types.CreateLifecycleProjectMemberRoleGroup, 0, len(extra.Members))
	for _, m := range extra.Members {
		rk := strings.ToUpper(strings.TrimSpace(m.RoleKey))
		if rk == "" {
			continue
		}
		taskSet := taskUserMap[rk]
		newUsers := make([]string, 0)
		// 保留 tasks 中存在的用户
		for _, uid := range m.Users {
			uid = strings.TrimSpace(uid)
			if taskSet[uid] {
				newUsers = append(newUsers, uid)
			}
		}
		// 添加 tasks 中存在但 members 中没有的用户
		for uid := range taskSet {
			found := false
			for _, existingUID := range m.Users {
				if strings.TrimSpace(existingUID) == uid {
					found = true
					break
				}
			}
			if !found {
				newUsers = append(newUsers, uid)
			}
		}
		if len(newUsers) != len(m.Users) {
			changed = true
		}
		newMembers = append(newMembers, types.CreateLifecycleProjectMemberRoleGroup{
			RoleKey: m.RoleKey,
			Users:   newUsers,
		})
	}

	// 添加 tasks 中有但 members 中没有的 roleKey
	for rk, userSet := range taskUserMap {
		found := false
		for _, m := range newMembers {
			if strings.ToUpper(strings.TrimSpace(m.RoleKey)) == rk {
				found = true
				break
			}
		}
		if !found {
			changed = true
			users := make([]string, 0, len(userSet))
			for uid := range userSet {
				users = append(users, uid)
			}
			newMembers = append(newMembers, types.CreateLifecycleProjectMemberRoleGroup{
				RoleKey: rk,
				Users:   users,
			})
		}
	}

	if !changed {
		return
	}

	extra.Members = newMembers
	full, err := writeExtraBucket(nil, extra)
	if err != nil {
		return
	}
	_ = l.svcCtx.DefaultDB.WithContext(l.ctx).Exec(
		"UPDATE requirements SET extra = ?, updated_at = ? WHERE id = ?", full, time.Now().UTC(), requirementID,
	)
}

// taskLinkedNode 是任务回写时判断角色是否跟任务走的节点。
type taskLinkedNode struct {
	RoleKey            string `db:"role_key"`
	SkipTaskGeneration bool   `db:"skip_task_generation"`
}

// taskLinkedRoleKeys 返回会生成任务的节点角色。
// skip_task_generation 的节点（例如快速流程的「新建」）不生成任务，不参与回写。
// 同一角色只要有一个会生成任务的节点，就跟任务走。
func taskLinkedRoleKeys(nodes []taskLinkedNode) map[string]bool {
	linked := make(map[string]bool)
	for _, node := range nodes {
		key := strings.ToUpper(strings.TrimSpace(node.RoleKey))
		if key == "" || node.SkipTaskGeneration {
			continue
		}
		linked[key] = true
	}
	return linked
}

// taskSyncKeepsExistingMembers 判断任务回写时是否保留该角色已保存的参与人。
// nodeInvolved 只包含会生成任务的节点角色。没有这类节点、也没有规则任务时保留原参与人。
// PM/PMO 未被规则托管时同样保留。
func taskSyncKeepsExistingMembers(roleKey string, nodeInvolved, ruleManaged bool) bool {
	rk := strings.ToUpper(strings.TrimSpace(roleKey))
	if (rk == "PM" || rk == "PMO") && !ruleManaged {
		return true
	}
	return !nodeInvolved && !ruleManaged
}

// membersSyncedFromTasks 用任务负责人回写参与人。
// 不会生成任务、也没有规则任务的角色保留原参与人，避免改排期清掉与任务无关的人。
// 会生成任务的节点角色和规则角色仍以当前任务负责人为准；任务里没有的人会被清空。
// PD 例外：原来有人时，回写结果不能变成空。只剩一人时不能去掉；有多人时可以按任务负责人减少，但不能一次全部去掉。
func membersSyncedFromTasks(
	oldMembers []types.CreateLifecycleProjectMemberRoleGroup,
	taskUsers map[string]map[string]bool,
	nodeInvolved map[string]bool,
	ruleManaged map[string]bool,
) []types.CreateLifecycleProjectMemberRoleGroup {
	oldMemberMap := make(map[string][]string)
	for _, m := range oldMembers {
		if normalizeRequirementMemberType(m.MemberType) == "WATCHER" {
			continue
		}
		rk := strings.ToUpper(strings.TrimSpace(m.RoleKey))
		if rk == "" {
			continue
		}
		users := make([]string, 0, len(m.Users))
		for _, u := range m.Users {
			u = strings.TrimSpace(u)
			if u != "" {
				users = append(users, u)
			}
		}
		oldMemberMap[rk] = users
	}

	roleKeySet := make(map[string]bool)
	for rk := range oldMemberMap {
		roleKeySet[rk] = true
	}
	for rk := range taskUsers {
		roleKeySet[rk] = true
	}

	newMembers := make([]types.CreateLifecycleProjectMemberRoleGroup, 0, len(roleKeySet))
	for rk := range roleKeySet {
		var users []string
		if taskSyncKeepsExistingMembers(rk, nodeInvolved[rk], ruleManaged[rk]) {
			kept, ok := oldMemberMap[rk]
			if !ok {
				continue
			}
			users = kept
		} else if userSet := taskUsers[rk]; len(userSet) > 0 {
			users = make([]string, 0, len(userSet))
			for uid := range userSet {
				users = append(users, uid)
			}
		}
		if len(users) == 0 && rk == "PD" {
			if kept := oldMemberMap[rk]; len(kept) > 0 {
				users = kept
			}
		}
		if users == nil {
			users = []string{}
		}
		newMembers = append(newMembers, types.CreateLifecycleProjectMemberRoleGroup{
			RoleKey: rk,
			Users:   users,
		})
	}
	return newMembers
}

// syncMembersFromTasksDirect 从 work_items 收集成员，然后调用统一入口同步
// changedNodeCode/newNodeStatus 可选：如果传入，用内存中的 status 过滤而不是 DB
func syncMembersFromTasksDirect(svcCtx *svc.ServiceContext, ctx context.Context, requirementID string, changedNodeCodeAndStatus ...string) error {
	logx.WithContext(ctx).Infof("syncMembersFromTasksDirect: reqId=%s changedNode=%v", requirementID, changedNodeCodeAndStatus)
	if svcCtx.DefaultDB == nil || svcCtx.RequirementsModel == nil {
		return nil
	}
	requirementID = strings.TrimSpace(requirementID)
	if requirementID == "" {
		return nil
	}

	// 解析可选参数
	var changedNodeCode, newNodeStatus string
	if len(changedNodeCodeAndStatus) >= 2 {
		changedNodeCode = changedNodeCodeAndStatus[0]
		newNodeStatus = changedNodeCodeAndStatus[1]
	}

	// 读 extra 拿 cards status（用于内存过滤）
	row, err := svcCtx.RequirementsModel.FindOne(ctx, requirementID)
	if err != nil {
		return err
	}
	var extra lifecycleRequirementExtra
	if _, err := parseExtraBucket(row.Extra, &extra); err != nil {
		return err
	}

	if isRegionalRequirement(row) {
		return nil
	}

	// 构建 cardStatusMap：extra 中的 status + 变化的节点用传入的 status
	cardStatusMap := make(map[string]string)
	for code, card := range extra.Cards {
		cardStatusMap[code] = string(card.Status)
	}
	if flow := extra.developmentFlowFor(row); flow != nil {
		for code, status := range flow.PreviousStatuses {
			cardStatusMap[code] = string(status)
		}
	}
	if changedNodeCode != "" {
		cardStatusMap[changedNodeCode] = newNodeStatus
	}

	// 查所有 work_items（不过滤 status，在内存中过滤）
	type taskUser struct {
		UserID   string `db:"user_id"`
		NodeCode string `db:"node_code"`
		RoleKey  string `db:"role_key"`
	}
	var taskUsers []taskUser
	err = svcCtx.DefaultDB.WithContext(ctx).Raw(`
		SELECT wi.assignee_user_id as user_id, rn.node_code, r.role_key
		FROM work_items wi
		JOIN requirement_nodes rn ON rn.id::text = wi.requirement_node_id::text AND rn.deleted_at IS NULL
 JOIN roles r ON r.id::text = `+taskRoleIDSQL+` AND r.deleted_at IS NULL
		WHERE wi.requirement_id = ?
		  AND wi.work_item_type <> 'review'
		  AND wi.assignee_user_id IS NOT NULL
		  AND wi.assignee_user_id::text <> ''
		  AND wi.deleted_at IS NULL
	`, requirementID).Scan(&taskUsers).Error
	if err != nil {
		return err
	}

	// Rule-owned management roles participate in task linkage as well.
	var ruleRoles []string
	if err := svcCtx.DefaultDB.WithContext(ctx).Raw(`SELECT DISTINCT upper(trim(r.role_key)) FROM requirement_nodes rn
 CROSS JOIN LATERAL jsonb_array_elements(CASE WHEN jsonb_typeof(rn.default_task_rules)='array' THEN rn.default_task_rules ELSE '[]'::jsonb END) rule
 JOIN roles r ON r.id::text=rule->>'roleId' AND r.deleted_at IS NULL
 WHERE rn.requirement_id=? AND rn.deleted_at IS NULL`, requirementID).Scan(&ruleRoles).Error; err != nil {
		return err
	}
	ruleManagedRoles := map[string]bool{}
	for _, key := range ruleRoles {
		ruleManagedRoles[key] = true
	}

	var nodeRoles []taskLinkedNode
	if err := svcCtx.DefaultDB.WithContext(ctx).Raw(`SELECT upper(trim(r.role_key)) AS role_key, rn.skip_task_generation
 FROM requirement_nodes rn
 JOIN roles r ON r.id = rn.role_id AND r.deleted_at IS NULL
 WHERE rn.requirement_id = ? AND rn.deleted_at IS NULL`, requirementID).Scan(&nodeRoles).Error; err != nil {
		return err
	}
	nodeInvolvedRoles := taskLinkedRoleKeys(nodeRoles)

	// 内存中过滤 skipped 节点 + 收集 roleKey
	logx.WithContext(ctx).Infof("syncMembersFromTasksDirect: cardStatusMap=%v taskUsersCount=%d", cardStatusMap, len(taskUsers))
	taskUserMap := make(map[string]map[string]bool)
	filteredCount := 0
	for _, tu := range taskUsers {
		if cardStatusMap[tu.NodeCode] == "skipped" {
			filteredCount++
			logx.WithContext(ctx).Infof("syncMembersFromTasksDirect: filtered node=%s user=%s", tu.NodeCode, tu.UserID)
			continue
		}
		rk := tu.RoleKey
		rkUpper := strings.ToUpper(strings.TrimSpace(rk))
		uid := strings.TrimSpace(tu.UserID)
		if rkUpper == "" || uid == "" || ((rkUpper == "PM" || rkUpper == "PMO") && !ruleManagedRoles[rkUpper]) {
			continue
		}
		if taskUserMap[rkUpper] == nil {
			taskUserMap[rkUpper] = make(map[string]bool)
		}
		taskUserMap[rkUpper][uid] = true
	}

	// 不会生成任务、且无规则任务的角色保留原参与人；任务节点角色和规则角色仍按任务负责人覆盖。
	newMembers := membersSyncedFromTasks(extra.Members, taskUserMap, nodeInvolvedRoles, ruleManagedRoles)

	logx.WithContext(ctx).Infof("syncMembersFromTasksDirect: filtered=%d collected=%d taskUserMap=%v", filteredCount, len(taskUserMap), taskUserMap)
	logx.WithContext(ctx).Infof("syncMembersFromTasksDirect: newMembers=%v", newMembers)

	// 调用统一入口同步
	return syncRequirementMembers(svcCtx, ctx, requirementID, extra.Members, newMembers)
}

// Task linkage changes membership, not an existing member's explicit role type
// or primary designation. Newly discovered users remain ordinary participants.
func retainTaskMemberTypes(svcCtx *svc.ServiceContext, ctx context.Context, requirementID string, oldMembers, linked []types.CreateLifecycleProjectMemberRoleGroup) ([]types.CreateLifecycleProjectMemberRoleGroup, error) {
	var current []struct{ UserID, RoleKey, MemberType string }
	if err := svcCtx.DefaultDB.WithContext(ctx).Raw(`SELECT rp.user_id,r.role_key,rp.member_type FROM requirement_participants rp JOIN roles r ON r.id=rp.role_id AND r.deleted_at IS NULL WHERE rp.requirement_id=? AND rp.deleted_at IS NULL AND upper(COALESCE(rp.member_type,'PARTICIPANT'))<>'WATCHER'`, requirementID).Scan(&current).Error; err != nil {
		return nil, err
	}
	type roleUser struct{ role, user string }
	typesByUser := map[roleUser][]string{}
	for _, row := range current {
		key := roleUser{strings.ToUpper(strings.TrimSpace(row.RoleKey)), row.UserID}
		typesByUser[key] = append(typesByUser[key], normalizeRequirementMemberType(row.MemberType))
	}
	type groupKey struct{ role, kind string }
	groups := map[groupKey]map[string]bool{}
	put := func(key groupKey, users []string) {
		if groups[key] == nil {
			groups[key] = map[string]bool{}
		}
		for _, user := range users {
			groups[key][user] = true
		}
	}
	for _, row := range linked {
		if normalizeRequirementMemberType(row.MemberType) == "WATCHER" {
			continue
		}
		role := strings.ToUpper(strings.TrimSpace(row.RoleKey))
		if len(row.Users) == 0 {
			put(groupKey{role, "PARTICIPANT"}, nil)
		}
		for _, user := range row.Users {
			kinds := typesByUser[roleUser{role, user}]
			if len(kinds) == 0 {
				kinds = []string{"PARTICIPANT"}
			}
			for _, kind := range kinds {
				put(groupKey{role, kind}, []string{user})
			}
		}
	}
	for _, row := range oldMembers {
		if normalizeRequirementMemberType(row.MemberType) == "WATCHER" {
			put(groupKey{strings.ToUpper(strings.TrimSpace(row.RoleKey)), "WATCHER"}, row.Users)
		}
	}
	keys := make([]groupKey, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].role != keys[j].role {
			return keys[i].role < keys[j].role
		}
		return keys[i].kind < keys[j].kind
	})
	out := make([]types.CreateLifecycleProjectMemberRoleGroup, 0, len(keys))
	for _, key := range keys {
		users := make([]string, 0, len(groups[key]))
		for user := range groups[key] {
			users = append(users, user)
		}
		sort.Strings(users)
		out = append(out, types.CreateLifecycleProjectMemberRoleGroup{RoleKey: key.role, MemberType: key.kind, Users: users})
	}
	return out, nil
}

// syncRequirementMembers 统一入口：对比旧/新 members，同步 extra + participants
func syncRequirementMembers(svcCtx *svc.ServiceContext, ctx context.Context, requirementID string, oldMembers, newMembers []types.CreateLifecycleProjectMemberRoleGroup) error {
	logx.WithContext(ctx).Infof("syncRequirementMembers: reqId=%s old=%v new=%v", requirementID, oldMembers, newMembers)
	if svcCtx.DefaultDB == nil || svcCtx.RequirementsModel == nil {
		return nil
	}
	requirementID = strings.TrimSpace(requirementID)
	if requirementID == "" {
		return nil
	}

	// 写 extra.members
	row, err := svcCtx.RequirementsModel.FindOne(ctx, requirementID)
	if err != nil {
		return err
	}
	var extra lifecycleRequirementExtra
	if _, err := parseExtraBucket(row.Extra, &extra); err != nil {
		return err
	}
	newMembers, err = retainTaskMemberTypes(svcCtx, ctx, requirementID, oldMembers, newMembers)
	if err != nil {
		return err
	}
	extra.Members = newMembers
	// 禁止用 members 重算覆盖 EnabledRoleKeys：
	// enabledRoleKeys 是「启用了哪些角色（含空角色槽）」的产品真源，由创建/显式改成员配置维护；
	// 任务联动只能同步有指派人的 members/participants。若在此 extractRoleKeysFromMembers，
	// 会丢掉仅存在于 enabledRoleKeys、尚无用户的角色（并与前端按 keys 补全 UI 冲突）。
	// extra.EnabledRoleKeys = extractRoleKeysFromMembers(newMembers)
	full, err := writeExtraBucket(nil, extra)
	if err != nil {
		return err
	}
	query := "UPDATE requirements SET extra = ?, updated_at = ? WHERE id = ?"
	if extra.developmentFlowFor(row) != nil {
		// Member linkage can race with a group change. Update its own field
		// without replacing the persisted skip state or card statuses.
		data, err := json.Marshal(newMembers)
		if err != nil {
			return err
		}
		full = string(data)
		query = "UPDATE requirements SET extra = jsonb_set(extra, '{lifecycle,members}', ?::jsonb, true), updated_at = ? WHERE id = ?"
	}
	result := svcCtx.DefaultDB.WithContext(ctx).Exec(query, full, time.Now().UTC(), requirementID)
	logx.WithContext(ctx).Infof("syncRequirementMembers: extra update rows=%v err=%v", result.RowsAffected, result.Error)

	if result.Error != nil {
		return result.Error
	}
	// 同步 requirement_participants 表
	return syncParticipantsTable(svcCtx, ctx, requirementID, newMembers)
}

// syncParticipantsTable 增量同步 requirement_participants 表与 members 保持一致。
// 同步 OWNER/PARTICIPANT；保留 WATCHER，避免任务联动误删关注者。
func syncParticipantsTable(svcCtx *svc.ServiceContext, ctx context.Context, requirementID string, members []types.CreateLifecycleProjectMemberRoleGroup) error {
	logx.WithContext(ctx).Infof("syncParticipantsTable: reqId=%s members=%v", requirementID, members)
	if svcCtx.DefaultDB == nil {
		return nil
	}
	now := time.Now().UTC()

	type participantRow struct {
		ID         string       `db:"id"`
		UserID     string       `db:"user_id"`
		RoleID     string       `db:"role_id"`
		MemberType string       `db:"member_type"`
		DeletedAt  sql.NullTime `db:"deleted_at"`
	}
	var existing []participantRow
	err := svcCtx.DefaultDB.WithContext(ctx).Raw(
		"SELECT id, user_id, role_id, coalesce(member_type, 'PARTICIPANT') as member_type, deleted_at FROM requirement_participants WHERE requirement_id = ?",
		requirementID,
	).Scan(&existing).Error
	if err != nil {
		return err
	}

	type key struct{ uid, rid, memberType string }
	desired := make(map[key]bool)
	roleIDCache := make(map[string]string)
	for _, m := range members {
		rk := strings.TrimSpace(m.RoleKey)
		if rk == "" {
			continue
		}
		memberType := normalizeRequirementMemberType(m.MemberType)
		if memberType == "WATCHER" {
			// 任务联动路径不维护关注者；关注者由成员 API / 需求 members 写入。
			continue
		}
		for _, uid := range m.Users {
			uid = strings.TrimSpace(uid)
			if uid == "" {
				continue
			}
			// 空角色槽不产生参与人；只有实际成员才需要解析、校验角色。
			roleID, ok := roleIDCache[rk]
			if !ok {
				err := svcCtx.DefaultDB.WithContext(ctx).Raw("SELECT id FROM roles WHERE role_key = ? AND deleted_at IS NULL LIMIT 1", rk).Scan(&roleID).Error
				if err != nil {
					return err
				}
				if roleID == "" {
					return fmt.Errorf("member role %q not found", rk)
				}
				roleIDCache[rk] = roleID
			}
			desired[key{uid, roleID, memberType}] = true
		}
	}

	existingActiveKeys := make(map[key]string)
	deletedRecords := make(map[key]string)
	for _, row := range existing {
		memberType := normalizeRequirementMemberType(row.MemberType)
		k := key{row.UserID, row.RoleID, memberType}
		if row.DeletedAt.Valid {
			deletedRecords[k] = row.ID
		} else {
			existingActiveKeys[k] = row.ID
		}
	}

	for k, pid := range existingActiveKeys {
		if k.memberType == "WATCHER" {
			continue
		}
		if !desired[k] {
			if err := svcCtx.DefaultDB.WithContext(ctx).Exec(
				"UPDATE requirement_participants SET deleted_at = ?, updated_at = ? WHERE id = ?",
				now, now, pid,
			).Error; err != nil {
				return err
			}
		}
	}
	for k := range desired {
		if _, ok := existingActiveKeys[k]; ok {
			continue
		}
		if _, err := uuid.Parse(k.uid); err != nil {
			continue
		}
		if _, err := uuid.Parse(k.rid); err != nil {
			continue
		}
		if deletedID, ok := deletedRecords[k]; ok {
			if err := svcCtx.DefaultDB.WithContext(ctx).Exec(
				"UPDATE requirement_participants SET deleted_at = NULL, member_type = ?, updated_at = ? WHERE id = ?",
				k.memberType, now, deletedID,
			).Error; err != nil {
				return err
			}
		} else {
			if err := svcCtx.DefaultDB.WithContext(ctx).Exec(
				"INSERT INTO requirement_participants (id, requirement_id, user_id, role_id, member_type, is_primary, sort_order, joined_at, created_at, updated_at, deleted_at, extra) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
				uuid.New().String(), requirementID, k.uid, k.rid, k.memberType, false, 0, now, now, now, nil, "{}",
			).Error; err != nil {
				return err
			}
		}
	}
	return nil
}
