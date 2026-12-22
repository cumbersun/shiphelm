package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/contextsync"
	"gateai_aicp/apps/backend/internal/storage"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
	storex "github.com/zeromicro/go-zero/core/stores/sqlx"
)

var (
	ErrTaskNotFound                = errors.New("task not found")
	ErrTaskRepositoryNotConfigured = errors.New("task repository is not configured")
)

type TaskRepository interface {
	Get(ctx context.Context, taskID string) (types.Task, error)
	UpdateStatus(ctx context.Context, taskID, status, note string) (types.Task, error)
	Complete(ctx context.Context, taskID, resultText, summary string, artifactIDs []string, metadata map[string]any) (types.Task, error)
}

type ModelTaskRepository struct {
	conn              storex.SqlConn
	requirementTasks  model.RequirementTasksModel
	requirements      model.RequirementsModel
	requirementPhases model.RequirementPhasesModel
	requirementNodes  model.RequirementNodesModel
	skills            model.SkillsModel
	documents         model.DocumentsModel
	documentHistories model.DocumentHistoriesModel
	requirementAssets model.RequirementAssetsModel
	storageObjects    model.StorageObjectsModel
	storageClient     storage.Client
	knowledgeMappings KnowledgeMappingRepository
	writeObjects      bool
	bucket            string
	contextSync       contextsync.FileChangeDispatcher
}

type taskResultStorageObject struct {
	ID          string
	Bucket      string
	Key         string
	ContentType string
	SizeBytes   int64
	Checksum    string
}

type workItemCompletionSnapshot struct {
	ID          string
	Status      string
	CompletedAt sql.NullTime
}

func NewModelTaskRepository(
	conn storex.SqlConn,
	requirementTasks model.RequirementTasksModel,
	requirements model.RequirementsModel,
	requirementPhases model.RequirementPhasesModel,
	requirementNodes model.RequirementNodesModel,
	skills model.SkillsModel,
	documents model.DocumentsModel,
	documentHistories model.DocumentHistoriesModel,
	requirementAssets model.RequirementAssetsModel,
) TaskRepository {
	return &ModelTaskRepository{
		conn:              conn,
		requirementTasks:  requirementTasks,
		requirements:      requirements,
		requirementPhases: requirementPhases,
		requirementNodes:  requirementNodes,
		skills:            skills,
		documents:         documents,
		documentHistories: documentHistories,
		requirementAssets: requirementAssets,
	}
}

func NewModelTaskRepositoryWithStorage(
	conn storex.SqlConn,
	requirementTasks model.RequirementTasksModel,
	requirements model.RequirementsModel,
	requirementPhases model.RequirementPhasesModel,
	requirementNodes model.RequirementNodesModel,
	skills model.SkillsModel,
	documents model.DocumentsModel,
	documentHistories model.DocumentHistoriesModel,
	requirementAssets model.RequirementAssetsModel,
	storageObjects model.StorageObjectsModel,
	storageClient storage.Client,
	writeObjects bool,
	bucket string,
) TaskRepository {
	repo := NewModelTaskRepository(conn, requirementTasks, requirements, requirementPhases, requirementNodes, skills, documents, documentHistories, requirementAssets).(*ModelTaskRepository)
	repo.storageObjects = storageObjects
	repo.storageClient = storageClient
	repo.writeObjects = writeObjects
	repo.bucket = strings.TrimSpace(bucket)
	return repo
}

func WithTaskKnowledgeMappingRepository(taskRepo TaskRepository, mappings KnowledgeMappingRepository) TaskRepository {
	if typed, ok := taskRepo.(*ModelTaskRepository); ok {
		typed.knowledgeMappings = mappings
	}
	return taskRepo
}

func WithTaskContextSyncDispatcher(taskRepo TaskRepository, dispatcher contextsync.FileChangeDispatcher) TaskRepository {
	if typed, ok := taskRepo.(*ModelTaskRepository); ok {
		typed.contextSync = dispatcher
	}
	return taskRepo
}

type contextSyncFileRef struct {
	ObjectType string
	ObjectID   string
}

