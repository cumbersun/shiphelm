package logic

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/larknotify"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
	"gorm.io/gorm/clause"
)

var errTaskManagedNodeCompletion = errors.New("此节点不支持手动完成")

func isTaskManagedNodeCompletion(row *model.Requirements, extra lifecycleRequirementExtra, cardID string) bool {
	flow := extra.developmentFlowFor(row)
	return (flow != nil && flow.ManualCard == cardID) ||
		(isRegionalRequirement(row) && strings.HasPrefix(cardID, "rg_"))
}

// extractLarkOpenID 提取用户的飞书标识符，用于 DM 私信发送。
// 委托给 larknotify.ExtractUserLarkOpenID（三级兜底：Extra → UserKey → DB ID）。
func extractLarkOpenID(u *model.Users) string {
	return larknotify.ExtractUserLarkOpenID(u)
}

// notifyContext 批量查询后的通知上下文，避免 N+1 查询。
type notifyContext struct {
	OperatorUserID   string
	OperatorUsername string
	AssigneeUserID   string
	AssigneeUsername string
	FollowerUserIDs  []string // "open_id:username" 或 "open_id"
	DMTargets        []string // 预计算的 DM 私信目标 open_id 列表（已去重），供 goroutine 直接使用
}

// buildNotifyContext 一次性批量查出操作人、负责人、所有成员的 User 记录，
// 在内存里按角色分配，供 larknotify.LifecyclePush 使用。
// usersModel 为 nil 或所有 id 为空时返回零值（不影响 Webhook 投递）。
func (l *LifecycleAPILogic) buildNotifyContext(
	operatorID, assigneeID string,
	members []types.CreateLifecycleProjectMemberRoleGroup,
) notifyContext {
	if l.svcCtx.UsersModel == nil {
		return notifyContext{}
	}

	// ① 收集去重后的所有 user ID
	idSet := make(map[string]bool)
	addID := func(id string) {
		if id = strings.TrimSpace(id); id != "" {
			idSet[id] = true
		}
	}
	addID(operatorID)
	addID(assigneeID)
	for _, rg := range members {
		for _, uid := range rg.Users {
			addID(uid)
		}
	}
	if len(idSet) == 0 {
		return notifyContext{}
	}

	// ② 一次批量查询
	ids := make([]string, 0, len(idSet))
	for id := range idSet {
		ids = append(ids, id)
	}
	rows, err := l.svcCtx.UsersModel.FindByIDs(l.ctx, ids)
	if err != nil {
		logx.WithContext(l.ctx).Errorf("[notifyContext] lookup failed for %d users: %v", len(ids), err)
		return notifyContext{}
	}
	if len(rows) == 0 {
		return notifyContext{}
	}
	userMap := make(map[string]*model.Users, len(rows))
	for _, u := range rows {
		if u != nil {
			userMap[u.Id] = u
		}
	}

	// ③ 按角色分配
	// 注意：OperatorUserID / AssigneeUserID 存储飞书 open_id（而非 DB UUID），
	// 因为 larknotify 的 <at> 标签需要 open_id 才能让飞书正确渲染 @提及。
	var ctx notifyContext
	if u, ok := userMap[operatorID]; ok {
		ctx.OperatorUserID = extractLarkOpenID(u)
		ctx.OperatorUsername = strings.TrimSpace(u.Username)
	}
	if u, ok := userMap[assigneeID]; ok {
		ctx.AssigneeUserID = extractLarkOpenID(u)
		ctx.AssigneeUsername = strings.TrimSpace(u.Username)
	}

	// ④ 成员列表 → followerUserIDs（去重）
	seen := make(map[string]bool)
	for _, rg := range members {
		for _, uid := range rg.Users {
			uid = strings.TrimSpace(uid)
			if uid == "" || seen[uid] {
				continue
			}
			seen[uid] = true
			if u, ok := userMap[uid]; ok {
				openID := extractLarkOpenID(u)
				username := strings.TrimSpace(u.Username)
				if openID != "" && username != "" {
					ctx.FollowerUserIDs = append(ctx.FollowerUserIDs, openID+":"+username)
				} else if openID != "" {
					ctx.FollowerUserIDs = append(ctx.FollowerUserIDs, openID)
				}
			}
		}
	}

	// ⑤ 预计算 DMTargets：操作人 + 负责人 + 所有成员的去重 open_id 列表。
	//    在请求 context 内一次性算好，避免 goroutine 内再查 DB（DB 连接池繁忙时易失败）。
	dmSeen := make(map[string]bool)
	addDM := func(openID string) {
		openID = strings.TrimSpace(openID)
		if openID != "" && !dmSeen[openID] {
			dmSeen[openID] = true
			ctx.DMTargets = append(ctx.DMTargets, openID)
		}
	}
	if u, ok := userMap[operatorID]; ok {
		addDM(extractLarkOpenID(u))
	}
	if u, ok := userMap[assigneeID]; ok {
		addDM(extractLarkOpenID(u))
	}
	for _, rg := range members {
		for _, uid := range rg.Users {
			if u, ok := userMap[strings.TrimSpace(uid)]; ok {
				addDM(extractLarkOpenID(u))
			}
		}
	}
	logx.Infof("[notifyContext] users=%d operator=%s assignee=%s followers=%d dm_targets=%d",
		len(userMap), ctx.OperatorUserID, ctx.AssigneeUserID, len(ctx.FollowerUserIDs), len(ctx.DMTargets))
	return ctx
}

