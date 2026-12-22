package logic

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/webhook"
	"gateai_aicp/apps/backend/internal/repo"
)

func (l *WebhookLogic) DispatchPendingEvents(limit int) (int, error) {
	repository, err := l.repo()
	if err != nil {
		return 0, err
	}
	return repository.DispatchPendingEvents(l.ctx, limit)
}

func (l *WebhookLogic) RunDueDeliveries(limit int) (int, error) {
	repository, err := l.repo()
	if err != nil {
		return 0, err
	}
	if _, err := repository.RecoverStaleSendingDeliveries(l.ctx, 5*time.Minute, limit); err != nil {
		return 0, err
	}
	deliveries, err := repository.ClaimDueDeliveries(l.ctx, limit, l.svcCtx.Conf().Webhook.MaxConcurrency, l.svcCtx.Conf().Webhook.MaxRequestsPerMinute)
	if err != nil {
		return 0, err
	}
	groups := groupWebhookDeliveriesByObject(deliveries)
	results := make(chan error, len(deliveries))
	parallelism := webhookDeliveryWorkerConcurrency(l.svcCtx.Conf().Webhook.DeliveryWorkerConcurrency, len(groups))
	sem := make(chan struct{}, parallelism)
	var wg sync.WaitGroup
	for _, group := range groups {
		group := group
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() {
				<-sem
				wg.Done()
			}()
			for _, delivery := range group {
				if err := l.runDelivery(repository, delivery); err != nil {
					l.Errorf("[webhook] run delivery id=%s event_id=%s: %v", delivery.ID, delivery.EventID, err)
					results <- err
					continue
				}
				results <- nil
			}
		}()
	}
	wg.Wait()
	close(results)
	processed := 0
	var firstErr error
	for err := range results {
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		processed++
	}
	return processed, firstErr
}

func webhookDeliveryWorkerConcurrency(configured, groupCount int) int {
	if groupCount <= 0 {
		return 1
	}
	if configured <= 0 {
		return groupCount
	}
	if configured > groupCount {
		return groupCount
	}
	return configured
}

func groupWebhookDeliveriesByObject(deliveries []repo.WebhookDeliveryRecord) [][]repo.WebhookDeliveryRecord {
	if len(deliveries) == 0 {
		return nil
	}
	ordered := append([]repo.WebhookDeliveryRecord(nil), deliveries...)
	sort.SliceStable(ordered, func(i, j int) bool {
		left := ordered[i]
		right := ordered[j]
		if lp, rp := webhookDeliveryEventPriority(left.EventType), webhookDeliveryEventPriority(right.EventType); lp != rp {
			return lp < rp
		}
		if !left.NextAttemptAt.Equal(right.NextAttemptAt) {
			return left.NextAttemptAt.Before(right.NextAttemptAt)
		}
		if !left.CreatedAt.Equal(right.CreatedAt) {
			return left.CreatedAt.Before(right.CreatedAt)
		}
		return left.ID < right.ID
	})
	groups := make([][]repo.WebhookDeliveryRecord, 0, len(ordered))
	groupIndex := map[string]int{}
	for _, delivery := range ordered {
		key := webhookDeliverySerialKey(delivery)
		if index, ok := groupIndex[key]; ok {
			groups[index] = append(groups[index], delivery)
			continue
		}
		groupIndex[key] = len(groups)
		groups = append(groups, []repo.WebhookDeliveryRecord{delivery})
	}
	return groups
}

func webhookDeliverySerialKey(delivery repo.WebhookDeliveryRecord) string {
	subscriptionID := strings.TrimSpace(delivery.SubscriptionID)
	objectType := strings.TrimSpace(delivery.ObjectType)
	objectID := strings.TrimSpace(delivery.ObjectID)
	if objectID == "" {
		return subscriptionID + ":delivery:" + strings.TrimSpace(delivery.ID)
	}
	if objectType == "" {
		objectType = "object"
	}
	return subscriptionID + ":" + objectType + ":" + objectID
}

