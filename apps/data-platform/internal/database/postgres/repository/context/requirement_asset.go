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

const SourceTypeRequirementAsset = "requirement_asset"

type RequirementAssetFileSource struct {
	ID                 string
	RequirementID      string
	ProjectID          string
	AssetType          string
	Title              string
	MIMEType           string
	SizeBytes          int64
	SourceType         string
	IsLatest           bool
	AssetDeleted       bool
	AssetCreated       time.Time
	AssetUpdated       time.Time
	DocumentID         string
	DocumentPresent    bool
	DocumentTitle      string
	DocumentFormat     string
	DocumentFileURL    string
	DocumentDeleted    bool
	DocumentUpdated    time.Time
	StorageObjectID    string
	StoragePresent     bool
	StorageProvider    string
	StorageBucket      string
	StorageObjectKey   string
	StorageRegion      string
	StorageContentType string
	StorageSize        int64
	StorageChecksum    string
	StorageStatus      string
	StorageDeleted     bool
	StorageUpdated     time.Time
}

func (s RequirementAssetFileSource) Deleted() bool {
	if s.AssetDeleted || !s.IsLatest {
		return true
	}
	if strings.TrimSpace(s.DocumentID) != "" && (!s.DocumentPresent || s.DocumentDeleted) {
		return true
	}
	return s.StoragePresent && (s.StorageDeleted || !strings.EqualFold(s.StorageStatus, "ACTIVE"))
}

func (s RequirementAssetFileSource) Unsupported() bool {
	if s.Deleted() {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(s.AssetType), "LINK") ||
		strings.TrimSpace(s.RequirementID) == "" ||
		!s.StoragePresent ||
		!strings.EqualFold(s.StorageProvider, "s3") ||
		strings.TrimSpace(s.StorageBucket) == "" ||
		strings.TrimSpace(s.StorageObjectKey) == ""
}

func (s RequirementAssetFileSource) Fingerprint() string {
	fields := []string{
		strings.TrimSpace(s.ID),
		strings.TrimSpace(s.RequirementID),
		strings.TrimSpace(s.ProjectID),
		strings.ToUpper(strings.TrimSpace(s.AssetType)),
		strings.TrimSpace(s.Title),
		strings.TrimSpace(s.MIMEType),
		strconv.FormatInt(s.SizeBytes, 10),
		strings.ToUpper(strings.TrimSpace(s.SourceType)),
		strconv.FormatBool(s.IsLatest),
		strconv.FormatBool(s.AssetDeleted),
		s.AssetUpdated.UTC().Format(time.RFC3339Nano),
		strings.TrimSpace(s.DocumentID),
		strconv.FormatBool(s.DocumentPresent),
		strings.TrimSpace(s.DocumentTitle),
		strings.TrimSpace(s.DocumentFormat),
		strings.TrimSpace(s.DocumentFileURL),
		strconv.FormatBool(s.DocumentDeleted),
		s.DocumentUpdated.UTC().Format(time.RFC3339Nano),
		strings.TrimSpace(s.StorageObjectID),
		strconv.FormatBool(s.StoragePresent),
		strings.ToLower(strings.TrimSpace(s.StorageProvider)),
		strings.TrimSpace(s.StorageBucket),
		strings.TrimSpace(s.StorageObjectKey),
		strings.TrimSpace(s.StorageRegion),
		strings.TrimSpace(s.StorageContentType),
		strconv.FormatInt(s.StorageSize, 10),
		strings.TrimSpace(s.StorageChecksum),
		strings.ToUpper(strings.TrimSpace(s.StorageStatus)),
		strconv.FormatBool(s.StorageDeleted),
		s.StorageUpdated.UTC().Format(time.RFC3339Nano),
	}
	sum := sha256.Sum256([]byte(strings.Join(fields, "\x00")))
	return hex.EncodeToString(sum[:])
}

type RequirementAssetRepository struct {
	database *sql.DB
}

func NewRequirementAssetRepository(database *sql.DB) (*RequirementAssetRepository, error) {
	if database == nil {
		return nil, fmt.Errorf("source PostgreSQL database is required")
	}
	return &RequirementAssetRepository{database: database}, nil
}

