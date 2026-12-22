package model

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

type TaskArtifact struct {
	Id                  string         `db:"id"`
	RequirementId       string         `db:"requirement_id"`
	TaskId              sql.NullString `db:"task_id"`
	RequirementNodeId   string         `db:"requirement_node_id"`
	StorageObjectId     string         `db:"storage_object_id"`
	Format              string         `db:"format"`
	MimeType            string         `db:"mime_type"`
	FileName            sql.NullString `db:"file_name"`
	Title               sql.NullString `db:"title"`
	SizeBytes           sql.NullInt64  `db:"size_bytes"`
	ChecksumSha256      sql.NullString `db:"checksum_sha256"`
	Status              string         `db:"status"`
	CreatedAt           time.Time      `db:"created_at"`
	UpdatedAt           time.Time      `db:"updated_at"`
	CreatedBy           sql.NullString `db:"created_by"`
	UpdatedBy           sql.NullString `db:"updated_by"`
	DeletedAt           sql.NullTime   `db:"deleted_at"`
	Extra               string         `db:"extra"`
	WorkItemId          sql.NullString `db:"work_item_id"`  // 所属 work-item；requirement work-item 允许多个终稿
	ArtifactType        string         `db:"artifact_type"` // WORK_ITEM_INPUT | DRAFT | FINAL
	ArtifactKind        string         `db:"artifact_kind"` // FILE | LINK
	SourceUrl           sql.NullString `db:"source_url"`
	StorageObjectKey    string         `db:"object_key"`
	StorageObjectBucket string         `db:"bucket"`
}

type TaskArtifactsModel interface {
	Insert(ctx context.Context, data *TaskArtifact) error
	UpdateContent(ctx context.Context, data *TaskArtifact) error
	SoftDelete(ctx context.Context, id, updatedBy string) error
	FindOne(ctx context.Context, id string) (*TaskArtifact, error)
	FindActiveByTask(ctx context.Context, taskID string) ([]*TaskArtifact, error)
	FindActiveByNode(ctx context.Context, nodeID string) ([]*TaskArtifact, error)
	FindActiveByIDs(ctx context.Context, ids []string) ([]*TaskArtifact, error)
	FindActiveByTaskAndFileNames(ctx context.Context, taskID string, fileNames []string) ([]*TaskArtifact, error)
	FindActiveByWorkItemID(ctx context.Context, workItemID, artifactType string) ([]*TaskArtifact, error)
	FindActiveByWorkItemIDs(ctx context.Context, workItemIDs []string, artifactType string) ([]*TaskArtifact, error)
	UpdateArtifactType(ctx context.Context, id, artifactType, updatedBy string) error
	CountActiveByTaskAndIDs(ctx context.Context, taskID string, artifactIDs []string) (int, error)
}

type defaultTaskArtifactsModel struct {
	conn  sqlx.SqlConn
	table string
}

func NewTaskArtifactsModel(conn sqlx.SqlConn) TaskArtifactsModel {
	return &defaultTaskArtifactsModel{conn: conn, table: `"public"."task_artifacts"`}
}

func (m *defaultTaskArtifactsModel) Insert(ctx context.Context, data *TaskArtifact) error {
	query := fmt.Sprintf(`insert into %s
		(id, task_id, requirement_node_id, storage_object_id, format, mime_type, file_name, title, size_bytes, checksum_sha256, status, created_by, updated_by, deleted_at, extra, work_item_id, artifact_type, artifact_kind, source_url, requirement_id)
		values ($1,NULLIF($2,'')::uuid,NULLIF($3,'')::uuid,NULLIF($4,'')::uuid,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,NULLIF($16,'')::uuid,$17,$18,$19,NULLIF($20,'')::uuid)`, m.table)
	_, err := m.conn.ExecCtx(ctx, query,
		data.Id, nullableUUIDString(data.TaskId), strings.TrimSpace(data.RequirementNodeId), data.StorageObjectId, data.Format, data.MimeType,
		data.FileName, data.Title, data.SizeBytes, data.ChecksumSha256, firstNonEmptyStorageStatus(data.Status),
		data.CreatedBy, data.UpdatedBy, data.DeletedAt, firstNonEmptyJSON(data.Extra),
		nullableUUIDString(data.WorkItemId), data.ArtifactType, firstNonEmptyArtifactKind(data.ArtifactKind), data.SourceUrl, data.RequirementId,
	)
	return err
}

