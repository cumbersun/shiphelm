package logic

import (
	"context"
	"errors"
	"time"

	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/storage"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/core/logx"
)

type acceptanceCleanupClient interface {
	activityStorageDeleter
	ArtifactCleanupScope() (bucket, basePath string)
}

// Permission rejection precedes repository writes/commit. Other errors can
// represent an unknown outcome, so they must never trigger deletion here.
func discardRejectedAcceptanceObject(ctx context.Context, service *svc.ServiceContext, object storage.ObjectInfo, writeErr error) {
	if !errors.Is(writeErr, ErrMissionPermissionDenied) {
		return
	}
	discardUnpublishedAcceptanceObject(ctx, service, object)
}

// Call only when the artifact repository has not been invoked, or has
// explicitly rejected authorization before writing. Unknown commits never
// reach this path. The attempt key is exclusive and references are rechecked.
func discardUnpublishedAcceptanceObject(ctx context.Context, service *svc.ServiceContext, object storage.ObjectInfo) {
	if service == nil {
		return
	}
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	deleter, ok := service.StorageClient.(acceptanceCleanupClient)
	if !ok {
		logx.WithContext(ctx).Error("acceptance rejected upload cleanup unavailable")
		return
	}
	bucket, base := deleter.ArtifactCleanupScope()
	if bucket != object.Bucket || base != object.BasePath {
		return
	}
	if err := productacceptance.NewStore(service.DefaultDB).CleanupUnpublishedObject(cleanupCtx, bucket, object.Key, base, deleter.Delete); err != nil {
		logx.WithContext(ctx).Errorf("acceptance rejected upload cleanup failed; no retry scheduled bucket=%q object_key=%q error_type=%T", bucket, object.Key, err)
	}
}
