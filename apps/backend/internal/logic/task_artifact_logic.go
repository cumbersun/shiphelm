package logic

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"path"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/nexus"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/storage"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/taskprogress"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
)

const maxArtifactBytes = 100 << 20
const maxArtifactBytesMessage = "100MB"

type TaskArtifactLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

type artifactWebhookEventEnsurer interface {
	EnsureWebhookEvent(context.Context, repo.ArtifactRecord, repo.ArtifactWebhookContext, string) error
}

func NewTaskArtifactLogic(ctx context.Context, svcCtx *svc.ServiceContext) *TaskArtifactLogic {
	return &TaskArtifactLogic{Logger: logx.WithContext(ctx), ctx: ctx, svcCtx: svcCtx}
}

func (l *TaskArtifactLogic) Upload(taskID, format, title string, header *multipart.FileHeader, overwriteArtifactIDs ...string) (*types.UploadTaskArtifactResponse, error) {
	return l.UploadWithRefs(types.UploadArtifactRequest{
		TaskID: taskID,
		Format: format,
		Title:  title,
	}, header, overwriteArtifactIDs...)
}

// UploadWithRefs is the full-fidelity entry point used by the inner
// handler. When WorkDir / InputMaterials are populated, it runs the
// ref-replace pipeline after the primary upload; otherwise behavior
// matches the legacy Upload signature.
func (l *TaskArtifactLogic) UploadWithRefs(req types.UploadArtifactRequest, header *multipart.FileHeader, overwriteArtifactIDs ...string) (*types.UploadTaskArtifactResponse, error) {
	if l.svcCtx.TaskArtifactRepo == nil || l.svcCtx.StorageClient == nil {
		return nil, repo.ErrTaskRepositoryNotConfigured
	}
	writeContext, scoped := l.ctx, false
	var scopedMissionID string
	// When TaskID is empty but NodeID is set, attach the artifact directly to
	// the requirement node without requiring a task (human upload flow).
	var (
		taskID            = strings.TrimSpace(req.TaskID)
		nodeID            = strings.TrimSpace(req.NodeID)
		projectID         string
		requirementID     string
		requirementNodeID string
		spaceID           = "unknown"
		workItemID        = strings.TrimSpace(req.WorkItemID)
		workItem          *model.WorkItems
		workItemBugID     string
	)
	if taskID != "" {
		if l.svcCtx.TaskRepo == nil {
			return nil, repo.ErrTaskRepositoryNotConfigured
		}
		task, err := l.svcCtx.TaskRepo.Get(l.ctx, taskID)
		if err != nil {
			return nil, err
		}
		missionID, err := l.artifactTaskMission(taskID)
		if err != nil {
			return nil, err
		}
		if missionID != "" {
			writeContext, scoped, err = NewMissionArtifactService(l.ctx, l.svcCtx).missionWriteContext(missionID, taskID, false)
			if err != nil {
				return nil, err
			}
			if scoped {
				scopedMissionID = missionID
			}
		}
		requirementID = task.RequirementID
		requirementNodeID = task.RequirementNodeID
		if workItemID == "" {
			workItemID = task.WorkItemID
		}
		if workItemID == "" && task.BusinessContext != nil {
			workItemID = strings.TrimSpace(task.BusinessContext.WorkItemID)
		}
		projectID, spaceID = l.resolveRequirementProjectAndSpace(requirementID, spaceID)
	} else if nodeID != "" {
		requirementNodeID = nodeID
		if l.svcCtx.RequirementNodesModel != nil {
			if node, err := l.svcCtx.RequirementNodesModel.FindOne(l.ctx, nodeID); err == nil && node != nil {
				requirementID = strings.TrimSpace(node.RequirementId)
				projectID, spaceID = l.resolveRequirementProjectAndSpace(requirementID, spaceID)
			}
		}
	} else if strings.TrimSpace(req.RequirementID) != "" {
		requirementID = strings.TrimSpace(req.RequirementID)
		projectID, spaceID = l.resolveRequirementProjectAndSpace(requirementID, spaceID)
	}
	if workItemID != "" {
		var err error
		workItem, err = l.loadTaskArtifactWorkItem(workItemID)
		if err != nil {
			return nil, err
		}
	}
	if workItem != nil && strings.EqualFold(strings.TrimSpace(workItem.WorkItemType), "bug") {
		resolvedBugID, bugProjectID, bugRequirementID, bugSpaceID, bugErr := l.resolveBugArtifactContext(workItemID)
		if bugErr != nil {
			return nil, bugErr
		}
		workItemBugID = resolvedBugID
		// Bug ownership is authoritative for a Bug WorkItem. Do not retain a
		// requirement/node copied from an unrelated lifecycle task.
		projectID = strings.TrimSpace(bugProjectID)
		requirementID = strings.TrimSpace(bugRequirementID)
		requirementNodeID = ""
		spaceID = firstNonEmpty(strings.TrimSpace(bugSpaceID), "unknown")
	} else if workItem != nil {
		// Requirement WorkItems never enter the Bug relation lookup. Preserve
		// explicit task ownership and only fill fields absent from the task.
		requirementID = firstNonEmpty(strings.TrimSpace(requirementID), strings.TrimSpace(workItem.RequirementId))
		requirementNodeID = firstNonEmpty(strings.TrimSpace(requirementNodeID), strings.TrimSpace(workItem.RequirementNodeId))
		if projectID == "" || spaceID == "unknown" || spaceID == "" {
			workItemProjectID, workItemSpaceID := l.resolveRequirementProjectAndSpace(requirementID, spaceID)
			projectID = firstNonEmpty(strings.TrimSpace(projectID), strings.TrimSpace(workItemProjectID))
			if strings.TrimSpace(workItemSpaceID) != "" {
				spaceID = strings.TrimSpace(workItemSpaceID)
			}
		}
	}
	if req.BugFinalMode && workItemBugID != "" {
		req.ArtifactType = types.ArtifactTypeFinal
	}
	artifactType, err := normalizeWritableArtifactType(req.ArtifactType)
	if err != nil {
		return nil, err
	}
	req.ArtifactType = artifactType
	format, mimeType, err := normalizeArtifactFormat(req.Format, header)
	if err != nil {
		return nil, err
	}
	if header == nil {
		return nil, fmt.Errorf("file is required")
	}
	if header.Size > maxArtifactBytes {
		return nil, fmt.Errorf("file size exceeds %s", maxArtifactBytesMessage)
	}
	file, err := header.Open()
	if err != nil {
		return nil, err
	}
	defer file.Close()
	body, err := io.ReadAll(io.LimitReader(file, maxArtifactBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxArtifactBytes {
		return nil, fmt.Errorf("file size exceeds %s", maxArtifactBytesMessage)
	}
	fileName := path.Base(strings.TrimSpace(header.Filename))
	if fileName == "." || fileName == "/" || fileName == "" {
		fileName = "artifact." + artifactExtension(format)
	}
	overwriteArtifactID := ""
	if len(overwriteArtifactIDs) > 0 {
		overwriteArtifactID = strings.TrimSpace(overwriteArtifactIDs[0])
	}
	if overwriteArtifactID == "" {
		overwriteArtifactID = strings.TrimSpace(req.ArtifactID)
	}
	if overwriteArtifactID != "" {
		existing, err := l.findTaskArtifact(taskID, overwriteArtifactID)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(existing.TaskID) != taskID {
			return nil, fmt.Errorf("artifact outside task")
		}
		missionID, err := l.artifactRecordMission(existing)
		if err != nil {
			return nil, err
		}
		if missionID != "" {
			if scopedMissionID != "" && scopedMissionID != missionID {
				return nil, ErrMissionPermissionDenied
			}
			writeContext, scoped, err = NewMissionArtifactService(l.ctx, l.svcCtx).missionWriteContext(missionID, taskID, false, overwriteArtifactID)
			if err != nil {
				return nil, err
			}
		}
	}
	if scoped && (requirementID != "" || requirementNodeID != "" || workItemID != "") {
		return nil, fmt.Errorf("artifact outside task: independent review artifacts cannot change requirement ownership")
	}
	// Resolve local file references first. The resolver is a no-op
	// when neither WorkDir nor InputMaterials is present, so legacy
	// callers pay zero cost.
	referencedRefs, refNote, resolvedBody, refErr := l.resolveRefsForUpload(req, taskID, spaceID, format, body, fileName)
	if refErr != nil {
		// Resolver failure is non-fatal: keep the original body so the
		// user retains their artifact; surface the error in the note.
		logx.WithContext(l.ctx).Errorf("artifact_upload: ref-resolver error: %v", refErr)
		refNote = "ref_replace_failed: " + refErr.Error()
	}
	if len(resolvedBody) > 0 {
		body = resolvedBody
	}
	objectKey := storage.TaskArtifactObjectKey(spaceID, requirementID, requirementNodeID, taskID, fileName)
	if scoped {
		objectKey = acceptanceArtifactObjectKey(objectKey)
	}
	if requirementID != "" && requirementNodeID == "" && taskID == "" && workItemID == "" {
		// Keep each requirement upload distinct even when filenames match.
		objectKey = storage.TaskArtifactObjectKey(spaceID, requirementID, "requirement", uuid.NewString(), fileName)
	}
	objectInfo, err := l.svcCtx.StorageClient.Put(l.ctx, storage.PutObjectInput{Key: objectKey, ContentType: mimeType, Body: body})
	if err != nil {
		return nil, err
	}
	artifactPublicURL := l.signTaskArtifactURL(objectInfo.Key)
	// Prefer the actor resolved from the auth context (human upload flow);
	// fall back to the task's producer for agent/MCP uploads without a JWT.
	createdBy := strings.TrimSpace(req.CreatedBy)
	if createdBy == "" {
		createdBy = l.resolveTaskArtifactCreatedBy(taskID)
	}
	input := repo.CreateArtifactInput{
		LocalArtifactID:   req.LocalArtifactID,
		TaskID:            taskID,
		RequirementID:     requirementID,
		ProjectID:         projectID,
		RequirementNodeID: requirementNodeID,
		WorkItemID:        workItemID,
		ArtifactType:      strings.TrimSpace(req.ArtifactType),
		Format:            format,
		MimeType:          mimeType,
		FileName:          fileName,
		Title:             req.Title,
		CreatedBy:         createdBy,
		Object:            objectInfo,
		ArtifactURL:       artifactPublicURL,
		DownloadURL:       artifactPublicURL,
		SourceURL:         artifactPublicURL,
	}
	var record repo.ArtifactRecord
	if overwriteArtifactID != "" {
		if existing, err := l.findTaskArtifact(taskID, overwriteArtifactID); err != nil {
			if scoped {
				discardUnpublishedAcceptanceObject(l.ctx, l.svcCtx, objectInfo)
			}
			return nil, err
		} else if strings.TrimSpace(existing.TaskID) != strings.TrimSpace(taskID) {
			if scoped {
				discardUnpublishedAcceptanceObject(l.ctx, l.svcCtx, objectInfo)
			}
			return nil, fmt.Errorf("artifact outside task")
		}
		record, err = l.svcCtx.TaskArtifactRepo.ReplaceContent(writeContext, overwriteArtifactID, input)
	} else {
		record, err = l.svcCtx.TaskArtifactRepo.Create(writeContext, input)
	}
	if err != nil {
		if scoped {
			discardRejectedAcceptanceObject(l.ctx, l.svcCtx, objectInfo, err)
		}
		return nil, err
	}
	if strings.EqualFold(strings.TrimSpace(record.ArtifactType), "FINAL") {
		l.enqueueTaskProgressFinalArtifact(record.WorkItemID)
	}
	// Create/ReplaceContent already writes the outbox event in the same
	// transaction as the artifact mutation. Do not append a second event here.
	resp := &types.UploadTaskArtifactResponse{
		ArtifactID:      record.ID,
		StorageObjectID: record.StorageObjectID,
		ObjectKey:       record.ObjectKey,
		FileName:        record.FileName,
		Format:          record.Format,
		MimeType:        record.MimeType,
		SizeBytes:       record.SizeBytes,
		ChecksumSHA256:  record.ChecksumSHA256,
		ArtifactType:    artifactType,
	}
	if len(referencedRefs) > 0 {
		resp.ReferencedArtifacts = referencedRefs
		resp.RefReplaceNote = refNote
	}
	// Nexus ingestion is driven exclusively by the request event recorded for
	// this upload and consumed into nexus_outbox. Do not synchronously import the
	// same artifact here.
	return resp, nil
}

func (l *TaskArtifactLogic) uploadTaskArtifactToNexus(requirementID, nodeID, workItemID string, req types.UploadArtifactRequest, record repo.ArtifactRecord, body []byte, fileName, mimeType, artifactType string) (*types.UploadNexusMaterialsRespData, error) {
	if l.svcCtx == nil || !l.svcCtx.ConfPtr().NexusMaterialUploadEnabled() {
		return nil, nil
	}
	requirementID = strings.TrimSpace(requirementID)
	if requirementID == "" {
		return nil, fmt.Errorf("requirement id is required")
	}
	lifecycle := NewLifecycleAPILogic(l.ctx, l.svcCtx)
	requirementRow, requirementExtra, err := lifecycle.loadRequirementRow(requirementID)
	if err != nil {
		return nil, err
	}
	var workItem *model.WorkItems
	workItemID = strings.TrimSpace(workItemID)
	if workItemID != "" {
		if l.svcCtx.WorkItemsModel == nil {
			return nil, fmt.Errorf("database not configured")
		}
		workItem, err = l.svcCtx.WorkItemsModel.FindOne(l.ctx, workItemID)
		if err == model.ErrNotFound {
			return nil, fmt.Errorf("work item not found")
		}
		if err != nil {
			return nil, err
		}
		if workItem != nil && strings.TrimSpace(workItem.RequirementId) != requirementID {
			return nil, fmt.Errorf("work item outside requirement")
		}
	}
	title := firstNonEmpty(req.Title, record.Title, fileName)
	nexusResp, err := lifecycle.uploadRequirementArtifactBytesToNexus(requirementArtifactNexusUploadInput{
		RequirementRow:   requirementRow,
		RequirementExtra: requirementExtra,
		WorkItem:         workItem,
		NodeID:           nodeID,
		TaskID:           req.TaskID,
		ArtifactID:       record.ID,
		ArtifactType:     artifactType,
		Title:            title,
		FileName:         fileName,
		ContentType:      mimeType,
		Body:             body,
	})
	if err != nil {
		return nil, err
	}
	return materialUploadResponseToData(nexusResp), nil
}

func (l *TaskArtifactLogic) ensureTaskArtifactWebhookEvent(record repo.ArtifactRecord, eventContext repo.ArtifactWebhookContext, eventType string) error {
	if l == nil || l.svcCtx == nil || l.svcCtx.TaskArtifactRepo == nil {
		return nil
	}
	ensurer, ok := l.svcCtx.TaskArtifactRepo.(artifactWebhookEventEnsurer)
	if !ok {
		return nil
	}
	return ensurer.EnsureWebhookEvent(l.ctx, record, eventContext, eventType)
}

func (l *TaskArtifactLogic) resolveBugIDByWorkItem(workItemID string) (string, error) {
	workItemID = strings.TrimSpace(workItemID)
	if l == nil || l.svcCtx == nil || l.svcCtx.BugWorkItemsModel == nil || workItemID == "" {
		return "", nil
	}
	bugID, err := l.svcCtx.BugWorkItemsModel.FindBugIDByWorkItemID(l.ctx, workItemID)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(bugID), nil
}

// loadTaskArtifactWorkItem is the type gate for shared WorkItem upload paths.
// A work_item_id alone must never be treated as proof that the owner is a Bug.
func (l *TaskArtifactLogic) loadTaskArtifactWorkItem(workItemID string) (*model.WorkItems, error) {
	workItemID = strings.TrimSpace(workItemID)
	if l == nil || l.svcCtx == nil || l.svcCtx.WorkItemsModel == nil || workItemID == "" {
		return nil, nil
	}
	workItem, err := l.svcCtx.WorkItemsModel.FindOne(l.ctx, workItemID)
	if err == model.ErrNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return workItem, nil
}

func (l *TaskArtifactLogic) resolveRequirementProjectAndSpace(requirementID, fallbackSpaceID string) (string, string) {
	requirementID = strings.TrimSpace(requirementID)
	projectID := ""
	spaceID := strings.TrimSpace(fallbackSpaceID)
	if l == nil || l.svcCtx == nil || l.svcCtx.RequirementsModel == nil || requirementID == "" {
		return projectID, spaceID
	}
	if row, err := l.svcCtx.RequirementsModel.FindOne(l.ctx, requirementID); err == nil && row != nil {
		projectID = nullableStringOrEmpty(row.ProjectId)
	}
	if got, err := l.svcCtx.RequirementsModel.GetSpaceIDByRequirementID(l.ctx, requirementID); err == nil && strings.TrimSpace(got) != "" {
		spaceID = strings.TrimSpace(got)
	}
	return projectID, spaceID
}

func (l *TaskArtifactLogic) resolveBugArtifactContext(workItemID string) (string, string, string, string, error) {
	workItemID = strings.TrimSpace(workItemID)
	if l == nil || l.svcCtx == nil || workItemID == "" || l.svcCtx.BugWorkItemsModel == nil || l.svcCtx.BugsModel == nil {
		return "", "", "", "", fmt.Errorf("resolve Bug artifact context: Bug models are not configured")
	}
	bugID, err := l.svcCtx.BugWorkItemsModel.FindBugIDByWorkItemID(l.ctx, workItemID)
	if err != nil {
		return "", "", "", "", err
	}
	bugID = strings.TrimSpace(bugID)
	if bugID == "" {
		return "", "", "", "", fmt.Errorf("resolve Bug artifact context: Bug WorkItem %s has no Bug relation", workItemID)
	}
	bug, err := l.svcCtx.BugsModel.FindOne(l.ctx, bugID)
	if err != nil {
		return "", "", "", "", err
	}
	if bug == nil {
		return "", "", "", "", fmt.Errorf("resolve Bug artifact context: Bug %s not found", bugID)
	}
	projectID := nullableStringOrEmpty(bug.ProjectId)
	requirementID := nullableStringOrEmpty(bug.RequirementId)
	spaceID, err := resolveCanonicalBugSpaceForBug(l.ctx, l.svcCtx, bug)
	if err != nil {
		return "", "", "", "", err
	}
	if strings.TrimSpace(spaceID) == "" {
		return "", "", "", "", fmt.Errorf("resolve Bug artifact context: Bug %s has no canonical Space", bugID)
	}
	return bugID, projectID, requirementID, strings.TrimSpace(spaceID), nil
}

func (l *TaskArtifactLogic) importBugAgentFinalArtifactToNexus(req types.UploadArtifactRequest, record repo.ArtifactRecord, bugID, workItemID string, body []byte) (*nexus.UploadMaterialsResponse, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.NexusClient == nil {
		return nil, ErrNexusClientMissing
	}
	bug, spaceID, err := l.resolveBugAgentNexusContext(bugID, workItemID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(bugID) == "" && bug != nil {
		bugID = strings.TrimSpace(bug.Id)
	}
	fileName := strings.TrimSpace(record.FileName)
	if fileName == "" {
		fileName = "artifact." + artifactExtension(record.Format)
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = strings.TrimSpace(record.Title)
	}
	if title == "" {
		title = fileName
	}
	sum := sha256.Sum256(body)
	checksum := hex.EncodeToString(sum[:])
	idempotencyKey := bugAgentFinalMaterialSlug(bugID, workItemID, record.ID, fileName, checksum)
	links := l.bugAgentFinalNexusLinks(bugID, workItemID)
	jobReq := nexus.CreateMaterialImportJobRequest{
		SpaceID:        spaceID,
		Title:          title,
		SourceType:     "file",
		Tags:           []string{"aicp", "bug-agent-final"},
		Links:          links,
		Context:        nexus.MaterialImportContext{Intent: "adopt", Role: "attachment", SlotKey: "final", ReplaceExisting: true, Reason: "AICP bug agent artifact upload"},
		IdempotencyKey: idempotencyKey,
		ContentHash:    checksum,
		Provenance: map[string]any{
			"source":       "aicp",
			"artifactType": "FINAL",
			"artifactId":   strings.TrimSpace(record.ID),
			"taskId":       strings.TrimSpace(record.TaskID),
			"workItemId":   strings.TrimSpace(workItemID),
			"bugId":        strings.TrimSpace(bugID),
		},
		Confirmation:  map[string]any{"confirmed": true, "source": "aicp"},
		ScanStatus:    "clean",
		CorrelationID: idempotencyKey,
	}
	if bug != nil {
		jobReq.Provenance["bugNo"] = strings.TrimSpace(bug.BugNo)
		if bug.RequirementId.Valid {
			jobReq.Provenance["requirementId"] = strings.TrimSpace(bug.RequirementId.String)
		}
		if bug.ProjectId.Valid {
			jobReq.Provenance["projectId"] = strings.TrimSpace(bug.ProjectId.String)
		}
	}
	return l.svcCtx.NexusClient.ImportMaterialFiles(l.ctx, jobReq, []nexus.FilePart{{
		FileName:    fileName,
		ContentType: firstNonEmpty(strings.TrimSpace(record.MimeType), "application/octet-stream"),
		Reader:      bytes.NewReader(body),
	}})
}

func (l *TaskArtifactLogic) importSubmittedBugArtifactsToNexus(taskID string, artifactIDs []string) {
	if l == nil || l.svcCtx == nil {
		return
	}
	if l.svcCtx.TaskRepo == nil || l.svcCtx.TaskArtifactRepo == nil {
		return
	}
	artifactIDs = compactStrings(artifactIDs)
	if len(artifactIDs) == 0 {
		return
	}
	task, err := l.svcCtx.TaskRepo.Get(l.ctx, taskID)
	if err != nil {
		logx.WithContext(l.ctx).Errorf("[artifact/nexus] resolve submitted task failed task_id=%s err=%v", taskID, err)
		return
	}
	workItemID := strings.TrimSpace(task.WorkItemID)
	if workItemID == "" && task.BusinessContext != nil {
		workItemID = strings.TrimSpace(task.BusinessContext.WorkItemID)
	}
	workItem, err := l.loadTaskArtifactWorkItem(workItemID)
	if err != nil {
		logx.WithContext(l.ctx).Errorf("[artifact/nexus] resolve submitted WorkItem failed task_id=%s work_item_id=%s err=%v", taskID, workItemID, err)
		return
	}
	if workItem == nil || !strings.EqualFold(strings.TrimSpace(workItem.WorkItemType), "bug") {
		return
	}
	bugID, err := l.resolveBugIDByWorkItem(workItemID)
	if err != nil {
		logx.WithContext(l.ctx).Errorf("[artifact/nexus] resolve submitted bug failed task_id=%s work_item_id=%s err=%v", taskID, workItemID, err)
		return
	}
	if strings.TrimSpace(bugID) == "" {
		return
	}
	records := make([]repo.ArtifactRecord, 0, len(artifactIDs))
	for _, artifactID := range artifactIDs {
		record, err := l.svcCtx.TaskArtifactRepo.Find(l.ctx, artifactID)
		if err != nil {
			logx.WithContext(l.ctx).Errorf("[artifact/nexus] load submitted artifact failed artifact_id=%s task_id=%s err=%v", artifactID, taskID, err)
			continue
		}
		if strings.TrimSpace(record.TaskID) != strings.TrimSpace(taskID) && !l.taskReferencesArtifact(taskID, artifactID) {
			logx.WithContext(l.ctx).Errorf("[artifact/nexus] skip submitted artifact outside task artifact_id=%s task_id=%s", artifactID, taskID)
			continue
		}
		records = append(records, record)
	}
	latest := latestSubmittedArtifact(records)
	if strings.TrimSpace(latest.ID) == "" {
		return
	}
	updatedBy := firstNonEmpty(strings.TrimSpace(latest.CreatedBy), strings.TrimSpace(task.AgentID), "system")
	eventContext := repo.ArtifactWebhookContext{
		RequirementID:     strings.TrimSpace(task.RequirementID),
		TaskID:            strings.TrimSpace(taskID),
		RequirementNodeID: strings.TrimSpace(task.RequirementNodeID),
		WorkItemID:        workItemID,
		BugID:             bugID,
		ArtifactURL:       l.signTaskArtifactURL(latest.ObjectKey),
	}
	eventContext.DownloadURL = eventContext.ArtifactURL
	eventContext.SourceURL = eventContext.ArtifactURL
	webhookEventReady := true
	if !strings.EqualFold(strings.TrimSpace(latest.ArtifactType), "FINAL") {
		updated, err := l.svcCtx.TaskArtifactRepo.UpdateArtifactType(l.ctx, latest.ID, "FINAL", updatedBy, eventContext)
		if err != nil {
			webhookEventReady = false
			logx.WithContext(l.ctx).Errorf("[artifact/nexus] mark submitted bug artifact final failed artifact_id=%s bug_id=%s work_item_id=%s err=%v", latest.ID, bugID, workItemID, err)
		} else {
			latest = mergeArtifactRecord(latest, updated)
			l.enqueueTaskProgressFinalArtifact(workItemID)
		}
	} else if err := l.ensureTaskArtifactWebhookEvent(latest, eventContext, "artifact.updated"); err != nil {
		webhookEventReady = false
		logx.WithContext(l.ctx).Errorf("[artifact/nexus] ensure submitted bug artifact final webhook failed artifact_id=%s bug_id=%s work_item_id=%s err=%v", latest.ID, bugID, workItemID, err)
	}
	webhookDeliveryEnabled := l.nexusArtifactWebhookDeliveryEnabled()
	if webhookDeliveryEnabled && webhookEventReady {
		logx.WithContext(l.ctx).Infof("[artifact/nexus] skip submitted bug artifact direct import: artifact webhook delivery enabled artifact_id=%s bug_id=%s work_item_id=%s", latest.ID, bugID, workItemID)
		return
	}
	// Preserve direct import only as a compatibility/failure fallback. It is
	// never used when the durable artifact event has been enqueued normally.
	forceDirectFallback := webhookDeliveryEnabled && !webhookEventReady
	if (!forceDirectFallback && !l.svcCtx.ConfPtr().NexusMaterialUploadEnabled()) || l.svcCtx.NexusClient == nil || l.svcCtx.StorageClient == nil {
		return
	}
	if forceDirectFallback {
		logx.WithContext(l.ctx).Infof("[artifact/nexus] use direct import fallback after webhook enqueue failure artifact_id=%s bug_id=%s work_item_id=%s", latest.ID, bugID, workItemID)
	}
	objectKey := strings.TrimSpace(latest.ObjectKey)
	if objectKey == "" {
		logx.WithContext(l.ctx).Errorf("[artifact/nexus] submitted artifact storage object missing artifact_id=%s task_id=%s", latest.ID, taskID)
		return
	}
	body, err := l.svcCtx.StorageClient.Get(l.ctx, objectKey)
	if err != nil {
		logx.WithContext(l.ctx).Errorf("[artifact/nexus] read submitted artifact failed artifact_id=%s task_id=%s err=%v", latest.ID, taskID, err)
		return
	}
	if _, err := l.importBugAgentFinalArtifactToNexus(types.UploadArtifactRequest{
		TaskID: taskID,
		Title:  firstNonEmpty(strings.TrimSpace(latest.Title), strings.TrimSpace(latest.FileName)),
	}, latest, bugID, workItemID, body); err != nil {
		logx.WithContext(l.ctx).Errorf("[artifact/nexus] import submitted bug artifact failed artifact_id=%s bug_id=%s work_item_id=%s err=%v", latest.ID, bugID, workItemID, err)
	}
}

func latestSubmittedArtifact(records []repo.ArtifactRecord) repo.ArtifactRecord {
	var latest repo.ArtifactRecord
	for _, record := range records {
		if strings.TrimSpace(record.ID) == "" {
			continue
		}
		if strings.TrimSpace(latest.ID) == "" || artifactRecordSortTime(record) >= artifactRecordSortTime(latest) {
			latest = record
		}
	}
	return latest
}

func artifactRecordSortTime(record repo.ArtifactRecord) int64 {
	if record.UpdatedAt > 0 {
		return record.UpdatedAt
	}
	return record.CreatedAt
}

func mergeArtifactRecord(base, update repo.ArtifactRecord) repo.ArtifactRecord {
	if strings.TrimSpace(update.ID) == "" {
		return base
	}
	if strings.TrimSpace(update.TaskID) == "" {
		update.TaskID = base.TaskID
	}
	if strings.TrimSpace(update.RequirementNodeID) == "" {
		update.RequirementNodeID = base.RequirementNodeID
	}
	if strings.TrimSpace(update.WorkItemID) == "" {
		update.WorkItemID = base.WorkItemID
	}
	if strings.TrimSpace(update.StorageObjectID) == "" {
		update.StorageObjectID = base.StorageObjectID
	}
	if strings.TrimSpace(update.ObjectKey) == "" {
		update.ObjectKey = base.ObjectKey
	}
	if strings.TrimSpace(update.Bucket) == "" {
		update.Bucket = base.Bucket
	}
	if strings.TrimSpace(update.Format) == "" {
		update.Format = base.Format
	}
	if strings.TrimSpace(update.MimeType) == "" {
		update.MimeType = base.MimeType
	}
	if strings.TrimSpace(update.FileName) == "" {
		update.FileName = base.FileName
	}
	if strings.TrimSpace(update.Title) == "" {
		update.Title = base.Title
	}
	if update.SizeBytes == 0 {
		update.SizeBytes = base.SizeBytes
	}
	if strings.TrimSpace(update.ChecksumSHA256) == "" {
		update.ChecksumSHA256 = base.ChecksumSHA256
	}
	if update.CreatedAt == 0 {
		update.CreatedAt = base.CreatedAt
	}
	if strings.TrimSpace(update.CreatedBy) == "" {
		update.CreatedBy = base.CreatedBy
	}
	return update
}

// nexusArtifactWebhookDeliveryEnabled is retained for the legacy direct-import
// fallback helper. Production task upload/result paths no longer call that
// helper; they emit request_events for event-consumer instead.
func (l *TaskArtifactLogic) nexusArtifactWebhookDeliveryEnabled() bool {
	if l == nil || l.svcCtx == nil || !webhookWorkerEnabled(l.svcCtx.Conf().Webhook) {
		return false
	}
	ready, _ := svc.NexusWebhookSubscriptionReady(*l.svcCtx.Conf())
	return ready
}

func (l *TaskArtifactLogic) resolveBugAgentNexusContext(bugID, workItemID string) (*model.Bugs, string, error) {
	bugID = strings.TrimSpace(bugID)
	if bugID == "" {
		resolvedBugID, err := l.resolveBugIDByWorkItem(workItemID)
		if err != nil {
			return nil, "", err
		}
		bugID = resolvedBugID
	}
	if bugID == "" || l.svcCtx.BugsModel == nil {
		return nil, "", fmt.Errorf("bug context is required")
	}
	bug, err := l.svcCtx.BugsModel.FindOne(l.ctx, bugID)
	if err == model.ErrNotFound {
		return nil, "", fmt.Errorf("bug not found")
	}
	if err != nil {
		return nil, "", err
	}
	spaceID, err := resolveCanonicalBugSpaceForBug(l.ctx, l.svcCtx, bug)
	if err != nil {
		return nil, "", err
	}
	return bug, spaceID, nil
}

func (l *TaskArtifactLogic) bugAgentFinalNexusLinks(bugID, workItemID string) []nexus.MaterialImportLink {
	seen := map[string]bool{}
	links := make([]nexus.MaterialImportLink, 0, 2)
	addTicket := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		links = append(links, requirementNexusTicketLink(id))
	}

	bugID = strings.TrimSpace(bugID)
	workItemID = strings.TrimSpace(workItemID)
	addTicket(bugID)
	if l != nil && l.svcCtx != nil && l.svcCtx.BugWorkItemsModel != nil && bugID != "" {
		workItemIDs, err := l.svcCtx.BugWorkItemsModel.FindWorkItemIDs(l.ctx, bugID)
		if err != nil {
			logx.WithContext(l.ctx).Errorf("[artifact/nexus] resolve bug work items failed bug_id=%s err=%v", bugID, err)
		} else {
			for _, id := range workItemIDs {
				addTicket(id)
			}
		}
	}
	addTicket(workItemID)
	return links
}

func bugAgentFinalMaterialSlug(parts ...string) string {
	cleaned := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			cleaned = append(cleaned, part)
		}
	}
	raw := strings.Join(cleaned, ":")
	sum := sha256.Sum256([]byte(raw))
	return "bug-agent-final:" + hex.EncodeToString(sum[:])
}