func nullableUUIDString(ns sql.NullString) string {
	if ns.Valid {
		return ns.String
	}
	return ""
}

func (m *defaultTaskArtifactsModel) SoftDelete(ctx context.Context, id, updatedBy string) error {
	query := fmt.Sprintf(`update %s
		set deleted_at = now(),
		    updated_at = now(),
		    updated_by = NULLIF($2, '')::uuid
		where id = $1 and deleted_at is null`, m.table)
	_, err := m.conn.ExecCtx(ctx, query, strings.TrimSpace(id), strings.TrimSpace(updatedBy))
	return err
}

func (m *defaultTaskArtifactsModel) UpdateContent(ctx context.Context, data *TaskArtifact) error {
	query := fmt.Sprintf(`update %s
		set storage_object_id = NULLIF($2, '')::uuid,
		    format = $3,
		    mime_type = $4,
		    file_name = $5,
		    title = $6,
		    size_bytes = $7,
		    checksum_sha256 = $8,
		    status = $9,
		    updated_by = $10,
		    extra = $11,
		    work_item_id = NULLIF($12, '')::uuid,
		    artifact_type = $13,
		    artifact_kind = $14,
		    source_url = $15,
		    updated_at = now()
		where id = $1 and deleted_at is null`, m.table)
	_, err := m.conn.ExecCtx(ctx, query,
		data.Id,
		data.StorageObjectId,
		data.Format,
		data.MimeType,
		data.FileName,
		data.Title,
		data.SizeBytes,
		data.ChecksumSha256,
		firstNonEmptyStorageStatus(data.Status),
		data.UpdatedBy,
		firstNonEmptyJSON(data.Extra),
		nullableUUIDString(data.WorkItemId),
		data.ArtifactType,
		firstNonEmptyArtifactKind(data.ArtifactKind),
		data.SourceUrl,
	)
	return err
}

func (m *defaultTaskArtifactsModel) FindOne(ctx context.Context, id string) (*TaskArtifact, error) {
	rows, err := m.find(ctx, "ta.id = $1", strings.TrimSpace(id))
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, ErrNotFound
	}
	return rows[0], nil
}

func (m *defaultTaskArtifactsModel) FindActiveByTask(ctx context.Context, taskID string) ([]*TaskArtifact, error) {
	return m.find(ctx, "ta.task_id = $1 and ta.status = 'ACTIVE' and ta.deleted_at is null", strings.TrimSpace(taskID))
}

func (m *defaultTaskArtifactsModel) FindActiveByNode(ctx context.Context, nodeID string) ([]*TaskArtifact, error) {
	return m.find(ctx, "ta.requirement_node_id = $1 and ta.status = 'ACTIVE' and ta.deleted_at is null", strings.TrimSpace(nodeID))
}

func (m *defaultTaskArtifactsModel) FindActiveByIDs(ctx context.Context, ids []string) ([]*TaskArtifact, error) {
	ids = compactModelStrings(ids)
	if len(ids) == 0 {
		return []*TaskArtifact{}, nil
	}
	args := make([]any, 0, len(ids))
	placeholders := make([]string, 0, len(ids))
	for _, id := range ids {
		args = append(args, id)
		placeholders = append(placeholders, fmt.Sprintf("$%d", len(args)))
	}
	return m.find(ctx, fmt.Sprintf("ta.id in (%s) and ta.status = 'ACTIVE' and ta.deleted_at is null", strings.Join(placeholders, ",")), args...)
}

func (m *defaultTaskArtifactsModel) FindActiveByWorkItemID(ctx context.Context, workItemID, artifactType string) ([]*TaskArtifact, error) {
	return m.FindActiveByWorkItemIDs(ctx, []string{workItemID}, artifactType)
}

func (m *defaultTaskArtifactsModel) FindActiveRequirementDocuments(ctx context.Context, requirementID string) ([]*TaskArtifact, error) {
	return m.find(ctx, "ta.requirement_id = $1 and ta.requirement_node_id is null and ta.work_item_id is null and ta.task_id is null and ta.artifact_type = 'FINAL' and ta.status = 'ACTIVE' and ta.deleted_at is null", strings.TrimSpace(requirementID))
}

