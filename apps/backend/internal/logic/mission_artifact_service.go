package logic

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"path"
	"strings"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/storage"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

// MissionArtifactService 只服务 /api/missions/:id/artifacts*。
// 人工物料写 artifacts_owner_bindings；Agent 产物只通过 task_owner_bindings 间接归属。
// 不调用 UploadWithRefs，避免卷入 node_id / work_item 的历史链路。
type MissionArtifactService struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewMissionArtifactService(ctx context.Context, svcCtx *svc.ServiceContext) *MissionArtifactService {
	return &MissionArtifactService{ctx: ctx, svcCtx: svcCtx}
}

func (s *MissionArtifactService) List(missionID string, query types.ListMissionArtifactsQuery) (*types.RequirementArtifactsListResponse, error) {
	if s.svcCtx == nil || s.svcCtx.TaskArtifactsModel == nil || s.svcCtx.ArtifactOwnerBindingModel == nil || s.svcCtx.TaskOwnerBindingModel == nil {
		return nil, fmt.Errorf("mission artifact dependencies not configured")
	}
	if err := s.ensureMissionReadable(missionID); err != nil {
		return nil, err
	}
	artifactType := normalizeRequirementArtifactTypeQuery(query.ArtifactType)
	if artifactType != "" && !isSupportedRequirementArtifactType(artifactType) {
		return nil, fmt.Errorf("%w: unsupported artifact_type: %q", ErrMissionInvalidInput, query.ArtifactType)
	}

	// 1) 人工直传：artifacts_owner_bindings(owner_type=mission) -> task_artifacts.id
	humanIDs, err := s.svcCtx.ArtifactOwnerBindingModel.ListArtifactIDsByOwner(s.ctx, taskOwnerTypeMission, missionID)
	if err != nil {
		return nil, err
	}
	humanRows, err := s.svcCtx.TaskArtifactsModel.FindActiveByIDs(s.ctx, humanIDs)
	if err != nil {
		return nil, err
	}

	// 2) Agent 产物：task_owner_bindings -> task_artifacts.task_id
	// 只读历史表，不回写 artifacts_owner_bindings，也不改 Agent 上传逻辑。
	taskIDs, err := s.svcCtx.TaskOwnerBindingModel.ListTaskIDsByOwner(s.ctx, taskOwnerTypeMission, missionID)
	if err != nil {
		return nil, err
	}
	agentRows := make([]*model.TaskArtifact, 0)
	for _, taskID := range taskIDs {
		rows, err := s.svcCtx.TaskArtifactsModel.FindActiveByTask(s.ctx, taskID)
		if err != nil {
			return nil, err
		}
		agentRows = append(agentRows, rows...)
	}

	merged := mergeMissionArtifactRows(humanRows, agentRows)
	return &types.RequirementArtifactsListResponse{Artifacts: taskArtifactsToLifecycleDocumentsOutput(filterMissionArtifactsByType(merged, artifactType))}, nil
}

func (s *MissionArtifactService) Content(missionID, artifactID string) (repo.ArtifactRecord, []byte, error) {
	if s.svcCtx == nil || s.svcCtx.TaskArtifactRepo == nil || s.svcCtx.StorageClient == nil || s.svcCtx.ArtifactOwnerBindingModel == nil {
		return repo.ArtifactRecord{}, nil, fmt.Errorf("mission artifact dependencies not configured")
	}
	if err := s.ensureMissionReadable(missionID); err != nil {
		return repo.ArtifactRecord{}, nil, err
	}
	records, err := s.svcCtx.TaskArtifactRepo.ListByIDs(s.ctx, []string{artifactID})
	if errors.Is(err, repo.ErrTaskNotFound) || err == nil && len(records) == 0 {
		return repo.ArtifactRecord{}, nil, fmt.Errorf("artifact not found")
	}
	if err != nil {
		return repo.ArtifactRecord{}, nil, err
	}
	record := records[0]
	if strings.TrimSpace(record.TaskID) != "" && s.svcCtx.TaskOwnerBindingModel == nil {
		return repo.ArtifactRecord{}, nil, fmt.Errorf("mission artifact task binding dependency not configured")
	}
	owner, err := NewTaskArtifactLogic(s.ctx, s.svcCtx).artifactRecordMission(record)
	if err != nil {
		return repo.ArtifactRecord{}, nil, err
	}
	if owner != missionID {
		return repo.ArtifactRecord{}, nil, ErrMissionPermissionDenied
	}
	body, err := s.svcCtx.StorageClient.Get(s.ctx, record.ObjectKey)
	return record, body, err
}

