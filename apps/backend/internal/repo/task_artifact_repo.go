package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/contextsync"
	"gateai_aicp/apps/backend/internal/storage"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
	storex "github.com/zeromicro/go-zero/core/stores/sqlx"
)

type ArtifactRecord struct {
	ID                string
	RequirementID     string
	TaskID            string
	RequirementNodeID string
	WorkItemID        string
	ArtifactType      string
	ArtifactKind      string
	SourceURL         string
	EventSequence     int64
	StorageObjectID   string
	ObjectKey         string
	Bucket            string
	Format            string
	MimeType          string
	FileName          string
	Title             string
	SizeBytes         int64
	ChecksumSHA256    string
	CreatedAt         int64
	UpdatedAt         int64
	CreatedBy         string
	Extra             string
}

type ArtifactWebhookContext struct {
	ProjectID         string
	RequirementID     string
	BusinessID        string
	BusinessIDs       []string
	TaskID            string
	RequirementNodeID string
	WorkItemID        string
	BugID             string
	ArtifactURL       string
	DownloadURL       string
	SourceURL         string
}

type CreateArtifactInput struct {
	LocalArtifactID   string
	TaskID            string
	RequirementID     string
	ProjectID         string
	RequirementNodeID string
	WorkItemID        string
	ArtifactType      string
	Format            string
	MimeType          string
	FileName          string
	Title             string
	CreatedBy         string
	Object            storage.ObjectInfo
	ArtifactURL       string
	DownloadURL       string
	SourceURL         string
	Extra             string
}

type QualityArtifactWriteInput struct {
	OperationID        string
	ExpectedArtifactID string
	ExpectedChecksum   string
	FirstWrite         bool
	Artifact           CreateArtifactInput
}

// QualityArtifactWriteRepository is optional so existing repository fakes and
// non-quality callers keep the stable TaskArtifactRepository contract.
type QualityArtifactWriteRepository interface {
	ApplyQualityWriteback(ctx context.Context, input QualityArtifactWriteInput) (ArtifactRecord, error)
	FindQualityWriteback(ctx context.Context, workItemID, operationID string) (ArtifactRecord, error)
}

type qualityArtifactTypeUpdater interface {
	UpdateArtifactType(ctx context.Context, id, artifactType, updatedBy string) error
}

type CreateLinkArtifactInput struct {
	RequirementID     string
	TaskID            string
	RequirementNodeID string
	WorkItemID        string
	ArtifactType      string
	Title             string
	SourceURL         string
	CreatedBy         string
}

// TaskArtifactLinkCreator is kept separate from TaskArtifactRepository so
// existing file-only repository implementations remain source compatible.
type TaskArtifactLinkCreator interface {
	CreateLink(ctx context.Context, input CreateLinkArtifactInput) (ArtifactRecord, error)
}

// ArtifactTitleUpdater updates only the display title and preserves the link/content payload.
// It is optional so existing repository fakes remain source-compatible.
type ArtifactTitleUpdater interface {
	UpdateTitle(ctx context.Context, artifactID, title, updatedBy string) (ArtifactRecord, error)
}

type TaskArtifactRepository interface {
	Create(ctx context.Context, input CreateArtifactInput) (ArtifactRecord, error)
	ReplaceContent(ctx context.Context, artifactID string, input CreateArtifactInput) (ArtifactRecord, error)
	UpdateArtifactType(ctx context.Context, artifactID, artifactType, updatedBy string, webhookContext ...ArtifactWebhookContext) (ArtifactRecord, error)
	Delete(ctx context.Context, artifactID, updatedBy string, webhookContext ...ArtifactWebhookContext) error
	Find(ctx context.Context, artifactID string) (ArtifactRecord, error)
	ListByTask(ctx context.Context, taskID string) ([]ArtifactRecord, error)
	ListByNode(ctx context.Context, nodeID string) ([]ArtifactRecord, error)
	ListByIDs(ctx context.Context, ids []string) ([]ArtifactRecord, error)
	ListByTaskAndFileNames(ctx context.Context, taskID string, fileNames []string) ([]ArtifactRecord, error)
	ListByWorkItem(ctx context.Context, workItemID, artifactType string) ([]ArtifactRecord, error)
	CountActiveByTaskAndIDs(ctx context.Context, taskID string, artifactIDs []string) (int, error)
}

type ModelTaskArtifactRepository struct {
	conn           storex.SqlConn
	storageObjects model.StorageObjectsModel
	artifacts      model.TaskArtifactsModel
	contextSync    contextsync.FileChangeDispatcher
}

