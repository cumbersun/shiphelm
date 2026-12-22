package logic

import (
	"context"
	"strings"

	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
)

// dispatchContextFileChange runs only after the caller's business write has
// succeeded. The dispatcher writes the retry table itself when Kafka fails, so
// a Context indexing outage never changes the business API result.
func dispatchContextFileChange(ctx context.Context, svcCtx *svc.ServiceContext, objectType, objectID string) {
	objectType = strings.TrimSpace(objectType)
	objectID = strings.TrimSpace(objectID)
	if svcCtx == nil || svcCtx.ContextSyncDispatcher == nil || objectType == "" || objectID == "" {
		return
	}
	queued, err := svcCtx.ContextSyncDispatcher.Dispatch(ctx, objectType, objectID)
	if err != nil {
		logx.WithContext(ctx).Errorf("[context-sync] async enqueue and retry persistence failed object_type=%s object_id=%s error_type=%T", objectType, objectID, err)
		return
	}
	if !queued {
		logx.WithContext(ctx).Errorf("[context-sync] Kafka publish deferred object_type=%s object_id=%s", objectType, objectID)
	}
}
