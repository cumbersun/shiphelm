package logic

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/contextsync"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
)

type contextV2CurrentFileSource struct {
	RequirementID      string
	ActivityObjectType string
	ActivityObjectID   string
	Fingerprint        string
	Title              string
	PathText           string
	Eligible           bool
}

type contextV2FileBreadcrumb struct {
	SpaceName        string
	BusinessName     string
	ProjectName      string
	RequirementTitle string
	PhaseName        string
	NodeTitle        string
	WorkItemTitle    string
	TaskNo           string
}

func (breadcrumb contextV2FileBreadcrumb) pathText(leaf string) string {
	values := []string{
		breadcrumb.SpaceName,
		breadcrumb.BusinessName,
		breadcrumb.ProjectName,
		breadcrumb.RequirementTitle,
		breadcrumb.PhaseName,
		breadcrumb.NodeTitle,
		breadcrumb.WorkItemTitle,
		breadcrumb.TaskNo,
		leaf,
	}
	parts := make([]string, 0, len(values))
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			if len(parts) > 0 && strings.EqualFold(parts[len(parts)-1], value) {
				continue
			}
			parts = append(parts, value)
		}
	}
	return contextV1TruncateRunes(strings.Join(parts, " / "), 1024)
}

type contextV2TaskArtifactSource struct {
	ID, RequirementID, Title, FileName, Format, MIMEType string
	Breadcrumb                                           contextV2FileBreadcrumb
	ArtifactKind, ArtifactStatus                         string
	ArtifactDeleted                                      bool
	ArtifactUpdated                                      time.Time
	StorageObjectID                                      string
	StoragePresent                                       bool
	StorageProvider, StorageBucket, StorageObjectKey     string
	StorageRegion, StorageType, StorageChecksum          string
	StorageSize                                          int64
	StorageStatus                                        string
	StorageDeleted                                       bool
	StorageUpdated                                       sql.NullTime
}

type contextV2RequirementAssetSource struct {
	ID, RequirementID, ProjectID, AssetType, Title, MIMEType string
	Breadcrumb                                               contextV2FileBreadcrumb
	SizeBytes                                                int64
	SourceType                                               string
	IsLatest, AssetDeleted                                   bool
	AssetUpdated                                             time.Time
	DocumentID                                               string
	DocumentPresent                                          bool
	DocumentTitle, DocumentFormat, DocumentFileURL           string
	DocumentDeleted                                          bool
	DocumentUpdated                                          sql.NullTime
	StorageObjectID                                          string
	StoragePresent                                           bool
	StorageProvider, StorageBucket, StorageObjectKey         string
	StorageRegion, StorageContentType, StorageChecksum       string
	StorageSize                                              int64
	StorageStatus                                            string
	StorageDeleted                                           bool
	StorageUpdated                                           sql.NullTime
}

type contextV2ActivityAttachmentSource struct {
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
	StorageUpdated                                     sql.NullTime
	ParentPresent, ParentDeleted                       bool
	ParentObjectType, ParentObjectID                   string
	ParentUpdated                                      time.Time
}