func NewModelTaskArtifactRepository(conn storex.SqlConn, storageObjects model.StorageObjectsModel, artifacts model.TaskArtifactsModel) TaskArtifactRepository {
	return &ModelTaskArtifactRepository{conn: conn, storageObjects: storageObjects, artifacts: artifacts}
}

func WithTaskArtifactContextSyncDispatcher(repository TaskArtifactRepository, dispatcher contextsync.FileChangeDispatcher) TaskArtifactRepository {
	if typed, ok := repository.(*ModelTaskArtifactRepository); ok {
		typed.contextSync = dispatcher
	}
	return repository
}

func (r *ModelTaskArtifactRepository) dispatchFileChange(ctx context.Context, artifactID string) {
	artifactID = strings.TrimSpace(artifactID)
	if r == nil || r.contextSync == nil || artifactID == "" {
		return
	}
	queued, err := r.contextSync.Dispatch(ctx, "task_artifact", artifactID)
	if err != nil {
		logx.WithContext(ctx).Errorf("[context-sync] task artifact publish and retry persistence failed artifact_id=%s error_type=%T", artifactID, err)
		return
	}
	if !queued {
		logx.WithContext(ctx).Errorf("[context-sync] task artifact Kafka publish deferred artifact_id=%s", artifactID)
	}
}

func (r *ModelTaskArtifactRepository) EnsureWebhookEvent(ctx context.Context, artifact ArtifactRecord, eventContext ArtifactWebhookContext, eventType string) error {
	artifact.ID = strings.TrimSpace(artifact.ID)
	eventType = strings.TrimSpace(eventType)
	if r == nil || r.conn == nil || artifact.ID == "" || eventType == "" {
		return nil
	}
	return insertArtifactWebhookEvent(ctx, r.conn, artifact, eventContext, eventType)
}

func (r *ModelTaskArtifactRepository) Create(ctx context.Context, input CreateArtifactInput) (ArtifactRecord, error) {
	var out ArtifactRecord
	err := r.conn.TransactCtx(ctx, func(ctx context.Context, session storex.Session) error {
		if err := CheckTaskArtifactWriteScope(ctx, session); err != nil {
			return err
		}
		storageObjects := model.NewStorageObjectsModel(storex.NewSqlConnFromSession(session))
		artifacts := model.NewTaskArtifactsModel(storex.NewSqlConnFromSession(session))
		object := &model.StorageObject{
			Id:          uuid.NewString(),
			Provider:    firstNonEmpty(input.Object.Provider, "s3"),
			Bucket:      input.Object.Bucket,
			ObjectKey:   input.Object.Key,
			ContentType: sql.NullString{String: input.Object.ContentType, Valid: input.Object.ContentType != ""},
			SizeBytes:   sql.NullInt64{Int64: input.Object.SizeBytes, Valid: input.Object.SizeBytes > 0},
			Checksum:    sql.NullString{String: input.Object.Checksum, Valid: input.Object.Checksum != ""},
			Status:      "ACTIVE",
			Extra:       "{}",
		}
		if err := storageObjects.Insert(ctx, object); err != nil {
			return err
		}
		artifact := &model.TaskArtifact{
			Id:                uuid.NewString(),
			RequirementId:     strings.TrimSpace(input.RequirementID),
			TaskId:            sql.NullString{String: strings.TrimSpace(input.TaskID), Valid: strings.TrimSpace(input.TaskID) != ""},
			RequirementNodeId: strings.TrimSpace(input.RequirementNodeID),
			StorageObjectId:   object.Id,
			Format:            strings.TrimSpace(input.Format),
			MimeType:          strings.TrimSpace(input.MimeType),
			FileName:          sql.NullString{String: strings.TrimSpace(input.FileName), Valid: strings.TrimSpace(input.FileName) != ""},
			Title:             sql.NullString{String: strings.TrimSpace(input.Title), Valid: strings.TrimSpace(input.Title) != ""},
			SizeBytes:         sql.NullInt64{Int64: input.Object.SizeBytes, Valid: input.Object.SizeBytes > 0},
			ChecksumSha256:    sql.NullString{String: input.Object.Checksum, Valid: input.Object.Checksum != ""},
			Status:            "ACTIVE",
			CreatedBy:         sql.NullString{String: strings.TrimSpace(input.CreatedBy), Valid: strings.TrimSpace(input.CreatedBy) != ""},
			UpdatedBy:         sql.NullString{String: strings.TrimSpace(input.CreatedBy), Valid: strings.TrimSpace(input.CreatedBy) != ""},
			Extra:             firstNonEmpty(input.Extra, "{}"),
			WorkItemId:        sql.NullString{String: strings.TrimSpace(input.WorkItemID), Valid: strings.TrimSpace(input.WorkItemID) != ""},
			ArtifactType:      firstNonEmptyArtifactType(input.ArtifactType),
			ArtifactKind:      "FILE",
		}
		if err := artifacts.Insert(ctx, artifact); err != nil {
			return err
		}
		if err := markLocalArtifactPublished(ctx, session, input, artifact.Id); err != nil {
			return err
		}
		out = mapArtifactRow(artifact)
		if err := BindTaskArtifactWriteScope(ctx, session, out.ID); err != nil {
			return err
		}
		out.StorageObjectID = object.Id
		out.ObjectKey = object.ObjectKey
		out.Bucket = object.Bucket
		now := time.Now().UTC().Unix()
		out.CreatedAt = now
		out.UpdatedAt = now
		if err := insertArtifactWebhookEvent(ctx, storex.NewSqlConnFromSession(session), out, ArtifactWebhookContext{
			ProjectID:         input.ProjectID,
			RequirementID:     input.RequirementID,
			TaskID:            input.TaskID,
			RequirementNodeID: input.RequirementNodeID,
			WorkItemID:        input.WorkItemID,
			ArtifactURL:       input.ArtifactURL,
			DownloadURL:       input.DownloadURL,
			SourceURL:         input.SourceURL,
		}, "artifact.created"); err != nil {
			return err
		}
		return nil
	})
	if err == nil {
		r.dispatchFileChange(ctx, out.ID)
	}
	return out, err
}

