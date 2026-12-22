package contextrepo

import (
	"context"
	"database/sql"
	"fmt"
	contextv1 "gateai_aicp/packages/data-platform-contract/context/v1"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
)

const SourceTypeActivityAttachment = "activity_attachment"

type ActivityAttachmentFileSource struct {
	ID, ItemType, ItemID, RequirementID                string
	FileName, ContentType                              string
	FileSize                                           int64
	AttachmentDeleted                                  bool
	AttachmentCreated, AttachmentUpdated               time.Time
	StorageObjectID                                    string
	StoragePresent                                     bool
	StorageProvider, StorageBucket, StorageObjectKey   string
	StorageRegion, StorageContentType, StorageChecksum string
	StorageSize                                        int64
	StorageStatus                                      string
	StorageDeleted                                     bool
	StorageUpdated                                     time.Time
	ParentPresent, ParentDeleted                       bool
	ParentObjectType, ParentObjectID                   string
	ParentUpdated                                      time.Time
}

func (s ActivityAttachmentFileSource) Deleted() bool {
	return s.AttachmentDeleted || !s.ParentPresent || s.ParentDeleted ||
		(s.StoragePresent && (s.StorageDeleted || !strings.EqualFold(s.StorageStatus, "ACTIVE")))
}

func (s ActivityAttachmentFileSource) Unsupported() bool {
	if s.Deleted() {
		return false
	}
	itemType := strings.ToLower(strings.TrimSpace(s.ItemType))
	return (itemType != "comment" && itemType != "reply") || strings.TrimSpace(s.RequirementID) == "" || !s.StoragePresent ||
		!strings.EqualFold(s.StorageProvider, "s3") || strings.TrimSpace(s.StorageBucket) == "" ||
		strings.TrimSpace(s.StorageObjectKey) == ""
}

func (s ActivityAttachmentFileSource) Fingerprint() string {
	return contextv1.ActivityAttachmentFingerprint(contextv1.ActivityAttachmentFingerprintInput{
		ID: s.ID, ItemType: s.ItemType, ItemID: s.ItemID, RequirementID: s.RequirementID,
		FileName: s.FileName, ContentType: s.ContentType, FileSize: s.FileSize,
		AttachmentDeleted: s.AttachmentDeleted, AttachmentUpdated: s.AttachmentUpdated,
		StorageObjectID: s.StorageObjectID, StoragePresent: s.StoragePresent,
		StorageProvider: s.StorageProvider, StorageBucket: s.StorageBucket, StorageObjectKey: s.StorageObjectKey,
		StorageRegion: s.StorageRegion, StorageContentType: s.StorageContentType, StorageSize: s.StorageSize,
		StorageChecksum: s.StorageChecksum, StorageStatus: s.StorageStatus, StorageDeleted: s.StorageDeleted,
		StorageUpdated: s.StorageUpdated, ParentPresent: s.ParentPresent, ParentDeleted: s.ParentDeleted,
		ParentObjectType: s.ParentObjectType, ParentObjectID: s.ParentObjectID, ParentUpdated: s.ParentUpdated,
	})
}

type ActivityAttachmentRepository struct {
	database *sql.DB
	comments *mongo.Collection
}

func NewActivityAttachmentRepository(database *sql.DB, mongoDatabase *mongo.Database) (*ActivityAttachmentRepository, error) {
	if database == nil || mongoDatabase == nil {
		return nil, fmt.Errorf("activity attachment PostgreSQL and MongoDB sources are required")
	}
	return &ActivityAttachmentRepository{database: database, comments: mongoDatabase.Collection("activity_comments")}, nil
}

