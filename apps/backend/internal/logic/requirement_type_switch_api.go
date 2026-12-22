package logic

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/stores/redis"
	"gorm.io/gorm"

	"gateai_aicp/apps/backend/internal/types"
)

const (
	requirementTypeSwitchCooldown       = 10 * time.Second
	requirementTypeSwitchLockSeconds    = 60
	requirementTypeSwitchIdempotencyTTL = 24 * 60 * 60
	requirementTypeChangedEvent         = "requirement_type_changed"
	requirementTypeChangedWebhookEvent  = "requirement.type_changed"
)

var (
	ErrPermRequirementTypeSwitch      = errors.New("仅需求 PM、PD 或管理员可以切换需求类型")
	ErrRequirementTypeSwitchExpired   = errors.New("需求已变化，请重新确认切换影响")
	ErrRequirementTypeSwitchBusy      = errors.New("需求类型正在切换，请稍后再试")
	ErrRequirementTypeSwitchCooling   = errors.New("需求类型刚刚切换过，请稍后再试")
	ErrRequirementTypeSwitchKeyReused = errors.New("idempotencyKey 已用于其他切换请求")
)

type typeSwitchPrepared struct {
	row     *typeSwitchRequirement
	current string
	target  string
	from    *typeSwitchTemplate
	to      *typeSwitchTemplate
	state   typeSwitchState
	plan    typeSwitchPlan
}

func (l *LifecycleAPILogic) ensureRequirementTypeSwitchPermission(db *gorm.DB, row *typeSwitchRequirement) error {
	if IsAdminFromCtx(l.ctx) {
		return nil
	}
	actor, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return err
	}
	if row.PmUserID != "" && row.PmUserID == actor {
		return nil
	}
	var allowed int64
	if err := db.Raw(`SELECT COUNT(1) FROM requirement_participants p JOIN roles r ON r.id = p.role_id
 WHERE p.requirement_id = ? AND p.user_id::text = ? AND p.deleted_at IS NULL AND UPPER(COALESCE(p.member_type,'PARTICIPANT')) <> 'WATCHER'
 AND (UPPER(r.role_key) IN ('PM','PMO','PD') OR UPPER(COALESCE(r.category,'')) IN ('PM','PD'))`, row.ID, actor).Scan(&allowed).Error; err != nil {
		return err
	}
	if allowed == 0 {
		return ErrPermRequirementTypeSwitch
	}
	return nil
}

func (l *LifecycleAPILogic) prepareRequirementTypeSwitch(db *gorm.DB, row *typeSwitchRequirement, targetType string) (*typeSwitchPrepared, error) {
	if err := errIfRequirementNotMutable(row.Status); err != nil {
		return nil, err
	}
	if !canSwitchRequirementStatus(row.Status) {
		return nil, fmt.Errorf("需求状态 %s 不允许切换类型", row.Status)
	}
	target := normalizeRequirementSwitchType(targetType)
	if target != "" && !isSupportedRequirementType(target) {
		return nil, fmt.Errorf("仅支持常规需求与快速优化之间切换")
	}
	regular, quick, err := resolveTypeSwitchTemplatePair(db, l.svcCtx.Conf().RequirementTypeSwitch)
	if err != nil {
		return nil, err
	}
	current := requirementTypeForTemplate(row.TemplateID, regular, quick)
	if current == "" {
		return nil, fmt.Errorf("当前需求模板「%s」不支持切换类型", row.TemplateName)
	}
	if target == "" {
		target = oppositeRequirementSwitchType(current)
	}
	p := &typeSwitchPrepared{row: row, current: current, target: target, from: regular, to: regular}
	if current == requirementTypeQuick {
		p.from = quick
	}
	if target == requirementTypeQuick {
		p.to = quick
	}
	if current == target {
		p.plan = typeSwitchPlan{CurrentType: current, TargetType: target, Noop: true}
		return p, nil
	}
	if p.state, err = loadTypeSwitchState(db, row, current, target); err != nil {
		return nil, err
	}
	if err := l.pinTypeSwitchTemplateRules(p.to); err != nil {
		return nil, err
	}
	if p.plan, err = buildTypeSwitchPlan(p.state, *p.to); err != nil {
		return nil, err
	}
	return p, nil
}

