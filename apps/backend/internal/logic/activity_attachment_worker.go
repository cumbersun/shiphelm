package logic

import (
	"context"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
)

const orphanStorageObjectAge = 24 * time.Hour
const orphanStorageObjectBatchSize = 100

type activityStorageDeleter interface {
	Delete(ctx context.Context, key string) error
}

// StartActivityAttachmentCleanupWorker periodically removes stale draft
// metadata and the corresponding object-store bytes. It is intentionally
// disabled when either database metadata or object storage is unavailable.
func StartActivityAttachmentCleanupWorker(ctx context.Context, svcCtx *svc.ServiceContext) {
	if svcCtx == nil || svcCtx.StorageObjectsModel == nil || svcCtx.StorageClient == nil {
		return
	}
	go func() {
		ticker := time.NewTicker(6 * time.Hour)
		defer ticker.Stop()
		cleanup := func() { cleanupOrphanStorageObjects(ctx, svcCtx, time.Now().UTC().Add(-orphanStorageObjectAge)) }
		cleanup()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				cleanup()
			}
		}
	}()
}

func cleanupOrphanStorageObjects(ctx context.Context, svcCtx *svc.ServiceContext, before time.Time) {
	deleter, ok := svcCtx.StorageClient.(activityStorageDeleter)
	if !ok {
		logx.Errorf("[activity/attachments] storage client does not support deletion")
		return
	}
	cleaner, ok := svcCtx.StorageObjectsModel.(model.StorageDraftCleaner)
	if !ok {
		logx.Errorf("[activity/attachments] storage metadata does not support locked draft cleanup")
		return
	}
	rows, err := svcCtx.StorageObjectsModel.FindDraftBefore(ctx, before, orphanStorageObjectBatchSize)
	if err != nil {
		logx.Errorf("[activity/attachments] find orphan drafts: %v", err)
		return
	}
	for _, row := range rows {
		if row == nil {
			continue
		}
		remove := deleter.Delete
		if binding, ok := parseAgentArtifactUploadBinding(row.Extra); ok &&
			binding.BugAttachment != nil && binding.BugAttachment.UseImageBed {
			remove = svcCtx.ImageBed.DeleteObject
		}
		if _, err := cleaner.CleanupDraft(ctx, row.Id, before, remove); err != nil {
			logx.Errorf("[activity/attachments] cleanup draft id=%s: %v", row.Id, err)
		}
	}
}
