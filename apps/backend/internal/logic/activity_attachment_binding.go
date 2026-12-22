package logic

import (
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"gorm.io/gorm"
)

const activityAttachmentMaxCount = 5
const activityAttachmentMaxTotalBytes int64 = 100 * 1024 * 1024

// GetOwnedStorageObjectStatus returns status for a storage object owned by the
// current user (used by the composer to re-pre-upload non-draft attachments).
func (l *ActivityLogic) GetOwnedStorageObjectStatus(storageObjectID string) (*types.ActivityStorageObjectStatusResponse, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.StorageObjectsModel == nil {
		return nil, ErrActivityStoreNotConfigured
	}
	id := strings.TrimSpace(storageObjectID)
	if id == "" {
		return nil, fmt.Errorf("%w: storageObjectId is required", ErrActivityValidation)
	}
	actorID := l.currentUserID()
	if actorID == "" {
		return nil, ErrActivityForbidden
	}
	row, err := l.svcCtx.StorageObjectsModel.FindOne(l.ctx, id)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return nil, ErrActivityNotFound
		}
		return nil, err
	}
	if row.DeletedAt.Valid {
		return nil, ErrActivityNotFound
	}
	if !row.CreatedBy.Valid || strings.TrimSpace(row.CreatedBy.String) != actorID {
		return nil, ErrActivityForbidden
	}
	return &types.ActivityStorageObjectStatusResponse{
		ID:     row.Id,
		Status: strings.TrimSpace(row.Status),
	}, nil
}