// pinTypeSwitchTemplateRules resolves each template workflow to the publication
// that requirement creation stores. Task creation afterwards reads that snapshot.
func (l *LifecycleAPILogic) pinTypeSwitchTemplateRules(tpl *typeSwitchTemplate) error {
	if l == nil || tpl == nil {
		return nil
	}
	for i := range tpl.Nodes {
		raw := strings.TrimSpace(tpl.Nodes[i].RulesJSON)
		if raw == "" || raw == "null" {
			continue
		}
		pinned, err := l.pinWorkflowRules(raw)
		if err != nil {
			return err
		}
		tpl.Nodes[i].RulesJSON = pinned
		var parsed []typeSwitchRule
		if err := json.Unmarshal([]byte(pinned), &parsed); err != nil {
			return err
		}
		if len(parsed) != len(tpl.Nodes[i].Rules) {
			return fmt.Errorf("节点 %s 的任务规则在固定 Workflow 后数量不一致", tpl.Nodes[i].NodeCode)
		}
		for j := range tpl.Nodes[i].Rules {
			tpl.Nodes[i].Rules[j].WorkflowID = parsed[j].WorkflowID
			tpl.Nodes[i].Rules[j].WorkflowPublicationID = parsed[j].WorkflowPublicationID
			tpl.Nodes[i].Rules[j].PublicationVersion = parsed[j].PublicationVersion
		}
	}
	return nil
}

func typeSwitchPlanVersion(sourceVersion, targetTemplateID string, plan typeSwitchPlan) string {
	parts := []string{sourceVersion, targetTemplateID, plan.CurrentType, plan.TargetType, plan.TargetCurrentNodeKey, fmt.Sprint(plan.ReopenTargetCurrent), fmt.Sprint(plan.CreateInfoReview)}
	for _, n := range plan.Nodes {
		parts = append(parts, "n:"+n.Action+":"+n.NodeID+":"+n.Key+":"+n.ToStatus)
	}
	appendSorted := func(prefix string, values []string) {
		sorted := append([]string(nil), values...)
		sort.Strings(sorted)
		for _, v := range sorted {
			parts = append(parts, prefix+v)
		}
	}
	appendSorted("a:", plan.ArchiveTaskIDs)
	appendSorted("r:", plan.RestoreTaskIDs)
	appendSorted("c:", plan.AutoCompleteNodeKeys)
	keys := []string{}
	for id, key := range plan.RuleKeyChanges {
		keys = append(keys, id+"="+key)
	}
	appendSorted("k:", keys)
	gen := []string{}
	for _, g := range plan.Generate {
		gen = append(gen, g.NodeKey+"/"+g.Rule.RuleKey)
	}
	appendSorted("g:", gen)
	sum := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(sum[:])
}

func (l *LifecycleAPILogic) PreviewRequirementTypeSwitch(requirementID, targetType string) (*types.LifecycleRequirementTypeSwitchPreview, error) {
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("database not configured")
	}
	db := l.svcCtx.DefaultDB.WithContext(l.ctx)
	row, err := loadTypeSwitchRequirement(db, strings.TrimSpace(requirementID), false)
	if err != nil {
		return nil, err
	}
	if err := l.ensureRequirementTypeSwitchPermission(db, row); err != nil {
		return nil, err
	}
	p, err := l.prepareRequirementTypeSwitch(db, row, targetType)
	if err != nil {
		return nil, err
	}
	return buildTypeSwitchPreview(db, p)
}

