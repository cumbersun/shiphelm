package logic

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/storage"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	AgentBugAttachmentUploadPath   = "/api/bug-attachment-uploads/"
	AgentBugAttachmentUploadHeader = "X-Codrive-Upload-Signature"
)

type agentBugAttachmentUpload struct {
	SignatureHash string `json:"signature_hash,omitempty"`
	UseImageBed   bool   `json:"image_bed,omitempty"`
	PublicURL     string `json:"public_url,omitempty"`
	AttachmentID  string `json:"attachment_id,omitempty"`
}

func (l *AgentMCPLogic) prepareAgentBugAttachment(binding agentArtifactUploadBinding, declaredType string) (*types.AgentArtifactUploadPrepareResponse, error) {
	contentType := agentBugScreenshotContentType(binding.FileName)
	if declaredType != "application/octet-stream" && !strings.EqualFold(declaredType, contentType) {
		return nil, fmt.Errorf("%w: %s requires Content-Type %s", ErrAgentValidation, binding.FileName, contentType)
	}
	cfg := l.svcCtx.ConfPtr()
	useImageBed := l.svcCtx.ImageBed != nil
	maxBytes := ProjectMaterialMaxUploadBytes()
	if useImageBed {
		maxBytes = min(maxBytes, int64(cfg.ImageBedMaxBytes()))
		if !l.svcCtx.ImageBed.MimeAllowed(contentType) {
			return nil, ErrProjectMaterialMimeNotAllowed
		}
	}
	if binding.ExpectedSizeBytes > maxBytes {
		return nil, fmt.Errorf("%w: Bug attachment exceeds the upload limit of %d bytes", ErrAgentValidation, maxBytes)
	}
	base := firstNonEmpty(cfg.AgentMCP.AttachmentUploadBaseURL, cfg.AgentMCPPublicBaseURL())
	address, err := url.Parse(strings.TrimSpace(base))
	if err != nil || address.Host == "" || address.User != nil || address.RawQuery != "" ||
		address.Fragment != "" || strings.Trim(address.Path, "/") != "" ||
		(address.Scheme != "https" && address.Scheme != "http") {
		return nil, fmt.Errorf("%w: Codrive attachment upload URL is not configured", ErrAgentUploadTransportUnsupported)
	}
	if l.svcCtx.StorageClient == nil {
		return nil, ErrAgentArtifactStorageUnavailable
	}
	actor, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return nil, err
	}
	if err := l.ensureAgentArtifactUploadQuota(); err != nil {
		return nil, err
	}

	id := uuid.NewString()
	now := l.nowFunc().UTC()
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return nil, err
	}
	signature := hex.EncodeToString(secret[:])
	binding.ExpectedContentType = contentType
	binding.ExpiresAt = now.Add(agentArtifactUploadTTLSeconds * time.Second).Format(time.RFC3339)
	binding.BugAttachment = &agentBugAttachmentUpload{SignatureHash: attachmentUploadSHA256([]byte(signature)), UseImageBed: useImageBed}
	extra, err := json.Marshal(map[string]any{agentArtifactUploadExtraKey: binding})
	if err != nil {
		return nil, err
	}

	env := firstNonEmpty(strings.ToLower(strings.TrimSpace(cfg.ObjectStorage.UploadEnv)), config.NormalizeUploadEnvSegment(cfg.Mode))
	ext := path.Ext(binding.FileName)
	name := sanitizeMaterialBaseName(strings.TrimSuffix(binding.FileName, ext))
	key := storage.ProjectMaterialStandaloneObjectKey(env, name+"_"+id+strings.ToLower(ext))
	provider, bucket := cfg.ObjectStorage.Provider, cfg.ObjectStorage.Bucket
	if useImageBed {
		provider, bucket = cfg.ImageBed.Provider, cfg.ImageBedBucket()
	}
	if err := l.svcCtx.StorageObjectsModel.Insert(l.ctx, &model.StorageObject{
		Id: id, Provider: firstNonEmpty(provider, "s3"), Bucket: bucket, ObjectKey: key, Status: "DRAFT",
		ContentType: sql.NullString{String: contentType, Valid: true},
		SizeBytes:   sql.NullInt64{Int64: binding.ExpectedSizeBytes, Valid: true},
		CreatedBy:   sql.NullString{String: actor, Valid: true},
		Extra:       string(extra),
	}); err != nil {
		return nil, err
	}
	address.Path = AgentBugAttachmentUploadPath + id
	return &types.AgentArtifactUploadPrepareResponse{
		Target:      &types.AgentArtifactTarget{Type: "bug", ID: binding.TargetID},
		Destination: "bug_attachment",
		UploadID:    id,
		ExpiresAt:   binding.ExpiresAt,
		UploadRequest: types.AgentArtifactUploadRequestSpec{
			Method: http.MethodPut,
			URL:    address.String(),
			Headers: map[string]string{
				AgentBugAttachmentUploadHeader: signature,
				"Content-Type":                 contentType,
				"Content-Length":               strconv.FormatInt(binding.ExpectedSizeBytes, 10),
			},
		},
	}, nil
}

