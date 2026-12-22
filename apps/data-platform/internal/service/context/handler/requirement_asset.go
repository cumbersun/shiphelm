package handler

import (
	"context"

	contextrepo "gateai_aicp/apps/data-platform/internal/database/postgres/repository/context"
	"gateai_aicp/apps/data-platform/internal/service/context/domain"
	contextv1 "gateai_aicp/packages/data-platform-contract/context/v1"
)

type RequirementAssetSource interface {
	FindRequirementAssetFile(ctx context.Context, id string) (contextrepo.RequirementAssetFileSource, bool, error)
}

type RequirementAsset struct {
	source RequirementAssetSource
}

func NewRequirementAsset(source RequirementAssetSource) *RequirementAsset {
	return &RequirementAsset{source: source}
}

func (*RequirementAsset) ObjectType() contextv1.ObjectType { return contextv1.ObjectRequirementAsset }

func (h *RequirementAsset) Load(ctx context.Context, ref domain.ObjectRef) (domain.FileSourceSnapshot, error) {
	snapshot := domain.FileSourceSnapshot{Ref: ref}
	if h == nil || h.source == nil {
		return snapshot, &domain.ProcessingError{
			Stage: domain.StageLoadSource, Code: "REQUIREMENT_ASSET_SOURCE_NOT_CONFIGURED", Retryable: false,
		}
	}
	source, found, err := h.source.FindRequirementAssetFile(ctx, ref.ObjectID)
	if err != nil {
		return snapshot, &domain.ProcessingError{
			Stage: domain.StageLoadSource, Code: "REQUIREMENT_ASSET_SOURCE_LOAD_FAILED", Retryable: true, Cause: err,
		}
	}
	if !found {
		snapshot.Deleted = true
		return snapshot, nil
	}
	snapshot.RequirementID = source.RequirementID
	snapshot.StorageObjectID = source.StorageObjectID
	// Storage object keys are physical locators and must never become public
	// Context title/path fields. Keep display metadata on business-owned values.
	snapshot.Title = firstNonEmpty(source.Title, source.DocumentTitle, "需求附件")
	snapshot.PathText = firstNonEmpty(source.DocumentTitle, source.Title, "需求附件")
	snapshot.MIMEType = firstNonEmpty(source.MIMEType, source.StorageContentType, source.DocumentFormat)
	snapshot.SizeBytes = source.StorageSize
	if snapshot.SizeBytes == 0 {
		snapshot.SizeBytes = source.SizeBytes
	}
	snapshot.Status = source.AssetType
	snapshot.CreatedAt = source.AssetCreated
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