func (m *defaultTaskArtifactsModel) FindActiveByWorkItemIDs(ctx context.Context, workItemIDs []string, artifactType string) ([]*TaskArtifact, error) {
	workItemIDs = compactModelStrings(workItemIDs)
	if len(workItemIDs) == 0 {
		return []*TaskArtifact{}, nil
	}
	args := make([]any, 0, len(workItemIDs)+1)
	placeholders := make([]string, 0, len(workItemIDs))
	for _, workItemID := range workItemIDs {
		args = append(args, workItemID)
		placeholders = append(placeholders, fmt.Sprintf("$%d", len(args)))
	}
	where := fmt.Sprintf("ta.work_item_id in (%s) and ta.status = 'ACTIVE' and ta.deleted_at is null", strings.Join(placeholders, ","))
	artifactType = strings.TrimSpace(artifactType)
	if artifactType != "" {
		args = append(args, artifactType)
		where += fmt.Sprintf(" and ta.artifact_type = $%d", len(args))
	}
	return m.find(ctx, where, args...)
}

func (m *defaultTaskArtifactsModel) FindActiveByTaskAndFileNames(ctx context.Context, taskID string, fileNames []string) ([]*TaskArtifact, error) {
	fileNames = compactModelStrings(fileNames)
	if len(fileNames) == 0 {
		return []*TaskArtifact{}, nil
	}
	args := []any{strings.TrimSpace(taskID)}
	placeholders := make([]string, 0, len(fileNames))
	for _, fileName := range fileNames {
		args = append(args, fileName)
		placeholders = append(placeholders, fmt.Sprintf("$%d", len(args)))
	}
	return m.find(ctx, fmt.Sprintf("ta.task_id = $1 and ta.file_name in (%s) and ta.status = 'ACTIVE' and ta.deleted_at is null", strings.Join(placeholders, ",")), args...)
}

func (m *defaultTaskArtifactsModel) UpdateArtifactType(ctx context.Context, id, artifactType, updatedBy string) error {
	query := fmt.Sprintf(`update %s
		set artifact_type = $2,
		    updated_at = now(),
		    updated_by = NULLIF($3, '')::uuid
		where id = $1 and deleted_at is null`, m.table)
	_, err := m.conn.ExecCtx(ctx, query, strings.TrimSpace(id), strings.TrimSpace(artifactType), strings.TrimSpace(updatedBy))
	return err
}

func (m *defaultTaskArtifactsModel) CountActiveByTaskAndIDs(ctx context.Context, taskID string, artifactIDs []string) (int, error) {
	artifactIDs = compactModelStrings(artifactIDs)
	if len(artifactIDs) == 0 {
		return 0, nil
	}
	args := []any{strings.TrimSpace(taskID)}
	placeholders := make([]string, 0, len(artifactIDs))
	for _, artifactID := range artifactIDs {
		args = append(args, artifactID)
		placeholders = append(placeholders, fmt.Sprintf("$%d", len(args)))
	}
	query := fmt.Sprintf(`select count(*) from %s ta where ta.task_id = $1 and ta.id in (%s) and ta.status = 'ACTIVE' and ta.deleted_at is null`, m.table, strings.Join(placeholders, ","))
	var count int
	if err := m.conn.QueryRowCtx(ctx, &count, query, args...); err != nil {
		return 0, err
	}
	return count, nil
}

func (m *defaultTaskArtifactsModel) find(ctx context.Context, where string, args ...any) ([]*TaskArtifact, error) {
	query := fmt.Sprintf(`select ta.id, coalesce(ta.requirement_id::text, '') as requirement_id, coalesce(ta.task_id::text, '') as task_id, coalesce(ta.requirement_node_id::text, '') as requirement_node_id, coalesce(ta.storage_object_id::text, '') as storage_object_id, ta.format, ta.mime_type,
		ta.file_name, ta.title, ta.size_bytes, ta.checksum_sha256, ta.status, ta.created_at, ta.updated_at,
		 ta.created_by, ta.updated_by, ta.deleted_at, ta.extra, ta.work_item_id, ta.artifact_type,
		 coalesce(ta.artifact_kind, 'FILE') as artifact_kind, ta.source_url,
		 coalesce(so.object_key, '') as object_key, coalesce(so.bucket, '') as bucket
		from %s ta
		left join "public"."storage_objects" so on so.id = ta.storage_object_id
		where %s
		order by ta.created_at asc`, m.table, where)
	var rows []*TaskArtifact
	if err := m.conn.QueryRowsCtx(ctx, &rows, query, args...); err != nil {
		return nil, err
	}
	return rows, nil
}

func firstNonEmptyArtifactKind(value string) string {
	if strings.EqualFold(strings.TrimSpace(value), "LINK") {
		return "LINK"
	}
	return "FILE"
}

func compactModelStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}
