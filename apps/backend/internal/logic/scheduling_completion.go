package logic

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/larknotify"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"

	"gorm.io/gorm"
)

const schedulingReason = "开发联调、测试验证均已完成"

type schedulingOutcome struct {
	Matched bool
	Tasks   int64
	Closes  bool
}

func schedulingEligible(dev, test, schedule string) bool {
	done := func(s string) bool { return s == "done" || s == "completed" }
	return done(dev) && done(test) && (schedule == "pending" || schedule == "active")
}

func (l *LifecycleAPILogic) afterDeliveryNodeCompleted(node *model.RequirementNodes) error {
	if node == nil || (node.Title != "开发联调" && node.Title != "测试验证") || l.svcCtx.DefaultDB == nil {
		return nil
	}
	_, err := l.reconcileScheduling(node.RequirementId, "live")
	return err
}

// The caller owns the transaction. The parent lock serializes type switches,
// concurrent downstream completions and a maintenance job for this requirement.
func (l *LifecycleAPILogic) reconcileScheduling(id, mode string) (schedulingOutcome, error) {
	return l.reconcileSchedulingWithCards(id, mode, false)
}

func (l *LifecycleAPILogic) reconcileSchedulingWithCards(id, mode string, afterTypeSwitch bool) (out schedulingOutcome, err error) {
	var row *model.Requirements
	var extra lifecycleRequirementExtra
	if afterTypeSwitch {
		// The switch already holds the parent lock and has rebuilt the target cards.
		row, extra, err = l.loadTypeSwitchRuntime(id)
	} else {
		row, extra, err = l.loadRequirementRowWithLock(id, true)
	}
	if err != nil {
		return out, err
	}
	if !row.TemplateId.Valid || (row.RequirementType != "" && normalizeRequirementSwitchType(row.RequirementType) != requirementTypeProduct) {
		return out, nil
	}
	regular := strings.TrimSpace(l.svcCtx.Conf().RequirementTypeSwitch.RegularTemplateID)
	db := l.svcCtx.DefaultDB.WithContext(l.ctx)
	if regular == "" {
		if err = db.Raw("SELECT id FROM requirement_templates WHERE is_default AND status='PUBLISHED' AND deleted_at IS NULL LIMIT 1").Scan(&regular).Error; err != nil {
			return out, err
		}
	}
	if regular != row.TemplateId.String {
		return out, nil
	}
	nodes, err := l.svcCtx.RequirementNodesModel.FindByRequirement(l.ctx, id)
	if err != nil {
		return out, err
	}
	byTitle := map[string]*model.RequirementNodes{}
	for _, n := range nodes {
		if n.DeletedAt.Valid {
			continue
		}
		switch n.Title {
		case "开发联调", "测试验证", "评估排期":
			if byTitle[n.Title] != nil {
				if mode == "live" {
					return out, nil
				}
				return out, fmt.Errorf("重复节点 %s", n.Title)
			}
			byTitle[n.Title] = n
		}
	}
	if len(byTitle) != 3 {
		if mode == "live" {
			return out, nil
		}
		return out, fmt.Errorf("当前流程缺少开发联调、测试验证或评估排期节点")
	}
	sched := byTitle["评估排期"]
	if !schedulingEligible(byTitle["开发联调"].Status, byTitle["测试验证"].Status, sched.Status) {
		return out, nil
	}
	out.Matched = true
	tasks := db.Table("work_items").Where("requirement_node_id=? AND deleted_at IS NULL AND work_item_type <> 'review' AND status IN ('pending','in_progress')", sched.Id)
	if err = tasks.Session(&gorm.Session{}).Count(&out.Tasks).Error; err != nil {
		return out, err
	}
	terminal := errIfRequirementNotMutable(row.Status) != nil
	if !terminal {
		roles := loadRoleKeysByID(l.ctx, l.svcCtx.DefaultDB, requirementNodeRoleIDs(nodes))
		active := map[string]bool{}
		for _, k := range extra.EnabledRoleKeys {
			active[normalizeRoleKey(k)] = true
		}
		var closes []requirementNodeCloseRow
		for _, n := range nodes {
			if n.DeletedAt.Valid {
				continue
			}
			status := n.Status
			if n.Id == sched.Id || status == "completed" {
				status = "done"
			}
			closes = append(closes, requirementNodeCloseRow{NodeCode: n.NodeCode, RoleID: n.RoleId, Status: status, SkipTaskGeneration: n.SkipTaskGeneration, DefaultTaskRules: n.DefaultTaskRules})
		}
		done, _, _ := evaluateEnabledRequirementNodesClosed(closes, roles, active)
		if done {
			blocked, e := hasIncompleteRequirementCompletionReview(l.ctx, l.svcCtx, id)
			if e != nil {
				return out, e
			}
			out.Closes = !blocked
		}
	}
	if mode == "preview" {
		return out, nil
	}
	before, err := loadRequirementActivityStatusLabel(l.ctx, l.svcCtx, id)
	if err != nil {
		return out, err
	}
	var changedTaskIDs []string
	if err = tasks.Session(&gorm.Session{}).Pluck("id", &changedTaskIDs).Error; err != nil {
		return out, err
	}
	now := time.Now().UTC()
	if err = tasks.Updates(map[string]any{"status": "completed", "completed_at": now, "updated_at": now, "updated_by": nil}).Error; err != nil {
		return out, err
	}
	result := db.Table("requirement_nodes").Where("id=? AND deleted_at IS NULL AND status IN ('pending','active')", sched.Id).Updates(map[string]any{"status": "done", "completed_at": now, "closed_at": now, "closed_by_user_id": nil, "updated_at": now, "updated_by": nil})
	if result.Error != nil {
		return out, result.Error
	}
	if result.RowsAffected != 1 {
		return out, fmt.Errorf("排期节点状态已变化")
	}
	key := sched.NodeCode
	var ne lifecycleNodeExtra
	if _, e := parseExtraBucket(sched.Extra, &ne); !afterTypeSwitch && e == nil && ne.CardID != "" {
		key = ne.CardID
	}
	state := extra.Cards[key]
	state.Status = types.LifecycleCardStatusDone
	state.StatusText = lifecycleCardStatusText(state.Status)
	state.RunCompleted = true
	extra.Cards[key] = state
	if afterTypeSwitch {
		err = saveTypeSwitchRuntimeExtra(row, extra)
	} else {
		err = l.saveRequirementExtra(row, extra)
	}
	if err != nil {
		return out, err
	}
	changes := map[string]any{"extra": row.Extra, "updated_at": now}
	if !terminal {
		changes["current_phase_code"] = l.currentPhaseCodeForRequirement(row, extra.Cards)
	}
	if out.Closes {
		changes["status"] = "DONE"
		changes["completed_at"] = now
	}
	if err = db.Table("requirements").Where("id=?", id).Updates(changes).Error; err != nil {
		return out, err
	}
	if !terminal && afterTypeSwitch {
		if _, err = refreshCurrentVisibleNodeInTx(l.ctx, l.svcCtx, id); err != nil {
			return out, err
		}
	} else if !terminal {
		refreshCurrentVisibleNode(l.ctx, l.svcCtx, id)
	}
	after, err := loadRequirementActivityStatusLabel(l.ctx, l.svcCtx, id)
	if err != nil {
		return out, err
	}
	event := schedulingActivity(id, sched.Id, before, after, mode, activityOperationID(l.ctx), now)
	if err = writeActivityOutboxInTransaction(l.ctx, l.svcCtx, event); err != nil {
		return out, err
	}
	if err = l.publishSchedulingCompletionEvents(id, sched.Id, changedTaskIDs); err != nil {
		return out, err
	}
	if mode == "live" {
		if out.Closes {
			old := row.Status
			row.Status = "DONE"
			row.CompletedAt.Valid = true
			row.CompletedAt.Time = now
			if err = createCollaborationCompletionEventInTx(l.ctx, db, l.svcCtx, row, old); err != nil {
				return out, err
			}
		}
		l.notifySchedulingCompleted(row, extra, sched, now)
	}
	return out, nil
}

