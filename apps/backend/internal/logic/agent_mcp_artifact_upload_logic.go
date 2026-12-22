package logic

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/storage"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
)

const (
	// agentArtifactUploadExtraKey 是 storage_objects.extra 里的绑定信息顶层键。
	// complete 只认这份后端写下的绑定，不认客户端重传的任何业务字段。
	agentArtifactUploadExtraKey = "agent_artifact_upload"
	// agentArtifactUploadTTLSeconds：上传地址有效期。对 Linear MCP 的 60 秒有意放宽，
	// 因为我们支持到 100 MiB，60 秒内传完需要约 14 Mbps 上行。补偿手段是 Key 由后端生成、
	// 签名锁死 Content-Type/Content-Length、每用户 DRAFT 有上限。
	agentArtifactUploadTTLSeconds = 300
	// agentArtifactUploadMaxDrafts：每用户未过期 DRAFT 上限。prepare 不走确认卡，
	// 这个上限是"未经用户确认就发放写存储凭证"这件事唯一的量化闸门。
	agentArtifactUploadMaxDrafts = 10
)

var (
	ErrAgentUploadTransportUnsupported = errors.New("object storage cannot issue a presigned upload request")
	ErrAgentUploadNotFound             = errors.New("uploaded object was not found in object storage")
	ErrAgentUploadIntegrityFailed      = errors.New("uploaded object does not match the prepared declaration")
)

var agentArtifactChecksumPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// agentArtifactUploadBinding 是 prepare 阶段由 Backend 写死的绑定信息。
// complete 全程只读这份，客户端无法在两步之间掉包目标工作项、文件名或产物类型。
type agentArtifactUploadBinding struct {
	Version                int    `json:"version,omitempty"`
	TargetType             string `json:"target_type,omitempty"`
	TargetID               string `json:"target_id,omitempty"`
	SpaceID                string `json:"space_id,omitempty"`
	ProjectID              string `json:"project_id,omitempty"`
	WorkItemID             string `json:"work_item_id"`
	RequirementID          string `json:"requirement_id"`
	RequirementNodeID      string `json:"requirement_node_id"`
	ArtifactType           string `json:"artifact_type"`
	FileName               string `json:"file_name"`
	Title                  string `json:"title,omitempty"`
	Format                 string `json:"format"`
	ExpectedContentType    string `json:"expected_content_type"`
	ExpectedSizeBytes      int64  `json:"expected_size_bytes"`
	ExpectedChecksumSHA256 string `json:"expected_checksum_sha256,omitempty"`
	ExpiresAt              string `json:"expires_at"`

	BugAttachment *agentBugAttachmentUpload `json:"bug_attachment,omitempty"`
}

// PrepareArtifactUpload 为一个需求工作项准备单文件直传。
//
// 它属于 write scope 但不产生用户可见 Artifact，因此不走确认卡、不写业务动作审计——
// 真正的用户可见写入发生在 complete。
func (l *AgentMCPLogic) PrepareArtifactUpload(
	workItemID string,
	req types.AgentArtifactUploadPrepareRequest,
) (*types.AgentArtifactUploadPrepareResponse, error) {
	workItemID = strings.TrimSpace(workItemID)
	if workItemID == "" {
		return nil, fmt.Errorf("%w: work_item_id is required", ErrAgentValidation)
	}
	// REQ-3774 A：这里也收 WI-123。但"这个编号不存在"必须并回 OBJECT_NOT_FOUND——
	// 下面 resolveAgentArtifactUploadTarget 对"不存在"与"越权"统一回 OBJECT_NOT_FOUND
	// 来防 ID 探测（设计 16.1），编号入口不能多出一条能区分两者的旁路。
	workItemID, err := l.resolveAgentWorkItemRef(workItemID)
	if err != nil {
		if errors.Is(err, ErrAgentRefNotFound) {
			return nil, ErrAgentArtifactNotFound
		}
		return nil, err
	}

	binding, err := l.resolveAgentArtifactUploadTarget(workItemID)
	if err != nil {
		return nil, err
	}
	binding.TargetType, binding.TargetID = "work_item", workItemID
	return l.prepareAgentArtifactBinding(binding, req)
}