// resolveRefsForUpload runs the image-bed ref-replace pipeline.
func (l *TaskArtifactLogic) resolveRefsForUpload(
	req types.UploadArtifactRequest,
	taskID, spaceID, format string,
	body []byte,
	primaryFileName string,
) ([]types.ReferencedArtifact, string, []byte, error) {
	workDir := strings.TrimSpace(req.WorkDir)
	rawMaterials := strings.TrimSpace(req.InputMaterials)
	if workDir == "" && rawMaterials == "" {
		return nil, "", nil, nil
	}
	if !isTextLikeFormat(format) {
		return nil, "", nil, nil
	}
	materials, err := ParseInputMaterialsJSON(rawMaterials)
	if err != nil {
		return nil, "", nil, err
	}
	materials.WorkDir = workDir
	resolver := NewArtifactRefResolver(
		l.ctx, l.svcCtx,
		strings.TrimSpace(taskID),
		spaceID,
		strings.TrimSpace(l.imageBedEnv()),
		workDir,
		primaryFileName,
		materials,
	)
	refs := resolver.ExtractLocalRefs(body, format)
	if len(refs) == 0 {
		return nil, "", nil, nil
	}
	resolved, err := resolver.Resolve(refs)
	if err != nil {
		return nil, "", nil, err
	}
	refPayload := make([]types.ReferencedArtifact, 0, len(resolved))
	foundCount, skippedCount := 0, 0
	for _, r := range resolved {
		refPayload = append(refPayload, types.ReferencedArtifact{
			OriginalPath:   r.OriginalPath,
			Found:          r.Found,
			Skipped:        r.Skipped,
			SkipReason:     r.SkipReason,
			ArtifactID:     r.ArtifactID,
			PublicURL:      r.PublicURL,
			ObjectKey:      r.ObjectKey,
			MimeType:       r.MimeType,
			SizeBytes:      r.SizeBytes,
			ChecksumSHA256: r.ChecksumSHA256,
		})
		if r.Found {
			foundCount++
		}
		if r.Skipped {
			skippedCount++
		}
	}
	resolvedBody := resolver.Apply(body, resolved)
	note := fmt.Sprintf("replaced %d local refs", foundCount)
	if skippedCount > 0 {
		note = fmt.Sprintf("%s; %d skipped", note, skippedCount)
	}
	return refPayload, note, resolvedBody, nil
}

