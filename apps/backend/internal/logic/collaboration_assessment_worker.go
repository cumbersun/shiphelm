package logic

import (
	"context"
	"time"

	"gateai_aicp/apps/backend/internal/metrics"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
)

func StartCollaborationAssessmentWorker(ctx context.Context, svcCtx *svc.ServiceContext) {
	if svcCtx == nil || svcCtx.DefaultDB == nil || svcCtx.MongoDB == nil {
		return
	}
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		run := func() { processCollaborationAssessmentJobs(ctx, svcCtx, 20) }
		run()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				run()
			}
		}
	}()
}

func processCollaborationAssessmentJobs(ctx context.Context, svcCtx *svc.ServiceContext, limit int) {
	if limit <= 0 {
		limit = 20
	}
	var jobs []collaborationAssessmentJobRow
	if err := svcCtx.DefaultDB.WithContext(ctx).Raw(`
WITH candidates AS (
  SELECT id
  FROM collaboration_assessment_jobs
  WHERE (status = 'pending' AND available_at <= NOW())
     OR (status = 'processing' AND locked_at IS NOT NULL AND locked_at <= NOW() - INTERVAL '3 minutes')
  ORDER BY available_at ASC, id ASC
  LIMIT ?
  FOR UPDATE SKIP LOCKED
)
UPDATE collaboration_assessment_jobs AS jobs
SET status = 'processing', locked_at = NOW(), attempt_count = attempt_count + 1, updated_at = NOW()
FROM candidates
WHERE jobs.id = candidates.id
RETURNING jobs.id, jobs.requirement_id, jobs.source_work_item_id, jobs.review_work_item_id,
          jobs.source_completion_version, COALESCE(jobs.source_artifact_id::text, '') AS source_artifact_id,
          jobs.source_artifact_checksum, jobs.source_content_hash, jobs.unit_id, jobs.cycle_id,
          jobs.status, jobs.payload, jobs.trace_id
`, limit).Scan(&jobs).Error; err != nil {
		logx.WithContext(ctx).Errorf("[collaboration-assessment] claim jobs: %v", err)
		observeCollaborationAssessmentPending(ctx, svcCtx)
		return
	}
	logic := NewCollaborationAssessmentLogic(ctx, svcCtx)
	for _, job := range jobs {
		if err := logic.processJob(job); err != nil {
			logx.WithContext(ctx).Errorf("[collaboration-assessment] process job=%s err=%v", job.ID, err)
		}
	}
	observeCollaborationAssessmentPending(ctx, svcCtx)
}

func observeCollaborationAssessmentPending(ctx context.Context, svcCtx *svc.ServiceContext) {
	var count int64
	if err := svcCtx.DefaultDB.WithContext(ctx).Raw("SELECT COUNT(*) FROM collaboration_assessment_jobs WHERE status IN ('pending', 'processing')").Scan(&count).Error; err != nil {
		logx.WithContext(ctx).Errorf("[collaboration-assessment] count pending jobs: %v", err)
		return
	}
	metrics.SetCollaborationAssessmentPending(float64(count))
}