func (l *AgentMCPLogic) prepareAgentArtifactBinding(binding agentArtifactUploadBinding, req types.AgentArtifactUploadPrepareRequest) (*types.AgentArtifactUploadPrepareResponse, error) {
	fileName, format, contentType, artifactType, checksum, err := normalizeAgentArtifactUploadRequest(req)
	if err != nil {
		return nil, err
	}
	if binding.TargetType == "bug" && agentBugScreenshotContentType(fileName) != "" {
		binding.FileName = fileName
		binding.ExpectedSizeBytes = req.SizeBytes
		binding.ExpectedChecksumSHA256 = checksum
		return l.prepareAgentBugAttachment(binding, contentType)
	}

	presigner, err := l.agentArtifactUploadPresigner()
	if err != nil {
		return nil, err
	}
	if err := l.ensureAgentArtifactUploadQuota(); err != nil {
		return nil, err
	}

	now := l.nowFunc()
	uploadID := uuid.NewString()
	expiresAt := now.UTC().Add(agentArtifactUploadTTLSeconds * time.Second)

	spaceID := binding.SpaceID
	if spaceID == "" {
		spaceID = l.resolveAgentArtifactUploadSpace(binding.RequirementID)
	}
	binding.SpaceID = spaceID
	objectKey := storage.AgentArtifactUploadObjectKey(
		spaceID, binding.RequirementID, binding.RequirementNodeID, uploadID, fileName,
	)
	if binding.TargetType != "work_item" {
		objectKey = path.Join("agent-artifact-uploads", spaceID, binding.TargetType, binding.TargetID, uploadID, fileName)
	}

	prepared, err := presigner.PresignPut(l.ctx, storage.PresignPutInput{
		Key:         objectKey,
		ContentType: contentType,
		SizeBytes:   req.SizeBytes,
		TTLSeconds:  agentArtifactUploadTTLSeconds,
	})
	if err != nil {
		return nil, fmt.Errorf("%w: presign upload: %v", ErrAgentArtifactStorageUnavailable, err)
	}

	binding.ArtifactType = artifactType
	binding.FileName = fileName
	binding.Title = strings.TrimSpace(req.Title)
	binding.Format = format
	binding.ExpectedContentType = contentType
	binding.ExpectedSizeBytes = req.SizeBytes
	binding.ExpectedChecksumSHA256 = checksum
	binding.ExpiresAt = expiresAt.Format(time.RFC3339)

	extra, err := json.Marshal(map[string]any{agentArtifactUploadExtraKey: binding})
	if err != nil {
		return nil, err
	}

	// 落 DRAFT 用 PresignPut 回传的最终 Key（已含 BasePath 前缀），
	// complete 阶段按这个 Key 去 HEAD 才找得到对象。
	// created_by 上有指向 users(id) 的外键：空串会直接撞约束，必须按"有值才写"处理。
	// 正常路径上 actor 必然存在（Agent 请求都过认证），这里是防御性的下限。
	actor := l.agentArtifactUploadActor()
	draft := &model.StorageObject{
		Id:          uploadID,
		Provider:    prepared.Provider,
		Bucket:      prepared.Bucket,
		ObjectKey:   prepared.Key,
		ContentType: sql.NullString{String: contentType, Valid: true},
		SizeBytes:   sql.NullInt64{Int64: req.SizeBytes, Valid: true},
		Status:      "DRAFT",
		CreatedBy:   sql.NullString{String: actor, Valid: actor != ""},
		Extra:       string(extra),
	}
	if checksum != "" {
		draft.Checksum = sql.NullString{String: "sha256:" + checksum, Valid: true}
	}
	if err := l.svcCtx.StorageObjectsModel.Insert(l.ctx, draft); err != nil {
		return nil, err
	}

	response := &types.AgentArtifactUploadPrepareResponse{
		Target:              &types.AgentArtifactTarget{Type: binding.TargetType, ID: binding.TargetID},
		SupportedOperations: agentArtifactTargetOperations(binding.TargetType),
		UploadID:            uploadID,
		ExpiresAt:           expiresAt.Format(time.RFC3339),
		UploadRequest: types.AgentArtifactUploadRequestSpec{
			Method:  prepared.Method,
			URL:     prepared.URL,
			Headers: prepared.Headers,
		},
	}
	if binding.TargetType == "bug" {
		response.Destination = "bug_document"
	}
	return response, nil
}