func buildTypeSwitchPreview(db *gorm.DB, p *typeSwitchPrepared) (*types.LifecycleRequirementTypeSwitchPreview, error) {
	preview := &types.LifecycleRequirementTypeSwitchPreview{
		CurrentType: p.current, TargetType: p.target, Noop: p.plan.Noop,
		FromTemplate:  types.LifecycleRequirementTypeSwitchTemplate{ID: p.from.ID, Name: p.from.Name, Type: p.current},
		ToTemplate:    types.LifecycleRequirementTypeSwitchTemplate{ID: p.to.ID, Name: p.to.Name, Type: p.target},
		SourceVersion: p.row.sourceVersion(),
		Nodes:         []types.LifecycleRequirementTypeSwitchNode{},
		Tasks: types.LifecycleRequirementTypeSwitchTasks{Archived: []types.LifecycleRequirementTypeSwitchTask{},
			Restored: []types.LifecycleRequirementTypeSwitchTask{}, Created: []types.LifecycleRequirementTypeSwitchTask{}},
		Warnings: []string{},
	}
	preview.PlanVersion = typeSwitchPlanVersion(preview.SourceVersion, p.to.ID, p.plan)
	if p.plan.Noop {
		return preview, nil
	}
	nodeTitleByID := map[string]string{}
	for _, n := range p.state.Nodes {
		nodeTitleByID[n.ID] = n.Title
		if n.ID == p.state.CurrentNodeID && !n.History {
			preview.CurrentNode = &types.LifecycleRequirementTypeSwitchNodeRef{NodeID: n.ID, Title: n.Title}
		}
	}
	nodeTitleByKey := map[string]string{}
	for _, change := range p.plan.Nodes {
		code := change.Key[strings.Index(change.Key, ":")+1:]
		toStatus := change.ToStatus
		for _, key := range p.plan.AutoCompleteNodeKeys {
			if key == change.Key {
				toStatus = "done"
				break
			}
		}
		preview.Nodes = append(preview.Nodes, types.LifecycleRequirementTypeSwitchNode{NodeID: change.NodeID, Code: code, Title: change.Title, FromStatus: change.FromStatus, ToStatus: toStatus, Action: change.Action})
		nodeTitleByKey[change.Key] = change.Title
		if change.Key == p.plan.TargetCurrentNodeKey {
			preview.TargetCurrentNode = &types.LifecycleRequirementTypeSwitchNodeRef{NodeID: change.NodeID, Title: change.Title}
		}
	}
	preview.ReopenTargetCurrent = p.plan.ReopenTargetCurrent

	userIDs := []string{}
	taskByID := map[string]typeSwitchTask{}
	for _, t := range p.state.Tasks {
		taskByID[t.ID] = t
		userIDs = append(userIDs, t.AssigneeUserID)
	}
	names, err := loadTypeSwitchUserNames(db, userIDs)
	if err != nil {
		return nil, err
	}
	taskItem := func(id string) types.LifecycleRequirementTypeSwitchTask {
		t := taskByID[id]
		return types.LifecycleRequirementTypeSwitchTask{ID: t.ID, Title: t.Title, Status: t.Status, NodeTitle: nodeTitleByID[t.NodeID], RoleKey: t.RoleKey, AssigneeID: t.AssigneeUserID, AssigneeName: names[t.AssigneeUserID]}
	}
	for _, id := range p.plan.ArchiveTaskIDs {
		preview.Tasks.Archived = append(preview.Tasks.Archived, taskItem(id))
	}
	for _, id := range p.plan.RestoreTaskIDs {
		preview.Tasks.Restored = append(preview.Tasks.Restored, taskItem(id))
	}
	for _, g := range p.plan.Generate {
		preview.Tasks.Created = append(preview.Tasks.Created, types.LifecycleRequirementTypeSwitchTask{Title: g.Rule.Title, NodeTitle: nodeTitleByKey[g.NodeKey], RoleKey: g.Rule.RoleKey})
	}
	if preview.ReopenTargetCurrent && preview.TargetCurrentNode != nil {
		preview.Warnings = append(preview.Warnings, fmt.Sprintf("当前节点将回退到「%s」并重新进入进行中", preview.TargetCurrentNode.Title))
	}
	if n := len(preview.Tasks.Archived); n > 0 {
		preview.Warnings = append(preview.Warnings, fmt.Sprintf("%d 个任务将移出当前流程，任务状态、验收报告和产物会作为历史记录保留", n))
	}
	return preview, nil
}