func (r *ModelTaskRepository) dispatchContextFileChanges(ctx context.Context, refs []contextSyncFileRef) {
	if r == nil || r.contextSync == nil {
		return
	}
	seen := make(map[string]struct{}, len(refs))
	for _, ref := range refs {
		ref.ObjectType = strings.TrimSpace(ref.ObjectType)
		ref.ObjectID = strings.TrimSpace(ref.ObjectID)
		key := ref.ObjectType + ":" + ref.ObjectID
		if ref.ObjectType == "" || ref.ObjectID == "" {
			continue
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		queued, err := r.contextSync.Dispatch(ctx, ref.ObjectType, ref.ObjectID)
		if err != nil {
			logx.WithContext(ctx).Errorf("[context-sync] task result publish and retry persistence failed object_type=%s object_id=%s error_type=%T", ref.ObjectType, ref.ObjectID, err)
			continue
		}
		if !queued {
			logx.WithContext(ctx).Errorf("[context-sync] task result Kafka publish deferred object_type=%s object_id=%s", ref.ObjectType, ref.ObjectID)
		}
	}
}

func (r *ModelTaskRepository) Get(ctx context.Context, taskID string) (types.Task, error) {
	if err := r.ensureReady(); err != nil {
		return types.Task{}, err
	}

	taskRow, err := r.requirementTasks.FindOne(ctx, strings.TrimSpace(taskID))
	if err != nil {
		return types.Task{}, mapModelError(err)
	}

	var requirementRow *model.Requirements
	var nodeRow *model.RequirementNodes
	if taskRow.RequirementId.Valid {
		requirementRow, err = r.requirements.FindOne(ctx, taskRow.RequirementId.String)
		if err != nil {
			return types.Task{}, mapModelError(err)
		}
		nodeRow, err = r.findNode(ctx, taskRow.RequirementNodeId.String)
		if err != nil {
			return types.Task{}, err
		}
	}

	taskSkills, err := r.loadTaskSkills(ctx, taskRow, nodeRow)
	if err != nil {
		return types.Task{}, err
	}

	skillRow, err := r.findSkill(ctx, taskRow, nodeRow)
	if err != nil {
		return types.Task{}, err
	}

	assetRows, err := r.requirementAssets.FindByRequirementTaskId(ctx, taskRow.Id)
	if err != nil {
		return types.Task{}, err
	}

	task, err := mapRequirementTaskToTask(taskRow, requirementRow, nodeRow, skillRow, taskSkills, assetRows)
	if err != nil {
		return types.Task{}, err
	}

	if task.NexusKnowledge == nil && requirementRow != nil {
		task.NexusKnowledge = r.nexusKnowledgeForRequirement(ctx, requirementRow, task.SkillIDs)
	}
	task.BusinessContext = r.taskBusinessContext(ctx, taskRow, requirementRow, nodeRow)

	return task, nil
}

type taskBusinessContextRow struct {
	TaskID            string `db:"task_id"`
	WorkItemID        string `db:"work_item_id"`
	RequirementID     string `db:"requirement_id"`
	RequirementNodeID string `db:"requirement_node_id"`
	OwnerType         string `db:"owner_type"`
	OwnerID           string `db:"owner_id"`
	ProjectID         string `db:"project_id"`
	SpaceID           string `db:"space_id"`
	SpaceName         string `db:"space_name"`
}

func (r *ModelTaskRepository) taskBusinessContext(ctx context.Context, taskRow *model.RequirementTasks, requirementRow *model.Requirements, nodeRow *model.RequirementNodes) *types.TaskBusinessContext {
	if taskRow == nil {
		return nil
	}
	if r != nil && r.conn != nil {
		if resolved, err := r.queryTaskBusinessContext(ctx, taskRow.Id); err == nil && resolved != nil {
			return resolved
		}
	}
	return buildTaskBusinessContext(taskBusinessContextRow{
		TaskID:            strings.TrimSpace(taskRow.Id),
		WorkItemID:        nullableString(taskRow.WorkItemId),
		RequirementID:     firstNonEmpty(nullableString(taskRow.RequirementId), requirementID(requirementRow)),
		RequirementNodeID: firstNonEmpty(nullableString(taskRow.RequirementNodeId), requirementNodeID(nodeRow)),
		OwnerType:         taskOwnerTypeForContext(taskRow, requirementRow),
		OwnerID:           requirementID(requirementRow),
		ProjectID:         requirementProjectID(requirementRow),
	})
}

func (r *ModelTaskRepository) queryTaskBusinessContext(ctx context.Context, taskID string) (*types.TaskBusinessContext, error) {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" || r == nil || r.conn == nil {
		return nil, nil
	}
	const query = `select
  t.id::text as task_id,
  coalesce(t.work_item_id::text, '') as work_item_id,
  coalesce(
      case when lower(btrim(coalesce(tob.owner_type, ''))) = 'requirement' then tob.owner_id::text end,
      t.requirement_id::text,
      wi.requirement_id::text,
      ''
  ) as requirement_id,
  coalesce(t.requirement_node_id::text, wi.requirement_node_id::text, '') as requirement_node_id,
  lower(btrim(coalesce(tob.owner_type, ''))) as owner_type,
  coalesce(tob.owner_id::text, '') as owner_id,
  coalesce(req_project.id::text, '') as project_id,
  coalesce(
      mission_space.id::text,
      req_space.id::text,
      ''
  ) as space_id,
  coalesce(mission_space.name, req_space.name, '') as space_name
from requirement_tasks t
left join task_owner_bindings tob on tob.task_id = t.id and tob.deleted_at is null
left join work_items wi on wi.id = t.work_item_id and wi.deleted_at is null
left join requirements req on req.id = coalesce(
    case when lower(btrim(coalesce(tob.owner_type, ''))) = 'requirement' then tob.owner_id end,
    t.requirement_id,
    wi.requirement_id
) and req.deleted_at is null
left join projects req_project on req_project.id = req.project_id and req_project.deleted_at is null
left join spaces req_space on req_space.id = req_project.space_id and req_space.deleted_at is null
left join mission_business mb on mb.mission_id = tob.owner_id and mb.deleted_at is null and upper(btrim(coalesce(mb.business_type, ''))) = 'LEAD'
left join space_business sb on sb.business_id = mb.business_id and sb.deleted_at is null
left join spaces mission_space on mission_space.id = sb.space_id and mission_space.deleted_at is null
where t.id = $1 and t.deleted_at is null
limit 1`
	var row taskBusinessContextRow
	if err := r.conn.QueryRowCtx(ctx, &row, query, taskID); err != nil {
		if errors.Is(err, storex.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return buildTaskBusinessContext(row), nil
}

func buildTaskBusinessContext(row taskBusinessContextRow) *types.TaskBusinessContext {
	taskID := strings.TrimSpace(row.TaskID)
	if taskID == "" {
		return nil
	}
	ctx := &types.TaskBusinessContext{
		ObjectType:        "task",
		ObjectID:          taskID,
		WorkItemID:        strings.TrimSpace(row.WorkItemID),
		RequirementID:     strings.TrimSpace(row.RequirementID),
		RequirementNodeID: strings.TrimSpace(row.RequirementNodeID),
		ProjectID:         strings.TrimSpace(row.ProjectID),
		SpaceID:           strings.TrimSpace(row.SpaceID),
		SpaceName:         strings.TrimSpace(row.SpaceName),
	}
	ownerType := strings.TrimSpace(strings.ToLower(row.OwnerType))
	ownerID := strings.TrimSpace(row.OwnerID)

	addObject := func(objectType, objectID string) {
		objectType = strings.TrimSpace(objectType)
		objectID = strings.TrimSpace(objectID)
		if objectType == "" || objectID == "" {
			return
		}
		for _, existing := range ctx.RelatedObjects {
			if existing.ObjectType == objectType && existing.ObjectID == objectID {
				return
			}
		}
		ctx.RelatedObjects = append(ctx.RelatedObjects, types.TaskBusinessObjectRef{ObjectType: objectType, ObjectID: objectID})
	}
	addRelation := func(sourceType, sourceID, relationType, targetType, targetID string) {
		sourceType = strings.TrimSpace(sourceType)
		sourceID = strings.TrimSpace(sourceID)
		relationType = strings.TrimSpace(relationType)
		targetType = strings.TrimSpace(targetType)
		targetID = strings.TrimSpace(targetID)
		if sourceType == "" || sourceID == "" || relationType == "" || targetType == "" || targetID == "" {
			return
		}
		for _, existing := range ctx.Relations {
			if existing.SourceType == sourceType && existing.SourceID == sourceID && existing.Type == relationType && existing.TargetType == targetType && existing.TargetID == targetID {
				return
			}
		}
		ctx.Relations = append(ctx.Relations, types.TaskBusinessRelation{
			SourceType: sourceType,
			SourceID:   sourceID,
			Type:       relationType,
			TargetType: targetType,
			TargetID:   targetID,
		})
	}

	addObject("task", taskID)
	addObject("work_item", ctx.WorkItemID)
	addObject("requirement_node", ctx.RequirementNodeID)
	addObject("requirement", ctx.RequirementID)
	addObject("project", ctx.ProjectID)
	addObject("space", ctx.SpaceID)
	if ownerType == "mission" {
		addObject("mission", ownerID)
		ctx.Metadata = map[string]any{
			"owner_type": ownerType,
			"owner_id":   ownerID,
		}
	}

	switch {
	case ownerType == "mission" && ownerID != "":
		ctx.PrimaryObjectType = "mission"
		ctx.PrimaryObjectID = ownerID
	case ctx.WorkItemID != "":
		ctx.PrimaryObjectType = "work_item"
		ctx.PrimaryObjectID = ctx.WorkItemID
	case ctx.RequirementNodeID != "":
		ctx.PrimaryObjectType = "requirement_node"
		ctx.PrimaryObjectID = ctx.RequirementNodeID
	case ctx.RequirementID != "":
		ctx.PrimaryObjectType = "requirement"
		ctx.PrimaryObjectID = ctx.RequirementID
	}
	ctx.ParentObjectType = ctx.PrimaryObjectType
	ctx.ParentObjectID = ctx.PrimaryObjectID

	if ctx.WorkItemID != "" {
		addRelation("task", taskID, "runs_on", "work_item", ctx.WorkItemID)
	} else if ownerType == "mission" && ownerID != "" {
		addRelation("task", taskID, "runs_on", "mission", ownerID)
	} else if ctx.RequirementNodeID != "" {
		addRelation("task", taskID, "runs_on", "requirement_node", ctx.RequirementNodeID)
	} else {
		addRelation("task", taskID, "runs_on", "requirement", ctx.RequirementID)
	}
	addRelation("work_item", ctx.WorkItemID, "belongs_to", "requirement_node", ctx.RequirementNodeID)
	addRelation("work_item", ctx.WorkItemID, "belongs_to", "requirement", ctx.RequirementID)
	addRelation("requirement_node", ctx.RequirementNodeID, "contained_by", "requirement", ctx.RequirementID)
	addRelation("requirement", ctx.RequirementID, "belongs_to", "project", ctx.ProjectID)
	addRelation("project", ctx.ProjectID, "belongs_to", "space", ctx.SpaceID)
	if ownerType == "mission" && ownerID != "" {
		addRelation("mission", ownerID, "belongs_to", "space", ctx.SpaceID)
	}
	return ctx
}

func taskOwnerTypeForContext(taskRow *model.RequirementTasks, requirementRow *model.Requirements) string {
	if taskRow != nil && taskRow.RequirementId.Valid && strings.TrimSpace(taskRow.RequirementId.String) != "" {
		return "requirement"
	}
	if requirementRow != nil && strings.TrimSpace(requirementRow.Id) != "" {
		return "requirement"
	}
	return ""
}

func (r *ModelTaskRepository) UpdateStatus(ctx context.Context, taskID, status, note string) (types.Task, error) {
	if err := r.ensureReady(); err != nil {
		return types.Task{}, err
	}

	var updated types.Task
	err := r.conn.TransactCtx(ctx, func(ctx context.Context, session storex.Session) error {
		txConn := storex.NewSqlConnFromSession(session)
		taskModel := model.NewRequirementTasksModel(txConn)
		requirementModel := model.NewRequirementsModel(txConn)
		nodeModel := model.NewRequirementNodesModel(txConn)
		assetModel := model.NewRequirementAssetsModel(txConn)

		taskRow, err := taskModel.FindOne(ctx, strings.TrimSpace(taskID))
		if err != nil {
			return mapModelError(err)
		}
		if err := applyExternalStatusUpdate(taskRow, status, note, time.Now().UTC()); err != nil {
			return err
		}
		if err := taskModel.UpdateTaskRuntime(ctx, taskRow); err != nil {
			return err
		}

		var requirementRow *model.Requirements
		var nodeRow *model.RequirementNodes
		if taskRow.RequirementId.Valid {
			requirementRow, err = requirementModel.FindOne(ctx, taskRow.RequirementId.String)
			if err != nil {
				return mapModelError(err)
			}
			nodeRow, err = r.findNodeWithModel(ctx, nodeModel, taskRow.RequirementNodeId.String)
			if err != nil {
				return err
			}
		}
		skillRow, err := r.findSkill(ctx, taskRow, nodeRow)
		if err != nil {
			return err
		}
		taskSkills, err := r.loadTaskSkills(ctx, taskRow, nodeRow)
		if err != nil {
			return err
		}
		assetRows, err := assetModel.FindByRequirementTaskId(ctx, taskRow.Id)
		if err != nil {
			return err
		}
		updated, err = mapRequirementTaskToTask(taskRow, requirementRow, nodeRow, skillRow, taskSkills, assetRows)
		if err != nil {
			return err
		}

		eventType := "task.status_changed"
		if isCompletedTaskStatusForWebhook(updated.Status) {
			eventType = "task.completed"
		}

		// WorkItem execution tasks intentionally keep requirement_id empty on
		// requirement_tasks. Their webhook owner is resolved from the typed
		// WorkItem instead of assuming every WorkItem is a Bug.
		if !taskRow.RequirementId.Valid {
			if strings.TrimSpace(updated.WorkItemID) == "" {
				return nil
			}
			return insertTaskWebhookEvent(ctx, txConn, updated, "", eventType)
		}

		projectID := ""
		if requirementRow.ProjectId.Valid {
			projectID = strings.TrimSpace(requirementRow.ProjectId.String)
		}
		return insertTaskWebhookEvent(ctx, txConn, updated, projectID, eventType)
	})
	if err != nil {
		return types.Task{}, err
	}
	return updated, nil
}

func (r *ModelTaskRepository) Complete(ctx context.Context, taskID, resultText, summary string, artifactIDs []string, metadata map[string]any) (types.Task, error) {
	if err := r.ensureReady(); err != nil {
		return types.Task{}, err
	}

	artifactIDs = compactStrings(artifactIDs)
	var completed types.Task
	changedFiles := make([]contextSyncFileRef, 0, len(artifactIDs)+1)
	err := r.conn.TransactCtx(ctx, func(ctx context.Context, session storex.Session) error {
		txConn := storex.NewSqlConnFromSession(session)
		taskModel := model.NewRequirementTasksModel(txConn)
		requirementModel := model.NewRequirementsModel(txConn)
		nodeModel := model.NewRequirementNodesModel(txConn)
		documentModel := model.NewDocumentsModel(txConn)
		documentHistoryModel := model.NewDocumentHistoriesModel(txConn)
		assetModel := model.NewRequirementAssetsModel(txConn)
		artifactModel := model.NewTaskArtifactsModel(txConn)

		taskRow, err := taskModel.FindOne(ctx, strings.TrimSpace(taskID))
		if err != nil {
			return mapModelError(err)
		}
		workItemSnapshot, err := lockWorkItemCompletionSnapshot(ctx, txConn, nullableString(taskRow.WorkItemId))
		if err != nil {
			return err
		}

		now := time.Now().UTC()
		if err := applyTaskResult(taskRow, resultText, summary, metadata, now); err != nil {
			return err
		}

		if err := taskModel.UpdateTaskRuntime(ctx, taskRow); err != nil {
			return err
		}
		if err := restoreWorkItemCompletionSnapshot(ctx, txConn, workItemSnapshot); err != nil {
			return err
		}

		// WorkItem execution tasks have no direct Requirement on the task row.
		// Emit only webhook records here; document/asset business behaviour and
		// the method's legacy return shape remain unchanged.
		if !taskRow.RequirementId.Valid {
			completed = types.Task{
				ID:         taskRow.Id,
				Status:     taskRow.Status,
				ResultText: resultText,
				Summary:    summary,
			}
			workItemID := nullableString(taskRow.WorkItemId)
			if workItemID == "" {
				return nil
			}
			webhookTask := taskWithArtifactIDs(completed, artifactIDs)
			webhookTask.WorkItemID = workItemID
			if len(artifactIDs) > 0 {
				updatedArtifactIDs, err := finalizeSubmittedTaskArtifacts(ctx, txConn, artifactModel, artifactIDs, taskRow, nil)
				if err != nil {
					return err
				}
				for _, artifactID := range updatedArtifactIDs {
					changedFiles = append(changedFiles, contextSyncFileRef{ObjectType: "task_artifact", ObjectID: artifactID})
				}
			}
			return insertTaskWebhookEvent(ctx, txConn, webhookTask, "", "task.completed")
		}

		nodeRow, err := r.findNodeWithModel(ctx, nodeModel, taskRow.RequirementNodeId.String)
		if err != nil {
			return err
		}

		requirementRow, err := requirementModel.FindOne(ctx, taskRow.RequirementId.String)
		if err != nil {
			return err
		}

		if len(artifactIDs) > 0 {
			skillRow, err := r.findSkill(ctx, taskRow, nodeRow)
			if err != nil {
				return err
			}
			assetRows, err := assetModel.FindByRequirementTaskId(ctx, taskRow.Id)
			if err != nil {
				return err
			}
			taskSkills, err := r.loadTaskSkills(ctx, taskRow, nodeRow)
			if err != nil {
				return err
			}
			completed, err = mapRequirementTaskToTask(taskRow, requirementRow, nodeRow, skillRow, taskSkills, assetRows)
			if err != nil {
				return err
			}
			completed = taskWithArtifactIDs(completed, artifactIDs)
			projectID := ""
			if requirementRow.ProjectId.Valid {
				projectID = strings.TrimSpace(requirementRow.ProjectId.String)
			}
			updatedArtifactIDs, err := finalizeSubmittedTaskArtifacts(ctx, txConn, artifactModel, artifactIDs, taskRow, requirementRow)
			if err != nil {
				return err
			}
			for _, artifactID := range updatedArtifactIDs {
				changedFiles = append(changedFiles, contextSyncFileRef{ObjectType: "task_artifact", ObjectID: artifactID})
			}
			return insertTaskWebhookEvent(ctx, txConn, completed, projectID, "task.completed")
		}

		docKey := buildTaskResultDocumentKey(taskRow)
		versionNo, err := nextTaskResultDocumentVersion(ctx, documentModel, docKey)
		if err != nil {
			return err
		}

		documentRow, historyRow, err := buildTaskResultOutputDocument(taskRow, requirementRow, nodeRow, docKey, versionNo, resultText, summary, now)
		if err != nil {
			return err
		}
		if objectInfo, err := r.writeTaskResultObject(ctx, requirementRow, documentRow, versionNo, resultText, now); err != nil {
			return err
		} else if objectInfo != nil {
			if err := attachDocumentStorageObject(documentRow, *objectInfo); err != nil {
				return err
			}
		}
		if _, err := documentModel.Insert(ctx, documentRow); err != nil {
			return err
		}
		if _, err := documentHistoryModel.Insert(ctx, historyRow); err != nil {
			return err
		}
		skillRow, err := r.findSkill(ctx, taskRow, nodeRow)
		if err != nil {
			return err
		}
		assetRows, err := assetModel.FindByRequirementTaskId(ctx, taskRow.Id)
		if err != nil {
			return err
		}
		assetRow, shouldInsert, err := buildTaskResultOutputAsset(findExistingTaskOutputAsset(assetRows), taskRow, requirementRow, nodeRow, documentRow, resultText, summary, now)
		if err != nil {
			return err
		}
		if shouldInsert {
			if _, err := assetModel.Insert(ctx, assetRow); err != nil {
				return err
			}
			assetRows = append(assetRows, assetRow)
		} else {
			if err := assetModel.Update(ctx, assetRow); err != nil {
				return err
			}
			assetRows = replaceTaskOutputAsset(assetRows, assetRow)
		}
		changedFiles = append(changedFiles, contextSyncFileRef{ObjectType: "requirement_asset", ObjectID: assetRow.Id})
		if err := r.updateTaskOutputAssetOwnership(ctx, assetRow.Id, nodeRow, taskRow); err != nil {
			return err
		}
		if err := insertMaterialLinkWebhookEventSQLX(ctx, txConn, requirementRow, nodeRow, assetRow, documentRow); err != nil {
			return err
		}
		artifactEventType := "artifact.created"
		if !shouldInsert {
			artifactEventType = "artifact.updated"
		}
		if err := insertArtifactWebhookEvent(ctx, txConn, taskOutputAssetArtifactRecord(assetRow, documentRow, taskRow), ArtifactWebhookContext{
			ProjectID:         assetRow.ProjectId,
			RequirementID:     assetRow.RequirementId,
			TaskID:            taskRow.Id,
			RequirementNodeID: nullableString(assetRow.RequirementNodeId),
		}, artifactEventType); err != nil {
			return err
		}

		taskSkills, err := r.loadTaskSkills(ctx, taskRow, nodeRow)
		if err != nil {
			return err
		}
		completed, err = mapRequirementTaskToTask(taskRow, requirementRow, nodeRow, skillRow, taskSkills, assetRows)
		if err != nil {
			return err
		}
		projectID := ""
		if requirementRow.ProjectId.Valid {
			projectID = strings.TrimSpace(requirementRow.ProjectId.String)
		}
		return insertTaskWebhookEvent(ctx, txConn, completed, projectID, "task.completed")
	})
	if err != nil {
		return types.Task{}, err
	}
	r.dispatchContextFileChanges(ctx, changedFiles)

	return completed, nil
}

// finalizeSubmittedTaskArtifacts promotes every artifact explicitly accepted in
// the task result to FINAL and emits artifact.updated in the same transaction as
// task completion. A successful task must not leave confirmed output as DRAFT.
func finalizeSubmittedTaskArtifacts(ctx context.Context, conn storex.SqlConn, artifactModel model.TaskArtifactsModel, artifactIDs []string, taskRow *model.RequirementTasks, requirementRow *model.Requirements) ([]string, error) {
	artifactIDs = compactStrings(artifactIDs)
	if conn == nil || artifactModel == nil || taskRow == nil || len(artifactIDs) == 0 {
		return []string{}, nil
	}
	rows, err := artifactModel.FindActiveByIDs(ctx, artifactIDs)
	if err != nil {
		return nil, err
	}
	updatedArtifactIDs := make([]string, 0, len(rows))
	projectID := ""
	if requirementRow != nil && requirementRow.ProjectId.Valid {
		projectID = strings.TrimSpace(requirementRow.ProjectId.String)
	}
	requirementID := nullableString(taskRow.RequirementId)
	taskID := strings.TrimSpace(taskRow.Id)
	nodeID := nullableString(taskRow.RequirementNodeId)
	taskWorkItemID := nullableString(taskRow.WorkItemId)
	updatedBy := firstNonEmpty(
		nullableString(taskRow.UpdatedBy),
		nullableString(taskRow.TriggeredByUserId),
		nullableString(taskRow.CreatedBy),
	)
	for _, row := range rows {
		if row == nil || strings.TrimSpace(row.Id) == "" || strings.TrimSpace(row.TaskId.String) != taskID {
			continue
		}
		if !strings.EqualFold(strings.TrimSpace(row.ArtifactType), "FINAL") {
			if err := artifactModel.UpdateArtifactType(ctx, row.Id, "FINAL", updatedBy); err != nil {
				return nil, err
			}
			row.ArtifactType = "FINAL"
			row.UpdatedAt = time.Now().UTC()
			updatedArtifactIDs = append(updatedArtifactIDs, row.Id)
		}
		record := mapArtifactRow(row)
		if err := insertArtifactWebhookEvent(ctx, conn, record, ArtifactWebhookContext{
			ProjectID:         projectID,
			RequirementID:     requirementID,
			TaskID:            taskID,
			RequirementNodeID: firstNonEmpty(strings.TrimSpace(record.RequirementNodeID), nodeID),
			WorkItemID:        firstNonEmpty(strings.TrimSpace(record.WorkItemID), taskWorkItemID),
		}, "artifact.updated"); err != nil {
			return nil, err
		}
	}
	return updatedArtifactIDs, nil
}

func lockWorkItemCompletionSnapshot(ctx context.Context, conn storex.SqlConn, workItemID string) (*workItemCompletionSnapshot, error) {
	workItemID = strings.TrimSpace(workItemID)
	if workItemID == "" {
		return nil, nil
	}
	var snapshot workItemCompletionSnapshot
	query := `select id, status, completed_at from work_items where id = $1 and deleted_at is null for update`
	if err := conn.QueryRowCtx(ctx, &snapshot, query, workItemID); err != nil {
		if errors.Is(err, storex.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &snapshot, nil
}

func restoreWorkItemCompletionSnapshot(ctx context.Context, conn storex.SqlConn, snapshot *workItemCompletionSnapshot) error {
	if snapshot == nil || strings.TrimSpace(snapshot.ID) == "" {
		return nil
	}
	query := `update work_items set status = $2, completed_at = $3 where id = $1 and deleted_at is null`
	_, err := conn.ExecCtx(ctx, query, snapshot.ID, snapshot.Status, snapshot.CompletedAt)
	return err
}

func (r *ModelTaskRepository) ensureReady() error {
	if r == nil || r.conn == nil || r.requirementTasks == nil || r.requirements == nil || r.requirementPhases == nil || r.requirementNodes == nil || r.skills == nil || r.documents == nil || r.documentHistories == nil || r.requirementAssets == nil {
		return ErrTaskRepositoryNotConfigured
	}

	return nil
}

func (r *ModelTaskRepository) findNode(ctx context.Context, nodeID string) (*model.RequirementNodes, error) {
	return r.findNodeWithModel(ctx, r.requirementNodes, nodeID)
}

func (r *ModelTaskRepository) findNodeWithModel(ctx context.Context, nodeModel model.RequirementNodesModel, nodeID string) (*model.RequirementNodes, error) {
	if strings.TrimSpace(nodeID) == "" {
		return nil, nil
	}

	nodeRow, err := nodeModel.FindOne(ctx, nodeID)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}

	return nodeRow, nil
}

func (r *ModelTaskRepository) findSkill(ctx context.Context, taskRow *model.RequirementTasks, nodeRow *model.RequirementNodes) (*model.Skills, error) {
	skillID := nullableString(taskRow.SkillId)
	if skillID == "" && nodeRow != nil {
		skillID = nullableString(nodeRow.SkillId)
	}
	if skillID == "" {
		return nil, nil
	}

	skillRow, err := r.skills.FindOne(ctx, skillID)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}

	return skillRow, nil
}

func (r *ModelTaskRepository) loadTaskSkills(ctx context.Context, taskRow *model.RequirementTasks, nodeRow *model.RequirementNodes) ([]types.TaskSkillSummary, error) {
	if r == nil || r.skills == nil {
		return []types.TaskSkillSummary{}, nil
	}

	skillIDs, skillKeys, err := taskSkillRefs(taskRow, nodeRow)
	if err != nil {
		return nil, err
	}

	seen := make(map[string]struct{}, len(skillIDs)+len(skillKeys)+1)
	result := make([]types.TaskSkillSummary, 0, len(skillIDs)+len(skillKeys)+1)
	appendSkill := func(skillRow *model.Skills) {
		if skillRow == nil {
			return
		}
		skillID := strings.TrimSpace(skillRow.Id)
		if skillID == "" {
			return
		}
		if _, ok := seen[skillID]; ok {
			return
		}
		seen[skillID] = struct{}{}
		result = append(result, taskSkillSummary(skillRow))
	}

	for _, skillID := range skillIDs {
		skillRow, err := r.skills.FindOne(ctx, skillID)
		if err != nil {
			if errors.Is(err, model.ErrNotFound) {
				continue
			}
			return nil, err
		}
		appendSkill(skillRow)
	}

	for _, skillKey := range skillKeys {
		skillRow, err := r.skills.FindOneBySkillKey(ctx, skillKey)
		if err != nil {
			if errors.Is(err, model.ErrNotFound) {
				continue
			}
			return nil, err
		}
		appendSkill(skillRow)
	}

	return result, nil
}

func mapRequirementTaskToTask(
	taskRow *model.RequirementTasks,
	requirementRow *model.Requirements,
	nodeRow *model.RequirementNodes,
	skillRow *model.Skills,
	taskSkills []types.TaskSkillSummary,
	assetRows []*model.RequirementAssets,
) (types.Task, error) {
	extra, err := parseJSONMap(taskRow.Extra)
	if err != nil {
		return types.Task{}, fmt.Errorf("parse task extra: %w", err)
	}

	inputPayload, err := parseJSONMap(taskRow.InputPayload)
	if err != nil {
		return types.Task{}, fmt.Errorf("parse task input_payload: %w", err)
	}

	resultSummary, err := parseJSONMap(taskRow.ResultSummary)
	if err != nil {
		return types.Task{}, fmt.Errorf("parse task result_summary: %w", err)
	}

	generatedMaterial, err := parseJSONArray(taskRow.GeneratedMaterial)
	if err != nil {
		return types.Task{}, fmt.Errorf("parse task generated_material: %w", err)
	}

	openedAtSec, openedAtSet := openedAtFromExtra(extra)
	status := mapDBStatusToExternal(taskRow.Status, openedAtSet)
	resultText := firstNonEmpty(
		stringValue(resultSummary["result_text"]),
		extractResultText(generatedMaterial),
	)
	metadata := extractMetadata(extra)
	if nullableString(taskRow.ExternalRunId) != "" {
		metadata["external_run_id"] = taskRow.ExternalRunId.String
	}
	if taskRow.TriggerSource != "" {
		metadata["trigger_source"] = taskRow.TriggerSource
	}
	if taskRow.TaskType != "" {
		metadata["task_type"] = taskRow.TaskType
	}
	agentID := taskAgentID(extra)
	skillID := firstNonEmpty(nullableString(taskRow.SkillId), skillIDFromSkill(skillRow))
	skillKeyValue := skillKey(skillRow)
	skillNameValue := skillName(skillRow)
	skillDisplayNameValue := skillDisplayName(skillRow)
	// agent 任务不应回填节点默认 skill，skills 为空时清空 skill 相关字段。
	if len(taskSkills) == 0 {
		skillID = ""
		skillKeyValue = ""
		skillNameValue = ""
		skillDisplayNameValue = ""
	}

	task := normalizeTask(types.Task{
		ID:                     taskRow.Id,
		RequirementID:          firstNonEmpty(taskRow.RequirementId.String, requirementID(requirementRow)),
		RequirementNodeID:      taskRow.RequirementNodeId.String,
		WorkItemID:             nullableString(taskRow.WorkItemId),
		CardID:                 traceCardID(extra),
		RequirementTitle:       requirementTitle(requirementRow),
		RequirementDescription: requirementDescription(requirementRow),
		SkillID:                skillID,
		SkillIDs:               taskSkillIDs(taskSkills),
		AgentID:                agentID,
		Skills:                 taskSkills,
		SkillKey:               skillKeyValue,
		SkillName:              skillNameValue,
		SkillDisplayName:       skillDisplayNameValue,
		PromptTemplate:         promptTemplate(nodeRow, skillRow),
		ExpectedOutput:         firstNonEmpty(stringValue(inputPayload["expected_output"]), stringValue(extra["expected_output"])),
		Status:                 status,
		StatusNote:             statusNote(extra, taskRow),
		ResultText:             resultText,
		Summary:                stringValue(resultSummary["summary"]),
		CreatedAt:              unixSecs(taskRow.CreatedAt),
		UpdatedAt:              unixSecs(taskRow.UpdatedAt),
		OpenedAt:               openedAtSec,
		StartedAt:              unixSecsNull(taskRow.StartedAt),
		CompletedAt:            completedAt(taskRow),
		FailedAt:               failedAt(taskRow),
		Metadata:               metadata,
		Attachments:            mapAttachments(assetRows),
		WorkspaceHint:          stringValue(extra["workspace_hint"]),
		NexusContext:           taskNexusContextFromPayloads(extra, inputPayload, taskRow, requirementRow, nodeRow, skillRow),
		NexusKnowledge:         taskNexusKnowledgeFromPayloads(extra, inputPayload),
	})

	return task, nil
}

func taskNexusKnowledgeFromPayloads(extra map[string]any, inputPayload map[string]any) *types.TaskNexusKnowledge {
	candidates := []map[string]any{
		anyMap(anyMap(extra["lifecycle"])["nexusKnowledge"]),
		anyMap(anyMap(extra["lifecycle"])["nexus_knowledge"]),
		anyMap(extra["nexusKnowledge"]),
		anyMap(extra["nexus_knowledge"]),
		anyMap(inputPayload["nexusKnowledge"]),
		anyMap(inputPayload["nexus_knowledge"]),
	}
	for _, candidate := range candidates {
		if candidate == nil {
			continue
		}
		wikiID := firstNonEmpty(stringValue(candidate["wikiId"]), stringValue(candidate["wiki_id"]))
		if wikiID == "" {
			continue
		}
		enabled, ok := boolValue(candidate["enabled"])
		if ok && !enabled {
			continue
		}
		return &types.TaskNexusKnowledge{
			WikiID:           wikiID,
			WikiName:         firstNonEmpty(stringValue(candidate["wikiName"]), stringValue(candidate["wiki_name"])),
			Enabled:          true,
			DocumentEndpoint: firstNonEmpty(stringValue(candidate["documentEndpoint"]), stringValue(candidate["document_endpoint"])),
		}
	}
	return nil
}

func (r *ModelTaskRepository) nexusKnowledgeForRequirement(ctx context.Context, requirementRow *model.Requirements, skillIDs []string) *types.TaskNexusKnowledge {
	if r == nil || r.knowledgeMappings == nil || requirementRow == nil || !requirementRow.ProjectId.Valid {
		return nil
	}
	projectID := strings.TrimSpace(requirementRow.ProjectId.String)
	if projectID == "" {
		return nil
	}
	mapping, err := r.knowledgeMappings.GetForTask(ctx, projectID, skillIDs)
	if err != nil || !mapping.Enabled {
		return nil
	}
	wikiID := strings.TrimSpace(mapping.WikiID)
	if wikiID == "" {
		return nil
	}
	return &types.TaskNexusKnowledge{
		WikiID:           wikiID,
		WikiName:         strings.TrimSpace(mapping.WikiName),
		Enabled:          true,
		DocumentEndpoint: fmt.Sprintf("/api/nexus/wikis/%s/document", wikiID),
	}
}

func taskNexusContextFromPayloads(extra map[string]any, inputPayload map[string]any, taskRow *model.RequirementTasks, requirementRow *model.Requirements, nodeRow *model.RequirementNodes, skillRow *model.Skills) *types.TaskNexusContext {
	candidates := []map[string]any{
		anyMap(anyMap(extra["lifecycle"])["nexusContext"]),
		anyMap(anyMap(extra["lifecycle"])["nexus_context"]),
		anyMap(extra["nexusContext"]),
		anyMap(extra["nexus_context"]),
		anyMap(inputPayload["nexusContext"]),
		anyMap(inputPayload["nexus_context"]),
	}
	for _, candidate := range candidates {
		if ctx := parseTaskNexusContext(candidate); ctx != nil {
			return ctx
		}
	}
	return nil
}

func parseTaskNexusContext(candidate map[string]any) *types.TaskNexusContext {
	if candidate == nil {
		return nil
	}
	externalID := firstNonEmpty(stringValue(candidate["externalId"]), stringValue(candidate["external_id"]))
	if externalID == "" {
		return nil
	}
	queryHints := map[string]string{}
	if rawHints := anyMap(firstNonNil(candidate["queryHints"], candidate["query_hints"])); rawHints != nil {
		for key, value := range rawHints {
			if text := stringValue(value); text != "" {
				queryHints[key] = text
			}
		}
	}
	return &types.TaskNexusContext{
		Provider:            normalizeNexusProvider(firstNonEmpty(stringValue(candidate["provider"]), "Codrive")),
		ExternalID:          externalID,
		FallbackExternalIDs: stringListValue(firstNonNil(candidate["fallbackExternalIds"], candidate["fallback_external_ids"])),
		Mode:                firstNonEmpty(stringValue(candidate["mode"]), "standard"),
		QueryHints:          queryHints,
	}
}

func normalizeNexusProvider(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "codrive":
		return "Codrive"
	default:
		return strings.TrimSpace(value)
	}
}

func firstNonNil(values ...any) any {
	for _, value := range values {
		if value != nil {
			return value
		}
	}
	return nil
}

func requirementID(requirementRow *model.Requirements) string {
	if requirementRow == nil {
		return ""
	}
	return strings.TrimSpace(requirementRow.Id)
}

func requirementProjectID(requirementRow *model.Requirements) string {
	if requirementRow == nil {
		return ""
	}
	return nullableString(requirementRow.ProjectId)
}

func requirementNodeID(nodeRow *model.RequirementNodes) string {
	if nodeRow == nil {
		return ""
	}
	return strings.TrimSpace(nodeRow.Id)
}

func requirementTitle(requirementRow *model.Requirements) string {
	if requirementRow == nil {
		return ""
	}
	return strings.TrimSpace(requirementRow.Title)
}

func requirementDescription(requirementRow *model.Requirements) string {
	if requirementRow == nil {
		return ""
	}
	return strings.TrimSpace(requirementRow.Description)
}

func NormalizeExternalTaskStatus(status string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "created", "pending", "todo":
		return "created", true
	case "opened", "open", "ready":
		return "opened", true
	case "running", "doing", "in_progress", "in-progress", "active":
		return "running", true
	case "failed", "failure", "error":
		return "failed", true
	case "stopped", "stop", "cancelled", "canceled", "cancel", "aborted":
		return "stopped", true
	case "completed", "complete", "success", "succeeded", "done", "finished":
		return "completed", true
	default:
		return "", false
	}
}