func (l *ContextV2Logic) contextV2CurrentFileSource(ctx context.Context, sourceType, sourceID string) (contextV2CurrentFileSource, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return contextV2CurrentFileSource{}, ErrContextSourceUnavailable
	}
	switch sourceType {
	case "task_artifact":
		const query = `
SELECT ta.id::text, COALESCE(r.id::text, ''),
 COALESCE(s.name, ''), COALESCE(b.name, ''), COALESCE(p.name, ''), COALESCE(r.title, ''),
 COALESCE(rp.phase_name, ''), COALESCE(rn.title, ''), COALESCE(wi.title, ''), COALESCE(rt.task_no, ''),
 COALESCE(ta.title, ''), COALESCE(ta.file_name, ''), COALESCE(ta.format, ''), COALESCE(ta.mime_type, ''),
 COALESCE(ta.artifact_kind, ''), COALESCE(ta.status, ''), ta.deleted_at IS NOT NULL, ta.updated_at,
 COALESCE(ta.storage_object_id::text, ''), so.id IS NOT NULL, COALESCE(so.provider, ''), COALESCE(so.bucket, ''),
 COALESCE(so.object_key, ''), COALESCE(so.region, ''), COALESCE(so.content_type, ''), COALESCE(so.size_bytes, 0),
 COALESCE(so.checksum, ''), COALESCE(so.status, ''), so.deleted_at IS NOT NULL, so.updated_at
FROM task_artifacts ta
LEFT JOIN requirement_tasks rt ON rt.id = ta.task_id AND rt.deleted_at IS NULL
LEFT JOIN work_items wi ON wi.id::text = COALESCE(NULLIF(ta.work_item_id::text, ''), NULLIF(rt.work_item_id::text, '')) AND wi.deleted_at IS NULL
LEFT JOIN requirement_nodes rn ON rn.id::text = COALESCE(NULLIF(ta.requirement_node_id::text, ''), NULLIF(wi.requirement_node_id::text, ''), NULLIF(rt.requirement_node_id::text, '')) AND rn.deleted_at IS NULL
LEFT JOIN requirement_phases rp ON rp.id = rn.requirement_phase_id AND rp.deleted_at IS NULL
LEFT JOIN requirements r ON r.id::text = COALESCE(NULLIF(rt.requirement_id::text, ''), NULLIF(wi.requirement_id::text, ''), NULLIF(rn.requirement_id::text, '')) AND r.deleted_at IS NULL
LEFT JOIN projects p ON p.id = r.project_id AND p.deleted_at IS NULL
LEFT JOIN spaces s ON s.id = p.space_id AND s.deleted_at IS NULL
LEFT JOIN business b ON b.id = COALESCE(r.business_id, p.business_id) AND b.deleted_at IS NULL
LEFT JOIN storage_objects so ON so.id = ta.storage_object_id
WHERE ta.id = ? LIMIT 1`
		var source contextV2TaskArtifactSource
		row := l.svcCtx.DefaultDB.WithContext(ctx).Raw(query, sourceID).Row()
		err := row.Scan(&source.ID, &source.RequirementID,
			&source.Breadcrumb.SpaceName, &source.Breadcrumb.BusinessName, &source.Breadcrumb.ProjectName,
			&source.Breadcrumb.RequirementTitle, &source.Breadcrumb.PhaseName, &source.Breadcrumb.NodeTitle,
			&source.Breadcrumb.WorkItemTitle, &source.Breadcrumb.TaskNo,
			&source.Title, &source.FileName, &source.Format, &source.MIMEType,
			&source.ArtifactKind, &source.ArtifactStatus, &source.ArtifactDeleted, &source.ArtifactUpdated,
			&source.StorageObjectID, &source.StoragePresent, &source.StorageProvider, &source.StorageBucket,
			&source.StorageObjectKey, &source.StorageRegion, &source.StorageType, &source.StorageSize,
			&source.StorageChecksum, &source.StorageStatus, &source.StorageDeleted, &source.StorageUpdated)
		if err == sql.ErrNoRows {
			return contextV2CurrentFileSource{}, nil
		}
		if err != nil {
			return contextV2CurrentFileSource{}, err
		}
		eligible := !source.ArtifactDeleted && strings.EqualFold(source.ArtifactStatus, "ACTIVE") &&
			strings.EqualFold(source.ArtifactKind, "FILE") && source.RequirementID != "" && source.StoragePresent &&
			!source.StorageDeleted && strings.EqualFold(source.StorageStatus, "ACTIVE") &&
			strings.EqualFold(source.StorageProvider, "s3") && source.StorageBucket != "" && source.StorageObjectKey != ""
		title := contextV2FirstNonEmpty(source.Title, source.FileName, "任务附件")
		pathText := source.Breadcrumb.pathText(contextV2FirstNonEmpty(source.FileName, source.Title, "任务附件"))
		return contextV2CurrentFileSource{
			RequirementID: source.RequirementID, Fingerprint: source.fingerprint(),
			Title: title, PathText: pathText, Eligible: eligible,
		}, nil
	case "requirement_asset":
		const query = `
SELECT ra.id::text, COALESCE(r.id::text, ''), COALESCE(p.id::text, ''),
 COALESCE(s.name, ''), COALESCE(b.name, ''), COALESCE(p.name, ''), COALESCE(r.title, ''),
 COALESCE(rp.phase_name, ''), COALESCE(rn.title, ''), COALESCE(wi.title, ''), COALESCE(rt.task_no, ''),
 COALESCE(ra.asset_type, ''), COALESCE(ra.title, ''), COALESCE(ra.mime_type, ''), COALESCE(ra.size_bytes, 0),
 COALESCE(ra.source_type, ''), ra.is_latest, ra.deleted_at IS NOT NULL, ra.updated_at,
 COALESCE(ra.document_id::text, ''), d.id IS NOT NULL, COALESCE(d.title, ''), COALESCE(d.format, ''),
 COALESCE(d.file_url, ''), d.deleted_at IS NOT NULL, d.updated_at,
 COALESCE(so.id::text, ''), so.id IS NOT NULL, COALESCE(so.provider, ''), COALESCE(so.bucket, ''),
 COALESCE(so.object_key, ''), COALESCE(so.region, ''), COALESCE(so.content_type, ''), COALESCE(so.size_bytes, 0),
 COALESCE(so.checksum, ''), COALESCE(so.status, ''), so.deleted_at IS NOT NULL, so.updated_at
FROM requirement_assets ra
LEFT JOIN requirement_tasks rt ON rt.id = ra.requirement_task_id AND rt.deleted_at IS NULL
LEFT JOIN work_items wi ON wi.id::text = rt.work_item_id::text AND wi.deleted_at IS NULL
LEFT JOIN requirement_nodes rn ON rn.id::text = COALESCE(NULLIF(ra.requirement_node_id::text, ''), NULLIF(wi.requirement_node_id::text, ''), NULLIF(rt.requirement_node_id::text, '')) AND rn.deleted_at IS NULL
LEFT JOIN requirement_phases rp ON rp.id::text = COALESCE(NULLIF(ra.requirement_phase_id::text, ''), NULLIF(rn.requirement_phase_id::text, '')) AND rp.deleted_at IS NULL
LEFT JOIN requirements r ON r.id = ra.requirement_id AND r.deleted_at IS NULL
LEFT JOIN projects p ON p.id = ra.project_id AND p.deleted_at IS NULL
LEFT JOIN spaces s ON s.id = p.space_id AND s.deleted_at IS NULL
LEFT JOIN business b ON b.id = COALESCE(r.business_id, p.business_id) AND b.deleted_at IS NULL
LEFT JOIN documents d ON d.id = ra.document_id
LEFT JOIN storage_objects so ON so.id = CASE
 WHEN COALESCE(d.file_url, '') ~* '^storage://[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$' THEN substring(d.file_url FROM 11)::uuid
 WHEN COALESCE(ra.storage_url, '') ~* '^storage://[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$' THEN substring(ra.storage_url FROM 11)::uuid
 ELSE NULL END
WHERE ra.id = ? LIMIT 1`
		var source contextV2RequirementAssetSource
		row := l.svcCtx.DefaultDB.WithContext(ctx).Raw(query, sourceID).Row()
		err := row.Scan(&source.ID, &source.RequirementID, &source.ProjectID,
			&source.Breadcrumb.SpaceName, &source.Breadcrumb.BusinessName, &source.Breadcrumb.ProjectName,
			&source.Breadcrumb.RequirementTitle, &source.Breadcrumb.PhaseName, &source.Breadcrumb.NodeTitle,
			&source.Breadcrumb.WorkItemTitle, &source.Breadcrumb.TaskNo,
			&source.AssetType, &source.Title, &source.MIMEType,
			&source.SizeBytes, &source.SourceType, &source.IsLatest, &source.AssetDeleted, &source.AssetUpdated,
			&source.DocumentID, &source.DocumentPresent, &source.DocumentTitle, &source.DocumentFormat, &source.DocumentFileURL,
			&source.DocumentDeleted, &source.DocumentUpdated, &source.StorageObjectID, &source.StoragePresent,
			&source.StorageProvider, &source.StorageBucket, &source.StorageObjectKey, &source.StorageRegion,
			&source.StorageContentType, &source.StorageSize, &source.StorageChecksum, &source.StorageStatus,
			&source.StorageDeleted, &source.StorageUpdated)
		if err == sql.ErrNoRows {
			return contextV2CurrentFileSource{}, nil
		}
		if err != nil {
			return contextV2CurrentFileSource{}, err
		}
		documentCurrent := source.DocumentID == "" || (source.DocumentPresent && !source.DocumentDeleted)
		eligible := !source.AssetDeleted && source.IsLatest && documentCurrent && !strings.EqualFold(source.AssetType, "LINK") &&
			source.RequirementID != "" && source.StoragePresent && !source.StorageDeleted && strings.EqualFold(source.StorageStatus, "ACTIVE") &&
			strings.EqualFold(source.StorageProvider, "s3") && source.StorageBucket != "" && source.StorageObjectKey != ""
		title := contextV2FirstNonEmpty(source.Title, source.DocumentTitle, "需求附件")
		pathText := source.Breadcrumb.pathText(contextV2FirstNonEmpty(source.DocumentTitle, source.Title, "需求附件"))
		return contextV2CurrentFileSource{
			RequirementID: source.RequirementID, Fingerprint: source.fingerprint(),
			Title: title, PathText: pathText, Eligible: eligible,
		}, nil
	case "activity_attachment":
		if l.svcCtx.MongoDB == nil {
			return contextV2CurrentFileSource{}, ErrContextSourceUnavailable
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
WHERE aa.id = ? LIMIT 1`
		var source contextV2ActivityAttachmentSource
		row := l.svcCtx.DefaultDB.WithContext(ctx).Raw(query, sourceID).Row()
		err := row.Scan(
			&source.ID, &source.ItemType, &source.ItemID, &source.FileName, &source.ContentType, &source.FileSize,
			&source.AttachmentDeleted, &source.AttachmentCreated, &source.AttachmentUpdated,
			&source.StorageObjectID, &source.StoragePresent, &source.StorageProvider, &source.StorageBucket,
			&source.StorageObjectKey, &source.StorageRegion, &source.StorageContentType, &source.StorageSize,
			&source.StorageChecksum, &source.StorageStatus, &source.StorageDeleted, &source.StorageUpdated,
		)
		if err == sql.ErrNoRows {
			return contextV2CurrentFileSource{}, nil
		}
		if err != nil {
			return contextV2CurrentFileSource{}, err
		}
		var parent activityCommentDocument
		err = l.svcCtx.MongoDB.Collection(activityCommentsCollection).FindOne(ctx, bson.M{
			"id": source.ItemID, "item_type": source.ItemType,
		}).Decode(&parent)
		if err != nil && !errors.Is(err, mongo.ErrNoDocuments) {
			return contextV2CurrentFileSource{}, err
		}
		if err == nil {
			source.ParentPresent = true
			source.ParentDeleted = parent.DeletedAt != nil
			source.ParentObjectType = parent.ObjectType
			source.ParentObjectID = parent.ObjectID
			source.ParentUpdated = parent.UpdatedAt
			source.RequirementID, err = l.contextV2ActivityObjectRequirementID(ctx, parent.ObjectType, parent.ObjectID)
			if err != nil {
				return contextV2CurrentFileSource{}, err
			}
		}
		eligible := !source.AttachmentDeleted && source.ParentPresent && !source.ParentDeleted &&
			(source.ItemType == "comment" || source.ItemType == "reply") && source.RequirementID != "" &&
			source.StoragePresent && !source.StorageDeleted && strings.EqualFold(source.StorageStatus, "ACTIVE") &&
			strings.EqualFold(source.StorageProvider, "s3") && source.StorageBucket != "" && source.StorageObjectKey != ""
		title := contextV2FirstNonEmpty(source.FileName, "评论附件")
		pathText := strings.Join([]string{source.RequirementID, "评论", title}, " / ")
		return contextV2CurrentFileSource{
			RequirementID: source.RequirementID, ActivityObjectType: source.ParentObjectType, ActivityObjectID: source.ParentObjectID,
			Fingerprint: source.fingerprint(),
			Title:       title, PathText: pathText, Eligible: eligible,
		}, nil
	default:
		return contextV2CurrentFileSource{}, ErrContextV2EvidenceInvalid
	}
}

func (l *ContextV2Logic) contextV2ActivityObjectRequirementID(ctx context.Context, objectType, objectID string) (string, error) {
	var query string
	args := []any{objectID}
	switch strings.TrimSpace(objectType) {
	case "requirement":
		query = `SELECT id::text FROM requirements WHERE id = ? AND deleted_at IS NULL`
	case "bug":
		query = `SELECT COALESCE(requirement_id::text, '') FROM bugs WHERE id = ? AND deleted_at IS NULL`
	case "task":
		query = `SELECT requirement_id FROM (
 SELECT requirement_id::text, 1 AS priority FROM work_items WHERE id = ? AND deleted_at IS NULL
 UNION ALL
 SELECT requirement_id::text, 2 AS priority FROM requirement_tasks WHERE id::text = ? AND deleted_at IS NULL
) source ORDER BY priority LIMIT 1`
		args = append(args, objectID)
	default:
		return "", nil
	}
	row := l.svcCtx.DefaultDB.WithContext(ctx).Raw(query, args...).Row()
	var requirementID string
	if err := row.Scan(&requirementID); err == sql.ErrNoRows {
		return "", nil
	} else if err != nil {
		return "", err
	}
	return strings.TrimSpace(requirementID), nil
}

func contextV2FirstNonEmpty(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}

func (s contextV2TaskArtifactSource) fingerprint() string {
	storageUpdated := time.Time{}
	if s.StorageUpdated.Valid {
		storageUpdated = s.StorageUpdated.Time
	}
	return contextV2Fingerprint([]string{
		s.ID, s.RequirementID, s.Title, s.FileName, s.Format, s.MIMEType,
		strings.ToUpper(strings.TrimSpace(s.ArtifactKind)), strings.ToUpper(strings.TrimSpace(s.ArtifactStatus)),
		strconv.FormatBool(s.ArtifactDeleted), s.ArtifactUpdated.UTC().Format(time.RFC3339Nano), s.StorageObjectID,
		strconv.FormatBool(s.StoragePresent), strings.ToLower(strings.TrimSpace(s.StorageProvider)), s.StorageBucket,
		s.StorageObjectKey, s.StorageRegion, s.StorageType, strconv.FormatInt(s.StorageSize, 10), s.StorageChecksum,
		strings.ToUpper(strings.TrimSpace(s.StorageStatus)), strconv.FormatBool(s.StorageDeleted), storageUpdated.UTC().Format(time.RFC3339Nano),
	})
}

func (s contextV2RequirementAssetSource) fingerprint() string {
	documentUpdated, storageUpdated := time.Time{}, time.Time{}
	if s.DocumentUpdated.Valid {
		documentUpdated = s.DocumentUpdated.Time
	}
	if s.StorageUpdated.Valid {
		storageUpdated = s.StorageUpdated.Time
	}
	return contextV2Fingerprint([]string{
		s.ID, s.RequirementID, s.ProjectID, strings.ToUpper(strings.TrimSpace(s.AssetType)), s.Title, s.MIMEType,
		strconv.FormatInt(s.SizeBytes, 10), strings.ToUpper(strings.TrimSpace(s.SourceType)), strconv.FormatBool(s.IsLatest),
		strconv.FormatBool(s.AssetDeleted), s.AssetUpdated.UTC().Format(time.RFC3339Nano), s.DocumentID,
		strconv.FormatBool(s.DocumentPresent), s.DocumentTitle, s.DocumentFormat, s.DocumentFileURL,
		strconv.FormatBool(s.DocumentDeleted), documentUpdated.UTC().Format(time.RFC3339Nano), s.StorageObjectID,
		strconv.FormatBool(s.StoragePresent), strings.ToLower(strings.TrimSpace(s.StorageProvider)), s.StorageBucket,
		s.StorageObjectKey, s.StorageRegion, s.StorageContentType, strconv.FormatInt(s.StorageSize, 10), s.StorageChecksum,
		strings.ToUpper(strings.TrimSpace(s.StorageStatus)), strconv.FormatBool(s.StorageDeleted), storageUpdated.UTC().Format(time.RFC3339Nano),
	})
}

func (s contextV2ActivityAttachmentSource) fingerprint() string {
	storageUpdated := time.Time{}
	if s.StorageUpdated.Valid {
		storageUpdated = s.StorageUpdated.Time
	}
	return contextsync.ActivityAttachmentFingerprint(contextsync.ActivityAttachmentFingerprintInput{
		ID: s.ID, ItemType: s.ItemType, ItemID: s.ItemID, RequirementID: s.RequirementID,
		FileName: s.FileName, ContentType: s.ContentType, FileSize: s.FileSize,
		AttachmentDeleted: s.AttachmentDeleted, AttachmentUpdated: s.AttachmentUpdated,
		StorageObjectID: s.StorageObjectID, StoragePresent: s.StoragePresent,
		StorageProvider: s.StorageProvider, StorageBucket: s.StorageBucket, StorageObjectKey: s.StorageObjectKey,
		StorageRegion: s.StorageRegion, StorageContentType: s.StorageContentType, StorageSize: s.StorageSize,
		StorageChecksum: s.StorageChecksum, StorageStatus: s.StorageStatus, StorageDeleted: s.StorageDeleted,
		StorageUpdated: storageUpdated, ParentPresent: s.ParentPresent, ParentDeleted: s.ParentDeleted,
		ParentObjectType: s.ParentObjectType, ParentObjectID: s.ParentObjectID, ParentUpdated: s.ParentUpdated,
	})
}

func contextV2Fingerprint(fields []string) string {
	for index := range fields {
		fields[index] = strings.TrimSpace(fields[index])
	}
	sum := sha256.Sum256([]byte(strings.Join(fields, "\x00")))
	return hex.EncodeToString(sum[:])
}