func loadTypeSwitchUserNames(db *gorm.DB, ids []string) (map[string]string, error) {
	unique := []string{}
	seen := map[string]bool{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id != "" && !seen[id] {
			seen[id] = true
			unique = append(unique, id)
		}
	}
	names := map[string]string{}
	if len(unique) == 0 {
		return names, nil
	}
	var rows []struct {
		ID       string `gorm:"column:id"`
		Username string `gorm:"column:username"`
	}
	if err := db.Raw(`SELECT id::text, username FROM users WHERE id::text IN ?`, unique).Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, r := range rows {
		names[r.ID] = r.Username
	}
	return names, nil
}

func (l *LifecycleAPILogic) SwitchRequirementType(requirementID string, req *types.LifecycleRequirementTypeSwitchRequest) (*types.LifecycleRequirement, error) {
	return l.switchRequirementTypeWithCommit(requirementID, req, l.withSharedWebhookTransaction)
}

// The native distributed lock covers the complete transaction, including the Agent receipt.
func (l *LifecycleAPILogic) switchRequirementTypeWithCommit(requirementID string, req *types.LifecycleRequirementTypeSwitchRequest, commit func(func(*LifecycleAPILogic) error) error) (*types.LifecycleRequirement, error) {
	if req == nil {
		return nil, fmt.Errorf("request is required")
	}
	requirementID = strings.TrimSpace(requirementID)
	idempotencyKey := strings.TrimSpace(req.IdempotencyKey)
	if idempotencyKey == "" {
		return nil, fmt.Errorf("idempotencyKey is required")
	}
	if strings.TrimSpace(req.TargetType) == "" {
		return nil, fmt.Errorf("targetType is required")
	}
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("database not configured")
	}
	db := l.svcCtx.DefaultDB.WithContext(l.ctx)
	row, err := loadTypeSwitchRequirement(db, requirementID, false)
	if err != nil {
		return nil, err
	}
	if err := l.ensureRequirementTypeSwitchPermission(db, row); err != nil {
		return nil, err
	}
	prepared, err := l.prepareRequirementTypeSwitch(db, row, req.TargetType)
	if err != nil {
		return nil, err
	}
	if prepared.plan.Noop {
		return l.buildRequirementFromID(requirementID)
	}
	if strings.TrimSpace(req.SourceVersion) == "" || strings.TrimSpace(req.PlanVersion) == "" {
		return nil, fmt.Errorf("sourceVersion and planVersion are required; preview the switch first")
	}
	store := l.svcCtx.Redis
	if store == nil || !store.PingCtx(l.ctx) {
		logx.WithContext(l.ctx).Errorf("[requirement-type-switch] redis unavailable requirement=%s", requirementID)
		return nil, fmt.Errorf("需求类型切换暂不可用：分布式锁服务不可用")
	}
	target := prepared.target
	idemKey := "requirement:type-switch:idempotency:" + idempotencyKey
	idemValue := requirementID + "|" + target
	taken, err := store.SetnxExCtx(l.ctx, idemKey, "pending|"+idemValue, requirementTypeSwitchIdempotencyTTL)
	if err != nil {
		return nil, err
	}
	if !taken {
		previous, err := store.GetCtx(l.ctx, idemKey)
		if err != nil {
			return nil, err
		}
		switch previous {
		case "done|" + idemValue:
			return l.buildRequirementFromID(requirementID)
		case "pending|" + idemValue:
			return nil, ErrRequirementTypeSwitchBusy
		default:
			return nil, ErrRequirementTypeSwitchKeyReused
		}
	}
	succeeded := false
	defer func() {
		if !succeeded {
			_, _ = store.DelCtx(l.ctx, idemKey)
		}
	}()
	cooldownKey := "requirement:type-switch:cooldown:" + requirementID
	if cooling, err := store.ExistsCtx(l.ctx, cooldownKey); err != nil {
		return nil, err
	} else if cooling {
		return nil, ErrRequirementTypeSwitchCooling
	}
	lock := redis.NewRedisLock(store, "requirement:type-switch:lock:"+requirementID)
	lock.SetExpire(requirementTypeSwitchLockSeconds)
	locked, err := lock.AcquireCtx(l.ctx)
	if err != nil {
		return nil, err
	}
	if !locked {
		return nil, ErrRequirementTypeSwitchBusy
	}
	defer func() { _, _ = lock.ReleaseCtx(l.ctx) }()

	var out *types.LifecycleRequirement
	err = commit(func(tx *LifecycleAPILogic) error {
		var txErr error
		out, txErr = tx.switchRequirementTypeInTx(requirementID, req)
		return txErr
	})
	if err != nil {
		return nil, err
	}
	succeeded = true
	if err := store.SetexCtx(l.ctx, idemKey, "done|"+idemValue, requirementTypeSwitchIdempotencyTTL); err != nil {
		logx.WithContext(l.ctx).Errorf("[requirement-type-switch] mark idempotency done failed requirement=%s err=%v", requirementID, err)
	}
	if err := store.SetexCtx(l.ctx, cooldownKey, "1", int(requirementTypeSwitchCooldown/time.Second)); err != nil {
		logx.WithContext(l.ctx).Errorf("[requirement-type-switch] set cooldown failed requirement=%s err=%v", requirementID, err)
	}
	return out, nil
}

