package logic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
)

const activityOutboxMaxRetries = 8

func StartActivityOutboxWorker(ctx context.Context, svcCtx *svc.ServiceContext) {
	if svcCtx == nil || svcCtx.ActivityOutboxRepo == nil || svcCtx.MongoDB == nil || !activityOutboxWorkerEnabled(svcCtx.Conf().Activity) {
		return
	}
	interval := activityOutboxInterval(svcCtx.Conf().Activity.DispatchIntervalSeconds)
	batchSize := svcCtx.Conf().Activity.BatchSize
	if batchSize <= 0 || batchSize > 100 {
		batchSize = 50
	}

	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		run := func() { dispatchActivityOutbox(ctx, svcCtx, batchSize) }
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

func dispatchActivityOutbox(ctx context.Context, svcCtx *svc.ServiceContext, batchSize int) {
	dispatchActivityOutboxWithWriters(ctx, svcCtx, batchSize, CreateActivityEvent, CreateActivityAuditLog)
}

type activityEventWriter func(context.Context, *svc.ServiceContext, CreateActivityEventCommand) error
type activityAuditWriter func(context.Context, *svc.ServiceContext, CreateActivityAuditLogCommand) error

func dispatchActivityOutboxWithWriters(ctx context.Context, svcCtx *svc.ServiceContext, batchSize int, writeEvent activityEventWriter, writeAudit activityAuditWriter) {
	dispatchActivityOutboxWithNotification(ctx, svcCtx, batchSize, writeEvent, writeAudit, func(ctx context.Context, service *svc.ServiceContext, command CreateActivityEventCommand) error {
		if command.FeedbackNotification != nil && command.FeedbackNotification.Stage != "" {
			// New intents have independent durable Lark acknowledgements.
			return nil
		}
		return deliverFeedbackNotification(ctx, service, command)
	})
}

func dispatchActivityOutboxWithNotification(ctx context.Context, svcCtx *svc.ServiceContext, batchSize int, writeEvent activityEventWriter, writeAudit activityAuditWriter, notify activityEventWriter) {
	records, err := svcCtx.ActivityOutboxRepo.FetchPending(ctx, batchSize, time.Now().UTC())
	if err != nil {
		logx.Errorf("[activity] fetch pending outbox events: %v", err)
		return
	}
	for _, record := range records {
		if err := svcCtx.ActivityOutboxRepo.MarkProcessing(ctx, record.ID); err != nil {
			logx.Errorf("[activity] mark outbox processing id=%s: %v", record.ID, err)
			continue
		}
		var command CreateActivityEventCommand
		if err := json.Unmarshal(record.EventPayload, &command); err != nil {
			markActivityOutboxFailure(ctx, svcCtx, record, fmt.Errorf("decode activity event payload: %w", err), true)
			continue
		}
		if err := writeEvent(ctx, svcCtx, command); err != nil && !errors.Is(err, ErrActivityEventHidden) {
			markActivityOutboxFailure(ctx, svcCtx, record, err, record.RetryCount+1 >= activityOutboxMaxRetries)
			continue
		}
		if err := writeAudit(ctx, svcCtx, activityAuditCommandFromEvent(command)); err != nil {
			markActivityOutboxFailure(ctx, svcCtx, record, fmt.Errorf("persist activity audit: %w", err), record.RetryCount+1 >= activityOutboxMaxRetries)
			continue
		}
		if command.FeedbackNotification != nil {
			if err := notify(ctx, svcCtx, command); err != nil {
				markActivityOutboxFailure(ctx, svcCtx, record, fmt.Errorf("deliver feedback notification: %w", err), record.RetryCount+1 >= activityOutboxMaxRetries)
				continue
			}
		}
		if err := svcCtx.ActivityOutboxRepo.MarkDone(ctx, record.ID); err != nil {
			logx.Errorf("[activity] mark outbox done id=%s: %v", record.ID, err)
		}
	}
}

func markActivityOutboxFailure(ctx context.Context, svcCtx *svc.ServiceContext, record repo.ActivityOutboxRecord, cause error, finalFail bool) {
	nextRetryAt := time.Now().UTC().Add(activityOutboxBackoff(record.RetryCount))
	if err := svcCtx.ActivityOutboxRepo.MarkFailed(ctx, record.ID, cause, nextRetryAt, finalFail); err != nil {
		logx.Errorf("[activity] mark outbox failure id=%s: %v", record.ID, err)
	}
}

func activityOutboxWorkerEnabled(conf config.ActivityConf) bool {
	if conf.Enabled != nil && !*conf.Enabled {
		return false
	}
	if conf.WorkerEnabled == nil {
		return true
	}
	return *conf.WorkerEnabled
}

func activityOutboxInterval(seconds int) time.Duration {
	if seconds <= 0 {
		return 5 * time.Second
	}
	return time.Duration(seconds) * time.Second
}
