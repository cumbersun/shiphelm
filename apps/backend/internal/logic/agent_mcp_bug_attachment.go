package logic

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
)

func normalizeAgentBugAttachmentUploadIDs(ids []string) ([]string, error) {
	if len(ids) > maxEntityAttachmentCount {
		return nil, fmt.Errorf("%w: too many attachment_upload_ids (maximum %d)", ErrAgentValidation, maxEntityAttachmentCount)
	}
	for i, raw := range ids {
		id, err := uuid.Parse(strings.TrimSpace(raw))
		if err != nil || id == uuid.Nil {
			return nil, fmt.Errorf("%w: attachment_upload_ids must be upload IDs returned by codrive.image.upload", ErrAgentValidation)
		}
		ids[i] = id.String()
	}
	return normalizeAgentBugStringValues(ids, "attachment_upload_ids", true)
}

// Called in the Bug write transaction, using the transaction's attachment store.
func (l *AgentMCPLogic) attachAgentBugScreenshots(bugID, actorID string, uploadIDs []string) ([]types.AgentBugAttachment, error) {
	if len(uploadIDs) == 0 {
		return nil, nil
	}
	if l.svcCtx.StorageObjectsModel == nil || l.svcCtx.AttachmentsModel == nil {
		return nil, ErrAttachmentStorageUnavailable
	}
	existing, count, err := l.svcCtx.AttachmentsModel.FindByEntity(l.ctx, "bug", bugID, 0, 100)
	if err != nil {
		return nil, err
	}
	byURL := make(map[string]types.AgentBugAttachment, len(existing))
	for _, item := range existing {
		byURL[item.FileUrl] = types.AgentBugAttachment{
			ID: item.Id, FileName: firstNonEmpty(item.FileName, agentAttachmentFileName(item.FileUrl)),
			CreatedAt: item.CreatedAt.UTC().Format(time.RFC3339),
		}
	}

	attachments := NewAttachmentLogic(l.ctx, l.svcCtx)
	attachments.afterCommit = l.lifecycle.afterCommitOrRun
	result := make([]types.AgentBugAttachment, 0, len(uploadIDs))
	for _, id := range uploadIDs {
		object, err := l.svcCtx.StorageObjectsModel.FindOne(l.ctx, id)
		if errors.Is(err, model.ErrNotFound) {
			return nil, ErrAgentArtifactNotFound
		}
		if err != nil {
			return nil, err
		}
		req, err := agentBugScreenshotAttachment(object, bugID, actorID)
		if err != nil {
			return nil, err
		}
		if item, ok := byURL[req.FileUrl]; ok {
			result = append(result, item)
			continue
		}
		if count >= maxEntityAttachmentCount {
			return nil, fmt.Errorf("%w: attachment limit reached (max %d)", ErrAgentValidation, maxEntityAttachmentCount)
		}
		item, err := attachments.Create(req)
		if err != nil {
			return nil, err
		}
		attached := types.AgentBugAttachment{ID: item.Id, FileName: item.FileName, CreatedAt: item.CreatedAt}
		byURL[req.FileUrl] = attached
		result = append(result, attached)
		count++
	}
	return result, nil
}

func agentBugScreenshotAttachment(object *model.StorageObject, bugID, actorID string) (*types.CreateAttachmentReq, error) {
	if object.DeletedAt.Valid || object.Status != "ACTIVE" || !object.CreatedBy.Valid || object.CreatedBy.String != actorID {
		return nil, ErrAgentArtifactNotFound
	}
	var metadata struct {
		Category  string `json:"category"`
		FileName  string `json:"fileName"`
		PublicURL string `json:"publicUrl"`
	}
	if json.Unmarshal([]byte(object.Extra), &metadata) != nil || metadata.Category != agentImageUploadCategory || metadata.PublicURL == "" {
		return nil, ErrAgentArtifactNotFound
	}
	source, err := url.Parse(metadata.PublicURL)
	if err != nil || source.Host == "" || source.User != nil || (source.Scheme != "https" && source.Scheme != "http") {
		return nil, ErrAttachmentSourceNotAllowed
	}
	if !isAgentBugScreenshotMime(metadata.FileName, object.ContentType.String) {
		return nil, fmt.Errorf("%w: Bug screenshot attachments must be PNG or JPEG", ErrAgentValidation)
	}
	return &types.CreateAttachmentReq{EntityType: "bug", EntityId: bugID, FileUrl: metadata.PublicURL, FileName: metadata.FileName}, nil
}

func isAgentBugScreenshotMime(fileName, mimeType string) bool {
	expected := agentBugScreenshotContentType(fileName)
	return expected != "" && mimeType == expected
}

func agentBugScreenshotContentType(fileName string) string {
	switch strings.ToLower(path.Ext(fileName)) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	default:
		return ""
	}
}