func (l *LifecycleAPILogic) switchRequirementTypeInTx(requirementID string, req *types.LifecycleRequirementTypeSwitchRequest) (*types.LifecycleRequirement, error) {
	db := l.svcCtx.DefaultDB.WithContext(l.ctx)
	row, err := loadTypeSwitchRequirement(db, requirementID, true)
	if err != nil {
		return nil, err
	}
	if err := l.ensureRequirementTypeSwitchPermission(db, row); err != nil {
		return nil, err
	}
	if row.sourceVersion() != strings.TrimSpace(req.SourceVersion) {
		return nil, ErrObjectVersionConflict
	}
	p, err := l.prepareRequirementTypeSwitch(db, row, req.TargetType)
	if err != nil {
		return nil, err
	}
	if p.plan.Noop {
		return l.buildRequirementFromID(requirementID)
	}
	if typeSwitchPlanVersion(row.sourceVersion(), p.to.ID, p.plan) != strings.TrimSpace(req.PlanVersion) {
		return nil, ErrRequirementTypeSwitchExpired
	}
	var running int64
	if err := db.Raw(`SELECT COUNT(1) FROM requirement_tasks WHERE requirement_id = ? AND deleted_at IS NULL AND LOWER(status) = 'running'`, requirementID).Scan(&running).Error; err != nil {
		return nil, err
	}
	if running > 0 {
		return nil, fmt.Errorf("需求有正在执行的 AI 任务，请等待完成或取消后再切换类型")
	}

	now := time.Now().UTC()
	batch := typeSwitchBatch{ID: uuid.NewString(), FromType: p.current, ToType: p.target, At: now}
	generate := func(nodeID, nodeCode, nodeTitle string, rule typeSwitchRule, userID string) error {
		return l.insertRuleGeneratedWorkItem(requirementID, nodeID, nodeCode, nodeTitle, typeSwitchTemplateRule(rule), userID)
	}
	result, err := applyTypeSwitchPlan(db, row, p.plan, p.to, batch, generate)
	if err != nil {
		return nil, err
	}
	completedNodes, err := l.completeTypeSwitchNodesInTx(requirementID, p.plan, result)
	if err != nil {
		return nil, err
	}

	actor := activityActorFromContext(l.ctx)
	operationID := strings.TrimSpace(req.IdempotencyKey)
	summary := map[string]any{
		"targetType": "requirement_type", "batchId": batch.ID, "fromType": p.current, "toType": p.target,
		"fromTemplateId": p.from.ID, "toTemplateId": p.to.ID, "reason": strings.TrimSpace(req.Reason),
		"archivedTaskCount": len(p.plan.ArchiveTaskIDs), "restoredTaskCount": len(p.plan.RestoreTaskIDs),
		"autoCompletedNodes": completedNodes,
	}
	for _, action := range []string{typeSwitchActionArchive, typeSwitchActionRestore, typeSwitchActionCreate} {
		titles := []string{}
		for _, n := range p.plan.Nodes {
			if n.Action == action {
				titles = append(titles, n.Title)
			}
		}
		summary[action+"Nodes"] = titles
	}
	events := []CreateActivityEventCommand{buildRequirementTypeChangedActivityEvent(requirementID, actor, now, l.ctx, operationID, batch.ID, p.from.Name, p.to.Name, req.Reason, summary)}
	if err := enqueueActivityEvents(l.ctx, l.svcCtx, events); err != nil {
		return nil, err
	}
	if p.target == requirementTypeProduct {
		if _, err := l.reconcileSchedulingWithCards(requirementID, "live", true); err != nil {
			return nil, err
		}
	}
	l.publishRequirementWebhookEventByIDAfterCommitAsync(requirementID, requirementTypeChangedWebhookEvent)

	finalRow, err := loadTypeSwitchRequirement(db, requirementID, false)
	if err != nil {
		return nil, err
	}
	audit := CreateActivityAuditLogCommand{
		ResourceType: "requirement", ResourceID: requirementID, ActionType: "type_switch", Actor: actor, OccurredAt: now,
		Source:         activitySourceFromContext(l.ctx),
		BeforeSnapshot: map[string]any{"templateId": p.from.ID, "requirementType": p.current, "currentNodeId": row.CurrentVisibleNodeID},
		AfterSnapshot: map[string]any{"templateId": p.to.ID, "requirementType": p.target, "currentNodeId": finalRow.CurrentVisibleNodeID,
			"plan": typeSwitchPlanSnapshot(p.plan), "batchId": batch.ID, "autoCompletedNodes": completedNodes},
		Changes:     []ActivityFieldChange{{Field: "type", Label: "类型", OldValue: p.from.Name, NewValue: p.to.Name}},
		OperationID: operationID, DedupeKey: activityDedupeKey(operationID, "requirement", requirementID, "type_switch_audit", batch.ID),
	}
	l.afterCommitOrRun(func(run *LifecycleAPILogic) {
		auditCtx, cancel := context.WithTimeout(asyncWebhookContext(run.ctx), 5*time.Second)
		defer cancel()
		if err := CreateActivityAuditLog(auditCtx, run.svcCtx, audit); err != nil {
			logx.WithContext(run.ctx).Errorf("[requirement-type-switch] audit log failed requirement=%s err=%v", requirementID, err)
		}
	})
	return l.buildRequirementFromID(requirementID)
}