func (l *TaskArtifactLogic) imageBedEnv() string {
	if l.svcCtx == nil {
		return "dev"
	}
	if env := strings.TrimSpace(l.svcCtx.Conf().ImageBed.UploadEnv); env != "" {
		return env
	}
	return "dev"
}

func isTextLikeFormat(format string) bool {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "markdown", "html", "text", "":
		return true
	}
	return false
}

func (l *TaskArtifactLogic) resolveTaskArtifactCreatedBy(taskID string) string {
	if l.svcCtx.RequirementTasksModel == nil || strings.TrimSpace(taskID) == "" {
		return ""
	}
	row, err := l.svcCtx.RequirementTasksModel.FindOne(l.ctx, strings.TrimSpace(taskID))
	if err != nil || row == nil {
		return ""
	}
	return taskArtifactProducerUserID(row.Extra, row.CreatedBy)
}

func (l *TaskArtifactLogic) ListByTask(taskID string) (*types.TaskArtifactsListResponse, error) {
	if l.svcCtx.TaskRepo == nil || l.svcCtx.TaskArtifactRepo == nil {
		return nil, repo.ErrTaskRepositoryNotConfigured
	}
	task, err := l.svcCtx.TaskRepo.Get(l.ctx, taskID)
	if err != nil {
		return nil, err
	}
	records, err := l.svcCtx.TaskArtifactRepo.ListByTask(l.ctx, taskID)
	if err != nil {
		return nil, err
	}
	resp := &types.TaskArtifactsListResponse{Artifacts: artifactRecordsToData(records, false)}
	if len(records) == 0 {
		resp.LegacyResultText = task.ResultText
	}
	return resp, nil
}

