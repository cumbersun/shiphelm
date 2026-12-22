package logic

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/core/logx"
)

// Activity consumers can run older code or have Mongo unavailable. A Lark
// receipt must therefore be acknowledged independently of activity delivery.
func StartFeedbackNotificationWorker(ctx context.Context, service *svc.ServiceContext) {
	if service == nil || service.DefaultDB == nil || service.FeedbackRepo == nil {
		return
	}
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			dispatchFeedbackNotifications(ctx, service, 50)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

func dispatchFeedbackNotifications(ctx context.Context, service *svc.ServiceContext, batchSize int) {
	store := repo.FeedbackNotificationDeliveryRepository{DB: service.DefaultDB}
	for i := 0; i < batchSize; i++ {
		// Claim just before delivery so a slow batch cannot exhaust later leases.
		records, err := store.Claim(ctx, 1, time.Now().UTC())
		if err != nil {
			logx.WithContext(ctx).Errorf("[feedback-notification] claim: %v", err)
			return
		}
		if len(records) == 0 {
			return
		}
		record := records[0]
		attemptCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		var command CreateActivityEventCommand
		err = json.Unmarshal(record.Payload, &command)
		if err == nil && feedbackGroupsNeedReconciliation(command.FeedbackNotification, record.Delivery, time.Now().UTC()) {
			err = errFeedbackGroupReconciliation
		}
		if err == nil {
			err = deliverFeedbackNotificationWithReceipts(attemptCtx, service, command, record.Delivery.Receipts, func(userID, messageID string) error {
				return store.Receipt(attemptCtx, record.ID, record.Delivery.ClaimID, userID, messageID)
			})
		}
		cancel()
		status, lastError := "done", ""
		retryAt := time.Now().UTC()
		if err != nil {
			status, lastError = "pending", err.Error()
			if record.Delivery.Attempts >= activityOutboxMaxRetries {
				status = "failed"
			}
			if errors.Is(err, errFeedbackGroupReconciliation) {
				status = "failed"
			}
			retryAt = retryAt.Add(activityOutboxBackoff(record.Delivery.Attempts - 1))
			logx.WithContext(ctx).Errorf("[feedback-notification] outbox_id=%s attempt=%d status=%s: %v", record.ID, record.Delivery.Attempts, status, err)
		}
		if err := store.Finish(ctx, record, status, retryAt, lastError); err != nil {
			logx.WithContext(ctx).Errorf("[feedback-notification] persist receipt outbox_id=%s: %v", record.ID, err)
		}
	}
}
