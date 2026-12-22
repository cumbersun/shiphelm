package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/templaterules"
	"gateai_aicp/apps/backend/internal/types"
	we "gateai_aicp/apps/backend/internal/workflowexecution"
	"strings"
	"time"
)

type workflowTaskMetadataKey struct{}

// WorkflowTask returns only access metadata for a denied Workflow entry or an
// ordinary task. Instance/draft reads still use WorkflowExecution's guards.
func (l *LifecycleAPILogic) WorkflowTask(taskID string, fn func(*we.Runtime) (we.Values, error)) (we.Values, error) {
	scoped := *l
	scoped.ctx = context.WithValue(l.ctx, workflowTaskMetadataKey{}, true)
	result, err := scoped.WorkflowExecution(taskID, "", false, fn)
	if err == nil && result != nil && result["access"] == nil {
		result["access"] = we.Values{"hasWorkflow": true, "allowed": true, "reason": ""}
	}
	return result, err
}

type workflowReopenKey struct{}
type workflowManualCompletionKey struct{}

// WorkflowExecution keeps domain writes in the existing shared sqlx/GORM
// transaction. No loopback HTTP calls, duplicate entity writer or task lifecycle.
func (l *LifecycleAPILogic) WorkflowExecution(taskID, instanceID string, write bool, fn func(*we.Runtime) (we.Values, error)) (result we.Values, err error) {
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, &we.Error{Status: 503, Code: "DATABASE_UNAVAILABLE", Message: "执行服务暂不可用"}
	}
	run := func(tx *LifecycleAPILogic) error {
		db := tx.svcCtx.DefaultDB.WithContext(tx.ctx)
		if taskID == "" {
			if e := db.Table("workflow_execution_instances").Select("work_item_id").Where("id = ?", instanceID).Scan(&taskID).Error; e != nil {
				return e
			}
		}
		if taskID == "" {
			return &we.Error{Status: 404, Code: "NOT_FOUND", Message: "执行实例不存在"}
		}
		// Requirement first, then task and workflow records, matching task completion.
		if write {
			if e := NewWorkItemService(tx.ctx, tx.svcCtx).lockWorkItemRequirement(taskID); e != nil {
				return e
			}
			var id string
			if e := db.Raw("SELECT id FROM work_items WHERE id = ? AND deleted_at IS NULL FOR UPDATE", taskID).Scan(&id).Error; e != nil {
				return e
			}
			if id == "" {
				return &we.Error{Status: 404, Code: "NOT_FOUND", Message: "任务不存在"}
			}
		}
		wi, e := tx.svcCtx.WorkItemsModel.FindOne(tx.ctx, taskID)
		if e != nil {
			return e
		}
		user, e := GetUserIDFromCtx(tx.ctx)
		if e != nil {
			return &we.Error{Status: 401, Code: "UNAUTHORIZED", Message: "请先登录"}
		}
		if wi.DeletedAt.Valid || wi.WorkItemType != "requirement" {
			return &we.Error{Status: 404, Code: "NOT_FOUND", Message: "需求任务不存在"}
		}
		if metadata, _ := tx.ctx.Value(workflowTaskMetadataKey{}).(bool); metadata && !write {
			var publicationID string
			if e = db.Raw("SELECT COALESCE(workflow_publication_id::text,'') AS publication_id FROM work_items WHERE id=?", taskID).Scan(&publicationID).Error; e != nil {
				return e
			}
			if publicationID == "" || wi.AssigneeUserId.String != user {
				if e = tx.EnsureRequirementReadable(wi.RequirementId); e != nil {
					if errors.Is(e, ErrAgentRequirementPermissionDenied) {
						return &we.Error{Status: 403, Code: "FORBIDDEN", Message: "你没有权限访问该需求"}
					}
					return e
				}
				allowed, reason := publicationID == "", ""
				if !allowed {
					reason = "仅当前任务经办人可以访问 Workflow 工作台"
				}
				result = we.Values{"workItemId": taskID, "publication": nil, "instance": nil, "access": we.Values{"hasWorkflow": publicationID != "", "allowed": allowed, "reason": reason}}
				return nil
			}
		}
		if wi.AssigneeUserId.String != user {
			return &we.Error{Status: 403, Code: "FORBIDDEN", Message: "仅当前任务经办人可以访问 Workflow 工作台"}
		}
		row, e := tx.svcCtx.RequirementsModel.FindOne(tx.ctx, wi.RequirementId)
		if e != nil {
			return e
		}
		if row.DeletedAt.Valid {
			return &we.Error{Status: 404, Code: "NOT_FOUND", Message: "需求不存在"}
		}
		// Reuse object permission without its terminal-state mutation guard for reads
		// and idempotent confirmation replay. Actual writes check terminal state below.
		permissionRow := *row
		permissionRow.Status = "IN_PROGRESS"
		if e = tx.ensureRequirementModifiableRow(row.Id, &permissionRow); e != nil {
			return &we.Error{Status: 403, Code: "FORBIDDEN", Message: e.Error()}
		}
		controlledID := tx.svcCtx.Conf().RequirementInteractionPolicy.NormalizedControlledBusinessLineID()
		runtime := &we.Runtime{Launches: we.NewRedisResearchLaunchStore(l.svcCtx.Redis), DB: db, ActorID: user, TaskID: taskID, HideGatePay: controlledID != "" && strings.TrimSpace(row.LeadBusinessId.String) != controlledID}
		e = db.Raw(`SELECT p.id,p.workflow_id,p.version,p.graph FROM work_items w JOIN workflow_publications p ON p.id=w.workflow_publication_id WHERE w.id=?`, taskID).Scan(&runtime.Publication).Error
		if e != nil {
			return e
		}
		if instanceID != "" {
			if write {
				var current string
				if e = db.Table("workflow_execution_instances").Select("id").Where("work_item_id=?", taskID).Order("round_no DESC").Limit(1).Scan(&current).Error; e != nil {
					return e
				}
				if current != instanceID {
					return &we.Error{Status: 409, Code: "HISTORICAL_INSTANCE", Message: "历史执行流程只读，请返回当前流程"}
				}
			}
			var pinned we.Publication
			if e = db.Table("workflow_publications p").Select("p.*").Joins("JOIN workflow_execution_instances i ON i.publication_id=p.id").Where("i.id=? AND i.work_item_id=?", instanceID, taskID).Scan(&pinned).Error; e != nil {
				return e
			}
			if pinned.ID != "" {
				runtime.Publication = pinned
			}
		}
		runtime.ResolveManualArtifact = func(id string) (we.ManualArtifact, error) {
			if tx.svcCtx.TaskArtifactRepo == nil {
				return we.ManualArtifact{}, fmt.Errorf("文档存储服务不可用")
			}
			a, err := tx.svcCtx.TaskArtifactRepo.Find(tx.ctx, id)
			if err != nil {
				return we.ManualArtifact{}, err
			}
			if a.RequirementID != wi.RequirementId || a.WorkItemID != wi.Id {
				return we.ManualArtifact{}, &we.Error{Status: 404, Code: "ARTIFACT_NOT_FOUND", Message: "文档不属于当前任务"}
			}
			version := we.Hash(we.Values{"id": a.ID, "updatedAt": a.UpdatedAt, "checksum": a.ChecksumSHA256, "url": a.SourceURL})
			return we.ManualArtifact{ID: a.ID, RequirementID: wi.RequirementId, Kind: a.ArtifactKind, Title: a.Title, FileName: a.FileName, URL: a.SourceURL, Version: version, Checksum: a.ChecksumSHA256}, nil
		}
		runtime.DeletePublishedArtifact = func(id string) error {
			if _, e := runtime.ResolveManualArtifact(id); e != nil {
				return e
			}
			_, e := NewTaskArtifactLogic(tx.ctx, tx.svcCtx).DeleteByRequirement(wi.RequirementId, id)
			return e
		}
		runtime.ReadManualArtifact = func(id string) (string, error) {
			_, body, err := tx.GetRequirementArtifactContent(wi.RequirementId, id)
			return string(body), err
		}
		runtime.TaskStatus = wi.Status
		runtime.CheckWritable = func() error {
			if wi.Status == "completed" || wi.Status == "cancelled" || wi.Status == "skipped" {
				return &we.Error{Status: 409, Code: "TASK_NOT_MUTABLE", Message: "该任务不可继续执行"}
			}
			return errIfRequirementNotMutable(row.Status)
		}
		// Read-only display must also work when the requirement is completed.
		// Workflow access has already been authorized above; mutation guards stay
		// in ReadValues and the existing write paths.
		runtime.ReadDisplayValues = func() (we.Values, error) {
			current, _, err := tx.loadRequirementRowWithLock(row.Id, false)
			if err != nil {
				return nil, err
			}
			return tx.readWorkflowRequirementValues(current)
		}
		runtime.ReadValues = func() (we.Values, error) {
			locked, _, e := tx.loadRequirementRowWithLock(row.Id, true)
			if e != nil {
				return nil, e
			}
			if e = errIfRequirementNotMutable(locked.Status); e != nil {
				return nil, e
			}
			return tx.readWorkflowRequirementValues(locked)
		}
		runtime.ReadCollaboration = func() (we.Values, error) {
			if _, err := runtime.ReadValues(); err != nil {
				return nil, err
			}
			return tx.readWorkflowCollaboration(row.Id)
		}
		runtime.WriteCollaboration = func(values we.Values) error { return tx.writeWorkflowCollaboration(row.Id, values) }
		runtime.ReadAIContext = func() (we.Values, error) {
			formatTime := func(v sql.NullTime) string {
				if !v.Valid {
					return ""
				}
				return v.Time.Format(time.RFC3339)
			}
			statuses, e := loadEffectiveRequirementStatuses(tx.ctx, tx.svcCtx, []string{row.Id})
			if e != nil {
				return nil, e
			}
			expected := ""
			if row.ExpectedReleaseAt.Valid {
				expected = row.ExpectedReleaseAt.Time.Format("2006-01-02")
			}
			values := we.Values{"id": row.Id, "projectName": "", "businessName": "", "requirementNo": row.RequirementNo, "status": row.Status, "statusText": statuses[row.Id], "expectedGoLive": expected,
				"task.id": wi.Id, "task.title": wi.Title, "task.description": wi.Description, "task.status": wi.Status, "task.priority": agentWorkItemFieldsFromExtra(wi.Extra).Priority, "task.assigneeName": "", "task.plannedStartAt": formatTime(wi.PlannedStartAt), "task.plannedEndAt": formatTime(wi.PlannedEndAt),
				"node.id": "", "node.code": "", "node.title": "", "node.status": "", "node.statusText": ""}
			if wi.AssigneeUserId.Valid {
				owner, e := tx.svcCtx.UsersModel.FindOne(tx.ctx, wi.AssigneeUserId.String)
				if e != nil {
					return nil, e
				}
				values["task.assigneeName"] = owner.Username
			}
			if wi.RequirementNodeId != "" {
				node, e := tx.svcCtx.RequirementNodesModel.FindOne(tx.ctx, wi.RequirementNodeId)
				if e != nil {
					return nil, e
				}
				values["node.id"] = node.Id
				values["node.code"] = node.NodeCode
				values["node.title"] = node.Title
				values["node.status"] = node.Status
				values["node.statusText"] = lifecycleCardStatusText(requirementNodeStatusToLifecycle(node.Status))
			}
			if row.ProjectId.Valid && row.ProjectId.String != "" {
				project, e := tx.svcCtx.ProjectsModel.FindOne(tx.ctx, row.ProjectId.String)
				if e != nil {
					return nil, e
				}
				values["projectName"] = project.Name
			}
			if row.BusinessId.Valid && row.BusinessId.String != "" && tx.svcCtx.BusinessRepo != nil {
				business, e := tx.svcCtx.BusinessRepo.Get(tx.ctx, row.BusinessId.String)
				if e != nil {
					return nil, e
				}
				values["businessName"] = business.Name
			}
			return values, nil
		}
		runtime.WriteValues = func(values we.Values) error {
			return tx.writeWorkflowRequirementValues(row.Id, user, values)
		}
		runtime.CheckReprocessable = func() error {
			return errIfRequirementNotMutable(row.Status)
		}
		runtime.StartTask = func() error {
			if wi.Status != "pending" {
				return nil
			}
			status := "in_progress"
			service := NewWorkItemService(tx.ctx, tx.svcCtx)
			service.afterCommit = tx.afterCommit
			service.webhookInTransaction = true
			if _, err := service.patchRow(taskID, &types.PatchWorkItemRequest{Status: &status}); err != nil {
				return err
			}
			wi.Status = status
			runtime.TaskStatus = status
			return nil
		}
		runtime.ReopenTask = func() error {
			if e := db.Exec("SELECT set_config('app.workflow_reopen', ?, true)", taskID).Error; e != nil {
				return e
			}
			status := "in_progress"
			service := NewWorkItemService(context.WithValue(tx.ctx, workflowReopenKey{}, true), tx.svcCtx)
			service.afterCommit = tx.afterCommit
			service.webhookInTransaction = true
			_, e := service.patchRow(taskID, &types.PatchWorkItemRequest{Status: &status})
			return e
		}
		runtime.CompleteTask = func() error {
			status := "completed"
			service := NewWorkItemService(tx.ctx, tx.svcCtx)
			service.afterCommit = tx.afterCommit
			service.webhookInTransaction = true
			_, e := service.patchRow(taskID, &types.PatchWorkItemRequest{Status: &status})
			return e
		}
		runtime.CompleteManualTask = func() error {
			if e := db.Exec("SELECT set_config('app.workflow_manual_completion', ?, true)", taskID).Error; e != nil {
				return e
			}
			status := "completed"
			service := NewWorkItemService(context.WithValue(tx.ctx, workflowManualCompletionKey{}, taskID), tx.svcCtx)
			service.afterCommit = tx.afterCommit
			service.webhookInTransaction = true
			_, e := service.patchRow(taskID, &types.PatchWorkItemRequest{Status: &status})
			return e
		}
		result, e = fn(runtime)
		return e
	}
	if write {
		err = l.withAtomicModelTransaction(run)
	} else {
		err = run(l)
	}
	return
}