func (l *TaskArtifactLogic) ListByNode(nodeID string) (*types.NodeArtifactsListResponse, error) {
	if l.svcCtx.TaskArtifactRepo == nil {
		return nil, repo.ErrTaskRepositoryNotConfigured
	}
	records, err := l.svcCtx.TaskArtifactRepo.ListByNode(l.ctx, nodeID)
	if err != nil {
		return nil, err
	}
	return &types.NodeArtifactsListResponse{Artifacts: artifactRecordsToData(records, true)}, nil
}

func (l *TaskArtifactLogic) signTaskArtifactURL(objectKey string) string {
	objectKey = strings.TrimSpace(objectKey)
	if l == nil || l.svcCtx == nil || l.svcCtx.StorageClient == nil || objectKey == "" {
		return ""
	}
	ttl := l.svcCtx.Conf().ObjectStorage.SignURLTTLSeconds
	if ttl <= 0 {
		ttl = 3600
	}
	url, err := l.svcCtx.StorageClient.SignURL(l.ctx, objectKey, normalizeArtifactTTL(ttl))
	if err != nil {
		logx.WithContext(l.ctx).Errorf("artifact_webhook: sign artifact url failed object_key=%s err=%v", objectKey, err)
		return ""
	}
	return strings.TrimSpace(url)
}