func buildRequirementTypeChangedActivityEvent(requirementID string, actor ActivityEventActorInput, now time.Time, ctx context.Context, operationID, batchID, fromTypeName, toTypeName, reason string, detailTarget map[string]any) CreateActivityEventCommand {
	return CreateActivityEventCommand{
		ObjectType: "requirement", ObjectID: requirementID, EventType: requirementTypeChangedEvent, ActionType: "update",
		Actor: actor, OccurredAt: now, Source: activitySourceFromContext(ctx),
		Reason: strings.TrimSpace(reason),
		Detail: &ActivityEventDetailInput{
			Changes:      []ActivityFieldChange{{Field: "type", Label: "类型", OldValue: fromTypeName, NewValue: toTypeName}},
			DetailTarget: detailTarget,
		},
		OperationID: operationID, DedupeKey: activityDedupeKey(operationID, "requirement", requirementID, requirementTypeChangedEvent, batchID),
	}
}

func typeSwitchPlanSnapshot(plan typeSwitchPlan) map[string]any {
	nodes := make([]map[string]any, 0, len(plan.Nodes))
	for _, n := range plan.Nodes {
		nodes = append(nodes, map[string]any{"action": n.Action, "nodeId": n.NodeID, "key": n.Key, "fromStatus": n.FromStatus, "toStatus": n.ToStatus})
	}
	generated := make([]string, 0, len(plan.Generate))
	for _, g := range plan.Generate {
		generated = append(generated, g.NodeKey+"/"+g.Rule.RuleKey)
	}
	return map[string]any{
		"nodes": nodes, "archivedTaskIds": plan.ArchiveTaskIDs, "restoredTaskIds": plan.RestoreTaskIDs, "ruleKeyChanges": plan.RuleKeyChanges,
		"generatedRules": generated, "currentNodeKey": plan.CurrentNodeKey, "targetCurrentNodeKey": plan.TargetCurrentNodeKey,
		"autoCompleteNodeKeys": plan.AutoCompleteNodeKeys,
	}
}