func isCompletedTaskStatusForWebhook(status string) bool {
	canonical, ok := NormalizeExternalTaskStatus(status)
	return ok && canonical == "completed"
}

func applyExternalStatusUpdate(taskRow *model.RequirementTasks, status, note string, now time.Time) error {
	extra, err := parseJSONMap(taskRow.Extra)
	if err != nil {
		return fmt.Errorf("parse task extra: %w", err)
	}

	rawStatus := strings.TrimSpace(status)
	var ok bool
	status, ok = NormalizeExternalTaskStatus(rawStatus)
	if !ok {
		return fmt.Errorf("unsupported status: %s", rawStatus)
	}

	note = strings.TrimSpace(note)
	switch status {
	case "created":
		taskRow.Status = "pending"
		taskRow.ErrorMessage = sql.NullString{}
		delete(extra, "opened_at")
	case "opened":
		taskRow.Status = "pending"
		extra["opened_at"] = now.Unix()
	case "running":
		taskRow.Status = "running"
		if !taskRow.StartedAt.Valid {
			taskRow.StartedAt = sql.NullTime{Time: now, Valid: true}
		}
		taskRow.ErrorMessage = sql.NullString{}
	case "failed":
		taskRow.Status = "failed"
		taskRow.FinishedAt = sql.NullTime{Time: now, Valid: true}
		taskRow.DurationMs = durationMillis(taskRow.StartedAt, now)
		if note != "" {
			taskRow.ErrorMessage = sql.NullString{String: note, Valid: true}
		} else {
			taskRow.ErrorMessage = sql.NullString{}
		}
	case "stopped":
		taskRow.Status = "cancelled"
		taskRow.FinishedAt = sql.NullTime{Time: now, Valid: true}
		taskRow.DurationMs = durationMillis(taskRow.StartedAt, now)
		taskRow.ErrorMessage = sql.NullString{}
	case "completed":
		taskRow.Status = "success"
		taskRow.FinishedAt = sql.NullTime{Time: now, Valid: true}
		taskRow.DurationMs = durationMillis(taskRow.StartedAt, now)
		taskRow.ErrorMessage = sql.NullString{}
	}

	if note != "" {
		extra["status_note"] = note
	} else {
		delete(extra, "status_note")
	}

	taskRow.Extra = mustMarshalJSON(extra, "{}")
	return nil
}