func attachmentUploadSHA256(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// The short-lived capability is bound to one prepared object. Receiving bytes
// never changes the Bug. Only the confirmed complete call can publish it.
func (l *AgentMCPLogic) ReceiveAgentBugAttachment(uploadID, signature, contentType string, size int64, body io.Reader) error {
	if _, err := uuid.Parse(uploadID); err != nil || len(signature) != 64 {
		return ErrAgentArtifactNotFound
	}
	if l.svcCtx.StorageObjectsModel == nil || l.svcCtx.DefaultDB == nil {
		return ErrAgentArtifactStorageUnavailable
	}
	object, err := l.svcCtx.StorageObjectsModel.FindOne(l.ctx, uploadID)
	if err != nil {
		return l.hideAgentArtifactVisibilityError(err)
	}
	signatureHash := attachmentUploadSHA256([]byte(signature))
	binding, err := l.authorizeAgentBugAttachmentUpload(object, signatureHash)
	if err != nil {
		return err
	}
	expectedSize, expectedType := binding.ExpectedSizeBytes, binding.ExpectedContentType
	if (size >= 0 && size != expectedSize) || !strings.EqualFold(contentType, expectedType) {
		return ErrAgentUploadIntegrityFailed
	}
	contents, err := io.ReadAll(io.LimitReader(body, expectedSize+1))
	if err != nil || int64(len(contents)) != expectedSize || http.DetectContentType(contents) != expectedType {
		return ErrAgentUploadIntegrityFailed
	}
	checksum := attachmentUploadSHA256(contents)
	if binding.ExpectedChecksumSHA256 != "" && checksum != binding.ExpectedChecksumSHA256 {
		return ErrAgentUploadIntegrityFailed
	}

	return l.svcCtx.DefaultDB.WithContext(l.ctx).Transaction(func(tx *gorm.DB) error {
		locked, err := lockAgentBugAttachmentObject(tx, uploadID)
		if err != nil {
			return err
		}
		current, err := l.authorizeAgentBugAttachmentUpload(locked, signatureHash)
		if err != nil {
			return err
		}
		upload := current.BugAttachment
		if upload.PublicURL != "" {
			if locked.Checksum.String != "sha256:"+checksum {
				return ErrAgentUploadIntegrityFailed
			}
			return nil
		}
		info, err := l.lifecycle.putStandaloneProjectMaterial(upload.UseImageBed, storage.PutObjectInput{
			Key: locked.ObjectKey, ContentType: expectedType, Body: contents,
		})
		if err != nil {
			return fmt.Errorf("%w: store Bug attachment: %v", ErrAgentArtifactStorageUnavailable, err)
		}
		upload.PublicURL, err = l.lifecycle.buildProjectMaterialPublicURLForUploader(upload.UseImageBed, info.Key)
		if err != nil {
			return fmt.Errorf("%w: %v", ErrAgentArtifactStorageUnavailable, err)
		}
		extra, err := json.Marshal(map[string]any{agentArtifactUploadExtraKey: current})
		if err != nil {
			return err
		}
		return tx.Table("storage_objects").Where("id = ?", uploadID).Updates(map[string]any{
			"provider": info.Provider, "bucket": info.Bucket, "object_key": info.Key,
			"checksum": "sha256:" + checksum, "extra": string(extra), "updated_at": l.nowFunc(),
		}).Error
	})
}

func (l *AgentMCPLogic) authorizeAgentBugAttachmentUpload(object *model.StorageObject, signatureHash string) (agentArtifactUploadBinding, error) {
	if object == nil || object.DeletedAt.Valid || object.Status != "DRAFT" || !object.CreatedBy.Valid {
		return agentArtifactUploadBinding{}, ErrAgentArtifactNotFound
	}
	binding, ok := parseAgentArtifactUploadBinding(object.Extra)
	if !ok || binding.TargetType != "bug" || binding.BugAttachment == nil ||
		subtle.ConstantTimeCompare([]byte(binding.BugAttachment.SignatureHash), []byte(signatureHash)) != 1 {
		return binding, ErrAgentArtifactNotFound
	}
	expires, err := time.Parse(time.RFC3339, binding.ExpiresAt)
	if err != nil || !l.nowFunc().Before(expires) {
		return binding, ErrAgentArtifactNotFound
	}
	return binding, nil
}

func lockAgentBugAttachmentObject(tx *gorm.DB, id string) (*model.StorageObject, error) {
	var row model.StorageObject
	err := tx.Table("storage_objects").Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id = ? AND deleted_at IS NULL", id).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrAgentArtifactNotFound
	}
	return &row, err
}