func (r *ModelTaskArtifactRepository) CreateLink(ctx context.Context, input CreateLinkArtifactInput) (ArtifactRecord, error) {
	var out ArtifactRecord
	err := r.conn.TransactCtx(ctx, func(ctx context.Context, session storex.Session) error {
		if err := CheckTaskArtifactWriteScope(ctx, session); err != nil {
			return err
		}
		conn := storex.NewSqlConnFromSession(session)
		artifacts := model.NewTaskArtifactsModel(conn)
		artifact := &model.TaskArtifact{
			Id:                uuid.NewString(),
			TaskId:            sql.NullString{String: strings.TrimSpace(input.TaskID), Valid: strings.TrimSpace(input.TaskID) != ""},
			RequirementId:     strings.TrimSpace(input.RequirementID),
			RequirementNodeId: strings.TrimSpace(input.RequirementNodeID),
			Format:            "link",
			MimeType:          "text/uri-list",
			Title:             sql.NullString{String: strings.TrimSpace(input.Title), Valid: strings.TrimSpace(input.Title) != ""},
			Status:            "ACTIVE",
			CreatedBy:         sql.NullString{String: strings.TrimSpace(input.CreatedBy), Valid: strings.TrimSpace(input.CreatedBy) != ""},
			UpdatedBy:         sql.NullString{String: strings.TrimSpace(input.CreatedBy), Valid: strings.TrimSpace(input.CreatedBy) != ""},
			Extra:             "{}",
			WorkItemId:        sql.NullString{String: strings.TrimSpace(input.WorkItemID), Valid: strings.TrimSpace(input.WorkItemID) != ""},
			ArtifactType:      firstNonEmptyArtifactType(input.ArtifactType),
			ArtifactKind:      "LINK",
			SourceUrl:         sql.NullString{String: strings.TrimSpace(input.SourceURL), Valid: strings.TrimSpace(input.SourceURL) != ""},
		}
		if err := artifacts.Insert(ctx, artifact); err != nil {
			return err
		}
		out = mapArtifactRow(artifact)
		if err := BindTaskArtifactWriteScope(ctx, session, out.ID); err != nil {
			return err
		}
		now := time.Now().UTC().Unix()
		out.CreatedAt = now
		out.UpdatedAt = now
		// LINK v1 is metadata-only. Do not emit the file-ingestion webhook: its
		// consumers may dereference sourceUrl, which would violate the no-fetch
		// contract and reintroduce SSRF risk through an asynchronous path.
		return nil
	})
	return out, err
}