func (l *LifecycleAPILogic) GetRequirementCardMemberProgress(requirementID, cardID string) (*types.LifecycleMemberProgress, error) {
	detail, err := l.GetRequirementCard(requirementID, cardID)
	if err != nil {
		return nil, err
	}
	if detail.MemberProgress == nil {
		return &types.LifecycleMemberProgress{Mode: "member_progress", Members: []types.LifecycleMemberProgressMember{}, ClosedAt: nil}, nil
	}
	return detail.MemberProgress, nil
}

func (l *LifecycleAPILogic) CompleteRequirementCardOwnPart(requirementID, cardID string, req *types.LifecycleCompleteOwnPartRequest) (*types.LifecycleMemberProgress, error) {
	var out *types.LifecycleMemberProgress
	if err := l.withSharedWebhookTransaction(func(tx *LifecycleAPILogic) error {
		var err error
		out, err = tx.completeRequirementCardOwnPartInTx(requirementID, cardID, req)
		return err
	}); err != nil {
		return nil, err
	}
	return out, nil
}

func (l *LifecycleAPILogic) completeRequirementCardOwnPartInTx(requirementID, cardID string, req *types.LifecycleCompleteOwnPartRequest) (*types.LifecycleMemberProgress, error) {
	node, _, err := l.findRequirementCardNode(requirementID, cardID)
	if err != nil {
		return nil, err
	}
	userID := l.currentUserID()
	if userID == "" || !scheduleContainsAssignee(schedulesFromNode(node), node, userID) {
		return nil, ErrPermCardMemberAction
	}
	if strings.EqualFold(strings.TrimSpace(node.Status), string(types.LifecycleCardStatusDone)) || strings.EqualFold(strings.TrimSpace(node.Status), "completed") {
		return l.GetRequirementCardMemberProgress(requirementID, node.Id)
	}
	if node.Status == string(types.LifecycleCardStatusSkipped) {
		return nil, fmt.Errorf("card already closed")
	}
	row, _, err := l.loadRequirementRow(requirementID)
	if err != nil {
		return nil, err
	}
	if err := errIfRequirementNotMutable(row.Status); err != nil {
		return nil, err
	}
	if blockReason, err := l.nodeArtifactBlocksCompleteOwnPart(node.Id); err != nil {
		return nil, err
	} else if blockReason != "" {
		return nil, fmt.Errorf("存在草稿物料，请先标记终稿后再完成")
	}
	if blockReason, err := l.nodeWorkItemsBlockComplete(node.Id); err != nil {
		return nil, err
	} else if blockReason != "" {
		return nil, fmt.Errorf("%s", blockReason)
	}
	if err := l.syncNodeMembersFromSchedules(requirementID, node, schedulesFromNode(node)); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	remark := ""
	if req != nil {
		remark = strings.TrimSpace(req.Remark)
	}
	if l.svcCtx.DefaultDB != nil {
		err = l.svcCtx.DefaultDB.Table("requirement_node_members").
			Where("requirement_node_id = ? and user_id = ? and deleted_at is null", node.Id, userID).
			Updates(map[string]any{"part_status": "completed", "completed_at": now, "completed_by_user_id": userID, "remark": remark, "updated_at": now}).Error
		if err != nil {
			return nil, err
		}
	}
	return l.autoCompleteRequirementCardWhenAllPartsDone(requirementID, cardID, node, userID, now)
}

func (l *LifecycleAPILogic) CompleteRequirementCard(requirementID, cardID string, req *types.LifecycleCompleteCardRequest) (map[string]any, error) {
	var out map[string]any
	if err := l.withSharedWebhookTransaction(func(tx *LifecycleAPILogic) error {
		var err error
		out, err = tx.completeRequirementCardInTx(requirementID, cardID, req)
		return err
	}); err != nil {
		return nil, err
	}
	return out, nil
}

func (l *LifecycleAPILogic) completeRequirementCardInTx(requirementID, cardID string, req *types.LifecycleCompleteCardRequest) (map[string]any, error) {
	node, _, err := l.findRequirementCardNode(requirementID, cardID)
	if err != nil {
		return nil, err
	}
	return l.completeRequirementNodeInTx(requirementID, node.Id, req)
}

// completeRequirementNodeInTx is the canonical stable-ID completion entry.
// The card-code wrapper above remains for legacy callers only.
func (l *LifecycleAPILogic) completeRequirementNodeInTx(requirementID, nodeID string, req *types.LifecycleCompleteCardRequest) (map[string]any, error) {
	completed, err := l.completeRequirementNodeStateInTx(requirementID, nodeID, req)
	if err != nil {
		return nil, err
	}
	row, extra, node, actorID, now := completed.row, completed.extra, completed.node, completed.actorID, completed.completedAt
	if completed.alreadyCompleted {
		progress, err := l.GetRequirementCardMemberProgress(requirementID, node.Id)
		if err != nil {
			return nil, err
		}
		closed, err := l.loadNodeClosedInfo(node.Id)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"requirementId":  requirementID,
			"cardId":         node.NodeCode,
			"status":         "done",
			"statusText":     lifecycleCardStatusText(types.LifecycleCardStatusDone),
			"closedBy":       closed.closedBy,
			"closedAt":       closed.closedAt,
			"memberProgress": progress,
		}, nil
	}
	if err := l.handleCompletedNodeReviewInTx(node, actorID, now); err != nil {
		return nil, err
	}
	// Keep all post-completion reads anchored to the stable node ID. NodeCode is
	// only a legacy display identifier and is not unique across phases.
	progress, err := l.GetRequirementCardMemberProgress(requirementID, node.Id)
	if err != nil {
		return nil, err
	}
	closedBy, _ := l.loadUserSummary(actorID)

	l.notifyRequirementNodeCompleted(row, extra, node, actorID, now)

	return map[string]any{
		"requirementId":  requirementID,
		"cardId":         node.NodeCode,
		"status":         "done",
		"statusText":     lifecycleCardStatusText(types.LifecycleCardStatusDone),
		"closedBy":       closedBy,
		"closedAt":       toUnixTimestamp(now),
		"memberProgress": progress,
	}, nil
}

