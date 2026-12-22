package handler

import (
	"context"

	contextrepo "gateai_aicp/apps/data-platform/internal/database/postgres/repository/context"
	"gateai_aicp/apps/data-platform/internal/service/context/domain"
	contextv1 "gateai_aicp/packages/data-platform-contract/context/v1"
)

type ActivityAttachmentSource interface {
	FindActivityAttachmentFile(context.Context, string) (contextrepo.ActivityAttachmentFileSource, bool, error)
}

type ActivityAttachment struct{ source ActivityAttachmentSource }

func NewActivityAttachment(source ActivityAttachmentSource) *ActivityAttachment {
	return &ActivityAttachment{source: source}
}

func (*ActivityAttachment) ObjectType() contextv1.ObjectType {
	return contextv1.ObjectActivityAttachment
}

func (h *ActivityAttachment) Load(ctx context.Context, ref domain.ObjectRef) (domain.FileSourceSnapshot, error) {
	snapshot := domain.FileSourceSnapshot{Ref: ref}
	if h == nil || h.source == nil {
		return snapshot, &domain.ProcessingError{Stage: domain.StageLoadSource, Code: "ACTIVITY_ATTACHMENT_SOURCE_NOT_CONFIGURED", Retryable: false}
	}
	source, found, err := h.source.FindActivityAttachmentFile(ctx, ref.ObjectID)
	if err != nil {
		return snapshot, &domain.ProcessingError{Stage: domain.StageLoadSource, Code: "ACTIVITY_ATTACHMENT_SOURCE_LOAD_FAILED", Retryable: true, Cause: err}
	}
	if !found {
		snapshot.Deleted = true
		return snapshot, nil
	}
	snapshot.RequirementID = source.RequirementID
	snapshot.StorageObjectID = source.StorageObjectID
	snapshot.Title = firstNonEmpty(source.FileName, "评论附件")
	snapshot.PathText = snapshot.Title
	snapshot.MIMEType = firstNonEmpty(source.ContentType, source.StorageContentType)
	snapshot.SizeBytes = source.StorageSize
	if snapshot.SizeBytes == 0 {
		snapshot.SizeBytes = source.FileSize
	}
	snapshot.CreatedAt = source.AttachmentCreated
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