func (r *ModelTaskArtifactRepository) Delete(ctx context.Context, artifactID, updatedBy string, webhookContext ...ArtifactWebhookContext) error {
	artifactID = strings.TrimSpace(artifactID)
	if artifactID == "" {
		return ErrTaskNotFound
	}
	isFile := false
	err := r.conn.TransactCtx(ctx, func(ctx context.Context, session storex.Session) error {
		if err := CheckTaskArtifactWriteScope(ctx, session); err != nil {
			return err
		}
		conn := storex.NewSqlConnFromSession(session)
		artifacts := model.NewTaskArtifactsModel(conn)
		row, err := artifacts.FindOne(ctx, artifactID)
		if err != nil {
			return mapModelError(err)
		}
		if err := artifacts.SoftDelete(ctx, artifactID, updatedBy); err != nil {
			return err
		}
		record := mapArtifactRow(row)
		isFile = strings.EqualFold(strings.TrimSpace(record.ArtifactKind), "FILE")
		record.UpdatedAt = time.Now().UTC().Unix()
		var eventContext ArtifactWebhookContext
		if len(webhookContext) > 0 {
			eventContext = webhookContext[0]
		}
		eventContext.TaskID = firstNonEmpty(eventContext.TaskID, record.TaskID)
		eventContext.RequirementID = firstNonEmpty(eventContext.RequirementID, record.RequirementID)
		eventContext.RequirementNodeID = firstNonEmpty(eventContext.RequirementNodeID, record.RequirementNodeID)
		eventContext.WorkItemID = firstNonEmpty(eventContext.WorkItemID, record.WorkItemID)
		return insertArtifactWebhookEvent(ctx, conn, record, eventContext, "artifact.deleted")
	})
	if err == nil && isFile {
		r.dispatchFileChange(ctx, artifactID)
	}
	return err
}

func (r *ModelTaskArtifactRepository) ReplaceContent(ctx context.Context, artifactID string, input CreateArtifactInput) (ArtifactRecord, error) {
	var out ArtifactRecord
	err := r.conn.TransactCtx(ctx, func(ctx context.Context, session storex.Session) error {
		if err := CheckTaskArtifactWriteScope(ctx, session); err != nil {
			return err
		}
		conn := storex.NewSqlConnFromSession(session)
		storageObjects := model.NewStorageObjectsModel(conn)
		artifacts := model.NewTaskArtifactsModel(conn)
		existing, err := artifacts.FindOne(ctx, strings.TrimSpace(artifactID))
		if err != nil {
			return mapModelError(err)
		}
		if strings.TrimSpace(existing.TaskId.String) != strings.TrimSpace(input.TaskID) {
			return ErrTaskNotFound
		}
		object := &model.StorageObject{
			Id:          uuid.NewString(),
			Provider:    firstNonEmpty(input.Object.Provider, "s3"),
			Bucket:      input.Object.Bucket,
			ObjectKey:   input.Object.Key,
			ContentType: sql.NullString{String: input.Object.ContentType, Valid: input.Object.ContentType != ""},
			SizeBytes:   sql.NullInt64{Int64: input.Object.SizeBytes, Valid: input.Object.SizeBytes > 0},
			Checksum:    sql.NullString{String: input.Object.Checksum, Valid: input.Object.Checksum != ""},
			Status:      "ACTIVE",
			Extra:       "{}",
		}
		if err := storageObjects.Insert(ctx, object); err != nil {
			return err
		}
		updated := &model.TaskArtifact{
			Id:                existing.Id,
			TaskId:            existing.TaskId,
			RequirementNodeId: existing.RequirementNodeId,
			StorageObjectId:   object.Id,
			Format:            strings.TrimSpace(input.Format),
			MimeType:          strings.TrimSpace(input.MimeType),
			FileName:          sql.NullString{String: strings.TrimSpace(input.FileName), Valid: strings.TrimSpace(input.FileName) != ""},
			Title:             sql.NullString{String: firstNonEmpty(strings.TrimSpace(input.Title), nullableString(existing.Title)), Valid: firstNonEmpty(strings.TrimSpace(input.Title), nullableString(existing.Title)) != ""},
			SizeBytes:         sql.NullInt64{Int64: input.Object.SizeBytes, Valid: input.Object.SizeBytes > 0},
			ChecksumSha256:    sql.NullString{String: input.Object.Checksum, Valid: input.Object.Checksum != ""},
			Status:            "ACTIVE",
			UpdatedBy:         sql.NullString{String: strings.TrimSpace(input.CreatedBy), Valid: strings.TrimSpace(input.CreatedBy) != ""},
			Extra:             firstNonEmpty(input.Extra, existing.Extra, "{}"),
			WorkItemId:        sql.NullString{String: firstNonEmpty(strings.TrimSpace(input.WorkItemID), nullableString(existing.WorkItemId)), Valid: firstNonEmpty(strings.TrimSpace(input.WorkItemID), nullableString(existing.WorkItemId)) != ""},
			ArtifactType:      artifactTypeForReplace(input.ArtifactType, existing.ArtifactType),
			ArtifactKind:      "FILE",
		}
		if err := artifacts.UpdateContent(ctx, updated); err != nil {
			return err
		}
		if err := markLocalArtifactPublished(ctx, session, input, existing.Id); err != nil {
			return err
		}
		out = mapArtifactRow(updated)
		out.StorageObjectID = object.Id
		out.ObjectKey = object.ObjectKey
		out.Bucket = object.Bucket
		out.UpdatedAt = time.Now().UTC().Unix()
		if out.CreatedAt == 0 {
			out.CreatedAt = existing.CreatedAt.UTC().Unix()
		}
		if err := insertArtifactWebhookEvent(ctx, conn, out, ArtifactWebhookContext{
			ProjectID:         input.ProjectID,
			RequirementID:     input.RequirementID,
			TaskID:            input.TaskID,
			RequirementNodeID: input.RequirementNodeID,
			WorkItemID:        input.WorkItemID,
			ArtifactURL:       input.ArtifactURL,
			DownloadURL:       input.DownloadURL,
			SourceURL:         input.SourceURL,
		}, "artifact.updated"); err != nil {
			return err
		}
		return nil
	})
	if err == nil {
		r.dispatchFileChange(ctx, out.ID)
	}
	return out, err
}