func applyTaskResult(taskRow *model.RequirementTasks, resultText, summary string, metadata map[string]any, now time.Time) error {
	extra, err := parseJSONMap(taskRow.Extra)
	if err != nil {
		return fmt.Errorf("parse task extra: %w", err)
	}

	resultText = strings.TrimSpace(resultText)
	summary = strings.TrimSpace(summary)
	extra["metadata"] = cloneMetadata(metadata)

	resultSummaryMap := map[string]any{
		"result_text": resultText,
	}
	if summary != "" {
		resultSummaryMap["summary"] = summary
	}

	taskRow.ResultSummary = mustMarshalJSON(resultSummaryMap, "{}")
	taskRow.GeneratedMaterial = mustMarshalJSON([]map[string]any{
		{
			"type":    "text",
			"content": resultText,
		},
	}, "[]")
	taskRow.Status = "success"
	taskRow.FinishedAt = sql.NullTime{Time: now, Valid: true}
	taskRow.DurationMs = durationMillis(taskRow.StartedAt, now)
	taskRow.ErrorMessage = sql.NullString{}
	taskRow.Extra = mustMarshalJSON(extra, "{}")
	taskRow.UpdatedAt = now

	return nil
}

func buildTaskResultOutputDocument(
	taskRow *model.RequirementTasks,
	requirementRow *model.Requirements,
	nodeRow *model.RequirementNodes,
	docKey string,
	versionNo int64,
	resultText, summary string,
	now time.Time,
) (*model.Documents, *model.DocumentHistories, error) {
	if taskRow == nil {
		return nil, nil, fmt.Errorf("task row is required")
	}
	if requirementRow == nil {
		return nil, nil, fmt.Errorf("requirement row is required")
	}

	documentID := uuid.New().String()
	producerUserID := taskResultProducerUserID(taskRow)
	documentRow := &model.Documents{
		Id:           documentID,
		DocKey:       docKey,
		VersionNo:    versionNo,
		BizType:      "REQUIREMENT_TASK",
		BizId:        taskRow.Id,
		AuthorUserId: nullString(producerUserID),
		DocType:      "TASK_OUTPUT",
		Title:        buildTaskResultDocumentTitle(taskRow, summary),
		Format:       "markdown",
		Content:      mustMarshalJSON(strings.TrimSpace(resultText), `""`),
		Summary:      nullString(summary),
		PlainText:    nullString(resultText),
		PublishedAt:  sql.NullTime{Time: now, Valid: true},
		CreatedAt:    now,
		UpdatedAt:    now,
		CreatedBy:    nullString(producerUserID),
		UpdatedBy:    nullString(producerUserID),
		Extra: mustMarshalJSON(map[string]any{
			"taskId":        taskRow.Id,
			"requirementId": taskRow.RequirementId,
			"nodeId":        taskRow.RequirementNodeId,
			"cardId":        nodeCode(nodeRow),
		}, "{}"),
	}

	snapshot, err := marshalDocumentSnapshot(documentRow)
	if err != nil {
		return nil, nil, err
	}

	historyRow := &model.DocumentHistories{
		Id:         uuid.New().String(),
		DocumentId: documentID,
		Action:     taskResultHistoryAction(versionNo),
		Snapshot:   snapshot,
		Remark:     nullString(summary),
		CreatedAt:  now,
		UpdatedAt:  now,
		CreatedBy:  nullString(producerUserID),
		UpdatedBy:  nullString(producerUserID),
		Extra: mustMarshalJSON(map[string]any{
			"taskId": taskRow.Id,
		}, "{}"),
	}

	return documentRow, historyRow, nil
}