func (l *TaskArtifactLogic) SignURL(taskID, artifactID string, ttl int) (*types.ArtifactURLResponse, error) {
	record, err := l.findTaskArtifact(taskID, artifactID)
	if err != nil {
		return nil, err
	}
	if _, err := enforceMissionArtifactRead(l.ctx, l.svcCtx, record); err != nil {
		return nil, err
	}
	ttl = normalizeArtifactTTL(ttl)
	url, err := l.svcCtx.StorageClient.SignURL(l.ctx, record.ObjectKey, ttl)
	if err != nil {
		return nil, err
	}
	return &types.ArtifactURLResponse{ArtifactID: record.ID, FileName: record.FileName, Format: record.Format, MimeType: record.MimeType, PresignedURL: url, ExpiresAt: time.Now().Add(time.Duration(ttl) * time.Second).Unix()}, nil
}

func (l *TaskArtifactLogic) Content(taskID, artifactID string) (repo.ArtifactRecord, []byte, error) {
	record, err := l.findTaskArtifact(taskID, artifactID)
	if err != nil {
		return repo.ArtifactRecord{}, nil, err
	}
	if _, err := enforceMissionArtifactRead(l.ctx, l.svcCtx, record); err != nil {
		return repo.ArtifactRecord{}, nil, err
	}
	body, err := l.svcCtx.StorageClient.Get(l.ctx, record.ObjectKey)
	return record, body, err
}