// notifyRequirementNodeCompleted is shared by explicit completion and work-item
// aggregation. Call only after this operation wins the node transition; delivery
// runs after commit using the base service, never the transaction-bound models.
func (l *LifecycleAPILogic) notifyRequirementNodeCompleted(row *model.Requirements, extra lifecycleRequirementExtra, node *model.RequirementNodes, actorID string, now time.Time) {
	// 批量查询通知所需的全部用户（操作人 + 负责人 + 所有成员），一次 SQL 搞定
	var assigneeID string
	if node != nil && node.AssigneeUserId.Valid {
		assigneeID = node.AssigneeUserId.String
	}
	nc := l.buildNotifyContext(actorID, assigneeID, extra.Members)
	// 提交后再发通知，且使用提交后（非事务）连接，避免异步 goroutine 用到已关闭的事务连接。
	l.afterCommitOrRun(func(run *LifecycleAPILogic) {
		run.sendLifecyclePushAsync(larknotify.LifecyclePush{
			TemplateType:     "requirement_status",
			PostTitle:        "✅ 卡片已完成",
			CardTitle:        "✅ 卡片已完成",
			RequirementTitle: row.Title,
			RequirementNo:    row.RequirementNo,
			OperatorUserID:   nc.OperatorUserID,
			OperatorUsername: nc.OperatorUsername,
			NodeName:         fmt.Sprintf("卡片「%s」", cardNotifyLabel(node.NodeCode, node)),
			PrevStatus:       larknotify.FormatCardStatusPlain("active"),
			NewStatus:        larknotify.FormatCardStatusPlain("done"),
			AssigneeUserID:   nc.AssigneeUserID,
			AssigneeDisplay:  nc.AssigneeUsername,
			UpdateTime:       larknotify.FormatUpdateTime(now),
			FollowerUserIDs:  nc.FollowerUserIDs,
			RequirementID:    row.Id,
			DMTargets:        nc.DMTargets,
			DMClient:         run.svcCtx.LarkOpenAPIClient,
		})
	})
}

type completedRequirementNodeState struct {
	row              *model.Requirements
	extra            lifecycleRequirementExtra
	node             *model.RequirementNodes
	cardID           string
	actorID          string
	completedAt      time.Time
	alreadyCompleted bool
}

// completeRequirementNodeStateInTx owns the exact-node canonical mutation and
// requirement/phase roll-up. Callers may add protocol-specific response data.
func (l *LifecycleAPILogic) completeRequirementNodeStateInTx(requirementID, nodeID string, req *types.LifecycleCompleteCardRequest) (*completedRequirementNodeState, error) {
	row, extra, err := l.loadRequirementRowWithLock(requirementID, true)
	if err != nil {
		return nil, err
	}
	if flow := extra.developmentFlowFor(row); flow != nil && generateDeterministicUUID(row.Id, flow.ManualCard) == strings.TrimSpace(nodeID) {
		// Follow-up task updates acquire the requirement lock before updating the node.
		row, extra, err = l.loadRequirementRowWithLock(requirementID, true)
		if err != nil {
			return nil, err
		}
	}
	var node model.RequirementNodes
	err = l.svcCtx.DefaultDB.WithContext(l.ctx).Table("requirement_nodes").
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id = ? AND deleted_at IS NULL", strings.TrimSpace(nodeID)).
		Take(&node).Error
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(node.Id) != strings.TrimSpace(nodeID) || node.DeletedAt.Valid || strings.TrimSpace(node.RequirementId) != strings.TrimSpace(requirementID) {
		return nil, fmt.Errorf("node not found on requirement")
	}
	cardID := strings.TrimSpace(node.NodeCode)
	status := strings.ToLower(strings.TrimSpace(node.Status))
	userID := l.currentUserID()
	isAdmin := l.isSpaceOrSystemAdmin()
	if !isAdmin {
		isMember, err := IsNodeMember(l.ctx, l.svcCtx, node.Id, userID)
		if err != nil {
			return nil, err
		}
		if !isMember {
			return nil, ErrPermCardComplete
		}
	}
	if status == string(types.LifecycleCardStatusDone) || status == "completed" {
		completedAt := node.UpdatedAt.UTC()
		if node.CompletedAt.Valid {
			completedAt = node.CompletedAt.Time.UTC()
		}
		return &completedRequirementNodeState{row: row, extra: extra, node: &node, cardID: cardID, completedAt: completedAt, alreadyCompleted: true}, nil
	}
	if status == string(types.LifecycleCardStatusSkipped) || status == string(types.LifecycleCardStatusTerminated) {
		return nil, fmt.Errorf("card already closed")
	}
	if err := errIfRequirementNotMutable(row.Status); err != nil {
		return nil, err
	}

	// Completing a node never completes its child work items implicitly.
	// Keep this validation in the shared lifecycle path so frontend and Agent
	// callers enforce the same platform rule.
	if isTaskManagedNodeCompletion(row, extra, cardID) {
		allowed, err := l.canRecompleteManualFollowup(row, extra, &node)
		if err != nil {
			return nil, err
		}
		if !allowed {
			return nil, errTaskManagedNodeCompletion
		}
	} else if blockReason, err := l.nodeWorkItemsBlockComplete(node.Id); err != nil {
		return nil, err
	} else if blockReason != "" {
		return nil, fmt.Errorf("%s", blockReason)
	}

	now := time.Now().UTC()
	actorID := userID
	if err := l.completeRequirementCardState(row, extra, &node, cardID, actorID, now); err != nil {
		return nil, err
	}
	return &completedRequirementNodeState{row: row, extra: extra, node: &node, cardID: cardID, actorID: actorID, completedAt: now}, nil
}