func (s *MissionArtifactService) Upload(missionID string, req types.UploadArtifactRequest, header *multipart.FileHeader) (*types.UploadTaskArtifactResponse, error) {
	if s.svcCtx == nil || s.svcCtx.TaskArtifactRepo == nil || s.svcCtx.StorageClient == nil || s.svcCtx.ArtifactOwnerBindingModel == nil {
		return nil, fmt.Errorf("mission artifact dependencies not configured")
	}
	writeContext, scoped, err := s.missionWriteContext(missionID, "", true)
	if err != nil {
		return nil, err
	}
	artifactType, err := normalizeWritableArtifactType(normalizeRequirementArtifactTypeQuery(req.ArtifactType))
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrMissionInvalidInput, err.Error())
	}
	if header == nil {
		return nil, fmt.Errorf("%w: file is required", ErrMissionInvalidInput)
	}
	format, mimeType, err := normalizeArtifactFormat(strings.TrimSpace(req.Format), header)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrMissionInvalidInput, err.Error())
	}
	if header.Size > maxArtifactBytes {
		return nil, fmt.Errorf("%w: file size exceeds %s", ErrMissionInvalidInput, maxArtifactBytesMessage)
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
		return nil, fmt.Errorf("%w: file size exceeds %s", ErrMissionInvalidInput, maxArtifactBytesMessage)
	}
	fileName := path.Base(strings.TrimSpace(header.Filename))
	if fileName == "." || fileName == "/" || fileName == "" {
		fileName = "artifact." + artifactExtension(format)
	}
	objectKey := storage.MissionArtifactObjectKey("unknown", missionID, fileName)
	if scoped {
		objectKey = acceptanceArtifactObjectKey(objectKey)
	}
	objectInfo, err := s.svcCtx.StorageClient.Put(s.ctx, storage.PutObjectInput{
		Key:         objectKey,
		ContentType: mimeType,
		Body:        body,
	})
	if err != nil {
		return nil, err
	}
	artifactURL := NewTaskArtifactLogic(s.ctx, s.svcCtx).signTaskArtifactURL(objectInfo.Key)
	// task_id 留空：人工上传不属于某次执行任务；归属只写 artifacts_owner_bindings。
	record, err := s.svcCtx.TaskArtifactRepo.Create(writeContext, repo.CreateArtifactInput{
		ArtifactType: artifactType,
		Format:       format,
		MimeType:     mimeType,
		FileName:     fileName,
		Title:        strings.TrimSpace(req.Title),
		CreatedBy:    strings.TrimSpace(s.actorUserID()),
		Object:       objectInfo,
		ArtifactURL:  artifactURL,
		DownloadURL:  artifactURL,
		SourceURL:    artifactURL,
		Extra:        "{}",
	})
	if err != nil {
		if scoped {
			discardRejectedAcceptanceObject(s.ctx, s.svcCtx, objectInfo, err)
		}
		return nil, err
	}
	if !scoped {
		if err := s.bindMissionArtifact(record.ID, missionID); err != nil {
			_ = s.svcCtx.TaskArtifactRepo.Delete(s.ctx, record.ID, strings.TrimSpace(s.actorUserID()))
			return nil, err
		}
	}
	return &types.UploadTaskArtifactResponse{
		ArtifactID:      record.ID,
		StorageObjectID: record.StorageObjectID,
		ObjectKey:       record.ObjectKey,
		FileName:        record.FileName,
		Format:          record.Format,
		MimeType:        record.MimeType,
		SizeBytes:       record.SizeBytes,
		ChecksumSHA256:  record.ChecksumSHA256,
		ArtifactType:    record.ArtifactType,
	}, nil
}

func (s *MissionArtifactService) CreateLink(missionID string, req types.CreateMissionArtifactLinkRequest) (*types.LifecycleDocumentOutput, error) {
	if s.svcCtx == nil || s.svcCtx.TaskArtifactRepo == nil || s.svcCtx.ArtifactOwnerBindingModel == nil {
		return nil, fmt.Errorf("mission artifact dependencies not configured")
	}
	writeContext, scoped, err := s.missionWriteContext(missionID, "", true)
	if err != nil {
		return nil, err
	}
	artifactType, err := normalizeWritableArtifactType(normalizeRequirementArtifactTypeQuery(req.ArtifactType))
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrMissionInvalidInput, err.Error())
	}
	sourceURL, parsedURL, err := normalizeRequirementArtifactLinkURL(req.URL)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrMissionInvalidInput, err.Error())
	}
	title := strings.TrimSpace(req.Title)
	if len(title) > 512 {
		return nil, fmt.Errorf("%w: title exceeds 512 characters", ErrMissionInvalidInput)
	}
	if title == "" {
		title = parsedURL.Hostname()
	}
	creator, ok := s.svcCtx.TaskArtifactRepo.(repo.TaskArtifactLinkCreator)
	if !ok {
		return nil, fmt.Errorf("artifact link creation unavailable")
	}
	record, err := creator.CreateLink(writeContext, repo.CreateLinkArtifactInput{
		ArtifactType: artifactType,
		Title:        title,
		SourceURL:    sourceURL,
		CreatedBy:    strings.TrimSpace(s.actorUserID()),
	})
	if err != nil {
		return nil, err
	}
	if !scoped {
		if err := s.bindMissionArtifact(record.ID, missionID); err != nil {
			_ = s.svcCtx.TaskArtifactRepo.Delete(s.ctx, record.ID, strings.TrimSpace(s.actorUserID()))
			return nil, err
		}
	}
	output := artifactRecordsToLifecycleDocuments([]repo.ArtifactRecord{record})
	if len(output) == 0 {
		return nil, fmt.Errorf("artifact link creation failed")
	}
	return &output[0], nil
}

