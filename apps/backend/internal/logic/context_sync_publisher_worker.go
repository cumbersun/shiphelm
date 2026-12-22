package logic

import (
	"context"
	"fmt"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/contextsync"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
)

func StartContextSyncPublisherWorker(ctx context.Context, svcCtx *svc.ServiceContext) {
	if svcCtx == nil || !svcCtx.Conf().ContextSync.Enabled {
		return
	}
	if svcCtx.ContextSyncPublisher == nil || svcCtx.ContextSyncPublishRepo == nil {
		logx.Error("[context-sync] publisher enabled but Kafka publisher or failure repository is unavailable")
		return
	}
	if runner, ok := svcCtx.ContextSyncDispatcher.(contextsync.DispatcherRunner); ok {
		go runner.Run(ctx)
	} else {
		logx.Error("[context-sync] async dispatcher runner is unavailable")
		return
	}
	interval := time.Duration(svcCtx.ConfPtr().ContextSyncPollIntervalSeconds()) * time.Second
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		run := func() {
			published, err := runContextSyncPublisherBatch(ctx, svcCtx)
			if err != nil {
				logx.Errorf("[context-sync] publish batch failed error_type=%T", err)
				return
			}
			if published > 0 {
				logx.Infof("[context-sync] published=%d", published)
			}
		}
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

func runContextSyncPublisherBatch(ctx context.Context, svcCtx *svc.ServiceContext) (int, error) {
	if svcCtx == nil || svcCtx.ContextSyncPublisher == nil || svcCtx.ContextSyncPublishRepo == nil {
		return 0, fmt.Errorf("Context sync publisher dependencies are not configured")
	}
	batchSize := svcCtx.ConfPtr().ContextSyncBatchSize()
	published := 0
	// Claim immediately before each publish instead of leasing the whole batch.
	// This keeps LeaseSeconds scoped to one Kafka request even when a batch is
	// large or the broker is slow, preventing another Backend pod from reclaiming
	// jobs that this pod has not started processing yet.
	for processed := 0; processed < batchSize; processed++ {
		jobs, err := svcCtx.ContextSyncPublishRepo.Claim(
			ctx,
			1,
			svcCtx.ConfPtr().ContextSyncLeaseSeconds(),
		)
		if err != nil {
			return published, err
		}
		if len(jobs) == 0 {
			break
		}
		job := jobs[0]
		message, buildErr := buildContextSyncMessage(svcCtx.ConfPtr().ContextSyncNamespaceID(), job)
		if buildErr != nil {
			if err := retryContextSyncPublish(ctx, svcCtx, job, buildErr); err != nil {
				return published, err
			}
			continue
		}
		publishCtx, cancel := context.WithTimeout(ctx, time.Duration(svcCtx.ConfPtr().ContextSyncPublishTimeoutSeconds())*time.Second)
		publishErr := svcCtx.ContextSyncPublisher.Publish(publishCtx, message)
		cancel()
		if publishErr != nil {
			if err := retryContextSyncPublish(ctx, svcCtx, job, publishErr); err != nil {
				return published, err
			}
			logx.Errorf("[context-sync] Kafka publish deferred object_type=%s attempt=%d error_type=%T", job.ObjectType, job.Attempts+1, publishErr)
			continue
		}
		acknowledged, ackErr := svcCtx.ContextSyncPublishRepo.Acknowledge(ctx, job)
		if ackErr != nil {
			return published, ackErr
		}
		if acknowledged {
			published++
		}
		// acknowledged=false means a newer generation arrived while this send
		// was in flight. That generation stays PENDING and will be published on
		// the next poll; the successful older send remains harmless and idempotent.
	}
	return published, nil
}

func buildContextSyncMessage(namespaceID string, job repo.ContextSyncPublishJob) (contextsync.Message, error) {
	if job.Generation <= 0 || job.OccurredAt.IsZero() {
		return contextsync.Message{}, fmt.Errorf("invalid Context sync publish job")
	}
	objectType, objectID, err := job.LogicalObject()
	if err != nil {
		return contextsync.Message{}, fmt.Errorf("normalize Context sync publish job: %w", err)
	}
	return contextsync.BuildFileChangeMessage(namespaceID, contextsync.FileChange{
		ObjectType: objectType,
		ObjectID:   objectID,
		EventID:    job.EventID,
		OccurredAt: job.OccurredAt,
	})
}

func retryContextSyncPublish(ctx context.Context, svcCtx *svc.ServiceContext, job repo.ContextSyncPublishJob, cause error) error {
	base := svcCtx.ConfPtr().ContextSyncRetryBaseSeconds()
	maximum := svcCtx.ConfPtr().ContextSyncRetryMaxSeconds()
	delay := contextSyncRetryDelay(job.Attempts, base, maximum)
	errorCode := fmt.Sprintf("%T", cause)
	_, err := svcCtx.ContextSyncPublishRepo.Retry(ctx, job, time.Now().UTC().Add(delay), errorCode)
	return err
}

func contextSyncRetryDelay(attempts, baseSeconds, maxSeconds int) time.Duration {
	if baseSeconds <= 0 {
		baseSeconds = 5
	}
	if maxSeconds < baseSeconds {
		maxSeconds = baseSeconds
	}
	if attempts < 0 {
		attempts = 0
	}
	if attempts > 20 {
		attempts = 20
	}
	seconds := int64(baseSeconds) << attempts
	if seconds > int64(maxSeconds) {
		seconds = int64(maxSeconds)
	}
	return time.Duration(seconds) * time.Second
}