// Resolve once when creating the requirement-node snapshot. Later task creation
// from role/member changes reuses this ID, not the latest publication.
func (l *LifecycleAPILogic) pinWorkflowRules(raw string) (string, error) {
	rules, err := templaterules.Parse(json.RawMessage(raw))
	if err != nil {
		return "", err
	}
	changed := false
	for idx := range rules {
		r := &rules[idx]
		if r.WorkflowID == "" {
			continue
		}
		pub, err := l.templateWorkflowPublication(r.WorkflowID)
		if err != nil {
			return "", err
		}
		r.WorkflowPublicationID = pub.ID
		r.PublicationVersion = pub.Version
		changed = true
	}
	if !changed {
		return raw, nil
	}
	b, err := json.Marshal(rules)
	return string(b), err
}
func (l *LifecycleAPILogic) templateWorkflowPublication(id string) (we.Publication, error) {
	var pub we.Publication
	if l.svcCtx.DefaultDB == nil {
		return pub, fmt.Errorf("workflow database unavailable")
	}
	// Shared templates must not grant access to a personal workflow's instructions.
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`SELECT p.id,p.workflow_id,p.version,p.graph FROM workflow_publications p JOIN workflows w ON w.id=p.workflow_id WHERE w.id=? AND w.deleted_at IS NULL AND w.scope_type='ORGANIZATION' ORDER BY p.version DESC LIMIT 1 FOR SHARE OF w,p`, id).Scan(&pub).Error
	if err != nil {
		return pub, err
	}
	if pub.ID == "" {
		return pub, fmt.Errorf("请选择已发布的组织 Workflow")
	}
	_, err = we.ParseGraph(pub.Graph)
	return pub, err
}
func (l *LifecycleAPILogic) associateTaskWorkflow(taskID string, rule templaterules.Rule) error {
	if rule.WorkflowPublicationID == "" {
		if rule.WorkflowID != "" {
			return fmt.Errorf("节点任务对应的 Workflow 尚未固定发布版本，请检查节点配置")
		}
		return nil
	}
	if l.svcCtx.DefaultDB == nil {
		return fmt.Errorf("workflow database unavailable")
	}
	// The requirement node's task rule is the source of truth. Keep its pinned
	// publication, validating availability without consulting legacy bindings.
	var available bool
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`SELECT EXISTS(SELECT 1 FROM workflow_publications p
 JOIN workflows w ON w.id=p.workflow_id AND w.deleted_at IS NULL AND w.scope_type='ORGANIZATION'
 WHERE p.id=? AND (?='' OR CAST(p.workflow_id AS text)=?))`, rule.WorkflowPublicationID, rule.WorkflowID, rule.WorkflowID).Scan(&available).Error
	if err != nil {
		return err
	}
	if !available {
		return fmt.Errorf("任务配置的 Workflow 发布版本不存在或不可用，请检查模板任务配置")
	}
	result := l.svcCtx.DefaultDB.WithContext(l.ctx).Exec(`UPDATE work_items SET workflow_publication_id=? WHERE id=? AND workflow_publication_id IS NULL`, rule.WorkflowPublicationID, taskID)
	return result.Error
}