func webhookDeliveryEventPriority(eventType string) int {
	eventType = strings.TrimSpace(eventType)
	switch {
	case eventType == "requirement.created":
		return 0
	case strings.HasPrefix(eventType, "requirement."):
		return 1
	case strings.HasPrefix(eventType, "node."):
		return 2
	case strings.HasPrefix(eventType, "task."):
		return 3
	default:
		return 4
	}
}

func (l *WebhookLogic) runDelivery(repository repo.WebhookRepository, delivery repo.WebhookDeliveryRecord) error {
	sub, err := repository.FindSubscription(l.ctx, delivery.SubscriptionID)
	if err != nil {
		return l.completeDeliveryFailure(repository, delivery, 0, err.Error(), false)
	}
	if suppressNexusArtifactDelivery(sub, delivery.EventType) {
		return l.completeDeliveryFailure(repository, delivery, 0, "artifact delivery retired in favor of event-consumer", false)
	}
	event, err := repository.FindEventByEventID(l.ctx, delivery.EventID)
	if err != nil {
		return l.completeDeliveryFailure(repository, delivery, 0, err.Error(), false)
	}
	var envelope webhook.CodriveEnvelope
	if err := json.Unmarshal(event.Payload, &envelope); err != nil {
		return l.completeDeliveryFailure(repository, delivery, 0, fmt.Sprintf("decode webhook envelope: %v", err), false)
	}
	rawBody, err := webhook.MarshalDeliveryBody(sub.Preset, envelope, jsonMap(sub.PayloadTemplate), sub.PayloadMode)
	if err != nil {
		return l.completeDeliveryFailure(repository, delivery, 0, err.Error(), false)
	}
	started := time.Now().UTC()
	traceID := webhookDeliveryTraceID(delivery, event)
	outcome := l.sendWebhook(sub, delivery.EventID, delivery.EventType, traceID, delivery.ID, rawBody)
	status := repo.WebhookDeliverySucceeded
	nextAttemptAt := time.Time{}
	// 成败判据是"对方收没收下"（outcome.Accepted），不是"状态码是不是 2xx"。
	// Lark 群机器人失败也回 HTTP 200，把错误放在响应体的 code 里——
	// 只看状态码会让一条都没进群的订阅永远显示健康，自动暂停和重试全部失效。
	if !outcome.Accepted {
		maxRetries := webhookMaxRetries(l.svcCtx.Conf().Webhook.MaxRetries)
		if !outcome.Retryable || delivery.AttemptCount+1 >= maxRetries {
			status = repo.WebhookDeliveryFailedFinal
		} else {
			status = repo.WebhookDeliveryRetryWait
			nextAttemptAt = time.Now().UTC().Add(retryDelay(delivery.AttemptCount + 1))
		}
	}
	completed, err := repository.CompleteDeliveryAttempt(l.ctx, repo.CompleteWebhookDeliveryAttemptInput{
		DeliveryID:          delivery.ID,
		RequestHash:         webhook.SHA256Hex(rawBody),
		RequestBodyExcerpt:  truncateRequestExcerpt(string(rawBody)),
		ResponseStatus:      outcome.StatusCode,
		ResponseBodyHash:    outcome.ResponseHash,
		ResponseBodyExcerpt: outcome.Excerpt,
		ErrorMessage:        outcome.ErrorMessage,
		TraceID:             traceID,
		Status:              status,
		NextAttemptAt:       nextAttemptAt,
		StartedAt:           started,
		FinishedAt:          time.Now().UTC(),
		// 个人 Webhook 连续失败要能自动暂停；预置订阅行为不变（阈值取 0）。
		AutoPauseAfterFailures: l.autoPauseAfterFailuresFor(sub),
	})
	if err != nil {
		return err
	}
	l.Infof("[webhook] delivery result delivery_id=%s subscription_id=%s event_id=%s event_type=%s status=%s http_status=%d attempt_count=%d response_hash=%s error=%q next_attempt_at=%s trace_id=%s",
		completed.ID,
		completed.SubscriptionID,
		completed.EventID,
		completed.EventType,
		completed.Status,
		completed.ResponseStatus,
		completed.AttemptCount,
		completed.ResponseBodyHash,
		completed.ErrorMessage,
		formatWebhookLogTime(completed.NextAttemptAt),
		traceID,
	)
	return err
}

