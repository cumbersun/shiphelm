package logic

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"gorm.io/gorm"
)

// WorkItemMigration 工作项迁移服务
type WorkItemMigration struct {
	ctx         context.Context
	svcCtx      *svc.ServiceContext
	transaction *LifecycleAPILogic
}

// NewWorkItemMigration 创建迁移服务
func NewWorkItemMigration(ctx context.Context, svcCtx *svc.ServiceContext) *WorkItemMigration {
	return &WorkItemMigration{
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

// Run 执行迁移
func (m *WorkItemMigration) Run(dryRun bool, requirementIds []string) (*types.MigrationResponse, error) {
	if !m.svcCtx.ConfPtr().MigrationEnabled() {
		return nil, fmt.Errorf("migration is disabled")
	}

	startTime := time.Now()
	resp := &types.MigrationResponse{
		DryRun: dryRun,
	}

	// 1. 查询待迁移的节点
	nodes, err := m.fetchNodes(requirementIds)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch nodes: %w", err)
	}
	resp.TotalNodes = len(nodes)

	// A requirement's source must not become visible between two node writes.
	// Reload each node inside the business transaction, and publish counters only after
	// the complete requirement transaction has committed.
	groups := make(map[string][]*model.RequirementNodes)
	for _, node := range nodes {
		if strings.TrimSpace(node.RequirementId) != "" {
			groups[node.RequirementId] = append(groups[node.RequirementId], node)
		}
	}
	ids := make([]string, 0, len(groups))
	for id := range groups {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		sort.Slice(groups[id], func(i, j int) bool { return groups[id][i].Id < groups[id][j].Id })
		local := &types.MigrationResponse{DryRun: dryRun}
		apply := func(tx *LifecycleAPILogic) error {
			migration := &WorkItemMigration{ctx: tx.ctx, svcCtx: tx.svcCtx, transaction: tx}
			for _, observed := range groups[id] {
				node, err := tx.svcCtx.RequirementNodesModel.FindOne(tx.ctx, observed.Id)
				if err != nil {
					return err
				}
				if node.DeletedAt.Valid {
					continue
				}
				if node.RequirementId != id {
					return fmt.Errorf("node requirement changed during migration")
				}
				if err := migration.migrateNode(node, dryRun, local); err != nil {
					return fmt.Errorf("node %s: %w", node.Id, err)
				}
			}
			return nil
		}
		lifecycle := NewLifecycleAPILogic(m.ctx, m.svcCtx)
		var err error
		if dryRun {
			err = apply(lifecycle)
		} else {
			err = lifecycle.withRequirementMemberMutation(id, apply)
		}
		if err != nil {
			resp.Errors = append(resp.Errors, fmt.Sprintf("requirement %s: %v", id, err))
			continue
		}
		resp.CreatedWorkItems += local.CreatedWorkItems
		resp.SkippedWorkItems += local.SkippedWorkItems
		resp.LinkedTasks += local.LinkedTasks
		resp.LinkedArtifacts += local.LinkedArtifacts
	}

	resp.Duration = time.Since(startTime).String()
	return resp, nil
}

// CheckStatus 查询迁移状态
func (m *WorkItemMigration) CheckStatus(requirementIds []string) (*types.MigrationStatusResponse, error) {
	if !m.svcCtx.ConfPtr().MigrationEnabled() {
		return nil, fmt.Errorf("migration is disabled")
	}

	resp := &types.MigrationStatusResponse{}

	// 1. 查询总节点数
	query := m.svcCtx.DefaultDB.WithContext(m.ctx).
		Table("requirement_nodes").
		Where("deleted_at IS NULL")
	if len(requirementIds) > 0 {
		query = query.Where("requirement_id IN ?", requirementIds)
	}
	err := query.Select("COUNT(*)").Row().Scan(&resp.TotalNodes)
	if err != nil {
		return nil, fmt.Errorf("failed to count nodes: %w", err)
	}

	// 2. 查询已创建的 work_items
	err = m.svcCtx.DefaultDB.WithContext(m.ctx).
		Table("work_items").
		Select("COUNT(*)").
		Where("deleted_at IS NULL").
		Row().Scan(&resp.TotalWorkItems)
	if err != nil {
		return nil, fmt.Errorf("failed to count work_items: %w", err)
	}

	// 3. 查询任务关联情况
	err = m.svcCtx.DefaultDB.WithContext(m.ctx).
		Table("requirement_tasks").
		Select("COUNT(*)").
		Where("work_item_id IS NOT NULL AND deleted_at IS NULL").
		Row().Scan(&resp.TasksLinked)
	if err != nil {
		return nil, fmt.Errorf("failed to count linked tasks: %w", err)
	}

	err = m.svcCtx.DefaultDB.WithContext(m.ctx).
		Table("requirement_tasks").
		Select("COUNT(*)").
		Where("work_item_id IS NULL AND deleted_at IS NULL").
		Row().Scan(&resp.TasksUnlinked)
	if err != nil {
		return nil, fmt.Errorf("failed to count unlinked tasks: %w", err)
	}

	// 4. 查询产物关联情况
	err = m.svcCtx.DefaultDB.WithContext(m.ctx).
		Table("task_artifacts").
		Select("COUNT(*)").
		Where("work_item_id IS NOT NULL AND deleted_at IS NULL").
		Row().Scan(&resp.ArtifactsLinked)
	if err != nil {
		return nil, fmt.Errorf("failed to count linked artifacts: %w", err)
	}

	err = m.svcCtx.DefaultDB.WithContext(m.ctx).
		Table("task_artifacts").
		Select("COUNT(*)").
		Where("work_item_id IS NULL AND deleted_at IS NULL").
		Row().Scan(&resp.ArtifactsUnlinked)
	if err != nil {
		return nil, fmt.Errorf("failed to count unlinked artifacts: %w", err)
	}

	// 5. 计算覆盖率
	if resp.TasksLinked+resp.TasksUnlinked > 0 {
		resp.TaskCoveragePercent = float64(resp.TasksLinked) / float64(resp.TasksLinked+resp.TasksUnlinked) * 100
	}
	if resp.ArtifactsLinked+resp.ArtifactsUnlinked > 0 {
		resp.ArtifactCoveragePercent = float64(resp.ArtifactsLinked) / float64(resp.ArtifactsLinked+resp.ArtifactsUnlinked) * 100
	}

	return resp, nil
}

// fetchNodes 查询待迁移的节点
func (m *WorkItemMigration) fetchNodes(requirementIds []string) ([]*model.RequirementNodes, error) {
	where := "deleted_at IS NULL"
	args := []interface{}{}
	if len(requirementIds) > 0 {
		where += " AND requirement_id IN ?"
		args = append(args, requirementIds)
	}

	var nodes []*model.RequirementNodes
	err := m.svcCtx.DefaultDB.WithContext(m.ctx).
		Table("requirement_nodes").
		Where(where, args...).
		Find(&nodes).Error
	if err != nil {
		return nil, err
	}
	return nodes, nil
}

// migrateNode 迁移单个节点
func (m *WorkItemMigration) migrateNode(node *model.RequirementNodes, dryRun bool, resp *types.MigrationResponse) error {
	// 规则节点由创建流程生成任务，旧迁移不能覆盖其任务标题或重复补任务。
	if node.DefaultTaskRules.Valid && strings.TrimSpace(node.DefaultTaskRules.String) != "null" {
		return nil
	}
	// 跳过 requirement_id 为空的脏数据
	if node.RequirementId == "" {
		return nil
	}

	// 1. 解析 extra 字段（格式：{"lifecycle": {...}}，需先提取 lifecycle 层）
	var extra lifecycleNodeExtra
	if node.Extra != "" {
		var wrapper struct {
			Lifecycle json.RawMessage `json:"lifecycle"`
		}
		if err := json.Unmarshal([]byte(node.Extra), &wrapper); err != nil {
			return fmt.Errorf("failed to parse extra: %w", err)
		}
		if len(wrapper.Lifecycle) > 0 {
			if err := json.Unmarshal(wrapper.Lifecycle, &extra); err != nil {
				return fmt.Errorf("failed to parse lifecycle extra: %w", err)
			}
		}
	}

	// 2. 根据是否有 schedules 决定迁移策略
	if len(extra.Schedules) > 0 {
		// 新节点：基于 schedules 创建多个 work_items
		return m.migrateScheduledNode(node, extra.Schedules, dryRun, resp)
	} else if node.AssigneeUserId.Valid {
		// 老节点：基于顶层 assignee 创建单个 work_item
		return m.migrateLegacyNode(node, dryRun, resp)
	}

	// 无排期信息，跳过
	return nil
}

// migrateScheduledNode 迁移有 schedules 的新节点
func (m *WorkItemMigration) migrateScheduledNode(node *model.RequirementNodes, schedules []lifecycleNodeSchedule, dryRun bool, resp *types.MigrationResponse) error {
	wiMap := make(map[string]string) // assignee -> work_item_id

	// Step A: 为每个 schedule upsert work_item（存在则更新，不存在则创建）
	for _, schedule := range schedules {
		if schedule.AssigneeUserID == "" {
			continue
		}

		// 生成确定性 UUID
		wiID := generateDeterministicUUID(node.Id, schedule.AssigneeUserID)

		// 查找是否已存在
		existing, err := m.svcCtx.WorkItemsModel.FindByNodeAndAssignee(m.ctx, node.Id, schedule.AssigneeUserID)
		if err != nil && err != model.ErrNotFound {
			return fmt.Errorf("failed to find work_item: %w", err)
		}
		if existing != nil {
			wiID = existing.Id
		}

		if !dryRun {
			if existing != nil {
				// 存在：更新字段
				if err := m.updateWorkItem(existing, node, schedule); err != nil {
					return fmt.Errorf("failed to update work_item: %w", err)
				}
				resp.SkippedWorkItems++
			} else {
				// 不存在：创建新的
				wi := &model.WorkItems{
					Id:                wiID,
					RequirementId:     node.RequirementId,
					RequirementNodeId: node.Id,
					WorkItemType:      "requirement",
					Title:             node.Title,
					AssigneeUserId:    sql.NullString{String: schedule.AssigneeUserID, Valid: true},
					Status:            m.mapNodeStatus(node),
					Extra:             "{}",
				}

				if schedule.PlannedStartAt != nil {
					if t, err := parseTimestamp(*schedule.PlannedStartAt); err == nil {
						wi.PlannedStartAt = sql.NullTime{Time: t, Valid: true}
					}
				}
				if schedule.PlannedEndAt != nil {
					if t, err := parseTimestamp(*schedule.PlannedEndAt); err == nil {
						wi.PlannedEndAt = sql.NullTime{Time: t, Valid: true}
					}
				}
				if schedule.EstimateDays != nil {
					wi.EstimateDays = sql.NullString{String: fmt.Sprintf("%.2f", *schedule.EstimateDays), Valid: true}
				}
				if node.StartedAt.Valid {
					wi.StartedAt = node.StartedAt
				}
				if node.CompletedAt.Valid {
					wi.CompletedAt = node.CompletedAt
				}

				err := m.insertWorkItem(wi)
				if err != nil {
					// 幂等处理：并发插入导致主键冲突时视为已存在
					if isDuplicateKeyError(err) {
						resp.SkippedWorkItems++
					} else {
						return fmt.Errorf("failed to insert work_item: %w", err)
					}
				} else {
					resp.CreatedWorkItems++
				}
			}
		} else {
			if existing == nil {
				resp.CreatedWorkItems++
			} else {
				resp.SkippedWorkItems++
			}
		}

		wiMap[schedule.AssigneeUserID] = wiID
	}

	// Step B: 关联任务
	if err := m.linkTasks(node.Id, wiMap, dryRun, resp); err != nil {
		return fmt.Errorf("failed to link tasks: %w", err)
	}

	// Step C: 关联产物
	if err := m.linkArtifacts(node.Id, wiMap, dryRun, resp); err != nil {
		return fmt.Errorf("failed to link artifacts: %w", err)
	}

	return nil
}

// The Run wrapper already owns a bound SQL transaction. Do not
// open another connection to insert a task, or refresh an intermediate pool.
func (m *WorkItemMigration) insertWorkItem(wi *model.WorkItems) error {
	if m.transaction == nil {
		return insertWorkItemWithCreatedWebhookEvent(m.ctx, m.svcCtx, wi, workItemWebhookContext{EventType: "work_item.created"})
	}
	if wi.CreatedAt.IsZero() {
		wi.CreatedAt = time.Now()
	}
	if wi.UpdatedAt.IsZero() {
		wi.UpdatedAt = wi.CreatedAt
	}
	if _, err := m.svcCtx.WorkItemsModel.Insert(m.ctx, wi); err != nil {
		return err
	}
	return publishWorkItemWebhookEvent(m.ctx, m.svcCtx, wi, workItemWebhookContext{EventType: "work_item.created"})
}

// updateWorkItem 更新已存在的工作项（只填充排期为空的字段，已有排期不覆盖）
func (m *WorkItemMigration) updateWorkItem(wi *model.WorkItems, node *model.RequirementNodes, schedule lifecycleNodeSchedule) error {
	// 同步标题
	wi.Title = node.Title
	// 同步状态
	wi.Status = m.mapNodeStatus(node)
	wi.UpdatedAt = time.Now()

	// 同步排期字段（只为空时填充，已有排期不覆盖）
	if schedule.PlannedStartAt != nil && !wi.PlannedStartAt.Valid {
		if t, err := parseTimestamp(*schedule.PlannedStartAt); err == nil {
			wi.PlannedStartAt = sql.NullTime{Time: t, Valid: true}
		}
	}
	if schedule.PlannedEndAt != nil && !wi.PlannedEndAt.Valid {
		if t, err := parseTimestamp(*schedule.PlannedEndAt); err == nil {
			wi.PlannedEndAt = sql.NullTime{Time: t, Valid: true}
		}
	}
	if schedule.EstimateDays != nil && !wi.EstimateDays.Valid {
		wi.EstimateDays = sql.NullString{String: fmt.Sprintf("%.2f", *schedule.EstimateDays), Valid: true}
	}
	if node.StartedAt.Valid && !wi.StartedAt.Valid {
		wi.StartedAt = node.StartedAt
	}
	if node.CompletedAt.Valid && !wi.CompletedAt.Valid {
		wi.CompletedAt = node.CompletedAt
	}

	return m.svcCtx.WorkItemsModel.Update(m.ctx, wi)
}

// isDuplicateKeyError 判断是否是主键冲突错误
func isDuplicateKeyError(err error) bool {
	return err != nil && strings.Contains(err.Error(), "duplicate key value violates unique constraint")
}

// migrateLegacyNode 迁移老节点（无 schedules）
func (m *WorkItemMigration) migrateLegacyNode(node *model.RequirementNodes, dryRun bool, resp *types.MigrationResponse) error {
	assignee := node.AssigneeUserId.String
	wiID := generateDeterministicUUID(node.Id, assignee)

	// 查找是否已存在
	existing, err := m.svcCtx.WorkItemsModel.FindByNodeAndAssignee(m.ctx, node.Id, assignee)
	if err != nil && err != model.ErrNotFound {
		return fmt.Errorf("failed to find work_item: %w", err)
	}
	if existing != nil {
		wiID = existing.Id
	}

	if !dryRun {
		if existing != nil {
			// 存在：更新字段（排期只为空时填充）
			existing.Title = node.Title
			existing.Status = m.mapNodeStatus(node)
			existing.UpdatedAt = time.Now()
			if node.PlannedStartAt.Valid && !existing.PlannedStartAt.Valid {
				existing.PlannedStartAt = node.PlannedStartAt
			}
			if node.PlannedEndAt.Valid && !existing.PlannedEndAt.Valid {
				existing.PlannedEndAt = node.PlannedEndAt
			}
			if node.EstimateDays.Valid && !existing.EstimateDays.Valid {
				existing.EstimateDays = node.EstimateDays
			}
			if node.StartedAt.Valid && !existing.StartedAt.Valid {
				existing.StartedAt = node.StartedAt
			}
			if node.CompletedAt.Valid && !existing.CompletedAt.Valid {
				existing.CompletedAt = node.CompletedAt
			}
			if err := m.svcCtx.WorkItemsModel.Update(m.ctx, existing); err != nil {
				return fmt.Errorf("failed to update work_item: %w", err)
			}
			resp.SkippedWorkItems++
		} else {
			// 不存在：创建新的
			wi := &model.WorkItems{
				Id:                wiID,
				RequirementId:     node.RequirementId,
				RequirementNodeId: node.Id,
				WorkItemType:      "requirement",
				Title:             node.Title,
				AssigneeUserId:    node.AssigneeUserId,
				Status:            m.mapNodeStatus(node),
				PlannedStartAt:    node.PlannedStartAt,
				PlannedEndAt:      node.PlannedEndAt,
				EstimateDays:      node.EstimateDays,
				StartedAt:         node.StartedAt,
				CompletedAt:       node.CompletedAt,
				Extra:             "{}",
			}

			err := m.insertWorkItem(wi)
			if err != nil {
				if isDuplicateKeyError(err) {
					resp.SkippedWorkItems++
				} else {
					return fmt.Errorf("failed to insert work_item: %w", err)
				}
			} else {
				resp.CreatedWorkItems++
			}
		}
	} else {
		if existing == nil {
			resp.CreatedWorkItems++
		} else {
			resp.SkippedWorkItems++
		}
	}

	// 关联任务和产物（无论 work_item 是否新创建都执行，确保幂等）
	wiMap := map[string]string{assignee: wiID}
	if err := m.linkTasks(node.Id, wiMap, dryRun, resp); err != nil {
		return fmt.Errorf("failed to link tasks: %w", err)
	}
	if err := m.linkArtifacts(node.Id, wiMap, dryRun, resp); err != nil {
		return fmt.Errorf("failed to link artifacts: %w", err)
	}

	return nil
}

// linkTasks 关联任务到 work_items
func (m *WorkItemMigration) linkTasks(nodeID string, wiMap map[string]string, dryRun bool, resp *types.MigrationResponse) error {
	// 查询该节点的所有任务
	var tasks []model.RequirementTasks
	err := m.svcCtx.DefaultDB.WithContext(m.ctx).
		Table("requirement_tasks").
		Where("requirement_node_id = ? AND deleted_at IS NULL", nodeID).
		Find(&tasks).Error
	if err != nil {
		return err
	}

	for _, task := range tasks {
		// 跳过已关联的任务（Valid=true 且非空字符串才算已关联）
		if task.WorkItemId.Valid && task.WorkItemId.String != "" {
			continue
		}

		// 根据 assignee_user_id 匹配 work_item（必须在 wiMap 中，不 fallback）
		var targetWI string
		if task.AssigneeUserId.Valid {
			targetWI = wiMap[task.AssigneeUserId.String]
		}

		if targetWI == "" {
			continue
		}

		// 更新任务
		if !dryRun {
			err := m.svcCtx.RequirementTasksModel.UpdateWorkItemID(m.ctx, task.Id, targetWI)
			if err != nil {
				return fmt.Errorf("failed to update task %s: %w", task.Id, err)
			}
		}
		resp.LinkedTasks++
	}

	return nil
}

// linkArtifacts 关联产物到 work_items
func (m *WorkItemMigration) linkArtifacts(nodeID string, wiMap map[string]string, dryRun bool, resp *types.MigrationResponse) error {
	// 查询该节点的所有产物
	var artifacts []model.TaskArtifact
	err := m.svcCtx.DefaultDB.WithContext(m.ctx).
		Table("task_artifacts").
		Where("requirement_node_id = ? AND deleted_at IS NULL", nodeID).
		Find(&artifacts).Error
	if err != nil {
		return err
	}

	//if nodeID == "1e6cc310-7436-4fdd-bec1-93936a390894" {
	//	fmt.Print("test")
	//}
	for _, artifact := range artifacts {
		// 跳过已关联的产物（Valid=true 且非空字符串才算已关联）
		if artifact.WorkItemId.Valid && artifact.WorkItemId.String != "" {
			continue
		}

		var targetWI string

		// 优先：按上传人匹配 work_item
		if artifact.CreatedBy.Valid {
			targetWI = wiMap[artifact.CreatedBy.String]
		}

		// 兜底：通过任务的 work_item_id 传导
		if targetWI == "" && artifact.TaskId.Valid {
			var task model.RequirementTasks
			err := m.svcCtx.DefaultDB.WithContext(m.ctx).
				Table("requirement_tasks").
				Where("id = ?", artifact.TaskId.String).
				First(&task).Error
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			if err == nil && task.WorkItemId.Valid {
				targetWI = task.WorkItemId.String
			}
		}

		if targetWI == "" {
			continue
		}

		// 更新产物
		if !dryRun {
			err := m.svcCtx.DefaultDB.WithContext(m.ctx).
				Table("task_artifacts").
				Where("id = ?", artifact.Id).
				Update("work_item_id", targetWI).Error
			if err != nil {
				return fmt.Errorf("failed to update artifact %s: %w", artifact.Id, err)
			}
			if m.transaction != nil {
				artifactID := artifact.Id
				m.transaction.afterCommitOrRun(func(run *LifecycleAPILogic) {
					dispatchContextFileChange(context.WithoutCancel(run.ctx), run.svcCtx, "task_artifact", artifactID)
				})
			} else {
				dispatchContextFileChange(m.ctx, m.svcCtx, "task_artifact", artifact.Id)
			}
		}
		resp.LinkedArtifacts++
	}

	return nil
}

// mapNodeStatus 映射节点状态到 work_item 状态
func (m *WorkItemMigration) mapNodeStatus(node *model.RequirementNodes) string {
	switch node.Status {
	case "completed", "done":
		return "completed"
	case "skipped":
		return "skipped"
	case "in_progress", "active":
		return "in_progress"
	default:
		if node.StartedAt.Valid {
			return "in_progress"
		}
		return "pending"
	}
}

// generateDeterministicUUID 生成确定性 UUID
func generateDeterministicUUID(nodeID, userID string) string {
	hash := sha256.Sum256([]byte(nodeID + ":" + userID))
	return fmt.Sprintf("%x-%x-%x-%x-%x",
		hash[0:4], hash[4:6], hash[6:8], hash[8:10], hash[10:16])
}

// parseTimestamp 兼容 RFC3339 和 Unix 时间戳字符串（如 "1781193600"）
func parseTimestamp(s string) (time.Time, error) {
	// 先尝试 RFC3339
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	// 再尝试 Unix 时间戳（秒）
	if unix, err := strconv.ParseInt(s, 10, 64); err == nil {
		return time.Unix(unix, 0).UTC(), nil
	}
	return time.Time{}, fmt.Errorf("unknown timestamp format: %s", s)
}