func schedulingActivity(id, nodeID, before, after, mode, operation string, now time.Time) CreateActivityEventCommand {
	reason := schedulingReason
	if mode == "apply" {
		reason = "上线补全：" + reason
	}
	eventType := "requirement_node_completed"
	detail := &ActivityEventDetailInput{DetailTarget: map[string]any{"targetType": "node", "objectType": "node", "objectId": nodeID, "nodeTitle": "评估排期"}}
	if before == after || strings.TrimSpace(before) == "" || strings.TrimSpace(after) == "" {
		eventType = "requirement_scheduling_completed"
	} else {
		detail.Changes = []ActivityFieldChange{{Field: "status", Label: "需求状态", OldValue: before, NewValue: after}}
	}
	return CreateActivityEventCommand{
		ObjectType: "requirement", ObjectID: id, EventType: eventType, ActionType: "status_flow",
		Actor:      ActivityEventActorInput{Type: activityActorSystem, SystemKey: "codrive_system"},
		OccurredAt: now, Source: "system", Reason: reason, Detail: detail, OperationID: operation,
		DedupeKey: activityDedupeKey(operation, "requirement", id, "scheduling_completed", nodeID),
	}
}

func schedulingRecipients(extra lifecycleRequirementExtra, node *model.RequirementNodes) []types.CreateLifecycleProjectMemberRoleGroup {
	owners := types.CreateLifecycleProjectMemberRoleGroup{}
	for _, m := range uniqueScheduleMembers(schedulesFromNode(node), node) {
		owners.Users = append(owners.Users, m.AssigneeUserID)
	}
	if len(owners.Users) > 0 {
		return []types.CreateLifecycleProjectMemberRoleGroup{owners}
	}
	var groups []types.CreateLifecycleProjectMemberRoleGroup
	for _, g := range extra.Members {
		if strings.EqualFold(g.RoleKey, "PMO") && !strings.EqualFold(g.MemberType, "WATCHER") {
			groups = append(groups, g)
		}
	}
	return groups
}

