package handler

import (
	"context"
	"strings"

	contextrepo "gateai_aicp/apps/data-platform/internal/database/postgres/repository/context"
	"gateai_aicp/apps/data-platform/internal/service/context/domain"
	contextv1 "gateai_aicp/packages/data-platform-contract/context/v1"
)

type TaskArtifactSource interface {
	FindTaskArtifactFile(ctx context.Context, id string) (contextrepo.TaskArtifactFileSource, bool, error)
}

type TaskArtifact struct {
	source TaskArtifactSource
}

func NewTaskArtifact(source TaskArtifactSource) *TaskArtifact {
	return &TaskArtifact{source: source}
}

func (*TaskArtifact) ObjectType() contextv1.ObjectType { return contextv1.ObjectTaskArtifact }

func (h *TaskArtifact) Load(ctx context.Context, ref domain.ObjectRef) (domain.FileSourceSnapshot, error) {
	snapshot := domain.FileSourceSnapshot{Ref: ref}
	if h == nil || h.source == nil {
		return snapshot, &domain.ProcessingError{
			Stage: domain.StageLoadSource, Code: "TASK_ARTIFACT_SOURCE_NOT_CONFIGURED", Retryable: false,
		}
	}
	source, found, err := h.source.FindTaskArtifactFile(ctx, ref.ObjectID)
	if err != nil {
		return snapshot, &domain.ProcessingError{
			Stage: domain.StageLoadSource, Code: "TASK_ARTIFACT_SOURCE_LOAD_FAILED", Retryable: true, Cause: err,
		}
	}
	if !found {
		snapshot.Deleted = true
		return snapshot, nil
	}
	snapshot.RequirementID = source.RequirementID
	snapshot.StorageObjectID = source.StorageObjectID
	snapshot.Title = firstNonEmpty(source.Title, source.FileName)
	snapshot.PathText = source.FileName
	snapshot.MIMEType = firstNonEmpty(source.MIMEType, source.StorageType, source.Format)
	snapshot.SizeBytes = source.StorageSize
	snapshot.Status = source.ArtifactStatus
	snapshot.CreatedAt = source.ArtifactCreated
	snapshot.Deleted = source.Deleted()
	snapshot.Unsupported = source.Unsupported()
	snapshot.Fingerprint = source.Fingerprint()
	if !snapshot.Deleted && !snapshot.Unsupported {
		snapshot.BinaryRef = &domain.BinaryRef{
			Provider: source.StorageProvider, Bucket: source.StorageBucket,
			ObjectKey: source.StorageObjectKey, Checksum: source.StorageChecksum,
		}
	}
	return snapshot, nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}