func (r *ActivityAttachmentRepository) FindActivityAttachmentFile(ctx context.Context, id string) (ActivityAttachmentFileSource, bool, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return ActivityAttachmentFileSource{}, false, fmt.Errorf("activity attachment ID is required")
	}
	const query = `
SELECT aa.id::text, COALESCE(aa.item_type, ''), COALESCE(aa.item_id::text, ''),
 COALESCE(aa.file_name, ''), COALESCE(aa.content_type, ''), COALESCE(aa.file_size, 0),
 aa.deleted_at IS NOT NULL, aa.created_at, aa.created_at,
 COALESCE(aa.storage_object_id::text, ''), so.id IS NOT NULL,
 COALESCE(so.provider, ''), COALESCE(so.bucket, ''), COALESCE(so.object_key, ''), COALESCE(so.region, ''),
 COALESCE(so.content_type, ''), COALESCE(so.size_bytes, 0), COALESCE(so.checksum, ''), COALESCE(so.status, ''),
 so.deleted_at IS NOT NULL, so.updated_at
FROM activity_attachments aa
LEFT JOIN storage_objects so ON so.id = aa.storage_object_id
WHERE aa.id = $1
LIMIT 1`
	var source ActivityAttachmentFileSource
	var storageUpdated sql.NullTime
	err := r.database.QueryRowContext(ctx, query, id).Scan(
		&source.ID, &source.ItemType, &source.ItemID, &source.FileName, &source.ContentType, &source.FileSize,
		&source.AttachmentDeleted, &source.AttachmentCreated, &source.AttachmentUpdated,
		&source.StorageObjectID, &source.StoragePresent, &source.StorageProvider, &source.StorageBucket,
		&source.StorageObjectKey, &source.StorageRegion, &source.StorageContentType, &source.StorageSize,
		&source.StorageChecksum, &source.StorageStatus, &source.StorageDeleted, &storageUpdated,
	)
	if err == sql.ErrNoRows {
		return ActivityAttachmentFileSource{}, false, nil
	}
	if err != nil {
		return ActivityAttachmentFileSource{}, false, fmt.Errorf("load activity attachment file %s: %w", id, err)
	}
	if storageUpdated.Valid {
		source.StorageUpdated = storageUpdated.Time
	}
	var parent struct {
		ID         string     `bson:"id"`
		ObjectType string     `bson:"object_type"`
		ObjectID   string     `bson:"object_id"`
		ItemType   string     `bson:"item_type"`
		UpdatedAt  time.Time  `bson:"updated_at"`
		DeletedAt  *time.Time `bson:"deleted_at,omitempty"`
	}
	err = r.comments.FindOne(ctx, bson.M{"id": source.ItemID, "item_type": source.ItemType}).Decode(&parent)
	if err != nil && !errorsIsMongoNotFound(err) {
		return ActivityAttachmentFileSource{}, false, fmt.Errorf("load activity attachment parent %s: %w", source.ItemID, err)
	}
	if err == nil {
		source.ParentPresent = true
		source.ParentDeleted = parent.DeletedAt != nil
		source.ParentObjectType = parent.ObjectType
		source.ParentObjectID = parent.ObjectID
		source.ParentUpdated = parent.UpdatedAt
		source.RequirementID, err = r.resolveRequirementID(ctx, parent.ObjectType, parent.ObjectID)
		if err != nil {
			return ActivityAttachmentFileSource{}, false, err
		}
	}
	return source, true, nil
}

func errorsIsMongoNotFound(err error) bool { return err == mongo.ErrNoDocuments }

func (r *ActivityAttachmentRepository) resolveRequirementID(ctx context.Context, objectType, objectID string) (string, error) {
	var requirementID string
	var query string
	switch strings.TrimSpace(objectType) {
	case "requirement":
		query = `SELECT id::text FROM requirements WHERE id = $1 AND deleted_at IS NULL`
	case "bug":
		query = `SELECT COALESCE(requirement_id::text, '') FROM bugs WHERE id = $1 AND deleted_at IS NULL`
	case "task":
		query = `SELECT requirement_id FROM (
 SELECT requirement_id::text, 1 AS priority FROM work_items WHERE id::text = $1 AND deleted_at IS NULL
 UNION ALL
 SELECT requirement_id::text, 2 AS priority FROM requirement_tasks WHERE id::text = $1 AND deleted_at IS NULL
) source ORDER BY priority LIMIT 1`
	default:
		return "", nil
	}
	err := r.database.QueryRowContext(ctx, query, strings.TrimSpace(objectID)).Scan(&requirementID)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("resolve activity attachment requirement: %w", err)
	}
	return strings.TrimSpace(requirementID), nil
}

func (r *ActivityAttachmentRepository) ListActiveActivityAttachmentFileIDs(ctx context.Context, afterID string, limit int) ([]string, error) {
	if limit <= 0 || limit > 1000 {
		return nil, fmt.Errorf("history batch limit must be between 1 and 1000")
	}
	const query = `
SELECT aa.id::text
FROM activity_attachments aa
JOIN storage_objects so ON so.id = aa.storage_object_id
WHERE aa.id::text > $1 AND aa.deleted_at IS NULL
  AND aa.item_type IN ('comment', 'reply')
  AND so.provider = 's3' AND so.status = 'ACTIVE' AND so.deleted_at IS NULL
ORDER BY aa.id::text ASC
LIMIT $2`
	rows, err := r.database.QueryContext(ctx, query, strings.TrimSpace(afterID), limit)
	if err != nil {
		return nil, fmt.Errorf("list active activity attachment files: %w", err)
	}
	defer rows.Close()
	ids := make([]string, 0, limit)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