func (l *AgentMCPLogic) findRegisteredAgentBugAttachment(binding agentArtifactUploadBinding) (*model.Attachments, error) {
	if l.svcCtx.AttachmentsModel == nil {
		return nil, ErrAttachmentStorageUnavailable
	}
	attachment, err := l.svcCtx.AttachmentsModel.FindOne(l.ctx, binding.BugAttachment.AttachmentID)
	if err != nil {
		return nil, l.hideAgentArtifactVisibilityError(err)
	}
	if attachment.EntityType != "bug" || attachment.EntityId != binding.TargetID || attachment.FileUrl != binding.BugAttachment.PublicURL {
		return nil, ErrAgentArtifactNotFound
	}
	return attachment, nil
}

func (l *AgentMCPLogic) completeAgentBugAttachment(uploadID, bugID, actorID, actionID string) (*types.AgentActionResponse, error) {
	db := l.svcCtx.DefaultDB.WithContext(l.ctx)
	row, err := lockAgentBugAttachmentObject(db, uploadID)
	if err != nil {
		return nil, err
	}
	binding, ok := parseAgentArtifactUploadBinding(row.Extra)
	if !ok || binding.BugAttachment == nil || binding.TargetType != "bug" || binding.TargetID != bugID ||
		!row.CreatedBy.Valid || row.CreatedBy.String != actorID {
		return nil, ErrAgentArtifactNotFound
	}

	upload := binding.BugAttachment
	switch row.Status {
	case "ACTIVE":
		if _, err := l.findRegisteredAgentBugAttachment(binding); err != nil {
			return nil, err
		}
	case "DRAFT":
		if upload.PublicURL == "" {
			return nil, ErrAgentUploadNotFound
		}
		// Serialize the attachment count and registration against other MCP
		// writes to this Bug. The upload row lock also serializes retries.
		var bug model.Bugs
		if err := db.Table("bugs").Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND deleted_at IS NULL", bugID).Take(&bug).Error; err != nil {
			return nil, l.hideAgentArtifactVisibilityError(err)
		}
		attachments := NewAttachmentLogic(l.ctx, l.svcCtx)
		attachments.afterCommit = l.lifecycle.afterCommitOrRun
		attached, err := attachments.Create(&types.CreateAttachmentReq{
			EntityType: "bug", EntityId: bugID, FileUrl: upload.PublicURL, FileName: binding.FileName,
		})
		if errors.Is(err, errAttachmentLimitReached) {
			return nil, fmt.Errorf("%w: %v", ErrAgentBusinessRule, err)
		}
		if err != nil {
			return nil, err
		}
		upload.AttachmentID = attached.Id
		upload.SignatureHash = ""
		extra, err := json.Marshal(map[string]any{agentArtifactUploadExtraKey: binding})
		if err != nil {
			return nil, err
		}
		if err := db.Table("storage_objects").Where("id = ?", uploadID).Updates(map[string]any{
			"status": "ACTIVE", "extra": string(extra), "updated_by": actorID, "updated_at": l.nowFunc(),
		}).Error; err != nil {
			return nil, err
		}
		material := types.UploadProjectMaterialResponse{
			URL: upload.PublicURL, ObjectKey: row.ObjectKey, Bucket: row.Bucket,
			FileName: binding.FileName, ContentType: binding.ExpectedContentType, SizeBytes: binding.ExpectedSizeBytes,
			Checksum: row.Checksum.String, StorageObjectID: uploadID,
			ProjectID: binding.ProjectID, EntityType: "bug", EntityID: bugID,
		}
		l.lifecycle.afterCommitOrRun(func(run *LifecycleAPILogic) {
			publishProjectMaterialWebhookEventAsync(run.ctx, run.svcCtx, material, "bug-attachment", actorID)
		})
	default:
		return nil, ErrAgentArtifactNotFound
	}

	return &types.AgentActionResponse{
		OK: true, Status: "succeeded", ActionID: actionID,
		Result: map[string]any{
			"target":      types.AgentArtifactTarget{Type: "bug", ID: bugID},
			"destination": "bug_attachment", "attachment_id": upload.AttachmentID,
			"storage_object_id": uploadID, "file_name": binding.FileName,
			"size_bytes": binding.ExpectedSizeBytes, "content_type": binding.ExpectedContentType,
		},
		ResultRef:     fmt.Sprintf("/api/agent/actions/%s/result", actionID),
		ChangeRecords: []types.AgentChangeRecord{},
	}, nil
}