// Internal snapshots are never accepted in a template write payload.
func validateTemplateWorkflowRule(rule templaterules.Rule) error {
	if strings.TrimSpace(rule.WorkflowPublicationID) != "" || rule.PublicationVersion != 0 {
		return fmt.Errorf("模板只能配置 workflowId，不能指定执行发布快照")
	}
	return nil
}

// Called inside the existing task mutation transaction. Lock task before reading
// execution state, matching WorkflowExecution's task -> instance lock order.
func (s *WorkItemService) checkWorkflowTaskStatusChange(wi *model.WorkItems, next string) error {
	if s.svcCtx.DefaultDB == nil {
		return nil
	}
	db := s.svcCtx.DefaultDB.WithContext(s.ctx)
	var task struct {
		Status        string
		PublicationID string
	}
	if err := db.Raw(`SELECT status,COALESCE(workflow_publication_id::text,'') AS publication_id FROM work_items WHERE id=? FOR UPDATE`, wi.Id).Scan(&task).Error; err != nil {
		return err
	}
	if task.PublicationID == "" {
		return nil
	}
	if task.Status != wi.Status {
		return ErrWorkItemMutationConflict
	}
	next = strings.ToLower(strings.TrimSpace(next))
	previous := strings.ToLower(strings.TrimSpace(task.Status))
	if previous == next {
		return nil
	}
	// The authorized manual path completes the task independently of all
	// execution rounds. Keep concurrency checks above and ordinary guards below.
	if next == "completed" && s.ctx.Value(workflowManualCompletionKey{}) == wi.Id {
		return nil
	}
	reopening := s.ctx.Value(workflowReopenKey{}) == true && next == "in_progress"
	workflowUnfinished := false
	if !reopening && (previous == "completed" && next == "in_progress") {
		if err := db.Raw("SELECT workflow_task_is_unfinished(?)", wi.Id).Scan(&workflowUnfinished).Error; err != nil {
			return err
		}
	}
	reopening = reopening || (previous == "completed" && next == "in_progress" && workflowUnfinished)
	if (previous == "completed" || previous == "cancelled" || previous == "skipped") && !reopening {
		return ErrWorkItemWorkflowReopen
	}
	var cancelled int64
	if err := db.Table("workflow_execution_instances").Where("work_item_id=? AND status='CANCELLED'", wi.Id).Count(&cancelled).Error; err != nil {
		return err
	}
	if cancelled > 0 && !reopening {
		return ErrWorkItemWorkflowReopen
	}
	if next == "completed" && s.ctx.Value(workflowManualCompletionKey{}) != wi.Id {
		var complete bool
		if err := db.Raw(`SELECT EXISTS(SELECT 1 FROM workflow_execution_instances i WHERE i.work_item_id=? AND i.status='COMPLETED' AND NOT EXISTS (SELECT 1 FROM workflow_execution_steps s WHERE s.instance_id=i.id AND s.status<>'CONFIRMED'))`, wi.Id).Scan(&complete).Error; err != nil {
			return err
		}
		if !complete {
			return ErrWorkItemWorkflowCompletion
		}
	}
	return nil
}