func (l *LifecycleAPILogic) notifySchedulingCompleted(row *model.Requirements, extra lifecycleRequirementExtra, node *model.RequirementNodes, now time.Time) {
	groups := schedulingRecipients(extra, node)
	if len(groups) == 0 {
		return
	}
	l.afterCommitOrRun(func(run *LifecycleAPILogic) {
		// The HTTP request may have ended before this post-commit lookup runs.
		lookupCtx, cancel := context.WithTimeout(context.WithoutCancel(run.ctx), 5*time.Second)
		defer cancel()
		lookup := *run
		lookup.ctx = lookupCtx
		nc := lookup.buildNotifyContext("", "", groups)
		if len(nc.DMTargets) == 0 {
			return
		}
		run.sendLifecyclePushAsync(larknotify.LifecyclePush{
			SystemDirectMessage: true,
			TemplateType:        "requirement_status",
			PostTitle:           "评估排期已由系统自动完成",
			CardTitle:           "评估排期已由系统自动完成",
			OperatorDisplayName: "系统",
			NodeName:            "评估排期",
			PrevStatus:          lifecycleCardStatusText(types.LifecycleCardStatus(node.Status)),
			NewStatus:           "已完成",
			ActionLine:          schedulingReason,
			RequirementTitle:    row.Title,
			RequirementNo:       row.RequirementNo,
			RequirementID:       row.Id,
			DMTargets:           nc.DMTargets,
			DMClient:            run.svcCtx.LarkOpenAPIClient,
			UpdateTime:          larknotify.FormatUpdateTime(now),
		})
	})
}

// Persist integration events in the same transaction as the completion. Backfill
// suppresses user notifications, while downstream state synchronization remains active.
func (l *LifecycleAPILogic) publishSchedulingCompletionEvents(requirementID, nodeID string, taskIDs []string) error {
	if l.svcCtx.WebhookRepo == nil || !repo.WebhookPublishEnabled() {
		return nil
	}
	row, err := l.svcCtx.RequirementsModel.FindOne(l.ctx, requirementID)
	if err != nil {
		return err
	}
	node, err := l.svcCtx.RequirementNodesModel.FindOne(l.ctx, nodeID)
	if err != nil {
		return err
	}
	if err := publishRequirementNodeWebhookEvent(l.ctx, l.svcCtx, row, node, "node.status_changed"); err != nil {
		return err
	}
	for _, id := range taskIDs {
		task, err := l.svcCtx.WorkItemsModel.FindOne(l.ctx, id)
		if err != nil {
			return err
		}
		event := workItemWebhookContext{EventType: "work_item.status_changed", RequirementID: requirementID, NodeID: nodeID, ProjectID: row.ProjectId.String}
		if err := publishWorkItemWebhookEvent(l.ctx, l.svcCtx, task, event); err != nil {
			return err
		}
	}
	snapshot, err := l.buildRequirementFromDB(row)
	if err != nil {
		return err
	}
	return publishRequirementWebhookEvent(l.ctx, l.svcCtx, *snapshot, "requirement.updated")
}