func (r *ModelTaskArtifactRepository) UpdateTitle(ctx context.Context, artifactID, title, updatedBy string) (ArtifactRecord, error) {
	artifactID = strings.TrimSpace(artifactID)
	title = strings.TrimSpace(title)
	if artifactID == "" {
		return ArtifactRecord{}, ErrTaskNotFound
	}
	if title == "" {
		return ArtifactRecord{}, fmt.Errorf("artifact title is required")
	}
	_, err := r.conn.ExecCtx(ctx, `update "public"."task_artifacts" set title = $2, updated_by = NULLIF($3, '')::uuid, updated_at = now() where id = $1 and deleted_at is null`, artifactID, title, strings.TrimSpace(updatedBy))
	if err != nil {
		return ArtifactRecord{}, err
	}
	return r.Find(ctx, artifactID)
}

func (r *ModelTaskArtifactRepository) UpdateArtifactType(ctx context.Context, artifactID, artifactType, updatedBy string, webhookContext ...ArtifactWebhookContext) (ArtifactRecord, error) {
	var out ArtifactRecord
	artifactID = strings.TrimSpace(artifactID)
	if artifactID == "" {
		return ArtifactRecord{}, ErrTaskNotFound
	}
	err := r.conn.TransactCtx(ctx, func(ctx context.Context, session storex.Session) error {
		if err := CheckTaskArtifactWriteScope(ctx, session); err != nil {
			return err
		}
		conn := storex.NewSqlConnFromSession(session)
		artifacts := model.NewTaskArtifactsModel(conn)
		row, err := artifacts.FindOne(ctx, artifactID)
		if err != nil {
			return mapModelError(err)
		}
		nextType := firstNonEmptyArtifactType(artifactType)
		if err := artifacts.UpdateArtifactType(ctx, artifactID, nextType, updatedBy); err != nil {
			return err
		}
		row.ArtifactType = nextType
		row.UpdatedBy = sql.NullString{String: strings.TrimSpace(updatedBy), Valid: strings.TrimSpace(updatedBy) != ""}
		row.UpdatedAt = time.Now().UTC()
		out = mapArtifactRow(row)
		var eventContext ArtifactWebhookContext
		if len(webhookContext) > 0 {
			eventContext = webhookContext[0]
		}
		eventContext.TaskID = firstNonEmpty(eventContext.TaskID, out.TaskID)
		eventContext.RequirementNodeID = firstNonEmpty(eventContext.RequirementNodeID, out.RequirementNodeID)
		return insertArtifactWebhookEvent(ctx, conn, out, eventContext, "artifact.updated")
	})
	if err == nil && strings.EqualFold(strings.TrimSpace(out.ArtifactKind), "FILE") {
		r.dispatchFileChange(ctx, out.ID)
	}
	return out, err
}

func (r *ModelTaskArtifactRepository) FindQualityWriteback(ctx context.Context, workItemID, operationID string) (ArtifactRecord, error) {
	rows, err := r.artifacts.FindActiveByWorkItemID(ctx, strings.TrimSpace(workItemID), "")
	if err != nil {
		return ArtifactRecord{}, err
	}
	for _, row := range rows {
		if qualityArtifactOperationID(row.Extra) == strings.TrimSpace(operationID) {
			return mapArtifactRow(row), nil
		}
	}
	return ArtifactRecord{}, ErrTaskNotFound
}