func (l *TaskArtifactLogic) ContentByArtifactID(artifactID string) (repo.ArtifactRecord, []byte, error) {
	record, err := l.findArtifact(artifactID)
	if err != nil {
		return repo.ArtifactRecord{}, nil, err
	}
	if _, err := enforceMissionArtifactRead(l.ctx, l.svcCtx, record); err != nil {
		return repo.ArtifactRecord{}, nil, err
	}
	body, err := l.svcCtx.StorageClient.Get(l.ctx, record.ObjectKey)
	return record, body, err
}

func (l *TaskArtifactLogic) ContentByFileName(taskID, fileName string) (repo.ArtifactRecord, []byte, error) {
	record, err := l.findTaskArtifactByFileName(taskID, fileName)
	if err != nil {
		return repo.ArtifactRecord{}, nil, err
	}
	if _, err := enforceMissionArtifactRead(l.ctx, l.svcCtx, record); err != nil {
		return repo.ArtifactRecord{}, nil, err
	}
	body, err := l.svcCtx.StorageClient.Get(l.ctx, record.ObjectKey)
	return record, body, err
}

func (l *TaskArtifactLogic) findTaskArtifactByFileName(taskID, fileName string) (repo.ArtifactRecord, error) {
	if l.svcCtx.TaskArtifactRepo == nil || l.svcCtx.StorageClient == nil {
		return repo.ArtifactRecord{}, repo.ErrTaskRepositoryNotConfigured
	}
	taskID = strings.TrimSpace(taskID)
	fileName = strings.TrimSpace(fileName)
	if taskID == "" {
		return repo.ArtifactRecord{}, fmt.Errorf("task_id is required")
	}
	if fileName == "" {
		return repo.ArtifactRecord{}, fmt.Errorf("file_name is required")
	}
	candidates := artifactFileNameCandidates(fileName)
	records, err := l.svcCtx.TaskArtifactRepo.ListByTaskAndFileNames(l.ctx, taskID, candidates)
	if err != nil {
		return repo.ArtifactRecord{}, err
	}
	record, ok := pickArtifactRecordByFileName(records, fileName)
	if !ok {
		return repo.ArtifactRecord{}, repo.ErrTaskNotFound
	}
	return record, nil
}

func (l *TaskArtifactLogic) Resolve(taskID string, fileNames []string) (*types.ResolveArtifactRefsResponse, error) {
	if l.svcCtx.TaskArtifactRepo == nil || l.svcCtx.StorageClient == nil {
		return nil, repo.ErrTaskRepositoryNotConfigured
	}
	fileNames = compactStrings(fileNames)
	records, err := l.svcCtx.TaskArtifactRepo.ListByTaskAndFileNames(l.ctx, taskID, fileNames)
	if err != nil {
		return nil, err
	}
	byName := make(map[string]repo.ArtifactRecord, len(records))
	for _, record := range records {
		byName[record.FileName] = record
	}
	ttl := normalizeArtifactTTL(0)
	resolved := make([]types.ResolvedArtifactRef, 0, len(fileNames))
	for _, fileName := range fileNames {
		item := types.ResolvedArtifactRef{FileName: fileName}
		if record, ok := byName[fileName]; ok {
			if _, err := enforceMissionArtifactRead(l.ctx, l.svcCtx, record); err != nil {
				return nil, err
			}
			url, err := l.svcCtx.StorageClient.SignURL(l.ctx, record.ObjectKey, ttl)
			if err != nil {
				return nil, err
			}
			item.Found = true
			item.ArtifactID = record.ID
			item.PresignedURL = url
			item.ExpiresAt = time.Now().Add(time.Duration(ttl) * time.Second).Unix()
		}
		resolved = append(resolved, item)
	}
	return &types.ResolveArtifactRefsResponse{Resolved: resolved}, nil
}