func (r *ModelTaskRepository) writeTaskResultObject(
	ctx context.Context,
	requirementRow *model.Requirements,
	documentRow *model.Documents,
	versionNo int64,
	resultText string,
	now time.Time,
) (*taskResultStorageObject, error) {
	if r == nil || !r.writeObjects || r.storageClient == nil || r.storageObjects == nil {
		return nil, nil
	}
	if requirementRow == nil || documentRow == nil {
		return nil, nil
	}
	spaceID := strings.TrimSpace(nullableString(requirementRow.BusinessId))
	if spaceID == "" {
		spaceID = "default"
	}
	objectID := uuid.New().String()
	key := storage.DocumentVersionObjectKey(spaceID, requirementRow.Id, documentRow.Id, versionNo, objectID, "content.md")
	putInfo, err := r.storageClient.Put(ctx, storage.PutObjectInput{
		Key:         key,
		ContentType: "text/markdown",
		Body:        []byte(strings.TrimSpace(resultText)),
	})
	if err != nil {
		return nil, err
	}
	storageRow := &model.StorageObject{
		Id:          objectID,
		Provider:    putInfo.Provider,
		Bucket:      firstNonEmpty(putInfo.Bucket, r.bucket),
		ObjectKey:   putInfo.Key,
		ContentType: nullString(putInfo.ContentType),
		SizeBytes:   sql.NullInt64{Int64: putInfo.SizeBytes, Valid: putInfo.SizeBytes >= 0},
		Checksum:    nullString(putInfo.Checksum),
		Status:      "ACTIVE",
		CreatedAt:   now,
		UpdatedAt:   now,
		CreatedBy:   documentRow.CreatedBy,
		UpdatedBy:   documentRow.UpdatedBy,
		Extra: mustMarshalJSON(map[string]any{
			"documentId":    documentRow.Id,
			"requirementId": requirementRow.Id,
			"filename":      "content.md",
		}, "{}"),
	}
	if err := r.storageObjects.Insert(ctx, storageRow); err != nil {
		return nil, err
	}
	return &taskResultStorageObject{
		ID:          storageRow.Id,
		Bucket:      storageRow.Bucket,
		Key:         storageRow.ObjectKey,
		ContentType: putInfo.ContentType,
		SizeBytes:   putInfo.SizeBytes,
		Checksum:    putInfo.Checksum,
	}, nil
}

