package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path"
	"strings"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Matches the requirement attachment form's existing limits.
const maxEntityAttachmentCount = 10
const requirementAttachmentMaxBytes = 20 << 20

type FeedbackAttachmentWriteRequest struct {
	EntityType      string `json:"entityType,omitempty"`
	EntityID        string `json:"entityId,omitempty"`
	StorageObjectID string `json:"storageObjectId,omitempty"`
	ModuleKey       string `json:"moduleKey,omitempty"`
	FileName        string `json:"fileName,omitempty"`
	ExpectedVersion *int64 `json:"expectedVersion"`
}
type FeedbackAttachmentWriteResponse struct {
	OperationID string                    `json:"operationId"`
	Attachment  *types.FeedbackAttachment `json:"attachment,omitempty"`
	Detail      any                       `json:"detail"`
}
type feedbackStorageBinding struct {
	ID          string         `gorm:"column:id"`
	ObjectKey   string         `gorm:"column:object_key"`
	CreatedBy   string         `gorm:"column:created_by"`
	Status      string         `gorm:"column:status"`
	DeletedAt   sql.NullTime   `gorm:"column:deleted_at"`
	Size        sql.NullInt64  `gorm:"column:size_bytes"`
	ContentType sql.NullString `gorm:"column:content_type"`
	Extra       repo.JSONBytes `gorm:"column:extra"`
}

func allowedRequirementAttachment(name, contentType string) bool {
	contentType = strings.ToLower(contentType)
	if strings.HasPrefix(contentType, "image/") || strings.HasPrefix(contentType, "video/") {
		return true
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".svg", ".avif", ".mp4", ".webm", ".ogg", ".mov", ".m4v", ".avi", ".mkv", ".pdf", ".doc", ".docx", ".xls", ".xlsx", ".ppt", ".pptx", ".txt", ".md", ".csv", ".html", ".htm":
		return true
	}
	return false
}

// Called only while holding the feedback row lock inside the shared transaction.
// Locks the object too, so a stale draft-cleanup candidate cannot delete a bound file.
func (l *LifecycleAPILogic) bindFeedbackAttachment(row *repo.FeedbackTicketRecord, objectID, module, name string) (string, error) {
	if row == nil || !feedbackAttachmentModuleAllowed(row.FeedbackType, module) || uuid.Validate(objectID) != nil || strings.TrimSpace(name) == "" || path.Base(strings.ReplaceAll(name, "\\", "/")) != name {
		return "", ErrFeedbackActionRequest
	}
	var object feedbackStorageBinding
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("storage_objects").Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", objectID).Take(&object).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", ErrFeedbackActionRequest
	}
	if err != nil {
		return "", err
	}
	actor, _ := GetUserIDFromCtx(l.ctx)
	var extra struct {
		Standalone bool   `json:"standalone"`
		Category   string `json:"category"`
	}
	if json.Unmarshal(object.Extra, &extra) != nil || !extra.Standalone || extra.Category != "requirement-attachment" || object.CreatedBy != actor || object.DeletedAt.Valid || (object.Status != "DRAFT" && object.Status != "ACTIVE") {
		return "", ErrFeedbackActionDenied
	}
	if !object.Size.Valid || object.Size.Int64 < 0 || object.Size.Int64 > requirementAttachmentMaxBytes || !allowedRequirementAttachment(name, object.ContentType.String) || !strings.EqualFold(path.Ext(name), path.Ext(object.ObjectKey)) {
		return "", ErrFeedbackActionRequest
	}
	var existing string
	err = l.svcCtx.DefaultDB.WithContext(l.ctx).Table("attachments").Select("id").Where("entity_type='feedback' AND entity_id=? AND module_key=? AND storage_object_id=? AND deleted_at IS NULL", row.ID, module, objectID).Take(&existing).Error
	if err == nil {
		return existing, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return "", err
	}
	var count int64
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("attachments").Where("entity_type='feedback' AND entity_id=? AND deleted_at IS NULL", row.ID).Count(&count).Error; err != nil {
		return "", err
	}
	if count >= maxEntityAttachmentCount {
		return "", ErrFeedbackActionRequest
	}
	id := uuid.NewString()
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("attachments").Create(map[string]any{"id": id, "entity_type": "feedback", "entity_id": row.ID, "file_url": "", "file_name": name, "module_key": module, "storage_object_id": objectID, "created_by": actor}).Error; err != nil {
		return "", err
	}
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("storage_objects").Where("id=?", objectID).Updates(map[string]any{"status": "ACTIVE", "updated_by": actor, "updated_at": gorm.Expr("now()")}).Error; err != nil {
		return "", err
	}
	return id, nil
}