func shouldAutoCompleteRequirementCard(progress *types.LifecycleMemberProgress, nodeStatus string) bool {
	if progress == nil || progress.TotalAssignees == 0 {
		return false
	}
	if progress.CompletedAssignees < progress.TotalAssignees {
		return false
	}
	status := strings.TrimSpace(nodeStatus)
	return status != string(types.LifecycleCardStatusDone) && status != string(types.LifecycleCardStatusSkipped)
}

// requirementNodeCloseRow 用于判断"需求所有可见节点是否都已收口"。
// 字段来自 requirement_nodes：role_id + default_task_rules 共同决定节点的可见角色集合，
// 必须和流程图（lifecycle_detail.go → requirementNodeRoleIDs）使用同一份口径，
// 否则会出现"节点看得见、有任务，但不算入完成"的分裂。
type requirementNodeCloseRow struct {
	NodeCode           string         `db:"node_code"`
	RoleID             string         `db:"role_id"`
	DefaultTaskRules   sql.NullString `db:"default_task_rules"`
	SkipTaskGeneration bool           `db:"skip_task_generation"`
	Status             string         `db:"status"`
}

// evaluateEnabledRequirementNodesClosed 检查需求所有**可见**节点是否都 done/skipped。
//
// 可见性判定委托给 requirement_flow_visibility.go 里的 ShouldShowFlowCardByRoleKeys：
// 节点自身角色 ∪ 任务规则角色构成卡片角色集合，再与活跃角色取交集。规则节点（带 default_task_rules）
// 即使自身角色未启用，只要任一规则角色启用就算入完成——这样和流程图、Agent/MCP 那条读路径
// 完全共用同一份规则，也满足"规则节点保留在主流程中，不再由节点原来单个角色是否启用
// 来自动跳过"的设计（docs/requirement-status-v2/implementation.md 第 74 行）。
//
// 历史节点（default_task_rules 为 NULL 或 []）只用自己的 role_id，行为与旧版完全一致。
func evaluateEnabledRequirementNodesClosed(
	nodes []requirementNodeCloseRow,
	roleKeyByRoleID map[string]string,
	activeRoleKeys map[string]bool,
) (allDone bool, checked []string, nonDone []string) {
	allDone = true
	for _, n := range nodes {
		roleKeys := requirementNodeRoleKeys(&model.RequirementNodes{
			RoleId:           n.RoleID,
			DefaultTaskRules: n.DefaultTaskRules,
		}, roleKeyByRoleID)
		if !ShouldShowFlowCardByRoleKeys(n.SkipTaskGeneration, roleKeys, activeRoleKeys) {
			continue
		}
		status := strings.ToLower(strings.TrimSpace(n.Status))
		checked = append(checked, n.NodeCode+"("+status+")")
		if status != "done" && status != "skipped" {
			allDone = false
			nonDone = append(nonDone, n.NodeCode+"("+status+")")
		}
	}
	return allDone, checked, nonDone
}

// cardStatusClosesRequirementNode：节点被完成或跳过（含「不需要 UI」）后，才有资格触发需求自动完成。
func cardStatusClosesRequirementNode(status types.LifecycleCardStatus) bool {
	return status == types.LifecycleCardStatusDone || status == types.LifecycleCardStatusSkipped
}

// autoCompleteRequirementWhenAllCardsDone 检查需求所有 enabled 节点是否都 done/skipped，是则把 status 写成 DONE。
// 调用点不只是完成节点/工作项：跳过卡片、改成员去掉角色后也要跑，否则最后一个非必需节点
// 关掉后 current_phase_code 已前进，需求却仍停在 ACTIVE。
// preRow/preExtra 必须是调用方已经写过库的最新数据，避免读到旧状态。
func (l *LifecycleAPILogic) autoCompleteRequirementWhenAllCardsDone(requirementID string, preRow *model.Requirements, preExtra lifecycleRequirementExtra, completionDisplayStatus ...string) bool {
	completed, err := l.autoCompleteRequirementWhenAllCardsDoneInTx(requirementID, preRow, preExtra, completionDisplayStatus...)
	if err != nil {
		logx.WithContext(l.ctx).Errorf("autoCompleteRequirementWhenAllCardsDone: %v", err)
	}
	return completed
}

