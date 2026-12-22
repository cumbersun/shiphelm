package contextrepo

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const SourceTypeTaskArtifact = "task_artifact"

type TaskArtifactFileSource struct {
	ID               string
	RequirementID    string
	Title            string
	FileName         string
	Format           string
	MIMEType         string
	ArtifactKind     string
	ArtifactStatus   string
	ArtifactDeleted  bool
	ArtifactCreated  time.Time
	ArtifactUpdated  time.Time
	StorageObjectID  string
	StoragePresent   bool
	StorageProvider  string
	StorageBucket    string
	StorageObjectKey string
	StorageRegion    string
	StorageType      string
	StorageSize      int64
	StorageChecksum  string
	StorageStatus    string
	StorageDeleted   bool
	StorageUpdated   time.Time
}

func (s TaskArtifactFileSource) Deleted() bool {
	return s.ArtifactDeleted || !strings.EqualFold(s.ArtifactStatus, "ACTIVE") ||
		(s.StoragePresent && (s.StorageDeleted || !strings.EqualFold(s.StorageStatus, "ACTIVE")))
}

func (s TaskArtifactFileSource) Unsupported() bool {
	if s.Deleted() {
		return false
	}
	return !strings.EqualFold(s.ArtifactKind, "FILE") ||
		strings.TrimSpace(s.RequirementID) == "" ||
		!s.StoragePresent ||
		!strings.EqualFold(s.StorageProvider, "s3") ||
		strings.TrimSpace(s.StorageBucket) == "" ||
		strings.TrimSpace(s.StorageObjectKey) == ""
}

func (s TaskArtifactFileSource) Fingerprint() string {
	fields := []string{
		strings.TrimSpace(s.ID),
		strings.TrimSpace(s.RequirementID),
		strings.TrimSpace(s.Title),
		strings.TrimSpace(s.FileName),
		strings.TrimSpace(s.Format),
		strings.TrimSpace(s.MIMEType),
		strings.ToUpper(strings.TrimSpace(s.ArtifactKind)),
		strings.ToUpper(strings.TrimSpace(s.ArtifactStatus)),
		strconv.FormatBool(s.ArtifactDeleted),
		s.ArtifactUpdated.UTC().Format(time.RFC3339Nano),
		strings.TrimSpace(s.StorageObjectID),
		strconv.FormatBool(s.StoragePresent),
		strings.ToLower(strings.TrimSpace(s.StorageProvider)),
		strings.TrimSpace(s.StorageBucket),
		strings.TrimSpace(s.StorageObjectKey),
		strings.TrimSpace(s.StorageRegion),
		strings.TrimSpace(s.StorageType),
		strconv.FormatInt(s.StorageSize, 10),
		strings.TrimSpace(s.StorageChecksum),
		strings.ToUpper(strings.TrimSpace(s.StorageStatus)),
		strconv.FormatBool(s.StorageDeleted),
		s.StorageUpdated.UTC().Format(time.RFC3339Nano),
	}
	sum := sha256.Sum256([]byte(strings.Join(fields, "\x00")))
	return hex.EncodeToString(sum[:])
}

type TaskArtifactRepository struct {
	database *sql.DB
}

func NewTaskArtifactRepository(database *sql.DB) (*TaskArtifactRepository, error) {
	if database == nil {
		return nil, fmt.Errorf("source PostgreSQL database is required")
	}
	return &TaskArtifactRepository{database: database}, nil
}

func (r *TaskArtifactRepository) FindTaskArtifactFile(ctx context.Context, id string) (TaskArtifactFileSource, bool, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return TaskArtifactFileSource{}, false, fmt.Errorf("task artifact ID is required")
	}
	const query = `
SELECT
    ta.id::text,
    COALESCE(rt.requirement_id::text, wi.requirement_id::text, rn.requirement_id::text, ''),
    COALESCE(ta.title, ''), COALESCE(ta.file_name, ''), COALESCE(ta.format, ''), COALESCE(ta.mime_type, ''),
    COALESCE(ta.artifact_kind, ''), COALESCE(ta.status, ''), ta.deleted_at IS NOT NULL, ta.created_at, ta.updated_at,
    COALESCE(ta.storage_object_id::text, ''), so.id IS NOT NULL,
    COALESCE(so.provider, ''), COALESCE(so.bucket, ''), COALESCE(so.object_key, ''), COALESCE(so.region, ''),
    COALESCE(so.content_type, ''), COALESCE(so.size_bytes, 0), COALESCE(so.checksum, ''), COALESCE(so.status, ''),
    so.deleted_at IS NOT NULL, so.updated_at
FROM task_artifacts ta
LEFT JOIN requirement_tasks rt ON rt.id = ta.task_id AND rt.deleted_at IS NULL
LEFT JOIN work_items wi ON wi.id::text = ta.work_item_id::text AND wi.deleted_at IS NULL
LEFT JOIN requirement_nodes rn ON rn.id = ta.requirement_node_id AND rn.deleted_at IS NULL
LEFT JOIN storage_objects so ON so.id = ta.storage_object_id
WHERE ta.id = $1
LIMIT 1`

	var source TaskArtifactFileSource
	var storageUpdated sql.NullTime
	err := r.database.QueryRowContext(ctx, query, id).Scan(
		&source.ID, &source.RequirementID,
		&source.Title, &source.FileName, &source.Format, &source.MIMEType,
		&source.ArtifactKind, &source.ArtifactStatus, &source.ArtifactDeleted, &source.ArtifactCreated, &source.ArtifactUpdated,
		&source.StorageObjectID, &source.StoragePresent,
		&source.StorageProvider, &source.StorageBucket, &source.StorageObjectKey, &source.StorageRegion,
		&source.StorageType, &source.StorageSize, &source.StorageChecksum, &source.StorageStatus,
		&source.StorageDeleted, &storageUpdated,
	)
	if err == sql.ErrNoRows {
		return TaskArtifactFileSource{}, false, nil
	}
	if err != nil {
		return TaskArtifactFileSource{}, false, fmt.Errorf("load task artifact file %s: %w", id, err)
	}
	if storageUpdated.Valid {
		source.StorageUpdated = storageUpdated.Time
	}
	return source, true, nil
}

func (r *TaskArtifactRepository) ListActiveTaskArtifactFileIDs(ctx context.Context, afterID string, limit int) ([]string, error) {
	if limit <= 0 || limit > 1000 {
		return nil, fmt.Errorf("history batch limit must be between 1 and 1000")
	}
	const query = `
SELECT ta.id::text
FROM task_artifacts ta
JOIN storage_objects so ON so.id = ta.storage_object_id
WHERE ta.id::text > $1
  AND ta.artifact_kind = 'FILE'
  AND ta.status = 'ACTIVE' AND ta.deleted_at IS NULL
  AND so.provider = 's3'
  AND so.status = 'ACTIVE' AND so.deleted_at IS NULL
ORDER BY ta.id::text ASC
LIMIT $2`
	rows, err := r.database.QueryContext(ctx, query, strings.TrimSpace(afterID), limit)
	if err != nil {
		return nil, fmt.Errorf("list active task artifact files: %w", err)
	}
	defer rows.Close()
	ids := make([]string, 0, limit)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan task artifact file ID: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate task artifact file IDs: %w", err)
	}
	return ids, nil
}