func normalizeAgentArtifactUploadRequest(
	req types.AgentArtifactUploadPrepareRequest,
) (fileName, format, contentType, artifactType, checksum string, err error) {
	fileName = path.Base(strings.ReplaceAll(strings.TrimSpace(req.FileName), "\\", "/"))
	if fileName == "" || fileName == "." || fileName == "/" || fileName == ".." {
		return "", "", "", "", "", fmt.Errorf("%w: file_name is required", ErrAgentValidation)
	}
	if req.SizeBytes <= 0 {
		return "", "", "", "", "", fmt.Errorf("%w: size_bytes must be greater than 0", ErrAgentValidation)
	}
	if req.SizeBytes > maxArtifactBytes {
		return "", "", "", "", "", fmt.Errorf("%w: size_bytes exceeds %s", ErrAgentValidation, maxArtifactBytesMessage)
	}
	artifactType, typeErr := normalizeWritableArtifactType(req.ArtifactType)
	if typeErr != nil {
		return "", "", "", "", "", fmt.Errorf("%w: %v", ErrAgentValidation, typeErr)
	}
	checksum = strings.ToLower(strings.TrimSpace(req.ChecksumSHA256))
	if checksum != "" && !agentArtifactChecksumPattern.MatchString(checksum) {
		return "", "", "", "", "", fmt.Errorf("%w: checksum_sha256 must be 64 lowercase hex characters", ErrAgentValidation)
	}
	contentType = strings.TrimSpace(req.ContentType)
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	// 直传拿不到文件头，所以走"扩展名优先、声明 MIME 兜底"，与人工上传同一组映射函数。
	format = extToArtifactFormat(strings.ToLower(strings.TrimPrefix(path.Ext(fileName), ".")))
	if format == "" {
		format = mimeToArtifactFormat(contentType)
	}
	return fileName, format, contentType, artifactType, checksum, nil
}

// resolveAgentArtifactUploadTarget 解析工作项归属并做对象级写权限校验。
// 不存在、越权一律返回 OBJECT_NOT_FOUND，防止拿 ID 探测存在性（设计 16.1）。
func (l *AgentMCPLogic) resolveAgentArtifactUploadTarget(workItemID string) (agentArtifactUploadBinding, error) {
	var binding agentArtifactUploadBinding
	if l.svcCtx.WorkItemsModel == nil {
		return binding, fmt.Errorf("work item model is not configured")
	}
	workItem, err := l.svcCtx.WorkItemsModel.FindOne(l.ctx, workItemID)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return binding, ErrAgentArtifactNotFound
		}
		return binding, err
	}
	if workItem == nil {
		return binding, ErrAgentArtifactNotFound
	}
	// 第一版只支持需求执行链路。Bug 工作项没有对等的外部上传路由与权限契约，
	// 明确拒绝而不是悄悄按需求处理（设计 D5 / NG6）。
	if strings.EqualFold(strings.TrimSpace(workItem.WorkItemType), "bug") {
		return binding, fmt.Errorf(
			"%w: artifact upload is not available for bug work items in this version", ErrAgentBusinessRule)
	}
	requirementID := strings.TrimSpace(workItem.RequirementId)
	nodeID := strings.TrimSpace(workItem.RequirementNodeId)
	if requirementID == "" || nodeID == "" {
		return binding, ErrAgentArtifactNotFound
	}
	if err := l.hideAgentArtifactUploadVisibilityError(l.lifecycle.EnsureRequirementModifiable(requirementID)); err != nil {
		return binding, err
	}
	binding.WorkItemID = workItemID
	binding.RequirementID = requirementID
	binding.RequirementNodeID = nodeID
	return binding, nil
}

func (l *AgentMCPLogic) agentArtifactUploadPresigner() (storage.UploadPresigner, error) {
	if l.svcCtx.StorageClient == nil {
		return nil, fmt.Errorf("%w: storage client is not configured", ErrAgentArtifactStorageUnavailable)
	}
	// LocalClient 有意不实现 UploadPresigner——它只能给出外部访问不到的 local:// 地址。
	presigner, ok := l.svcCtx.StorageClient.(storage.UploadPresigner)
	if !ok {
		return nil, ErrAgentUploadTransportUnsupported
	}
	return presigner, nil
}