func (l *LifecycleAPILogic) autoCompleteRequirementWhenAllCardsDoneInTx(requirementID string, preRow *model.Requirements, preExtra lifecycleRequirementExtra, completionDisplayStatus ...string) (bool, error) {
	if l.svcCtx.RequirementsModel == nil || preRow == nil {
		logx.WithContext(l.ctx).Infof("autoCompleteRequirementWhenAllCardsDone: nil model or row")
		return false, nil
	}
	// 需求已经是终态则跳过
	if errIfRequirementNotMutable(preRow.Status) != nil {
		logx.WithContext(l.ctx).Infof("autoCompleteRequirementWhenAllCardsDone: already terminal status=%s", preRow.Status)
		return false, nil
	}

	allCards := preExtra.Cards
	if len(allCards) == 0 {
		logx.WithContext(l.ctx).Infof("autoCompleteRequirementWhenAllCardsDone: no cards")
		return false, nil
	}

	logx.WithContext(l.ctx).Infof("autoCompleteRequirementWhenAllCardsDone: enabledRoleKeys=%v", preExtra.EnabledRoleKeys)

	var nodes []requirementNodeCloseRow
	if l.svcCtx.DefaultDB != nil {
		err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
			SELECT rn.node_code, rn.role_id, rn.default_task_rules, rn.skip_task_generation, rn.status
			FROM requirement_nodes rn
			WHERE rn.requirement_id = ? AND rn.deleted_at IS NULL
		`, requirementID).Scan(&nodes).Error
		if err != nil {
			return false, err
		}
	}
	if len(nodes) == 0 {
		return false, nil
	}
	// 分站流程由节点开关决定，待办节点不能因角色未分配而被完成判断忽略。
	if isRegionalRequirement(preRow) && (len(nodes) == 0 || slices.ContainsFunc(nodes, func(node requirementNodeCloseRow) bool {
		return !cardStatusClosesRequirementNode(types.LifecycleCardStatus(node.Status))
	})) {
		return false, nil
	}

	activeRoleKeys := make(map[string]bool, len(preExtra.EnabledRoleKeys))
	for _, k := range preExtra.EnabledRoleKeys {
		if key := normalizeRoleKey(k); key != "" {
			activeRoleKeys[key] = true
		}
	}

	roleKeyByRoleID := map[string]string{}
	if l.svcCtx.DefaultDB != nil && len(nodes) > 0 {
		roleIDs := make([]string, 0, len(nodes))
		seen := make(map[string]struct{}, len(nodes))
		for _, n := range nodes {
			id := strings.TrimSpace(n.RoleID)
			if id == "" {
				continue
			}
			if _, ok := seen[id]; ok {
				continue
			}
			seen[id] = struct{}{}
			roleIDs = append(roleIDs, id)
		}
		var err error
		roleKeyByRoleID, err = loadRoleKeysByIDWithError(l.ctx, l.svcCtx.DefaultDB, roleIDs)
		if err != nil {
			return false, err
		}
	}

	allDone, checkedCards, nonDoneCards := evaluateEnabledRequirementNodesClosed(nodes, roleKeyByRoleID, activeRoleKeys)
	logx.WithContext(l.ctx).Infof("autoCompleteRequirementWhenAllCardsDone: checked=%v allDone=%v nonDone=%v", checkedCards, allDone, nonDoneCards)
	if !allDone {
		return false, nil
	}
	if blocked, err := hasIncompleteRequirementCompletionReview(l.ctx, l.svcCtx, requirementID); err != nil {
		return false, err
	} else if blocked {
		logx.WithContext(l.ctx).Infof("autoCompleteRequirementWhenAllCardsDone: requirement review still pending req=%s", requirementID)
		return false, nil
	}

	// 所有 enabled 卡片都完成，自动完成需求
	now := time.Now()
	beforeStatus := preRow.Status
	beforeDisplayStatus := ""
	if len(completionDisplayStatus) > 0 {
		beforeDisplayStatus = strings.TrimSpace(completionDisplayStatus[0])
	}
	completionActorID := ""
	if len(completionDisplayStatus) > 1 {
		completionActorID = strings.TrimSpace(completionDisplayStatus[1])
	}
	if beforeDisplayStatus == "" {
		beforeDisplayStatus = loadRequirementCurrentVisibleNodeDisplay(l.ctx, l.svcCtx, requirementID)
	}
	if strings.TrimSpace(beforeDisplayStatus) == "" {
		beforeDisplayStatus = larknotify.FormatRequirementDBStatusPlain(beforeStatus)
	}
	preRow.Status = "DONE"
	preRow.CompletedAt = sql.NullTime{Time: now, Valid: true}
	preRow.TerminatedAt = sql.NullTime{}
	preRow.CurrentPhaseCode = l.currentPhaseCodeForRequirement(preRow, allCards)
	preRow.UpdatedAt = now
	if actorID := l.currentLifecycleMemberUserID(); isRequirementUserUUID(actorID) {
		preRow.UpdatedBy = sql.NullString{String: actorID, Valid: true}
	} else if strings.TrimSpace(actorID) != "" {
		// AI review completion may run without an authenticated user context.
		// Never write demo/user-key fallbacks such as "u-pm" into UUID columns.
		logx.WithContext(l.ctx).Infof("autoCompleteRequirementWhenAllCardsDone: skip non-UUID actor=%q", actorID)
	}
	if err := l.svcCtx.RequirementsModel.Update(l.ctx, preRow); err != nil {
		return false, err
	}
	if err := l.emitRequirementCompletionEvents(requirementID, preRow, beforeStatus, beforeDisplayStatus, completionActorID); err != nil {
		return false, err
	}
	logx.WithContext(l.ctx).Infof("autoCompleteRequirementWhenAllCardsDone: req=%s auto-completed", requirementID)
	return true, nil
}

// emitRequirementCompletionEvents emits the collaboration completion record and
// "-> 已完成" activity status event once for a real non-DONE -> DONE transition.
// Shared by autoCompleteRequirementWhenAllCardsDoneInTx and the review confirmation
// finalizer post-commit path so DONE transitions never double-write or drop events.
func (l *LifecycleAPILogic) emitRequirementCompletionEvents(requirementID string, row *model.Requirements, beforeStatus, beforeDisplayStatus, completionActorID string) error {
	if row == nil || strings.EqualFold(strings.TrimSpace(beforeStatus), "DONE") || !strings.EqualFold(strings.TrimSpace(row.Status), "DONE") {
		return nil
	}
	beforeDisplayStatus = strings.TrimSpace(beforeDisplayStatus)
	if beforeDisplayStatus == "" {
		beforeDisplayStatus = loadRequirementCurrentVisibleNodeDisplay(l.ctx, l.svcCtx, requirementID)
	}
	if strings.TrimSpace(beforeDisplayStatus) == "" {
		beforeDisplayStatus = larknotify.FormatRequirementDBStatusPlain(beforeStatus)
	}
	if err := createCollaborationCompletionEventInTx(l.ctx, l.svcCtx.DefaultDB, l.svcCtx, row, beforeStatus); err != nil {
		return err
	}
	occurredAt := row.UpdatedAt
	if row.CompletedAt.Valid && !row.CompletedAt.Time.IsZero() {
		occurredAt = row.CompletedAt.Time
	}
	return enqueueRequirementStatusActivityEventWithDisplay(l.ctx, l.svcCtx, requirementID, beforeDisplayStatus, "已完成", occurredAt, completionActorID)
}

func isRequirementUserUUID(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return false
	}
	_, err := uuid.Parse(value)
	return err == nil
}

func (l *LifecycleAPILogic) autoCompleteRequirementCardWhenAllPartsDone(requirementID, cardID string, node *model.RequirementNodes, actorID string, now time.Time) (*types.LifecycleMemberProgress, error) {
	progress, err := l.GetRequirementCardMemberProgress(requirementID, cardID)
	if err != nil {
		return nil, err
	}
	if !shouldAutoCompleteRequirementCard(progress, node.Status) {
		return progress, nil
	}
	var lockedNode model.RequirementNodes
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("requirement_nodes").
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id = ? AND deleted_at IS NULL", node.Id).
		Take(&lockedNode).Error; err != nil {
		return nil, err
	}
	lockedStatus := strings.ToLower(strings.TrimSpace(lockedNode.Status))
	if lockedStatus == string(types.LifecycleCardStatusDone) || lockedStatus == "completed" {
		return l.GetRequirementCardMemberProgress(requirementID, lockedNode.Id)
	}
	if lockedStatus == string(types.LifecycleCardStatusSkipped) || lockedStatus == string(types.LifecycleCardStatusTerminated) {
		return nil, fmt.Errorf("card already closed")
	}
	row, extra, err := l.loadRequirementRow(requirementID)
	if err != nil {
		return nil, err
	}
	if isTaskManagedNodeCompletion(row, extra, lockedNode.NodeCode) {
		return nil, errTaskManagedNodeCompletion
	}
	if err := l.completeRequirementCardState(row, extra, &lockedNode, cardID, actorID, now); err != nil {
		return nil, err
	}
	if err := l.handleCompletedNodeReviewInTx(&lockedNode, actorID, now); err != nil {
		return nil, err
	}
	return l.GetRequirementCardMemberProgress(requirementID, cardID)
}

func (l *LifecycleAPILogic) completeRequirementCardState(row *model.Requirements, extra lifecycleRequirementExtra, node *model.RequirementNodes, cardID, actorID string, now time.Time) error {
	if row == nil || node == nil {
		return nil
	}
	// T32：归属还是「无」占位的需求不允许推进流程。放在这里是因为它是两条节点完成路径
	// （UI 的 CompleteRequirementCard 与事务内的 completeRequirementNodeStateInTx）的共同收口，
	// 一处拦截两边都覆盖。未配置占位 ID 时本检查恒为通过。
	if err := ensureRequirementOwnershipResolved(l.ctx, l.svcCtx.DefaultDB, row); err != nil {
		return err
	}
	prevNodeStatus := strings.TrimSpace(node.Status)
	prevRequirementStatus := strings.TrimSpace(row.Status)
	// Snapshot the effective template status_text before closing the node. Once
	// the last node is written as done, the resolver has no active node to return
	// and would incorrectly fall back to the raw requirement status
	// (ACTIVE/进行中) for the completion activity's old value.
	prevRequirementStatusText := loadRequirementCurrentVisibleNodeDisplay(l.ctx, l.svcCtx, row.Id)
	state := extra.Cards[cardID]
	state.Status = types.LifecycleCardStatusDone
	state.RunCompleted = true
	extra.Cards[cardID] = state
	row.CurrentPhaseCode = l.currentPhaseCodeForRequirement(row, extra.Cards)
	row.UpdatedAt = now

	allCompleted := l.allVisibleRequirementCardsCompleted(row.Id, extra)
	if allCompleted {
		blocked, err := hasIncompleteRequirementCompletionReview(l.ctx, l.svcCtx, row.Id)
		if err != nil {
			return err
		}
		allCompleted = !blocked
	}
	logx.WithContext(l.ctx).Infof("completeRequirementCardState: req=%s cardID=%s allCompleted=%v", row.Id, cardID, allCompleted)
	if allCompleted {
		row.Status = lifecycleStatusToRequirement(types.LifecycleRequirementStatusCompleted)
		row.CompletedAt = sql.NullTime{Time: now, Valid: true}
	}

	if err := l.saveRequirementExtra(row, extra); err != nil {
		return err
	}
	if err := l.svcCtx.RequirementsModel.Update(l.ctx, row); err != nil {
		return err
	}
	if allCompleted {
		if err := createCollaborationCompletionEventInTx(l.ctx, l.svcCtx.DefaultDB, l.svcCtx, row, prevRequirementStatus); err != nil {
			return err
		}
	}
	node.Status = string(types.LifecycleCardStatusDone)
	node.CompletedAt = sql.NullTime{Time: now, Valid: true}
	ensureRequirementNodeLifecycleTimes(node, node.Status, now)
	node.UpdatedAt = now
	node.UpdatedBy = nullableStringFromRaw(actorID)
	if err := l.svcCtx.RequirementNodesModel.UpdateRuntimeFields(l.ctx, node); err != nil {
		return err
	}
	if l.svcCtx.DefaultDB != nil {
		if err := l.svcCtx.DefaultDB.Table("requirement_nodes").Where("id = ?", node.Id).Updates(map[string]any{
			"closed_by_user_id": actorID,
			"closed_at":         now,
			"updated_at":        now,
			"updated_by":        actorID,
		}).Error; err != nil {
			return err
		}
	}
	// 节点完成后刷新可见节点
	refreshCurrentVisibleNode(l.ctx, l.svcCtx, row.Id)
	nodeEventType := "node.status_changed"
	if prevNodeStatus == strings.TrimSpace(node.Status) {
		nodeEventType = "node.updated"
	}
	// 最后一个节点完成时，需求本身会记录一条完成事件，这里跳过节点完成事件，
	// 避免动态区重复出现“节点完成 + 需求完成”两条系统日志。
	if !allCompleted {
		if err := enqueueRequirementNodeStatusActivityEvent(l.ctx, l.svcCtx, row.Id, node.Id, node.Title, prevNodeStatus, node.Status, now, ""); err != nil {
			return err
		}
	}
	if err := enqueueRequirementStatusActivityEvent(l.ctx, l.svcCtx, row, prevRequirementStatus, prevRequirementStatusText, actorID); err != nil {
		return err
	}
	l.publishRequirementNodeWebhookEventAfterCommitAsync(row, node, nodeEventType)
	l.publishRequirementWebhookEventByIDAfterCommitAsync(row.Id, "requirement.updated")
	return l.afterDeliveryNodeCompleted(node)
}

func (l *LifecycleAPILogic) allVisibleRequirementCardsCompleted(requirementID string, extra lifecycleRequirementExtra) bool {
	if l == nil || l.svcCtx == nil || l.svcCtx.RequirementNodesModel == nil {
		return false
	}

	// 活跃角色口径与 autoCompleteRequirementWhenAllCardsDone / 流程图对齐：
	// enabledRoleKeys 是真源；历史需求没写时用「有成员的角色」反推，
	// 反推结果是 role_id，必须换成 role_key 再比较（原先直接拿 ID 和 key 比，永远不相等）。
	activeRoleKeys := make(map[string]bool, len(extra.EnabledRoleKeys))
	for _, k := range extra.EnabledRoleKeys {
		if key := normalizeRoleKey(k); key != "" {
			activeRoleKeys[key] = true
		}
	}
	if len(activeRoleKeys) == 0 && l.svcCtx.DefaultDB != nil {
		memberRoleIDs := resolveRequirementMemberRoleIDs(l.ctx, l.svcCtx, requirementID)
		for _, roleKey := range loadRoleKeysByID(l.ctx, l.svcCtx.DefaultDB, memberRoleIDs) {
			if key := normalizeRoleKey(roleKey); key != "" {
				activeRoleKeys[key] = true
			}
		}
	}

	allNodes, err := l.svcCtx.RequirementNodesModel.FindByRequirement(l.ctx, requirementID)
	if err != nil {
		logx.WithContext(l.ctx).Errorf("allVisibleRequirementCardsCompleted: load requirement nodes failed, requirement=%s, err=%v", requirementID, err)
		return false
	}

	roleKeyByRoleID := loadRoleKeysByID(l.ctx, l.svcCtx.DefaultDB, requirementNodeRoleIDs(allNodes))

	return visibleRequirementCardsCompletedByNodeVisibility(extra, allNodes, roleKeyByRoleID, activeRoleKeys)
}

// visibleRequirementCardsCompletedByNodeVisibility 是 allVisibleRequirementCardsCompleted
// 的纯判定内核。卡片可见性委托给 requirement_flow_visibility.go 的
// ShouldShowFlowCardByRoleKeys（节点自身角色 ∪ default_task_rules 角色，
// skip_task_generation 恒可见），与流程图、Agent/MCP 读路径、
// autoCompleteRequirementWhenAllCardsDone 完全共用同一份规则。
// 完成状态读 extra.Cards：completeRequirementCardState 在节点落库前就要做这个判定，
// 刚完成的卡片此刻只存在于内存里的 extra。
func visibleRequirementCardsCompletedByNodeVisibility(
	extra lifecycleRequirementExtra,
	nodes []*model.RequirementNodes,
	roleKeyByRoleID map[string]string,
	activeRoleKeys map[string]bool,
) bool {
	visibleByCardCode := make(map[string]bool, len(nodes))
	for _, node := range nodes {
		if node == nil {
			continue
		}
		code := strings.TrimSpace(node.NodeCode)
		if code == "" {
			continue
		}
		visibleByCardCode[code] = ShouldShowFlowCardByRoleKeys(
			node.SkipTaskGeneration,
			requirementNodeRoleKeys(node, roleKeyByRoleID),
			activeRoleKeys,
		)
	}
	anyVisible := false
	for cardCode, state := range extra.Cards {
		if !visibleByCardCode[strings.TrimSpace(cardCode)] {
			continue
		}
		anyVisible = true
		if state.Status != types.LifecycleCardStatusDone && state.Status != types.LifecycleCardStatusSkipped {
			return false
		}
	}
	return anyVisible
}

func visibleRequirementCardsCompleted(extra lifecycleRequirementExtra, nodeCodeToRoleID map[string]string, validRoleSet map[string]struct{}) bool {
	anyVisible := false
	for cardCode, state := range extra.Cards {
		roleID, hasNode := nodeCodeToRoleID[strings.TrimSpace(cardCode)]
		if !hasNode {
			continue
		}
		if roleID != "" && len(validRoleSet) > 0 {
			if _, ok := validRoleSet[roleID]; !ok {
				continue
			}
		}
		anyVisible = true
		if state.Status != types.LifecycleCardStatusDone && state.Status != types.LifecycleCardStatusSkipped {
			return false
		}
	}
	return anyVisible
}

func (l *LifecycleAPILogic) PatchRequirementCardDocumentTitle(requirementID, cardID, documentID string, req *types.LifecyclePatchCardDocumentRequest) (*types.LifecycleDocumentOutput, error) {
	var out *types.LifecycleDocumentOutput
	var changedAssetID string
	if err := l.withAtomicModelTransaction(func(tx *LifecycleAPILogic) error {
		var err error
		out, changedAssetID, err = tx.patchRequirementCardDocumentTitleInTx(requirementID, cardID, documentID, req)
		return err
	}); err != nil {
		return nil, err
	}
	dispatchContextFileChange(l.ctx, l.svcCtx, "requirement_asset", changedAssetID)
	return out, nil
}

func (l *LifecycleAPILogic) patchRequirementCardDocumentTitleInTx(requirementID, cardID, documentID string, req *types.LifecyclePatchCardDocumentRequest) (*types.LifecycleDocumentOutput, string, error) {
	title := ""
	if req != nil {
		title = strings.TrimSpace(req.Name)
		if title == "" {
			title = strings.TrimSpace(req.Title)
		}
	}
	if title == "" {
		return nil, "", fmt.Errorf("name is required")
	}
	if len([]rune(title)) > 200 {
		return nil, "", fmt.Errorf("name is too long")
	}
	node, _, err := l.findRequirementCardNode(requirementID, cardID)
	if err != nil {
		return nil, "", err
	}
	row, _, err := l.loadRequirementRow(requirementID)
	if err != nil {
		return nil, "", err
	}
	if err := errIfRequirementNotMutable(row.Status); err != nil {
		return nil, "", err
	}
	if l.svcCtx.DocumentsModel == nil || l.svcCtx.RequirementAssetsModel == nil {
		return nil, "", fmt.Errorf("database not configured")
	}
	doc, err := l.svcCtx.DocumentsModel.FindOne(l.ctx, documentID)
	if err != nil {
		if err == model.ErrNotFound {
			return nil, "", fmt.Errorf("document not found")
		}
		return nil, "", err
	}
	count, err := l.svcCtx.RequirementAssetsModel.Count(l.ctx, model.RequirementAssetsFilter{RequirementID: requirementID})
	if err != nil {
		return nil, "", err
	}
	assets, err := l.svcCtx.RequirementAssetsModel.FindList(l.ctx, model.RequirementAssetsFilter{RequirementID: requirementID}, 0, int(count))
	if err != nil {
		return nil, "", err
	}
	var target *model.RequirementAssets
	for _, asset := range assets {
		if asset != nil && asset.DocumentId.Valid && asset.DocumentId.String == documentID && asset.RequirementNodeId.Valid && asset.RequirementNodeId.String == node.Id {
			target = asset
			break
		}
	}
	if target == nil {
		return nil, "", fmt.Errorf("document not found")
	}
	now := time.Now().UTC()
	doc.Title = title
	doc.UpdatedAt = now
	doc.UpdatedBy = nullableStringFromRaw(l.currentUserID())
	if err := l.svcCtx.DocumentsModel.Update(l.ctx, doc); err != nil {
		return nil, "", err
	}
	target.Title = title
	target.UpdatedAt = now
	target.UpdatedBy = nullableStringFromRaw(l.currentUserID())
	if err := l.svcCtx.RequirementAssetsModel.Update(l.ctx, target); err != nil {
		return nil, "", err
	}
	l.publishRequirementMaterialLinkWebhookEventAfterCommitAsync(row, node, target, doc, "active")
	l.publishRequirementDocumentArtifactWebhookEventAfterCommitAsync(row, node, target, doc, "artifact.updated")
	return &types.LifecycleDocumentOutput{ID: target.Id, DocumentID: documentID, TaskID: nullableStringOrEmpty(target.RequirementTaskId), Name: title, Body: requirementAssetBody(target, doc), CanCurrentUserEditTitle: true}, target.Id, nil
}