// bindActivityAttachments verifies the caller-owned draft objects, creates the
// PostgreSQL binding rows, and only then promotes the objects to ACTIVE. The
// timeline itself is Mongo-backed, so a failed SQL transaction is compensated
// by soft-deleting the just-created Mongo item in its caller.
func (l *ActivityLogic) bindActivityAttachments(item activityCommentDocument, inputs []types.ActivityAttachmentInput) ([]types.ActivityAttachmentData, error) {
	if len(inputs) == 0 {
		return nil, nil
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil || l.svcCtx.ActivityAttachmentsModel == nil || l.svcCtx.StorageClient == nil {
		return nil, fmt.Errorf("%w: activity attachment storage is not configured", ErrActivityStoreNotConfigured)
	}
	if len(inputs) > activityAttachmentMaxCount {
		return nil, fmt.Errorf("%w: max %d attachments per item", ErrActivityValidation, activityAttachmentMaxCount)
	}

	actorID := strings.TrimSpace(item.Author.ID)
	if actorID == "" {
		return nil, ErrActivityForbidden
	}
	seen := make(map[string]struct{}, len(inputs))
	attachments := make([]types.ActivityAttachmentData, 0, len(inputs))
	totalBytes := int64(0)

	err := l.svcCtx.DefaultDB.WithContext(l.ctx).Transaction(func(tx *gorm.DB) error {
		for _, input := range inputs {
			storageObjectID := strings.TrimSpace(input.StorageObjectID)
			if storageObjectID == "" {
				return fmt.Errorf("%w: storageObjectId is required", ErrActivityValidation)
			}
			if _, duplicate := seen[storageObjectID]; duplicate {
				return fmt.Errorf("%w: duplicate storageObjectId", ErrActivityValidation)
			}
			seen[storageObjectID] = struct{}{}

			var object storageObjectBindingRow
			query := tx.Raw(`select id, object_key, content_type, size_bytes, status, created_by from storage_objects where id = ? and deleted_at is null for update`, storageObjectID).Scan(&object)
			if query.Error != nil {
				return fmt.Errorf("load storage object: %w", query.Error)
			}
			if query.RowsAffected == 0 || strings.TrimSpace(object.ID) == "" {
				return fmt.Errorf("%w: storage object not found", ErrActivityValidation)
			}
			if !object.CreatedBy.Valid || strings.TrimSpace(object.CreatedBy.String) != actorID {
				return ErrActivityForbidden
			}
			totalBytes += object.SizeBytes
			if totalBytes > activityAttachmentMaxTotalBytes {
				return fmt.Errorf("%w: total attachment size exceeds 100MB limit", ErrActivityValidation)
			}

			if !strings.EqualFold(strings.TrimSpace(object.Status), "draft") {
				if item.PublishCollab == nil || !strings.EqualFold(strings.TrimSpace(object.Status), "active") {
					return fmt.Errorf("%w: storage object must be draft", ErrActivityValidation)
				}
				var bound activityAttachmentBindingRow
				err := tx.Where("item_type = ? AND item_id = ? AND storage_object_id = ? AND created_by = ? AND deleted_at IS NULL",
					item.ItemType, item.ID, object.ID, actorID).Take(&bound).Error
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return fmt.Errorf("%w: attachment already belongs to another activity", ErrActivityValidation)
				}
				if err != nil {
					return err
				}
				attachments = append(attachments, types.ActivityAttachmentData{
					ID: bound.ID, StorageObjectID: object.ID, FileName: bound.FileName, FileSize: bound.FileSize,
					ContentType: bound.ContentType, CreatedAt: bound.CreatedAt.UnixMilli(),
				})
				continue
			}

			contentType := strings.TrimSpace(input.ContentType)
			if contentType == "" {
				contentType = strings.TrimSpace(object.ContentType.String)
			}
			if contentType == "" {
				contentType = "application/octet-stream"
			}
			fileName := strings.TrimSpace(input.FileName)
			if fileName == "" {
				fileName = activityAttachmentFileName(object.ObjectKey)
			}
			if fileName == "" {
				return fmt.Errorf("%w: fileName is required", ErrActivityValidation)
			}
			attachment := model.ActivityAttachment{
				ID: uuid.NewString(), ItemType: item.ItemType, ItemID: item.ID,
				StorageObjectID: sql.NullString{String: object.ID, Valid: true}, FileName: fileName,
				FileURL: "", FileSize: object.SizeBytes, ContentType: contentType,
				CreatedAt: item.CreatedAt, CreatedBy: actorID,
			}
			if err := tx.Create(&activityAttachmentBindingRow{
				ID: attachment.ID, ItemType: attachment.ItemType, ItemID: attachment.ItemID,
				StorageObjectID: object.ID, FileName: attachment.FileName, FileURL: attachment.FileURL,
				FileSize: attachment.FileSize, ContentType: attachment.ContentType, CreatedAt: attachment.CreatedAt, CreatedBy: attachment.CreatedBy,
			}).Error; err != nil {
				return fmt.Errorf("create activity attachment: %w", err)
			}
			result := tx.Exec(`update storage_objects set status = 'ACTIVE', updated_at = now(), updated_by = ? where id = ? and lower(status) = 'draft' and deleted_at is null`, actorID, object.ID)
			if result.Error != nil {
				return fmt.Errorf("activate storage object: %w", result.Error)
			}
			if result.RowsAffected != 1 {
				return fmt.Errorf("%w: storage object is no longer draft", ErrActivityConflict)
			}
			attachments = append(attachments, types.ActivityAttachmentData{ID: attachment.ID, StorageObjectID: object.ID, FileName: fileName, FileSize: object.SizeBytes, ContentType: contentType, CreatedAt: item.CreatedAt.UnixMilli()})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	// The transaction is committed before Context sees the locator. Data will
	// re-load the binding, parent Activity item, and storage object as the
	// current source of truth.
	if contextActivityAttachmentItemType(item.ItemType) {
		for _, attachment := range attachments {
			dispatchContextFileChange(l.ctx, l.svcCtx, "activity_attachment", attachment.ID)
		}
	}
	return attachments, nil
}

func contextActivityAttachmentItemType(itemType string) bool {
	return itemType == types.ActivityItemTypeComment || itemType == types.ActivityItemTypeReply
}

func (l *ActivityLogic) retainActivityAttachments(item activityCommentDocument, retainedIDs []string) error {
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return fmt.Errorf("%w: activity attachment storage is not configured", ErrActivityStoreNotConfigured)
	}
	actorID := strings.TrimSpace(item.Author.ID)
	if actorID == "" {
		return ErrActivityForbidden
	}
	retained := make(map[string]struct{}, len(retainedIDs))
	for _, id := range retainedIDs {
		id = strings.TrimSpace(id)
		if id != "" {
			retained[id] = struct{}{}
		}
	}
	removedIDs := make([]string, 0)
	result := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(
		`update activity_attachments set deleted_at = now() where item_type = ? and item_id = ? and created_by = ? and deleted_at is null and id <> all(?) returning id::text`,
		item.ItemType, item.ID, actorID, pq.Array(sortedActivityAttachmentIDs(retained)),
	).Scan(&removedIDs)
	if result.Error != nil {
		return result.Error
	}
	for _, attachmentID := range removedIDs {
		dispatchContextFileChange(l.ctx, l.svcCtx, "activity_attachment", attachmentID)
	}
	return nil
}

func sortedActivityAttachmentIDs(ids map[string]struct{}) []string {
	result := make([]string, 0, len(ids))
	for id := range ids {
		result = append(result, id)
	}
	sort.Strings(result)
	return result
}

type storageObjectBindingRow struct {
	ID          string         `gorm:"column:id"`
	ObjectKey   string         `gorm:"column:object_key"`
	ContentType sql.NullString `gorm:"column:content_type"`
	SizeBytes   int64          `gorm:"column:size_bytes"`
	Status      string         `gorm:"column:status"`
	CreatedBy   sql.NullString `gorm:"column:created_by"`
}

type activityAttachmentBindingRow struct {
	ID              string    `gorm:"column:id"`
	ItemType        string    `gorm:"column:item_type"`
	ItemID          string    `gorm:"column:item_id"`
	StorageObjectID string    `gorm:"column:storage_object_id"`
	FileName        string    `gorm:"column:file_name"`
	FileURL         string    `gorm:"column:file_url"`
	FileSize        int64     `gorm:"column:file_size"`
	ContentType     string    `gorm:"column:content_type"`
	CreatedAt       time.Time `gorm:"column:created_at"`
	CreatedBy       string    `gorm:"column:created_by"`
}

func (activityAttachmentBindingRow) TableName() string { return "activity_attachments" }

func activityAttachmentFileName(objectKey string) string {
	objectKey = strings.TrimSuffix(strings.TrimSpace(objectKey), "/")
	if index := strings.LastIndex(objectKey, "/"); index >= 0 {
		return objectKey[index+1:]
	}
	return objectKey
}