func (l *AgentMCPLogic) ensureAgentArtifactUploadQuota() error {
	if l.svcCtx.StorageObjectsModel == nil {
		return fmt.Errorf("storage objects model is not configured")
	}
	total, err := l.svcCtx.StorageObjectsModel.CountDraftsByCreatorAndExtraKey(
		l.ctx,
		l.agentArtifactUploadActor(),
		agentArtifactUploadExtraKey,
		l.nowFunc().UTC().Add(-agentArtifactUploadTTLSeconds*time.Second),
	)
	if err != nil {
		return err
	}
	if total >= agentArtifactUploadMaxDrafts {
		return fmt.Errorf(
			"%w: at most %d pending artifact uploads per user; finish or wait for the existing ones to expire",
			ErrAgentBusinessRule, agentArtifactUploadMaxDrafts)
	}
	return nil
}

func (l *AgentMCPLogic) resolveAgentArtifactUploadSpace(requirementID string) string {
	_, spaceID := NewTaskArtifactLogic(l.ctx, l.svcCtx).resolveRequirementProjectAndSpace(requirementID, "unknown")
	if strings.TrimSpace(spaceID) == "" {
		return "unknown"
	}
	return spaceID
}

func (l *AgentMCPLogic) agentArtifactUploadActor() string {
	userID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(userID)
}

func (l *AgentMCPLogic) nowFunc() time.Time {
	if l.now != nil {
		return l.now()
	}
	return time.Now()
}

// hideAgentArtifactUploadVisibilityError 把写权限被拒也折叠成 OBJECT_NOT_FOUND。
// 与读路径的 hideAgentArtifactVisibilityError 分开，避免改动 artifact.get 的既有行为。
func (l *AgentMCPLogic) hideAgentArtifactUploadVisibilityError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrPermRequirementModify) {
		return ErrAgentArtifactNotFound
	}
	return l.hideAgentArtifactVisibilityError(err)
}

type agentArtifactUploadCompleteArguments struct {
	UploadID string                     `json:"upload_id"`
	Target   *types.AgentArtifactTarget `json:"target,omitempty"`
}

// CompleteArtifactUpload 确认对象已直传完成，把 DRAFT 登记为正式 Artifact。
//
// 这是本能力唯一的用户可见写入：走既有确认卡（agent-mcp 侧）、action_id、幂等与同步审计。
// 全程只使用 prepare 阶段由 Backend 写下的绑定，不读客户端在本次请求里重传的任何业务字段。
func (l *AgentMCPLogic) CompleteArtifactUpload(
	uploadID string,
	req *types.AgentWriteRequest,
	expected ...types.AgentArtifactTarget,
) (*types.AgentActionResponse, error) {
	uploadID = strings.TrimSpace(uploadID)
	if req == nil || uploadID == "" {
		return nil, fmt.Errorf("%w: upload_id and body are required", ErrAgentValidation)
	}
	var arguments agentArtifactUploadCompleteArguments
	if len(req.Arguments) > 0 {
		if err := json.Unmarshal(req.Arguments, &arguments); err != nil {
			return nil, fmt.Errorf("%w: arguments are invalid", ErrAgentValidation)
		}
	}
	if strings.TrimSpace(arguments.UploadID) != "" && strings.TrimSpace(arguments.UploadID) != uploadID {
		return nil, fmt.Errorf("%w: upload_id must match path id", ErrAgentValidation)
	}
	if err := validateAgentWriteRequest(req, "codrive.artifact.upload.complete"); err != nil {
		return nil, err
	}
	actorID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return nil, err
	}
	// Authorize before idempotency replay as well as inside the transaction.
	if l.svcCtx == nil || l.svcCtx.StorageObjectsModel == nil {
		return nil, fmt.Errorf("upload storage unavailable")
	}
	object, err := l.svcCtx.StorageObjectsModel.FindOne(l.ctx, uploadID)
	if err != nil {
		return nil, l.hideAgentArtifactVisibilityError(err)
	}
	if object == nil || object.DeletedAt.Valid || !object.CreatedBy.Valid || object.CreatedBy.String != actorID {
		return nil, ErrAgentArtifactNotFound
	}
	binding, ok := parseAgentArtifactUploadBinding(object.Extra)
	if !ok {
		return nil, ErrAgentArtifactNotFound
	}
	if err := l.validateArtifactUploadTarget(binding, expected); err != nil {
		return nil, err
	}
	if object.Status == "ACTIVE" && binding.TargetType != "work_item" && binding.TargetType != "mission" {
		if binding.BugAttachment != nil {
			if _, err := l.findRegisteredAgentBugAttachment(binding); err != nil {
				return nil, err
			}
		} else if err := l.validateActiveNativeDocument(object, binding); err != nil {
			return nil, err
		}
	}
	if arguments.Target != nil && (arguments.Target.Type != binding.TargetType || arguments.Target.ID != binding.TargetID) {
		return nil, ErrAgentArtifactNotFound
	}
	actionID := strings.TrimSpace(req.MCPContext.ActionID)
	meta := AgentAuditMeta{
		ActionID:          actionID,
		Tool:              "codrive.artifact.upload.complete",
		Intent:            "artifact.upload",
		ResourceType:      "ARTIFACT",
		ActionType:        artifactUploadAuditType(binding.TargetType),
		SourceApp:         req.MCPContext.SourceApp,
		MCPClientID:       req.MCPContext.MCPClientID,
		ConfirmationMode:  req.MCPContext.ConfirmationMode,
		AuthorizationNote: req.MCPContext.AuthorizationNote,
		IdempotencyKey:    req.MCPContext.IdempotencyKey, TurnID: req.MCPContext.TurnID}
	if binding.TargetType != "work_item" {
		meta.ResourceType = strings.ToUpper(binding.TargetType)
		meta.ResourceID = binding.TargetID
	}
	if binding.BugAttachment != nil {
		meta.ActionType = "AGENT_BUG_ATTACHMENT_UPLOAD"
	}
	return l.withAgentActionTransaction(meta, func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
		return tx.completeAgentArtifactUpload(uploadID, actorID, actionID, expected...)
	})
}