func (l *TaskArtifactLogic) PatchContent(taskID, artifactID string, req types.PatchArtifactRequest) (*types.PatchArtifactResponse, error) {
	if l.svcCtx.TaskArtifactRepo == nil || l.svcCtx.StorageClient == nil {
		return nil, repo.ErrTaskRepositoryNotConfigured
	}
	req.Format = strings.ToLower(strings.TrimSpace(req.Format))
	if req.Format == "" {
		req.Format = "markdown"
	}
	if !isTextLikeFormat(req.Format) {
		return nil, fmt.Errorf("patch only supports text formats (markdown/html/text)")
	}
	if len(req.Content) > maxArtifactBytes {
		return nil, fmt.Errorf("content size exceeds %s", maxArtifactBytesMessage)
	}
	record, err := l.findTaskArtifact(taskID, artifactID)
	if err != nil {
		return nil, err
	}
	missionID, err := l.artifactRecordMission(record)
	if err != nil {
		return nil, err
	}
	if missionID != "" {
		if l.svcCtx.MissionsModel == nil {
			return nil, fmt.Errorf("missions model not configured")
		}
		mission, err := l.svcCtx.MissionsModel.FindOne(l.ctx, missionID)
		if err != nil {
			return nil, err
		}
		if mission.TaskType == "acceptance" {
			if strings.TrimSpace(record.TaskID) != strings.TrimSpace(taskID) {
				return nil, ErrMissionPermissionDenied
			}
			return NewMissionArtifactService(l.ctx, l.svcCtx).Patch(missionID, artifactID, req)
		}
	}
	_, mimeType, err := normalizeArtifactFormat(req.Format, nil)
	if err != nil {
		return nil, err
	}
	body := []byte(req.Content)
	objectInfo, err := l.svcCtx.StorageClient.Put(l.ctx, storage.PutObjectInput{
		Key:         record.ObjectKey,
		ContentType: mimeType,
		Body:        body,
	})
	if err != nil {
		return nil, err
	}
	artifactPublicURL := l.signTaskArtifactURL(objectInfo.Key)
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = record.Title
	}
	updated, err := l.svcCtx.TaskArtifactRepo.ReplaceContent(l.ctx, artifactID, repo.CreateArtifactInput{
		TaskID:            record.TaskID,
		RequirementNodeID: record.RequirementNodeID,
		Format:            req.Format,
		MimeType:          mimeType,
		FileName:          record.FileName,
		Title:             title,
		CreatedBy:         record.CreatedBy,
		Object:            objectInfo,
		ArtifactURL:       artifactPublicURL,
		DownloadURL:       artifactPublicURL,
		SourceURL:         artifactPublicURL,
	})
	if err != nil {
		return nil, err
	}
	return &types.PatchArtifactResponse{
		ArtifactID:     updated.ID,
		FileName:       updated.FileName,
		Format:         updated.Format,
		MimeType:       updated.MimeType,
		SizeBytes:      updated.SizeBytes,
		ChecksumSHA256: updated.ChecksumSHA256,
		UpdatedAt:      updated.UpdatedAt,
	}, nil
}