// ApplyQualityWriteback atomically changes the PostgreSQL artifact projection.
// The object has already been uploaded, but it is not visible as a FINAL until
// this transaction commits. OperationID makes crash recovery idempotent.
func (r *ModelTaskArtifactRepository) ApplyQualityWriteback(ctx context.Context, input QualityArtifactWriteInput) (ArtifactRecord, error) {
	var out ArtifactRecord
	input.OperationID = strings.TrimSpace(input.OperationID)
	input.ExpectedArtifactID = strings.TrimSpace(input.ExpectedArtifactID)
	input.ExpectedChecksum = strings.TrimSpace(input.ExpectedChecksum)
	if input.OperationID == "" || input.ExpectedArtifactID == "" || strings.TrimSpace(input.Artifact.WorkItemID) == "" {
		return out, fmt.Errorf("invalid quality artifact writeback input")
	}
	err := r.conn.TransactCtx(ctx, func(ctx context.Context, session storex.Session) error {
		conn := storex.NewSqlConnFromSession(session)
		storageObjects := model.NewStorageObjectsModel(conn)
		artifacts := model.NewTaskArtifactsModel(conn)
		rows, err := artifacts.FindActiveByWorkItemID(ctx, input.Artifact.WorkItemID, "")
		if err != nil {
			return err
		}
		for _, row := range rows {
			if qualityArtifactOperationID(row.Extra) == input.OperationID {
				out = mapArtifactRow(row)
				return nil
			}
		}
		current, err := artifacts.FindOne(ctx, input.ExpectedArtifactID)
		if err != nil {
			return mapModelError(err)
		}
		if strings.TrimSpace(current.WorkItemId.String) != strings.TrimSpace(input.Artifact.WorkItemID) ||
			!(strings.EqualFold(strings.TrimSpace(current.ArtifactType), "FINAL") || strings.EqualFold(strings.TrimSpace(current.ArtifactType), "DRAFT") || strings.EqualFold(strings.TrimSpace(current.ArtifactType), "WORK_ITEM_INPUT")) ||
			!strings.EqualFold(strings.TrimSpace(current.ChecksumSha256.String), input.ExpectedChecksum) {
			return fmt.Errorf("quality artifact writeback guard mismatch")
		}
		object := &model.StorageObject{
			Id: uuid.NewString(), Provider: firstNonEmpty(input.Artifact.Object.Provider, "s3"),
			Bucket: input.Artifact.Object.Bucket, ObjectKey: input.Artifact.Object.Key,
			ContentType: sql.NullString{String: input.Artifact.Object.ContentType, Valid: input.Artifact.Object.ContentType != ""},
			SizeBytes:   sql.NullInt64{Int64: input.Artifact.Object.SizeBytes, Valid: input.Artifact.Object.SizeBytes > 0},
			Checksum:    sql.NullString{String: input.Artifact.Object.Checksum, Valid: input.Artifact.Object.Checksum != ""},
			Status:      "ACTIVE", Extra: "{}",
		}
		if err := storageObjects.Insert(ctx, object); err != nil {
			return err
		}
		extra := qualityArtifactOperationExtra(current.Extra, input.Artifact.Extra, input.OperationID)
		if input.FirstWrite {
			created := &model.TaskArtifact{
				Id: uuid.NewString(), TaskId: current.TaskId, RequirementNodeId: current.RequirementNodeId,
				StorageObjectId: object.Id, Format: strings.TrimSpace(input.Artifact.Format), MimeType: strings.TrimSpace(input.Artifact.MimeType),
				FileName:       sql.NullString{String: strings.TrimSpace(input.Artifact.FileName), Valid: strings.TrimSpace(input.Artifact.FileName) != ""},
				Title:          sql.NullString{String: firstNonEmpty(strings.TrimSpace(input.Artifact.Title), nullableString(current.Title)), Valid: firstNonEmpty(strings.TrimSpace(input.Artifact.Title), nullableString(current.Title)) != ""},
				SizeBytes:      sql.NullInt64{Int64: input.Artifact.Object.SizeBytes, Valid: input.Artifact.Object.SizeBytes > 0},
				ChecksumSha256: sql.NullString{String: input.Artifact.Object.Checksum, Valid: input.Artifact.Object.Checksum != ""},
				Status:         "ACTIVE", CreatedBy: sql.NullString{String: strings.TrimSpace(input.Artifact.CreatedBy), Valid: strings.TrimSpace(input.Artifact.CreatedBy) != ""},
				UpdatedBy: sql.NullString{String: strings.TrimSpace(input.Artifact.CreatedBy), Valid: strings.TrimSpace(input.Artifact.CreatedBy) != ""},
				Extra:     extra, WorkItemId: current.WorkItemId, ArtifactType: "FINAL", ArtifactKind: "FILE",
			}
			if err := artifacts.Insert(ctx, created); err != nil {
				return err
			}
			// A work item may contain multiple independent FINAL outputs. Quality
			// review replaces only the Markdown artifact it reviewed; unrelated
			// FINAL files and links must keep their business role.
			if err := demoteReviewedQualityArtifact(ctx, artifacts, current.Id, input.Artifact.CreatedBy); err != nil {
				return err
			}
			out = mapArtifactRow(created)
			out.StorageObjectID, out.ObjectKey, out.Bucket = object.Id, object.ObjectKey, object.Bucket
			out.CreatedAt, out.UpdatedAt = time.Now().UTC().Unix(), time.Now().UTC().Unix()
			if err := insertArtifactWebhookEvent(ctx, conn, out, qualityArtifactWebhookContext(input.Artifact), "artifact.created"); err != nil {
				return err
			}
			old := mapArtifactRow(current)
			old.ArtifactType = "DRAFT"
			if err := insertArtifactWebhookEvent(ctx, conn, old, qualityArtifactWebhookContext(input.Artifact), "artifact.updated"); err != nil {
				return err
			}
			return nil
		}
		updated := &model.TaskArtifact{
			Id: current.Id, TaskId: current.TaskId, RequirementNodeId: current.RequirementNodeId,
			StorageObjectId: object.Id, Format: strings.TrimSpace(input.Artifact.Format), MimeType: strings.TrimSpace(input.Artifact.MimeType),
			FileName:       sql.NullString{String: strings.TrimSpace(input.Artifact.FileName), Valid: strings.TrimSpace(input.Artifact.FileName) != ""},
			Title:          sql.NullString{String: firstNonEmpty(strings.TrimSpace(input.Artifact.Title), nullableString(current.Title)), Valid: firstNonEmpty(strings.TrimSpace(input.Artifact.Title), nullableString(current.Title)) != ""},
			SizeBytes:      sql.NullInt64{Int64: input.Artifact.Object.SizeBytes, Valid: input.Artifact.Object.SizeBytes > 0},
			ChecksumSha256: sql.NullString{String: input.Artifact.Object.Checksum, Valid: input.Artifact.Object.Checksum != ""},
			Status:         "ACTIVE", UpdatedBy: sql.NullString{String: strings.TrimSpace(input.Artifact.CreatedBy), Valid: strings.TrimSpace(input.Artifact.CreatedBy) != ""},
			Extra: extra, WorkItemId: current.WorkItemId, ArtifactType: "FINAL", ArtifactKind: "FILE",
		}
		if err := artifacts.UpdateContent(ctx, updated); err != nil {
			return err
		}
		out = mapArtifactRow(updated)
		out.StorageObjectID, out.ObjectKey, out.Bucket = object.Id, object.ObjectKey, object.Bucket
		out.CreatedAt, out.UpdatedAt = current.CreatedAt.UTC().Unix(), time.Now().UTC().Unix()
		return insertArtifactWebhookEvent(ctx, conn, out, qualityArtifactWebhookContext(input.Artifact), "artifact.updated")
	})
	return out, err
}