func attachDocumentStorageObject(documentRow *model.Documents, object taskResultStorageObject) error {
	if documentRow == nil {
		return fmt.Errorf("document row is required")
	}
	extra, err := parseJSONMap(documentRow.Extra)
	if err != nil {
		return err
	}
	extra["storageObject"] = map[string]any{
		"id":          object.ID,
		"bucket":      object.Bucket,
		"objectKey":   object.Key,
		"contentType": object.ContentType,
		"sizeBytes":   object.SizeBytes,
		"checksum":    object.Checksum,
	}
	documentRow.FileUrl = sql.NullString{String: "storage://" + object.ID, Valid: strings.TrimSpace(object.ID) != ""}
	documentRow.Extra = mustMarshalJSON(extra, "{}")
	return nil
}

func buildTaskResultOutputAsset(
	existingAsset *model.RequirementAssets,
	taskRow *model.RequirementTasks,
	requirementRow *model.Requirements,
	nodeRow *model.RequirementNodes,
	documentRow *model.Documents,
	resultText, summary string,
	now time.Time,
) (*model.RequirementAssets, bool, error) {
	if taskRow == nil {
		return nil, false, fmt.Errorf("task row is required")
	}
	if requirementRow == nil {
		return nil, false, fmt.Errorf("requirement row is required")
	}
	if documentRow == nil {
		return nil, false, fmt.Errorf("document row is required")
	}

	projectID := nullableString(requirementRow.ProjectId)
	if strings.TrimSpace(projectID) == "" {
		return nil, false, fmt.Errorf("requirement project_id is required")
	}

	extraMap := map[string]any{}
	shouldInsert := existingAsset == nil
	assetRow := &model.RequirementAssets{}
	if shouldInsert {
		assetRow.Id = uuid.New().String()
		assetRow.CreatedAt = now
		assetRow.CreatedBy = taskRow.CreatedBy
		assetRow.SourceType = "TASK"
		assetRow.AssetType = "TASK_OUTPUT"
		assetRow.SortOrder = 0
		assetRow.Tags = "[]"
		assetRow.IsLatest = true
	} else {
		*assetRow = *existingAsset
		if parsed, err := parseJSONMap(existingAsset.Extra); err == nil {
			extraMap = parsed
		}
	}

	extraMap["cardId"] = nodeCode(nodeRow)
	extraMap["body"] = strings.TrimSpace(resultText)
	extraMap["lifecycle"] = map[string]any{"cardId": nodeCode(nodeRow)}

	assetRow.RequirementId = taskRow.RequirementId.String
	assetRow.ProjectId = projectID
	assetRow.RequirementPhaseId = nullString(nodePhaseID(nodeRow))
	assetRow.RequirementNodeId = nullString(nodeID(nodeRow))
	assetRow.RequirementTaskId = sql.NullString{String: taskRow.Id, Valid: true}
	assetRow.DocumentId = sql.NullString{String: documentRow.Id, Valid: true}
	assetRow.AssetType = "TASK_OUTPUT"
	assetRow.Title = documentRow.Title
	assetRow.Description = nullString(summary)
	assetRow.MimeType = sql.NullString{String: "text/markdown", Valid: true}
	assetRow.SourceType = "TASK"
	assetRow.IsLatest = true
	assetRow.UpdatedAt = now
	assetRow.UpdatedBy = taskRow.UpdatedBy
	assetRow.Extra = mustMarshalJSON(extraMap, "{}")

	return assetRow, shouldInsert, nil
}

func taskOutputAssetArtifactRecord(assetRow *model.RequirementAssets, documentRow *model.Documents, taskRow *model.RequirementTasks) ArtifactRecord {
	if assetRow == nil {
		return ArtifactRecord{}
	}
	record := ArtifactRecord{
		ID:                assetRow.Id,
		RequirementNodeID: nullableString(assetRow.RequirementNodeId),
		Format:            "markdown",
		MimeType:          nullableString(assetRow.MimeType),
		FileName:          firstNonEmpty(strings.TrimSpace(documentFilename(documentRow)), "task-output.md"),
		Title:             assetRow.Title,
		SizeBytes:         assetRow.SizeBytes.Int64,
		CreatedAt:         assetRow.CreatedAt.UTC().Unix(),
		UpdatedAt:         assetRow.UpdatedAt.UTC().Unix(),
		CreatedBy:         nullableString(assetRow.CreatedBy),
	}
	if taskRow != nil {
		record.TaskID = taskRow.Id
	}
	if documentRow != nil {
		record.StorageObjectID = strings.TrimPrefix(nullableString(documentRow.FileUrl), "storage://")
		record.ObjectKey = strings.TrimSpace(documentRow.FileUrl.String)
		record.ChecksumSHA256 = nullableString(documentRow.Checksum)
		if record.MimeType == "" {
			record.MimeType = "text/markdown"
		}
		if record.SizeBytes == 0 {
			record.SizeBytes = int64(len(strings.TrimSpace(nullableString(documentRow.PlainText))))
		}
	}
	return record
}

