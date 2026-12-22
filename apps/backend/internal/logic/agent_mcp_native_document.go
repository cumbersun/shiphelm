package logic

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/tool"
	"gateai_aicp/apps/backend/internal/storage"
	"gateai_aicp/apps/backend/internal/types"
	"gorm.io/gorm/clause"
)

// Call only after verifying the document's owner. Signed URLs are delivery references, not stored credentials.
func (l *AgentMCPLogic) agentDocumentDownload(key, fileName, contentType string) (*types.AgentArtifactDownload, error) {
	if l.svcCtx == nil || l.svcCtx.StorageClient == nil {
		return nil, ErrAgentArtifactStorageUnavailable
	}
	ttl := l.svcCtx.Conf().ObjectStorage.SignURLTTLSeconds
	if ttl <= 0 {
		ttl = 300
	}
	signed, err := l.svcCtx.StorageClient.SignDownloadURL(l.ctx, key, ttl, tool.BuildAttachmentContentDisposition(fileName, "document"), contentType)
	if err != nil {
		return nil, fmt.Errorf("%w: sign document download: %v", ErrAgentArtifactStorageUnavailable, err)
	}
	u, err := url.Parse(signed)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, ErrAgentArtifactDownloadTransportUnsupported
	}
	return &types.AgentArtifactDownload{URL: signed, ExpiresAt: l.nowFunc().UTC().Add(time.Duration(ttl) * time.Second).Format(time.RFC3339)}, nil
}
func (l *AgentMCPLogic) completeNativeArtifactUpload(object *model.StorageObject, binding agentArtifactUploadBinding, actor, action string) (*types.AgentActionResponse, error) {
	if l.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("native document database unavailable")
	}
	var locked model.StorageObject
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("storage_objects").Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND deleted_at IS NULL", object.Id).Take(&locked).Error; err != nil {
		return nil, err
	}
	current, ok := parseAgentArtifactUploadBinding(locked.Extra)
	if !ok || current.TargetType != binding.TargetType || current.TargetID != binding.TargetID || !locked.CreatedBy.Valid || locked.CreatedBy.String != actor {
		return nil, ErrAgentArtifactNotFound
	}
	created := false
	switch strings.ToUpper(locked.Status) {
	case "ACTIVE":
		if e := l.validateActiveNativeDocument(&locked, binding); e != nil {
			return nil, e
		}
	case "DRAFT":
		if expired, err := agentArtifactUploadExpired(binding.ExpiresAt, l.nowFunc()); err != nil || expired {
			return nil, ErrAgentArtifactNotFound
		}
		presigner, err := l.agentArtifactUploadPresigner()
		if err != nil {
			return nil, err
		}
		stat, err := presigner.StatObject(l.ctx, locked.ObjectKey)
		if err != nil {
			if errors.Is(err, storage.ErrObjectNotFound) {
				return nil, ErrAgentUploadNotFound
			}
			return nil, fmt.Errorf("%w: head document: %v", ErrAgentArtifactStorageUnavailable, err)
		}
		if err := verifyAgentArtifactUploadIntegrity(binding, stat); err != nil {
			return nil, err
		}
		if binding.TargetType == "project" {
			body, err := l.svcCtx.StorageClient.Get(l.ctx, locked.ObjectKey)
			if err != nil {
				return nil, err
			}
			if int64(len(body)) != binding.ExpectedSizeBytes {
				return nil, ErrAgentUploadIntegrityFailed
			}
			// The native project default category is rich-text, not requirement-attachment:
			// preserve bytes, while retaining its mandatory MIME/content consistency check.
			if err := validateMaterialMimeConsistency(binding.ExpectedContentType, body); err != nil {
				return nil, fmt.Errorf("%w: %v", ErrAgentValidation, err)
			}
		} else {
			row := &bugDocumentRow{ID: locked.Id, BugID: binding.TargetID, Kind: bugDocumentKindFile, Title: firstNonEmpty(binding.Title, binding.FileName), ObjectKey: locked.ObjectKey, Format: binding.Format, MimeType: binding.ExpectedContentType, FileName: binding.FileName, SizeBytes: binding.ExpectedSizeBytes, CreatedBy: actor, CreatedAt: l.nowFunc()}
			if err := resolveBugDocumentStore(nil, l.svcCtx).Insert(l.ctx, row); err != nil {
				return nil, err
			}
		}
		extra := map[string]any{}
		if err := json.Unmarshal([]byte(locked.Extra), &extra); err != nil {
			return nil, err
		}
		if binding.TargetType == "project" {
			extra["projectId"] = binding.TargetID
			extra["category"] = "rich-text"
			extra["fileName"] = binding.FileName
			extra["title"] = firstNonEmpty(binding.Title, binding.FileName)
			extra["uploaderUserId"] = actor
		}
		encoded, _ := json.Marshal(extra)
		if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("storage_objects").Where("id=?", locked.Id).Updates(map[string]any{"status": "ACTIVE", "extra": string(encoded), "updated_by": actor, "updated_at": l.nowFunc()}).Error; err != nil {
			return nil, err
		}
		created = true
	default:
		return nil, ErrAgentArtifactNotFound
	}
	download, err := l.agentDocumentDownload(locked.ObjectKey, binding.FileName, binding.ExpectedContentType)
	if err != nil {
		return nil, err
	}
	result := map[string]any{"storage_object_id": locked.Id, "target": types.AgentArtifactTarget{Type: binding.TargetType, ID: binding.TargetID}, "file_name": binding.FileName, "format": binding.Format, "content_type": binding.ExpectedContentType, "size_bytes": binding.ExpectedSizeBytes, "checksum_sha256": binding.ExpectedChecksumSHA256, "download": download, "supported_operations": agentArtifactTargetOperations(binding.TargetType)}
	if binding.TargetType == "bug" {
		result["document_id"] = locked.Id
		result["document_kind"] = "bug_document"
	} else {
		result["material_id"] = locked.Id
		result["document_kind"] = "project_material"
		if created && l.svcCtx.WebhookRepo != nil {
			// Match the native project material event; enqueue in the same business/audit transaction.
			materialURL, err := l.lifecycle.buildObjectStoragePublicURLForUploader(locked.ObjectKey)
			if err != nil {
				return nil, err
			}
			event := types.UploadProjectMaterialResponse{URL: materialURL, ObjectKey: locked.ObjectKey, Bucket: locked.Bucket, FileName: binding.FileName, ContentType: binding.ExpectedContentType, SizeBytes: binding.ExpectedSizeBytes, Checksum: binding.ExpectedChecksumSHA256, StorageObjectID: locked.Id, ProjectID: binding.TargetID}
			if err := publishProjectMaterialWebhookEvent(l.ctx, l.svcCtx, event, "rich-text", actor); err != nil {
				return nil, err
			}
			result["external_sync_status"] = "outbox_committed"
		}
	}
	return &types.AgentActionResponse{OK: true, Status: "succeeded", ActionID: action, Result: result, ResultRef: fmt.Sprintf("/api/agent/actions/%s/result", action), ChangeRecords: []types.AgentChangeRecord{}}, nil
}

func (l *AgentMCPLogic) validateActiveNativeDocument(object *model.StorageObject, b agentArtifactUploadBinding) error {
	if b.TargetType == "project" {
		var extra map[string]any
		if json.Unmarshal([]byte(object.Extra), &extra) != nil || extra["projectId"] != b.TargetID {
			return ErrAgentArtifactNotFound
		}
	}
	if b.TargetType == "bug" {
		row, e := resolveBugDocumentStore(nil, l.svcCtx).Find(l.ctx, object.Id)
		if e != nil || row.BugID != b.TargetID {
			return ErrAgentArtifactNotFound
		}
	}
	return nil
}