func demoteReviewedQualityArtifact(ctx context.Context, artifacts qualityArtifactTypeUpdater, artifactID, updatedBy string) error {
	return artifacts.UpdateArtifactType(ctx, strings.TrimSpace(artifactID), "DRAFT", strings.TrimSpace(updatedBy))
}

func qualityArtifactOperationExtra(existing, incoming, operationID string) string {
	values := map[string]any{}
	_ = json.Unmarshal([]byte(strings.TrimSpace(existing)), &values)
	if values == nil {
		values = map[string]any{}
	}
	incomingValues := map[string]any{}
	_ = json.Unmarshal([]byte(strings.TrimSpace(incoming)), &incomingValues)
	for key, value := range incomingValues {
		values[key] = value
	}
	values["qualityWritebackOperationId"] = strings.TrimSpace(operationID)
	encoded, _ := json.Marshal(values)
	return string(encoded)
}

func qualityArtifactOperationID(extra string) string {
	var values map[string]any
	if json.Unmarshal([]byte(strings.TrimSpace(extra)), &values) != nil {
		return ""
	}
	value, _ := values["qualityWritebackOperationId"].(string)
	return strings.TrimSpace(value)
}

func qualityArtifactWebhookContext(input CreateArtifactInput) ArtifactWebhookContext {
	return ArtifactWebhookContext{
		ProjectID: input.ProjectID, RequirementID: input.RequirementID, TaskID: input.TaskID,
		RequirementNodeID: input.RequirementNodeID, WorkItemID: input.WorkItemID,
		ArtifactURL: input.ArtifactURL, DownloadURL: input.DownloadURL, SourceURL: input.SourceURL,
	}
}