func documentFilename(documentRow *model.Documents) string {
	if documentRow == nil {
		return ""
	}
	title := strings.TrimSpace(documentRow.Title)
	if title == "" {
		return ""
	}
	if strings.Contains(title, ".") {
		return title
	}
	return title + ".md"
}

func taskResultProducerUserID(taskRow *model.RequirementTasks) string {
	if taskRow == nil {
		return ""
	}
	if userID := taskAssigneeUserIDFromExtra(taskRow.Extra); userID != "" {
		return userID
	}
	return nullableString(taskRow.CreatedBy)
}

func taskAssigneeUserIDFromExtra(extraText string) string {
	extra := map[string]any{}
	if err := json.Unmarshal([]byte(strings.TrimSpace(extraText)), &extra); err != nil {
		return ""
	}
	if lifecycle, ok := extra["lifecycle"].(map[string]any); ok {
		if value, ok := lifecycle["assigneeUserId"].(string); ok {
			return strings.TrimSpace(value)
		}
	}
	if value, ok := extra["assigneeUserId"].(string); ok {
		return strings.TrimSpace(value)
	}
	return ""
}

func nodeRoleID(nodeRow *model.RequirementNodes) string {
	if nodeRow == nil {
		return ""
	}
	return strings.TrimSpace(nodeRow.RoleId)
}

func (r *ModelTaskRepository) updateTaskOutputAssetOwnership(ctx context.Context, assetID string, nodeRow *model.RequirementNodes, taskRow *model.RequirementTasks) error {
	if r == nil || r.conn == nil || strings.TrimSpace(assetID) == "" {
		return nil
	}
	_, err := r.conn.ExecCtx(ctx, `update requirement_assets set owner_role_id = $2, producer_user_id = $3, updated_at = now() where id = $1`, assetID, nullString(nodeRoleID(nodeRow)), nullString(taskResultProducerUserID(taskRow)))
	return err
}

func buildTaskResultDocumentKey(taskRow *model.RequirementTasks) string {
	return fmt.Sprintf("task-output:%s", taskRow.Id)
}

func buildTaskResultDocumentTitle(taskRow *model.RequirementTasks, summary string) string {
	summary = strings.TrimSpace(summary)
	if summary != "" {
		return truncateString(summary, 256)
	}
	base := strings.TrimSpace(taskRow.TaskNo)
	if base == "" {
		base = strings.TrimSpace(taskRow.Id)
	}
	if base == "" {
		base = "task-result"
	}
	return truncateString(fmt.Sprintf("%s-output.md", base), 256)
}

func taskResultHistoryAction(versionNo int64) string {
	if versionNo <= 1 {
		return "CREATE"
	}
	return "UPDATE"
}

func nextTaskResultDocumentVersion(ctx context.Context, documentsModel model.DocumentsModel, docKey string) (int64, error) {
	latest, err := documentsModel.FindLatestByDocKey(ctx, docKey)
	if errors.Is(err, model.ErrNotFound) {
		return nextTaskResultDocumentVersionFromLatest(nil), nil
	}
	if err != nil {
		return 0, err
	}
	return nextTaskResultDocumentVersionFromLatest(latest), nil
}

func nextTaskResultDocumentVersionFromLatest(latest *model.Documents) int64 {
	if latest == nil {
		return 1
	}
	return latest.VersionNo + 1
}

func findExistingTaskOutputAsset(assetRows []*model.RequirementAssets) *model.RequirementAssets {
	for _, assetRow := range assetRows {
		if assetRow == nil {
			continue
		}
		if assetRow.AssetType == "TASK_OUTPUT" {
			return assetRow
		}
	}
	return nil
}

func taskWithArtifactIDs(task types.Task, artifactIDs []string) types.Task {
	seen := map[string]struct{}{}
	for _, attachment := range task.Attachments {
		if id := strings.TrimSpace(attachment.ID); id != "" {
			seen[id] = struct{}{}
		}
	}
	for _, id := range artifactIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		task.Attachments = append(task.Attachments, types.TaskAttachment{ID: id})
		seen[id] = struct{}{}
	}
	return task
}

func replaceTaskOutputAsset(assetRows []*model.RequirementAssets, updated *model.RequirementAssets) []*model.RequirementAssets {
	if updated == nil {
		return assetRows
	}
	replaced := false
	for idx, assetRow := range assetRows {
		if assetRow == nil {
			continue
		}
		if assetRow.Id == updated.Id {
			assetRows[idx] = updated
			replaced = true
			break
		}
	}
	if !replaced {
		return append(assetRows, updated)
	}
	return assetRows
}

func marshalDocumentSnapshot(documentRow *model.Documents) (string, error) {
	if documentRow == nil {
		return "", fmt.Errorf("document row is required")
	}

	raw, err := json.Marshal(map[string]any{
		"id":             documentRow.Id,
		"doc_key":        documentRow.DocKey,
		"version_no":     documentRow.VersionNo,
		"biz_type":       documentRow.BizType,
		"biz_id":         documentRow.BizId,
		"author_user_id": nullableString(documentRow.AuthorUserId),
		"doc_type":       documentRow.DocType,
		"title":          documentRow.Title,
		"format":         documentRow.Format,
		"content":        documentRow.Content,
		"summary":        nullableString(documentRow.Summary),
		"plain_text":     nullableString(documentRow.PlainText),
		"file_url":       nullableString(documentRow.FileUrl),
		"checksum":       nullableString(documentRow.Checksum),
		"published_at":   nullableTimeString(documentRow.PublishedAt),
		"created_at":     documentRow.CreatedAt.UTC().Format(time.RFC3339Nano),
		"updated_at":     documentRow.UpdatedAt.UTC().Format(time.RFC3339Nano),
		"created_by":     nullableString(documentRow.CreatedBy),
		"updated_by":     nullableString(documentRow.UpdatedBy),
		"deleted_at":     nullableTimeString(documentRow.DeletedAt),
		"extra":          documentRow.Extra,
	})
	if err != nil {
		return "", fmt.Errorf("marshal document snapshot: %w", err)
	}
	return string(raw), nil
}

func parseJSONMap(raw string) (map[string]any, error) {
	if strings.TrimSpace(raw) == "" {
		return map[string]any{}, nil
	}

	var result map[string]any
	if err := json.Unmarshal([]byte(raw), &result); err != nil {
		return nil, err
	}
	if result == nil {
		return map[string]any{}, nil
	}

	return result, nil
}

func parseJSONArray(raw string) ([]map[string]any, error) {
	if strings.TrimSpace(raw) == "" {
		return []map[string]any{}, nil
	}

	var result []map[string]any
	if err := json.Unmarshal([]byte(raw), &result); err != nil {
		return nil, err
	}
	if result == nil {
		return []map[string]any{}, nil
	}

	return result, nil
}

func extractMetadata(extra map[string]any) map[string]any {
	if value, ok := extra["metadata"].(map[string]any); ok && value != nil {
		return cloneMetadata(value)
	}

	return map[string]any{}
}

func cloneMetadata(metadata map[string]any) map[string]any {
	if metadata == nil {
		return map[string]any{}
	}

	cloned := make(map[string]any, len(metadata))
	for key, value := range metadata {
		if isLegacyTaskResultMetadataKey(key) {
			continue
		}
		cloned[key] = value
	}
	return cloned
}

func isLegacyTaskResultMetadataKey(key string) bool {
	normalized := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(key), "-", "_"))
	switch normalized {
	case "context" + "_text", "contexttext", "context" + "_package", "contextpackage",
		"nexus" + "_knowledge", "nexusknowledge", "wiki" + "_id", "wikiid",
		"trace" + "_id", "traceid", "trace_doc" + "_path", "tracedocpath", "trace" + "_document", "tracedocument",
		"documents", "materials", "document" + "_ids", "documentids", "material" + "_ids", "materialids",
		"ray" + "_wiki", "raywiki", "raw" + "_material", "rawmaterial":
		return true
	default:
		return strings.Contains(normalized, "nexus"+"_"+"wiki") ||
			strings.Contains(normalized, "ray"+"_"+"wiki") ||
			strings.Contains(normalized, "."+"raw")
	}
}

func anyMap(value any) map[string]any {
	if value == nil {
		return nil
	}
	if result, ok := value.(map[string]any); ok {
		return result
	}
	if raw, ok := value.(map[string]json.RawMessage); ok {
		result := make(map[string]any, len(raw))
		for key, item := range raw {
			var decoded any
			if err := json.Unmarshal(item, &decoded); err == nil {
				result[key] = decoded
			}
		}
		return result
	}
	return nil
}

func traceCardID(extra map[string]any) string {
	return stringValue(anyMap(extra["lifecycle"])["cardId"])
}

func mapAttachments(assetRows []*model.RequirementAssets) []types.TaskAttachment {
	if len(assetRows) == 0 {
		return []types.TaskAttachment{}
	}

	attachments := make([]types.TaskAttachment, 0, len(assetRows))
	for _, assetRow := range assetRows {
		if assetRow == nil {
			continue
		}
		attachments = append(attachments, types.TaskAttachment{
			ID:          assetRow.Id,
			Name:        assetRow.Title,
			ContentType: nullableString(assetRow.MimeType),
			DownloadURL: nullableString(assetRow.StorageUrl),
		})
	}

	return attachments
}