func (l *TaskArtifactLogic) DeleteByRequirement(requirementID, artifactID string) (*types.DeleteResponse, error) {
	if l.svcCtx.TaskArtifactRepo == nil {
		return nil, repo.ErrTaskRepositoryNotConfigured
	}
	requirementID = strings.TrimSpace(requirementID)
	artifactID = strings.TrimSpace(artifactID)
	if requirementID == "" {
		return nil, fmt.Errorf("requirement id is required")
	}
	if artifactID == "" {
		return nil, fmt.Errorf("artifact_id is required")
	}
	record, err := l.svcCtx.TaskArtifactRepo.Find(l.ctx, artifactID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(record.RequirementNodeID) == "" {
		if strings.TrimSpace(record.RequirementID) != requirementID || strings.TrimSpace(record.WorkItemID) != "" || strings.TrimSpace(record.TaskID) != "" {
			return nil, fmt.Errorf("artifact outside requirement")
		}
		actorUserID := taskArtifactActorUserID(l.ctx)
		if actorUserID == "" || (actorUserID != strings.TrimSpace(record.CreatedBy) && !IsAdminFromCtx(l.ctx)) {
			return nil, ErrPermRequirementDocumentDelete
		}
		projectID := ""
		if l.svcCtx.RequirementsModel != nil {
			if requirement, err := l.svcCtx.RequirementsModel.FindOne(l.ctx, requirementID); err == nil && requirement != nil {
				projectID = strings.TrimSpace(requirement.ProjectId.String)
			}
		}
		if err := l.svcCtx.TaskArtifactRepo.Delete(l.ctx, artifactID, actorUserID, repo.ArtifactWebhookContext{
			RequirementID: requirementID, ProjectID: projectID,
		}); err != nil {
			return nil, err
		}
		return &types.DeleteResponse{ID: artifactID, Message: "deleted successfully"}, nil
	}
	if l.svcCtx.RequirementNodesModel == nil {
		return nil, repo.ErrTaskRepositoryNotConfigured
	}
	node, err := l.svcCtx.RequirementNodesModel.FindOne(l.ctx, record.RequirementNodeID)
	if err != nil {
		if err == model.ErrNotFound {
			return nil, fmt.Errorf("document node not found")
		}
		return nil, err
	}
	if node == nil || strings.TrimSpace(node.RequirementId) != requirementID {
		return nil, fmt.Errorf("artifact outside requirement")
	}
	actorUserID := taskArtifactActorUserID(l.ctx)
	isNodeAssignee := scheduleContainsAssignee(schedulesFromNode(node), node, actorUserID)
	artifactCreatorUserID := strings.TrimSpace(record.CreatedBy)
	if actorUserID == "" || (!isNodeAssignee && actorUserID != artifactCreatorUserID) {
		return nil, ErrPermArtifactDelete
	}
	if err := l.svcCtx.TaskArtifactRepo.Delete(l.ctx, artifactID, actorUserID); err != nil {
		return nil, err
	}
	if strings.EqualFold(strings.TrimSpace(record.ArtifactType), "FINAL") {
		l.enqueueTaskProgressFinalArtifact(record.WorkItemID)
	}
	return &types.DeleteResponse{ID: artifactID, Message: "deleted successfully"}, nil
}

func (l *TaskArtifactLogic) enqueueTaskProgressFinalArtifact(workItemID string) {
	if l == nil || l.svcCtx == nil || l.svcCtx.TaskProgress == nil || strings.TrimSpace(workItemID) == "" {
		return
	}
	if err := l.svcCtx.TaskProgress.EnqueueTrigger(l.ctx, taskprogress.TriggerInput{
		WorkItemID: strings.TrimSpace(workItemID), TriggerType: taskprogress.TriggerWorkItemFieldChanged,
		Operation: "NONE", ChangedFields: []string{"FINAL_ARTIFACT"},
	}); err != nil {
		logx.WithContext(l.ctx).Errorf("TaskProgress final artifact trigger enqueue failed work_item_id=%s: %v", workItemID, err)
	}
}

func taskArtifactActorUserID(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if v, ok := ctx.Value(ctxkey.UserIDKey).(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

func artifactFileNameCandidates(fileName string) []string {
	trimmed := strings.Trim(strings.ReplaceAll(strings.TrimSpace(fileName), "\\", "/"), "/")
	for strings.HasPrefix(trimmed, "./") {
		trimmed = strings.TrimPrefix(trimmed, "./")
	}
	if trimmed == "" {
		return nil
	}
	base := path.Base(trimmed)
	if base == "." || base == "/" || base == trimmed {
		return []string{trimmed}
	}
	return []string{trimmed, base}
}

func pickArtifactRecordByFileName(records []repo.ArtifactRecord, fileName string) (repo.ArtifactRecord, bool) {
	candidates := artifactFileNameCandidates(fileName)
	for _, candidate := range candidates {
		for _, record := range records {
			if record.FileName == candidate {
				return record, true
			}
		}
	}
	return repo.ArtifactRecord{}, false
}

func (l *TaskArtifactLogic) findTaskArtifact(taskID, artifactID string) (repo.ArtifactRecord, error) {
	if l.svcCtx.TaskArtifactRepo == nil || l.svcCtx.StorageClient == nil {
		return repo.ArtifactRecord{}, repo.ErrTaskRepositoryNotConfigured
	}
	taskID = strings.TrimSpace(taskID)
	record, err := l.svcCtx.TaskArtifactRepo.Find(l.ctx, artifactID)
	if err != nil {
		return repo.ArtifactRecord{}, err
	}
	if record.TaskID != taskID && !l.taskReferencesArtifact(taskID, artifactID) {
		return repo.ArtifactRecord{}, repo.ErrTaskNotFound
	}
	return record, nil
}

func (l *TaskArtifactLogic) findArtifact(artifactID string) (repo.ArtifactRecord, error) {
	if l.svcCtx.TaskArtifactRepo == nil || l.svcCtx.StorageClient == nil {
		return repo.ArtifactRecord{}, repo.ErrTaskRepositoryNotConfigured
	}
	artifactID = strings.TrimSpace(artifactID)
	if artifactID == "" {
		return repo.ArtifactRecord{}, fmt.Errorf("artifact_id is required")
	}
	return l.svcCtx.TaskArtifactRepo.Find(l.ctx, artifactID)
}

func (l *TaskArtifactLogic) taskReferencesArtifact(taskID, artifactID string) bool {
	if strings.TrimSpace(taskID) == "" || strings.TrimSpace(artifactID) == "" || l.svcCtx.TaskRepo == nil {
		return false
	}
	task, err := l.svcCtx.TaskRepo.Get(l.ctx, taskID)
	if err != nil {
		return false
	}
	for _, id := range task.InputMaterialIDs {
		if strings.TrimSpace(id) == artifactID {
			return true
		}
	}
	return false
}

func artifactRecordsToData(records []repo.ArtifactRecord, includeTaskID bool) []types.TaskArtifactData {
	out := make([]types.TaskArtifactData, 0, len(records))
	for _, record := range records {
		item := types.TaskArtifactData{
			ArtifactID:     record.ID,
			FileName:       record.FileName,
			Format:         record.Format,
			MimeType:       record.MimeType,
			Title:          record.Title,
			SizeBytes:      record.SizeBytes,
			ChecksumSHA256: record.ChecksumSHA256,
			CreatedAt:      record.CreatedAt,
			CreatedBy:      record.CreatedBy,
			ArtifactKind:   record.ArtifactKind,
			SourceURL:      record.SourceURL,
		}
		if includeTaskID {
			item.TaskID = record.TaskID
		}
		out = append(out, item)
	}
	return out
}

func taskArtifactProducerUserID(extraText string, createdBy sql.NullString) string {
	if userID := taskArtifactAssigneeUserIDFromExtra(extraText); userID != "" {
		return userID
	}
	if createdBy.Valid {
		return strings.TrimSpace(createdBy.String)
	}
	return ""
}

func taskArtifactAssigneeUserIDFromExtra(extraText string) string {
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

func normalizeArtifactFormat(format string, header *multipart.FileHeader) (string, string, error) {
	format = strings.ToLower(strings.TrimSpace(format))
	switch format {
	case "markdown":
		return "markdown", "text/markdown", nil
	case "html":
		return "html", "text/html", nil
	case "json":
		return "json", "application/json", nil
	case "text":
		return "text", "text/plain", nil
	case "pdf":
		return "pdf", "application/pdf", nil
	case "image":
		return "image", "application/octet-stream", nil
	case "binary", "":
		// Auto-detect from the uploaded file via http.DetectContentType.
		// Ref-replace uses this same mime to verify policy.
		mime := "application/octet-stream"
		if header != nil {
			if f, err := header.Open(); err == nil {
				defer f.Close()
				peek := make([]byte, 512)
				if n, _ := io.ReadFull(io.LimitReader(f, 512), peek); n > 0 {
					mime = http.DetectContentType(peek[:n])
				}
			}
		}
		// http.DetectContentType can't distinguish Office formats (docx/xlsx/pptx)
		// from generic zip — use file extension as a stronger signal.
		ext := ""
		if header != nil {
			ext = strings.ToLower(strings.TrimPrefix(path.Ext(header.Filename), "."))
		}
		detected := extToArtifactFormat(ext)
		if detected == "" {
			detected = mimeToArtifactFormat(mime)
		}
		return detected, mime, nil
	}
	return "", "", fmt.Errorf("unsupported artifact format: %q", format)
}

// extToArtifactFormat maps file extension to format. Returns "" when unknown.
// Takes priority over mime detection for ambiguous types (e.g. docx = zip bytes).
func extToArtifactFormat(ext string) string {
	switch ext {
	case "md", "markdown":
		return "markdown"
	case "html", "htm":
		return "html"
	case "json":
		return "json"
	case "txt":
		return "text"
	case "pdf":
		return "pdf"
	case "png", "jpg", "jpeg", "gif", "webp", "bmp", "svg", "ico", "tiff":
		return "image"
	case "doc", "docx", "odt":
		return "word"
	case "xls", "xlsx", "ods", "csv":
		return "excel"
	case "ppt", "pptx", "odp":
		return "ppt"
	case "zip", "rar", "7z", "tar", "gz", "tgz":
		return "archive"
	case "mp4", "mov", "avi", "webm", "mkv":
		return "video"
	case "mp3", "wav", "ogg", "m4a", "flac":
		return "audio"
	}
	return ""
}

func mimeToArtifactFormat(mime string) string {
	mime = strings.SplitN(mime, ";", 2)[0]
	mime = strings.TrimSpace(strings.ToLower(mime))
	switch mime {
	case "text/markdown", "text/x-markdown":
		return "markdown"
	case "text/html":
		return "html"
	case "application/json":
		return "json"
	case "text/plain", "text/csv":
		return "text"
	case "application/pdf":
		return "pdf"
	// Word
	case "application/msword",
		"application/vnd.openxmlformats-officedocument.wordprocessingml.document",
		"application/vnd.oasis.opendocument.text":
		return "word"
	// Excel
	case "application/vnd.ms-excel",
		"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
		"application/vnd.oasis.opendocument.spreadsheet":
		return "excel"
	// PowerPoint
	case "application/vnd.ms-powerpoint",
		"application/vnd.openxmlformats-officedocument.presentationml.presentation",
		"application/vnd.oasis.opendocument.presentation":
		return "ppt"
	// Archive
	case "application/zip", "application/x-rar-compressed", "application/x-7z-compressed",
		"application/x-tar", "application/gzip":
		return "archive"
	// Video
	case "video/mp4", "video/quicktime", "video/x-msvideo", "video/webm":
		return "video"
	// Audio
	case "audio/mpeg", "audio/wav", "audio/ogg", "audio/mp4":
		return "audio"
	}
	if strings.HasPrefix(mime, "image/") {
		return "image"
	}
	return "binary"
}

func artifactExtension(format string) string {
	switch format {
	case "markdown":
		return "md"
	case "html":
		return "html"
	case "binary":
		return "bin"
	}
	return format
}

func normalizeArtifactTTL(ttl int) int {
	if ttl <= 0 {
		return 300
	}
	if ttl > 3600 {
		return 3600
	}
	return ttl
}