func (s *MissionArtifactService) Patch(missionID, artifactID string, req types.PatchArtifactRequest) (*types.PatchArtifactResponse, error) {
	if s.svcCtx == nil || s.svcCtx.TaskArtifactRepo == nil || s.svcCtx.StorageClient == nil || s.svcCtx.ArtifactOwnerBindingModel == nil {
		return nil, fmt.Errorf("mission artifact dependencies not configured")
	}
	writeContext, scoped, err := s.missionWriteContext(missionID, "", false, artifactID)
	if err != nil {
		return nil, err
	}
	record, err := s.svcCtx.TaskArtifactRepo.Find(s.ctx, artifactID)
	if err != nil {
		if err == repo.ErrTaskNotFound {
			return nil, fmt.Errorf("artifact not found")
		}
		return nil, err
	}
	if err := s.ensureMissionArtifactAccessible(record, missionID); err != nil {
		return nil, err
	}
	if scoped && strings.TrimSpace(record.TaskID) != "" {
		writeContext, _, err = s.missionWriteContext(missionID, record.TaskID, false, artifactID)
		if err != nil {
			return nil, err
		}
	}
	if strings.EqualFold(strings.TrimSpace(record.ArtifactKind), types.ArtifactKindLink) {
		return nil, fmt.Errorf("%w: link artifact content is immutable", ErrMissionInvalidInput)
	}
	req.Format = strings.ToLower(strings.TrimSpace(req.Format))
	if req.Format == "" {
		req.Format = "markdown"
	}
	if !isTextLikeFormat(req.Format) {
		return nil, fmt.Errorf("%w: patch only supports text formats (markdown/html/text)", ErrMissionInvalidInput)
	}
	if len(req.Content) > maxArtifactBytes {
		return nil, fmt.Errorf("%w: content size exceeds %s", ErrMissionInvalidInput, maxArtifactBytesMessage)
	}
	_, mimeType, err := normalizeArtifactFormat(req.Format, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrMissionInvalidInput, err.Error())
	}
	objectKey := record.ObjectKey
	if scoped {
		fileName := firstNonEmpty(strings.TrimSpace(record.FileName), "artifact."+artifactExtension(req.Format))
		objectKey = acceptanceArtifactObjectKey(storage.MissionArtifactObjectKey("unknown", missionID, fileName))
	}
	objectInfo, err := s.svcCtx.StorageClient.Put(s.ctx, storage.PutObjectInput{
		Key:         objectKey,
		ContentType: mimeType,
		Body:        []byte(req.Content),
	})
	if err != nil {
		return nil, err
	}
	artifactURL := NewTaskArtifactLogic(s.ctx, s.svcCtx).signTaskArtifactURL(objectInfo.Key)
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = strings.TrimSpace(record.Title)
	}
	updated, err := s.svcCtx.TaskArtifactRepo.ReplaceContent(writeContext, artifactID, repo.CreateArtifactInput{
		TaskID:            strings.TrimSpace(record.TaskID),
		RequirementNodeID: strings.TrimSpace(record.RequirementNodeID),
		WorkItemID:        strings.TrimSpace(record.WorkItemID),
		ArtifactType:      strings.TrimSpace(record.ArtifactType),
		Format:            req.Format,
		MimeType:          mimeType,
		FileName:          strings.TrimSpace(record.FileName),
		Title:             title,
		CreatedBy:         strings.TrimSpace(record.CreatedBy),
		Object:            objectInfo,
		ArtifactURL:       artifactURL,
		DownloadURL:       artifactURL,
		SourceURL:         artifactURL,
		Extra:             firstNonEmpty(strings.TrimSpace(record.Extra), "{}"),
	})
	if err != nil {
		if scoped {
			discardRejectedAcceptanceObject(s.ctx, s.svcCtx, objectInfo, err)
		}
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

func (s *MissionArtifactService) Delete(missionID, artifactID string) error {
	if s.svcCtx == nil || s.svcCtx.TaskArtifactRepo == nil || s.svcCtx.ArtifactOwnerBindingModel == nil {
		return fmt.Errorf("mission artifact dependencies not configured")
	}
	writeContext, scoped, err := s.missionWriteContext(missionID, "", false, artifactID)
	if err != nil {
		return err
	}
	record, err := s.svcCtx.TaskArtifactRepo.Find(s.ctx, artifactID)
	if err != nil {
		if err == repo.ErrTaskNotFound {
			return fmt.Errorf("artifact not found")
		}
		return err
	}
	if err := s.ensureMissionArtifactAccessible(record, missionID); err != nil {
		return err
	}
	if scoped && strings.TrimSpace(record.TaskID) != "" {
		writeContext, _, err = s.missionWriteContext(missionID, record.TaskID, false, artifactID)
		if err != nil {
			return err
		}
	}
	return s.svcCtx.TaskArtifactRepo.Delete(writeContext, artifactID, strings.TrimSpace(s.actorUserID()))
}

func (s *MissionArtifactService) ensureMissionReadable(missionID string) error {
	return ensureMissionReadable(s.ctx, s.svcCtx, missionID)
}

func (s *MissionArtifactService) actorUserID() string {
	userID, _ := GetUserIDFromCtx(s.ctx)
	return strings.TrimSpace(userID)
}

func filterMissionArtifactsByType(rows []*model.TaskArtifact, artifactType string) []*model.TaskArtifact {
	artifactType = strings.TrimSpace(artifactType)
	if artifactType == "" {
		return rows
	}
	upperType := strings.ToUpper(artifactType)
	filtered := make([]*model.TaskArtifact, 0, len(rows))
	for _, row := range rows {
		if row == nil {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(row.ArtifactType), upperType) {
			filtered = append(filtered, row)
		}
	}
	return filtered
}

// mergeMissionArtifactRows 合并人工物料与 Agent 产物，按 id 去重，人工记录优先保留。
func mergeMissionArtifactRows(humanRows, agentRows []*model.TaskArtifact) []*model.TaskArtifact {
	out := make([]*model.TaskArtifact, 0, len(humanRows)+len(agentRows))
	seen := make(map[string]struct{}, len(humanRows)+len(agentRows))
	appendUnique := func(rows []*model.TaskArtifact) {
		for _, row := range rows {
			if row == nil {
				continue
			}
			id := strings.TrimSpace(row.Id)
			if id == "" {
				continue
			}
			if _, ok := seen[id]; ok {
				continue
			}
			seen[id] = struct{}{}
			out = append(out, row)
		}
	}
	appendUnique(humanRows)
	appendUnique(agentRows)
	return out
}

// bindMissionArtifact 只写物料归属表，不写 task_owner_bindings。
func (s *MissionArtifactService) bindMissionArtifact(artifactID, missionID string) error {
	if s.svcCtx == nil || s.svcCtx.ArtifactOwnerBindingModel == nil {
		return fmt.Errorf("artifact owner binding model not configured")
	}
	artifactID = strings.TrimSpace(artifactID)
	missionID = strings.TrimSpace(missionID)
	if artifactID == "" || missionID == "" {
		return fmt.Errorf("%w: artifact_id and mission_id are required", ErrMissionInvalidInput)
	}
	if err := s.svcCtx.ArtifactOwnerBindingModel.EnsureOwner(
		s.ctx,
		artifactID,
		taskOwnerTypeMission,
		missionID,
		strings.TrimSpace(s.actorUserID()),
	); err != nil {
		if err == model.ErrArtifactOwnerBindingConflict {
			return ErrMissionPermissionDenied
		}
		return err
	}
	return nil
}

// ensureMissionArtifactAccessible 人工物料看 artifacts_owner_bindings，
// Agent 产物没有物料归属行，改走 task_id -> task_owner_bindings。
func (s *MissionArtifactService) ensureMissionArtifactAccessible(record repo.ArtifactRecord, missionID string) error {
	if s.svcCtx == nil || s.svcCtx.ArtifactOwnerBindingModel == nil {
		return fmt.Errorf("artifact owner binding model not configured")
	}
	ok, err := s.svcCtx.ArtifactOwnerBindingModel.ExistsOwner(
		s.ctx,
		strings.TrimSpace(record.ID),
		taskOwnerTypeMission,
		strings.TrimSpace(missionID),
	)
	if err != nil {
		return err
	}
	if ok {
		return nil
	}
	taskID := strings.TrimSpace(record.TaskID)
	if taskID == "" || s.svcCtx.TaskOwnerBindingModel == nil {
		return ErrMissionPermissionDenied
	}
	owned, err := s.svcCtx.TaskOwnerBindingModel.ExistsOwner(s.ctx, taskID, taskOwnerTypeMission, strings.TrimSpace(missionID))
	if err != nil {
		return err
	}
	if !owned {
		return ErrMissionPermissionDenied
	}
	return nil
}