func (l *AgentMCPLogic) completeAgentArtifactUpload(
	uploadID, actorID, actionID string,
	expected ...types.AgentArtifactTarget,
) (*types.AgentActionResponse, error) {
	if l.svcCtx.StorageObjectsModel == nil {
		return nil, fmt.Errorf("artifact repository is not configured")
	}
	object, err := l.svcCtx.StorageObjectsModel.FindOne(l.ctx, uploadID)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return nil, ErrAgentArtifactNotFound
		}
		return nil, err
	}
	if object == nil || object.DeletedAt.Valid {
		return nil, ErrAgentArtifactNotFound
	}
	binding, ok := parseAgentArtifactUploadBinding(object.Extra)
	if !ok {
		// 不是 Agent 直传会话的存储对象——不暴露它存在，与越权同一响应。
		return nil, ErrAgentArtifactNotFound
	}
	// 会话属主校验：换个用户拿到 upload_id 也只能得到 OBJECT_NOT_FOUND。
	if !object.CreatedBy.Valid || strings.TrimSpace(object.CreatedBy.String) != strings.TrimSpace(actorID) {
		return nil, ErrAgentArtifactNotFound
	}

	if err := l.validateArtifactUploadTarget(binding, expected); err != nil {
		return nil, err
	}
	if binding.BugAttachment != nil {
		return l.completeAgentBugAttachment(uploadID, binding.TargetID, actorID, actionID)
	}
	if binding.TargetType == "bug" || binding.TargetType == "project" {
		return l.completeNativeArtifactUpload(object, binding, actorID, actionID)
	}
	if l.svcCtx.TaskArtifactRepo == nil {
		return nil, fmt.Errorf("artifact repository unavailable")
	}
	registrar, ok := l.svcCtx.TaskArtifactRepo.(repo.ArtifactDraftRegistrar)
	if !ok {
		return nil, fmt.Errorf("artifact repository does not support draft registration")
	}

	// 先看这条上传是不是已经登记过。已登记就直接返回同一条 Artifact，
	// 且不再受上传窗口过期的约束——expires_at 管的是"还能不能传"，不是"登记还算不算数"。
	if existing, findErr := registrar.FindByStorageObjectID(l.ctx, uploadID); findErr == nil {
		return agentArtifactUploadCompleteResponse(actionID, existing, binding), nil
	} else if !errors.Is(findErr, model.ErrNotFound) {
		return nil, findErr
	}

	if expired, expErr := agentArtifactUploadExpired(binding.ExpiresAt, l.nowFunc()); expErr == nil && expired {
		return nil, ErrAgentArtifactNotFound
	}

	// The typed owner was reauthorized above, before replay and data-plane access.

	presigner, err := l.agentArtifactUploadPresigner()
	if err != nil {
		return nil, err
	}
	stat, err := presigner.StatObject(l.ctx, object.ObjectKey)
	if err != nil {
		if errors.Is(err, storage.ErrObjectNotFound) {
			return nil, fmt.Errorf(
				"%w: upload the file to the prepared URL before calling complete", ErrAgentUploadNotFound)
		}
		return nil, fmt.Errorf("%w: head uploaded object: %v", ErrAgentArtifactStorageUnavailable, err)
	}
	if err := verifyAgentArtifactUploadIntegrity(binding, stat); err != nil {
		return nil, err
	}

	// TaskID 与人工上传同源：按节点解析当前任务，没有任务就直接挂到节点。
	taskID := ""
	if binding.TargetType == "work_item" {
		taskID, err = l.lifecycle.resolveTaskIDForNode(binding.RequirementNodeID)
		if err != nil {
			return nil, err
		}
	}
	projectID, _ := NewTaskArtifactLogic(l.ctx, l.svcCtx).resolveRequirementProjectAndSpace(binding.RequirementID, "unknown")

	artifactCtx := l.ctx
	if binding.TargetType == "mission" {
		artifactCtx = repo.WithAgentMissionArtifactOwner(artifactCtx, binding.TargetID)
	}
	record, created, err := registrar.CreateFromDraftObject(artifactCtx, repo.CreateArtifactFromDraftInput{
		StorageObjectID:   uploadID,
		ActorUserID:       actorID,
		TaskID:            taskID,
		RequirementID:     binding.RequirementID,
		ProjectID:         projectID,
		RequirementNodeID: binding.RequirementNodeID,
		WorkItemID:        binding.WorkItemID,
		ArtifactType:      binding.ArtifactType,
		Format:            binding.Format,
		MimeType:          binding.ExpectedContentType,
		FileName:          binding.FileName,
		Title:             firstNonEmpty(binding.Title, binding.FileName),
		SizeBytes:         binding.ExpectedSizeBytes,
		ChecksumSHA256:    agentArtifactUploadChecksum(binding, stat),
	})
	if err != nil {
		if errors.Is(err, repo.ErrArtifactDraftObjectNotFound) {
			return nil, ErrAgentArtifactNotFound
		}
		return nil, err
	}
	if binding.TargetType == "mission" {
		if l.svcCtx.ArtifactOwnerBindingModel == nil {
			return nil, fmt.Errorf("artifact ownership unavailable")
		}
		if err := l.svcCtx.ArtifactOwnerBindingModel.EnsureOwner(l.ctx, record.ID, "mission", binding.TargetID, actorID); err != nil {
			return nil, err
		}
	}
	if created {
		// Context 文件变更必须等外层事务提交后再分发：这里还在事务里，
		// 回滚的话下游会收到一个并不存在的 Artifact。
		artifactID := strings.TrimSpace(record.ID)
		l.lifecycle.afterCommitOrRun(func(run *LifecycleAPILogic) {
			if run == nil || run.svcCtx == nil || strings.TrimSpace(artifactID) == "" {
				return
			}
			if dispatcher, ok := run.svcCtx.TaskArtifactRepo.(repo.ArtifactDraftRegistrar); ok {
				dispatcher.DispatchArtifactFileChange(run.ctx, artifactID)
			}
		})
	}
	return agentArtifactUploadCompleteResponse(actionID, record, binding), nil
}