func (r *ModelTaskArtifactRepository) Find(ctx context.Context, artifactID string) (ArtifactRecord, error) {
	row, err := r.artifacts.FindOne(ctx, artifactID)
	if err != nil {
		return ArtifactRecord{}, mapModelError(err)
	}
	return mapArtifactRow(row), nil
}

func (r *ModelTaskArtifactRepository) ListByTask(ctx context.Context, taskID string) ([]ArtifactRecord, error) {
	rows, err := r.artifacts.FindActiveByTask(ctx, taskID)
	return mapArtifactRows(rows), err
}

func (r *ModelTaskArtifactRepository) ListByNode(ctx context.Context, nodeID string) ([]ArtifactRecord, error) {
	rows, err := r.artifacts.FindActiveByNode(ctx, nodeID)
	return mapArtifactRows(rows), err
}

func (r *ModelTaskArtifactRepository) ListByWorkItem(ctx context.Context, workItemID, artifactType string) ([]ArtifactRecord, error) {
	rows, err := r.artifacts.FindActiveByWorkItemID(ctx, workItemID, artifactType)
	return mapArtifactRows(rows), err
}

func (r *ModelTaskArtifactRepository) ListByIDs(ctx context.Context, ids []string) ([]ArtifactRecord, error) {
	rows, err := r.artifacts.FindActiveByIDs(ctx, ids)
	return mapArtifactRows(rows), err
}

func (r *ModelTaskArtifactRepository) ListByTaskAndFileNames(ctx context.Context, taskID string, fileNames []string) ([]ArtifactRecord, error) {
	rows, err := r.artifacts.FindActiveByTaskAndFileNames(ctx, taskID, fileNames)
	return mapArtifactRows(rows), err
}

func (r *ModelTaskArtifactRepository) CountActiveByTaskAndIDs(ctx context.Context, taskID string, artifactIDs []string) (int, error) {
	return r.artifacts.CountActiveByTaskAndIDs(ctx, taskID, artifactIDs)
}

func mapArtifactRows(rows []*model.TaskArtifact) []ArtifactRecord {
	out := make([]ArtifactRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, mapArtifactRow(row))
	}
	return out
}

func mapArtifactRow(row *model.TaskArtifact) ArtifactRecord {
	if row == nil {
		return ArtifactRecord{}
	}
	return ArtifactRecord{
		ID:                row.Id,
		RequirementID:     row.RequirementId,
		TaskID:            row.TaskId.String,
		RequirementNodeID: row.RequirementNodeId,
		WorkItemID:        nullableString(row.WorkItemId),
		ArtifactType:      row.ArtifactType,
		ArtifactKind:      firstNonEmptyArtifactKind(row.ArtifactKind),
		SourceURL:         nullableString(row.SourceUrl),
		StorageObjectID:   row.StorageObjectId,
		ObjectKey:         row.StorageObjectKey,
		Bucket:            row.StorageObjectBucket,
		Format:            row.Format,
		MimeType:          row.MimeType,
		FileName:          nullableString(row.FileName),
		Title:             nullableString(row.Title),
		SizeBytes:         row.SizeBytes.Int64,
		ChecksumSHA256:    nullableString(row.ChecksumSha256),
		CreatedAt:         row.CreatedAt.UTC().Unix(),
		UpdatedAt:         row.UpdatedAt.UTC().Unix(),
		CreatedBy:         nullableString(row.CreatedBy),
		Extra:             row.Extra,
	}
}

func firstNonEmptyArtifactType(value string) string {
	value = strings.ToUpper(strings.TrimSpace(value))
	if value == "WORK_ITEM_INPUT" {
		return value
	}
	return "FINAL"
}

func artifactTypeForReplace(value, existing string) string {
	value = strings.ToUpper(strings.TrimSpace(value))
	if value == "WORK_ITEM_INPUT" || value == "FINAL" {
		return value
	}
	existing = strings.ToUpper(strings.TrimSpace(existing))
	if existing == "WORK_ITEM_INPUT" || existing == "FINAL" {
		return existing
	}
	return "FINAL"
}

func firstNonEmptyArtifactKind(value string) string {
	if strings.EqualFold(strings.TrimSpace(value), "LINK") {
		return "LINK"
	}
	return "FILE"
}