func WriteFeedbackAttachment(ctx context.Context, service *svc.ServiceContext, fileID, key, fingerprint string, request FeedbackAttachmentWriteRequest) (*FeedbackAttachmentWriteResponse, error) {
	if request.ExpectedVersion == nil || *request.ExpectedVersion < 1 {
		return nil, ErrFeedbackActionRequest
	}
	id, action := request.EntityID, "attach"
	if fileID != "" {
		if request.EntityType != "" || request.EntityID != "" || request.StorageObjectID != "" || request.ModuleKey != "" || request.FileName != "" {
			return nil, ErrFeedbackActionRequest
		}
		if service == nil || service.FeedbackRepo == nil {
			return nil, repo.ErrFeedbackTransactionRequired
		}
		file, err := service.FeedbackRepo.FindAttachment(ctx, fileID)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrAttachmentNotFound
		}
		if err != nil {
			return nil, err
		}
		id, action = file.FeedbackID, "detach"
	} else if request.EntityType != "feedback" || id == "" {
		return nil, ErrFeedbackActionRequest
	}
	l := NewLifecycleAPILogic(ctx, service)
	receipt, err := l.withFeedbackMutation(feedbackMutationInput{FeedbackID: id, Key: key, Fingerprint: fingerprint, Action: action, ExpectedVersion: request.ExpectedVersion},
		func(tx *LifecycleAPILogic, row *repo.FeedbackTicketRecord) error {
			return authorizeFeedbackWrite(tx.ctx, tx.svcCtx, row)
		},
		func(tx *LifecycleAPILogic, receipt repo.FeedbackMutationReceipt) error {
			_, err := readAuthorizedFeedback(tx.ctx, tx.svcCtx, receipt.FeedbackID)
			return err
		},
		func(tx *LifecycleAPILogic, row *repo.FeedbackTicketRecord) (feedbackMutationResult, error) {
			result := feedbackMutationResult{Ticket: row, AttachmentID: fileID}
			if fileID == "" {
				result.HTTPStatus = 201
				var err error
				result.AttachmentID, err = tx.bindFeedbackAttachment(row, request.StorageObjectID, request.ModuleKey, request.FileName)
				if err != nil {
					return result, err
				}
			} else {
				actor, _ := GetUserIDFromCtx(tx.ctx)
				// Keep the object and binding for immutable historical references.
				if err := tx.svcCtx.DefaultDB.WithContext(tx.ctx).Table("attachments").Where("id=? AND entity_type='feedback' AND entity_id=? AND deleted_at IS NULL", fileID, row.ID).Updates(map[string]any{"deleted_at": gorm.Expr("now()"), "deleted_by": actor}).Error; err != nil {
					return result, err
				}
			}
			result.Changes = []ActivityFieldChange{{Field: "attachments", Label: "附件", NewValue: result.AttachmentID}}
			return result, nil
		})
	if err != nil {
		return nil, err
	}
	detail, err := GetFeedbackDetail(ctx, service, receipt.FeedbackID)
	if err != nil {
		return nil, err
	}
	result := &FeedbackAttachmentWriteResponse{OperationID: receipt.OperationID, Detail: detail}
	if fileID == "" {
		file, err := service.FeedbackRepo.FindAttachment(ctx, receipt.AttachmentID)
		if err != nil {
			return nil, err
		}
		result.Attachment = &types.FeedbackAttachment{ID: file.ID, StorageObjectID: file.StorageObjectID, ModuleKey: file.ModuleKey, FileName: file.FileName, SizeBytes: file.SizeBytes, ContentType: file.ContentType, CreatedAt: file.CreatedAt}
	}
	return result, nil
}