func agentArtifactUploadCompleteResponse(
	actionID string,
	record repo.ArtifactRecord,
	binding agentArtifactUploadBinding,
) *types.AgentActionResponse {
	return &types.AgentActionResponse{
		OK:       true,
		Status:   "succeeded",
		ActionID: actionID,
		Result: types.AgentArtifactUploadCompleteResponse{
			Target:          &types.AgentArtifactTarget{Type: binding.TargetType, ID: binding.TargetID},
			ArtifactID:      strings.TrimSpace(record.ID),
			StorageObjectID: strings.TrimSpace(record.StorageObjectID),
			WorkItemID:      strings.TrimSpace(binding.WorkItemID),
			ArtifactType:    strings.TrimSpace(record.ArtifactType),
			FileName:        strings.TrimSpace(record.FileName),
			Format:          strings.TrimSpace(record.Format),
			ContentType:     strings.TrimSpace(record.MimeType),
			SizeBytes:       record.SizeBytes,
			ChecksumSHA256:  strings.TrimSpace(record.ChecksumSHA256),
		},
		ResultRef:     fmt.Sprintf("/api/agent/actions/%s/result", actionID),
		Error:         nil,
		ChangeRecords: []types.AgentChangeRecord{},
	}
}

func parseAgentArtifactUploadBinding(extra string) (agentArtifactUploadBinding, bool) {
	var envelope struct {
		Binding *agentArtifactUploadBinding `json:"agent_artifact_upload"`
	}
	if strings.TrimSpace(extra) == "" {
		return agentArtifactUploadBinding{}, false
	}
	if err := json.Unmarshal([]byte(extra), &envelope); err != nil || envelope.Binding == nil {
		return agentArtifactUploadBinding{}, false
	}
	binding := *envelope.Binding
	if binding.TargetType == "" {
		binding.TargetType = "work_item"
		binding.TargetID = binding.WorkItemID
	}
	if binding.TargetType == "work_item" {
		if binding.WorkItemID == "" || binding.RequirementID == "" || binding.TargetID != binding.WorkItemID {
			return agentArtifactUploadBinding{}, false
		}
	} else if binding.Version != 2 || !agentWorkbenchContains([]string{"mission", "bug", "project"}, binding.TargetType) || binding.TargetID == "" || binding.SpaceID == "" {
		return agentArtifactUploadBinding{}, false
	}
	return binding, true
}