func mapDBStatusToExternal(dbStatus string, openedAtSet bool) string {
	switch dbStatus {
	case "pending":
		if openedAtSet {
			return "opened"
		}
		return "created"
	case "running":
		return "running"
	case "success":
		return "completed"
	case "failed", "cancelled":
		return "failed"
	default:
		return dbStatus
	}
}

func promptTemplate(nodeRow *model.RequirementNodes, skillRow *model.Skills) string {
	if nodeRow != nil && nodeRow.PromptTemplate.Valid {
		return nodeRow.PromptTemplate.String
	}
	if skillRow != nil && skillRow.DefaultPromptTemplate.Valid {
		return skillRow.DefaultPromptTemplate.String
	}
	return ""
}

func skillName(skillRow *model.Skills) string {
	if skillRow == nil {
		return ""
	}
	return skillRow.Name
}

func skillDisplayName(skillRow *model.Skills) string {
	if skillRow == nil {
		return ""
	}
	if skillRow.DisplayName.Valid && skillRow.DisplayName.String != "" {
		return skillRow.DisplayName.String
	}
	return skillRow.Name
}

func skillKey(skillRow *model.Skills) string {
	if skillRow == nil {
		return ""
	}
	return strings.TrimSpace(skillRow.SkillKey)
}

func skillIDFromSkill(skillRow *model.Skills) string {
	if skillRow == nil {
		return ""
	}
	return skillRow.Id
}

func taskSkillSummary(skillRow *model.Skills) types.TaskSkillSummary {
	if skillRow == nil {
		return types.TaskSkillSummary{}
	}
	return types.TaskSkillSummary{
		ID:       strings.TrimSpace(skillRow.Id),
		Name:     strings.TrimSpace(skillRow.Name),
		SkillKey: strings.TrimSpace(skillRow.SkillKey),
	}
}

func taskSkillIDs(skills []types.TaskSkillSummary) []string {
	if len(skills) == 0 {
		return []string{}
	}
	ids := make([]string, 0, len(skills))
	for _, skill := range skills {
		skillID := strings.TrimSpace(skill.ID)
		if skillID == "" {
			continue
		}
		ids = append(ids, skillID)
	}
	return ids
}

func statusNote(extra map[string]any, taskRow *model.RequirementTasks) string {
	return firstNonEmpty(stringValue(extra["status_note"]), nullableString(taskRow.ErrorMessage))
}

func completedAt(taskRow *model.RequirementTasks) int64 {
	if isCompletedTaskStatusForWebhook(taskRow.Status) {
		return unixSecsNull(taskRow.FinishedAt)
	}
	return 0
}

func failedAt(taskRow *model.RequirementTasks) int64 {
	if taskRow.Status == "failed" || taskRow.Status == "cancelled" {
		return unixSecsNull(taskRow.FinishedAt)
	}
	return 0
}

func openedAtFromExtra(extra map[string]any) (int64, bool) {
	v, ok := extra["opened_at"]
	if !ok || v == nil {
		return 0, false
	}
	switch x := v.(type) {
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return 0, false
		}
		t, err := time.Parse(time.RFC3339Nano, s)
		if err != nil {
			t, err = time.Parse(time.RFC3339, s)
		}
		if err != nil {
			return 0, false
		}
		return t.Unix(), true
	case float64:
		if x == 0 {
			return 0, false
		}
		return coalesceEpochSeconds(int64(x)), true
	case int64:
		return coalesceEpochSeconds(x), x != 0
	default:
		return 0, false
	}
}

func extractResultText(generatedMaterial []map[string]any) string {
	for _, item := range generatedMaterial {
		if content := stringValue(item["content"]); content != "" {
			return content
		}
	}
	return ""
}

func mustMarshalJSON(value any, fallback string) string {
	raw, err := json.Marshal(value)
	if err != nil {
		return fallback
	}
	return string(raw)
}

func durationMillis(startedAt sql.NullTime, finishedAt time.Time) sql.NullInt64 {
	if !startedAt.Valid {
		return sql.NullInt64{}
	}
	return sql.NullInt64{
		Int64: finishedAt.Sub(startedAt.Time).Milliseconds(),
		Valid: true,
	}
}

// coalesceEpochSeconds treats values greater than 1e11 as Unix milliseconds (legacy extra.opened_at) and converts to seconds.
func coalesceEpochSeconds(v int64) int64 {
	if v > 100_000_000_000 {
		return v / 1000
	}
	return v
}

func unixSecs(value time.Time) int64 {
	if value.IsZero() {
		return 0
	}
	return value.UTC().Unix()
}

func unixSecsNull(value sql.NullTime) int64 {
	if !value.Valid {
		return 0
	}
	return unixSecs(value.Time)
}

func nullableString(value sql.NullString) string {
	if !value.Valid {
		return ""
	}
	return value.String
}

func nullString(value string) sql.NullString {
	value = strings.TrimSpace(value)
	if value == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: value, Valid: true}
}

func nullableTimeString(value sql.NullTime) string {
	if !value.Valid {
		return ""
	}
	return value.Time.UTC().Format(time.RFC3339Nano)
}

func nodeCode(nodeRow *model.RequirementNodes) string {
	if nodeRow == nil {
		return ""
	}
	return strings.TrimSpace(nodeRow.NodeCode)
}

func nodeID(nodeRow *model.RequirementNodes) string {
	if nodeRow == nil {
		return ""
	}
	return strings.TrimSpace(nodeRow.Id)
}

func nodeTitle(nodeRow *model.RequirementNodes) string {
	if nodeRow == nil {
		return ""
	}
	return strings.TrimSpace(firstNonEmpty(nodeRow.Title, nodeRow.NodeCode))
}

func nodePhaseID(nodeRow *model.RequirementNodes) string {
	if nodeRow == nil {
		return ""
	}
	return strings.TrimSpace(nodeRow.RequirementPhaseId)
}

func stringValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	default:
		return ""
	}
}

func boolValue(value any) (bool, bool) {
	switch typed := value.(type) {
	case bool:
		return typed, true
	case string:
		switch strings.ToLower(strings.TrimSpace(typed)) {
		case "true", "1", "yes", "enabled":
			return true, true
		case "false", "0", "no", "disabled":
			return false, true
		}
	}
	return false, false
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func stringListValue(value any) []string {
	switch typed := value.(type) {
	case []string:
		return compactStrings(typed)
	case []any:
		values := make([]string, 0, len(typed))
		for _, item := range typed {
			if text := stringValue(item); text != "" {
				values = append(values, text)
			}
		}
		return compactStrings(values)
	default:
		return nil
	}
}

func compactStrings(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func truncateString(value string, max int) string {
	if max <= 0 {
		return ""
	}
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return string(runes[:max])
}

func taskSkillRefs(taskRow *model.RequirementTasks, nodeRow *model.RequirementNodes) ([]string, []string, error) {
	skillIDs := make([]string, 0, 4)
	seenIDs := make(map[string]struct{}, 4)
	appendID := func(skillID string) {
		skillID = strings.TrimSpace(skillID)
		if skillID == "" {
			return
		}
		if _, ok := seenIDs[skillID]; ok {
			return
		}
		seenIDs[skillID] = struct{}{}
		skillIDs = append(skillIDs, skillID)
	}

	taskExtra := struct {
		SkillIDs []string `json:"skillIds,omitempty"`
		AgentIDs []string `json:"agentIds,omitempty"`
	}{}
	if err := parseLifecycleExtra(taskRow.Extra, &taskExtra); err != nil {
		return nil, nil, fmt.Errorf("parse task extra: %w", err)
	}
	for _, skillID := range taskExtra.SkillIDs {
		appendID(skillID)
	}

	appendID(nullableString(taskRow.SkillId))
	return skillIDs, nil, nil
}

func parseLifecycleExtra(raw string, out any) error {
	root := map[string]json.RawMessage{}
	if strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), &root); err != nil {
			return err
		}
	}
	if payload, ok := root["lifecycle"]; ok && len(payload) > 0 {
		if err := json.Unmarshal(payload, out); err != nil {
			return err
		}
	}
	return nil
}

func taskAgentID(extra map[string]any) string {
	lifecycle, ok := extra["lifecycle"].(map[string]any)
	if !ok {
		return ""
	}
	agentIDs, ok := lifecycle["agentIds"].([]any)
	if !ok || len(agentIDs) == 0 {
		return ""
	}
	first, ok := agentIDs[0].(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(first)
}

func normalizeTask(task types.Task) types.Task {
	if task.Metadata == nil {
		task.Metadata = map[string]any{}
	}
	if task.SkillIDs == nil {
		task.SkillIDs = []string{}
	}
	if task.Skills == nil {
		task.Skills = []types.TaskSkillSummary{}
	}
	if task.Attachments == nil {
		task.Attachments = []types.TaskAttachment{}
	}
	return task
}

func mapModelError(err error) error {
	if errors.Is(err, model.ErrNotFound) {
		return ErrTaskNotFound
	}

	return err
}

func anySliceToStrings(value any) []string {
	items, ok := value.([]any)
	if !ok || len(items) == 0 {
		return []string{}
	}
	result := make([]string, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok {
			continue
		}
		text = strings.TrimSpace(text)
		if text == "" {
			continue
		}
		if _, exists := seen[text]; exists {
			continue
		}
		seen[text] = struct{}{}
		result = append(result, text)
	}
	return result
}