func (r *RequirementAssetRepository) FindRequirementAssetFile(ctx context.Context, id string) (RequirementAssetFileSource, bool, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return RequirementAssetFileSource{}, false, fmt.Errorf("requirement asset ID is required")
	}
	const query = `
SELECT
    ra.id::text, ra.requirement_id::text, ra.project_id::text,
    COALESCE(ra.asset_type, ''), COALESCE(ra.title, ''), COALESCE(ra.mime_type, ''),
    COALESCE(ra.size_bytes, 0), COALESCE(ra.source_type, ''), ra.is_latest,
    ra.deleted_at IS NOT NULL, ra.created_at, ra.updated_at,
    COALESCE(ra.document_id::text, ''), d.id IS NOT NULL,
    COALESCE(d.title, ''), COALESCE(d.format, ''), COALESCE(d.file_url, ''),
    d.deleted_at IS NOT NULL, d.updated_at,
    COALESCE(so.id::text, ''), so.id IS NOT NULL,
    COALESCE(so.provider, ''), COALESCE(so.bucket, ''), COALESCE(so.object_key, ''), COALESCE(so.region, ''),
    COALESCE(so.content_type, ''), COALESCE(so.size_bytes, 0), COALESCE(so.checksum, ''), COALESCE(so.status, ''),
    so.deleted_at IS NOT NULL, so.updated_at
FROM requirement_assets ra
LEFT JOIN documents d ON d.id = ra.document_id
LEFT JOIN storage_objects so ON so.id = CASE
    WHEN COALESCE(d.file_url, '') ~* '^storage://[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
        THEN substring(d.file_url FROM 11)::uuid
    WHEN COALESCE(ra.storage_url, '') ~* '^storage://[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
        THEN substring(ra.storage_url FROM 11)::uuid
    ELSE NULL
END
WHERE ra.id = $1
LIMIT 1`

	var source RequirementAssetFileSource
	var documentUpdated sql.NullTime
	var storageUpdated sql.NullTime
	err := r.database.QueryRowContext(ctx, query, id).Scan(
		&source.ID, &source.RequirementID, &source.ProjectID,
		&source.AssetType, &source.Title, &source.MIMEType,
		&source.SizeBytes, &source.SourceType, &source.IsLatest,
		&source.AssetDeleted, &source.AssetCreated, &source.AssetUpdated,
		&source.DocumentID, &source.DocumentPresent,
		&source.DocumentTitle, &source.DocumentFormat, &source.DocumentFileURL,
		&source.DocumentDeleted, &documentUpdated,
		&source.StorageObjectID, &source.StoragePresent,
		&source.StorageProvider, &source.StorageBucket, &source.StorageObjectKey, &source.StorageRegion,
		&source.StorageContentType, &source.StorageSize, &source.StorageChecksum, &source.StorageStatus,
		&source.StorageDeleted, &storageUpdated,
	)
	if err == sql.ErrNoRows {
		return RequirementAssetFileSource{}, false, nil
	}
	if err != nil {
		return RequirementAssetFileSource{}, false, fmt.Errorf("load requirement asset file %s: %w", id, err)
	}
	if documentUpdated.Valid {
		source.DocumentUpdated = documentUpdated.Time
	}
	if storageUpdated.Valid {
		source.StorageUpdated = storageUpdated.Time
	}
	return source, true, nil
}

func (r *RequirementAssetRepository) ListActiveRequirementAssetFileIDs(ctx context.Context, afterID string, limit int) ([]string, error) {
	if limit <= 0 || limit > 1000 {
		return nil, fmt.Errorf("history batch limit must be between 1 and 1000")
	}
	const query = `
SELECT ra.id::text
FROM requirement_assets ra
LEFT JOIN documents d ON d.id = ra.document_id
JOIN storage_objects so ON so.id = CASE
    WHEN COALESCE(d.file_url, '') ~* '^storage://[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
        THEN substring(d.file_url FROM 11)::uuid
    WHEN COALESCE(ra.storage_url, '') ~* '^storage://[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
        THEN substring(ra.storage_url FROM 11)::uuid
    ELSE NULL
END
WHERE ra.id::text > $1
  AND ra.is_latest = true AND ra.deleted_at IS NULL
  AND (ra.document_id IS NULL OR d.deleted_at IS NULL)
  AND UPPER(COALESCE(ra.asset_type, '')) <> 'LINK'
  AND so.provider = 's3' AND so.status = 'ACTIVE' AND so.deleted_at IS NULL
ORDER BY ra.id::text ASC
LIMIT $2`
	rows, err := r.database.QueryContext(ctx, query, strings.TrimSpace(afterID), limit)
	if err != nil {
		return nil, fmt.Errorf("list active requirement asset files: %w", err)
	}
	defer rows.Close()
	ids := make([]string, 0, limit)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan requirement asset file ID: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate requirement asset file IDs: %w", err)
	}
	return ids, nil
}
