package logic

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/storage"
	"github.com/google/uuid"
)

func agentArtifactVersion(record repo.ArtifactRecord) string {
	data, _ := json.Marshal([]any{record.ID, record.StorageObjectID, record.ChecksumSHA256, record.ArtifactType, record.ArtifactKind, record.SourceURL, record.Title, record.FileName, record.Format, record.MimeType, record.UpdatedAt, record.Extra})
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Persist a tracked DRAFT using the original service connection before putting
// bytes. The business transaction can fail without changing the old object;
// abandoned objects remain discoverable by the existing locked draft cleaner.
func (l *AgentMCPLogic) prepareInlineArtifact(binding agentArtifactUploadBinding, body, format, title, artifactType string) (string, agentArtifactUploadBinding, error) {
	if len(body) > int(agentArtifactInlineMaxBytes) {
		return "", binding, ErrAgentResponseTooLarge
	}
	format = strings.ToLower(strings.TrimSpace(format))
	if format == "" {
		format = "markdown"
	}
	if !isTextLikeFormat(format) {
		return "", binding, ErrAgentArtifactContentUnsupported
	}
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil || l.svcCtx.StorageObjectsModel == nil || l.svcCtx.StorageClient == nil {
		return "", binding, ErrAgentArtifactStorageUnavailable
	}
	if err := l.ensureAgentArtifactUploadQuota(); err != nil {
		return "", binding, err
	}
	_, mimeType, err := normalizeArtifactFormat(format, nil)
	if err != nil {
		return "", binding, err
	}
	actor, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return "", binding, err
	}
	id := uuid.NewString()
	key := path.Join("agent-artifact-edits", binding.SpaceID, binding.TargetType, binding.TargetID, id, "body."+artifactExtension(format))
	hash := sha256.Sum256([]byte(body))
	binding.ExpectedChecksumSHA256 = hex.EncodeToString(hash[:])
	binding.ExpectedSizeBytes = int64(len(body))
	binding.ExpectedContentType = mimeType
	binding.Format = format
	binding.FileName = "body." + artifactExtension(format)
	binding.Title = title
	binding.ArtifactType = artifactType
	binding.ExpiresAt = l.nowFunc().Add(agentArtifactUploadTTLSeconds * time.Second).UTC().Format(time.RFC3339)
	encoded, _ := json.Marshal(map[string]any{agentArtifactUploadExtraKey: binding, "agent_inline_edit": true})
	draft := &model.StorageObject{Id: id, Provider: "s3", ObjectKey: key, ContentType: sql.NullString{String: mimeType, Valid: true}, SizeBytes: sql.NullInt64{Int64: int64(len(body)), Valid: true}, Checksum: sql.NullString{String: "sha256:" + binding.ExpectedChecksumSHA256, Valid: true}, Status: "DRAFT", CreatedBy: sql.NullString{String: actor, Valid: true}, Extra: string(encoded)}
	if err := l.svcCtx.StorageObjectsModel.Insert(l.ctx, draft); err != nil {
		return "", binding, err
	}
	object, err := l.svcCtx.StorageClient.Put(l.ctx, storage.PutObjectInput{Key: key, ContentType: mimeType, Body: []byte(body)})
	if err != nil {
		return "", binding, fmt.Errorf("%w: put draft: %v", ErrAgentArtifactStorageUnavailable, err)
	}
	if object.Key == "" || object.SizeBytes != int64(len(body)) {
		return "", binding, ErrAgentUploadIntegrityFailed
	}
	// S3 Get/Delete/Put all resolve the same base path; the pre-Put logical key
	// therefore also remains cleanable if the process exits before this metadata update.
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("storage_objects").Where("id=? AND status='DRAFT' AND deleted_at IS NULL", id).Updates(map[string]any{"provider": object.Provider, "bucket": object.Bucket, "object_key": object.Key, "updated_at": l.nowFunc()}).Error; err != nil {
		return "", binding, err
	}
	return id, binding, nil
}