func suppressNexusArtifactDelivery(sub repo.WebhookSubscriptionRecord, eventType string) bool {
	return strings.TrimSpace(sub.Preset) == repo.WebhookPresetNexusPlatform &&
		strings.HasPrefix(strings.TrimSpace(eventType), "artifact.")
}

func webhookDeliveryTraceID(delivery repo.WebhookDeliveryRecord, event repo.WebhookEventRecord) string {
	return firstNonEmpty(delivery.TraceID, event.TraceID, event.CorrelationID, event.EventID)
}

func (l *WebhookLogic) completeDeliveryFailure(repository repo.WebhookRepository, delivery repo.WebhookDeliveryRecord, statusCode int, message string, retryable bool) error {
	status := repo.WebhookDeliveryFailedFinal
	nextAttemptAt := time.Time{}
	maxRetries := webhookMaxRetries(l.svcCtx.Conf().Webhook.MaxRetries)
	if retryable && delivery.AttemptCount+1 < maxRetries {
		status = repo.WebhookDeliveryRetryWait
		nextAttemptAt = time.Now().UTC().Add(retryDelay(delivery.AttemptCount + 1))
	}
	// 这条路径拿不到订阅记录（有时正是因为读订阅失败才走到这里），
	// 所以按订阅 id 现查一次范围，查不到就退回"不自动暂停"，绝不误暂停别人的订阅。
	_, err := repository.CompleteDeliveryAttempt(l.ctx, repo.CompleteWebhookDeliveryAttemptInput{
		DeliveryID:             delivery.ID,
		ResponseStatus:         statusCode,
		ErrorMessage:           message,
		TraceID:                delivery.TraceID,
		Status:                 status,
		NextAttemptAt:          nextAttemptAt,
		StartedAt:              time.Now().UTC(),
		FinishedAt:             time.Now().UTC(),
		AutoPauseAfterFailures: l.autoPauseAfterFailuresForSubscriptionID(repository, delivery.SubscriptionID),
	})
	return err
}

func formatWebhookLogTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func isRetryableWebhookStatus(statusCode int) bool {
	return statusCode == 0 || statusCode == http.StatusRequestTimeout || statusCode == http.StatusTooManyRequests || statusCode >= 500
}

func retryDelay(attemptNo int) time.Duration {
	switch {
	case attemptNo <= 1:
		return time.Minute
	case attemptNo == 2:
		return 5 * time.Minute
	case attemptNo == 3:
		return 15 * time.Minute
	default:
		return time.Hour
	}
}

func webhookMaxRetries(value int) int {
	if value <= 0 {
		return 5
	}
	return value
}

// autoPauseAfterFailuresForSubscriptionID 在只有订阅 id 的场景下取自动暂停阈值。
// 读不到订阅就返回 0：宁可这次不计入自动暂停，也不能凭猜把别人的订阅停掉。
func (l *WebhookLogic) autoPauseAfterFailuresForSubscriptionID(repository repo.WebhookRepository, subscriptionID string) int {
	if strings.TrimSpace(subscriptionID) == "" {
		return 0
	}
	sub, err := repository.FindSubscription(l.ctx, subscriptionID)
	if err != nil {
		return 0
	}
	return l.autoPauseAfterFailuresFor(sub)
}

// autoPauseAfterFailuresFor 这条订阅连续失败几次该自动暂停。
// 非个人订阅返回 0（不自动暂停），保证预置/管理员范围的行为不被本期改动波及。
func (l *WebhookLogic) autoPauseAfterFailuresFor(sub repo.WebhookSubscriptionRecord) int {
	if strings.TrimSpace(sub.ScopeType) != repo.WebhookScopeTypeUser {
		return 0
	}
	return l.svcCtx.Conf().Webhook.UserSubscriptions.ResolvedAutoPauseAfterFailures()
}