func agentArtifactUploadExpired(expiresAt string, now time.Time) (bool, error) {
	expiresAt = strings.TrimSpace(expiresAt)
	if expiresAt == "" {
		return false, nil
	}
	parsed, err := time.Parse(time.RFC3339, expiresAt)
	if err != nil {
		return false, err
	}
	return now.After(parsed), nil
}

// verifyAgentArtifactUploadIntegrity 比对实际上传结果与 prepare 时的声明。
// 直传绕过了 Backend 的内容读取，这里是唯一一次"我们真的看了一眼传上来的是什么"。
func verifyAgentArtifactUploadIntegrity(binding agentArtifactUploadBinding, stat storage.ObjectStat) error {
	if stat.SizeBytes != binding.ExpectedSizeBytes {
		return fmt.Errorf("%w: uploaded object is %d bytes, prepared declaration was %d",
			ErrAgentUploadIntegrityFailed, stat.SizeBytes, binding.ExpectedSizeBytes)
	}
	if actual := normalizeAgentArtifactMediaType(stat.ContentType); actual != "" {
		if expected := normalizeAgentArtifactMediaType(binding.ExpectedContentType); expected != "" && actual != expected {
			return fmt.Errorf("%w: uploaded object content type is %q, prepared declaration was %q",
				ErrAgentUploadIntegrityFailed, actual, expected)
		}
	}
	// 校验和只在两边都有值时比对：对象存储只有在上传方带了 SHA-256 元数据时才回传。
	expectedChecksum := strings.ToLower(strings.TrimSpace(binding.ExpectedChecksumSHA256))
	actualChecksum := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(stat.Checksum), "sha256:"))
	if expectedChecksum != "" && actualChecksum != "" && expectedChecksum != actualChecksum {
		return fmt.Errorf("%w: uploaded object checksum does not match the prepared declaration",
			ErrAgentUploadIntegrityFailed)
	}
	return nil
}

func agentArtifactUploadChecksum(binding agentArtifactUploadBinding, stat storage.ObjectStat) string {
	if checksum := strings.TrimSpace(stat.Checksum); checksum != "" {
		return checksum
	}
	if checksum := strings.TrimSpace(binding.ExpectedChecksumSHA256); checksum != "" {
		return "sha256:" + checksum
	}
	return ""
}

func normalizeAgentArtifactMediaType(value string) string {
	value = strings.ToLower(strings.TrimSpace(strings.Split(value, ";")[0]))
	if value == "application/octet-stream" {
		// 通用二进制不构成"类型不符"的证据：对象存储在缺省时也会回这个值。
		return ""
	}
	return value
}
