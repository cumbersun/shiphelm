package logic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/pkg/webhook"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
	"gorm.io/gorm"
)

var allowedWebhookEvents = func() map[string]struct{} {
	events := webhook.SupportedEventTypes()
	allowed := make(map[string]struct{}, len(events))
	for _, event := range events {
		allowed[event] = struct{}{}
	}
	return allowed
}()

type WebhookLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
	// httpClient is an injectable HTTP dependency for isolated delivery tests; nil uses the guarded transport.
	httpClient *http.Client
	// audienceForTest 单测里替换相关人员判定（真判定要查库）。生产恒为 nil。
	audienceForTest func(objectType, objectID string, userIDs []string) []string
}

func NewWebhookLogic(ctx context.Context, svcCtx *svc.ServiceContext) *WebhookLogic {
	return &WebhookLogic{Logger: logx.WithContext(ctx), ctx: ctx, svcCtx: svcCtx}
}

func (l *WebhookLogic) ListSubscriptions(req types.WebhookSubscriptionListReq) (*types.WebhookSubscriptionListResp, error) {
	repository, err := l.repo()
	if err != nil {
		return nil, err
	}
	enabled, hasEnabled := parseOptionalBool(req.Enabled)
	if strings.TrimSpace(req.Enabled) != "" && !hasEnabled {
		return nil, fmt.Errorf("enabled must be true or false")
	}
	items, err := repository.ListAllSubscriptions(l.ctx, repo.WebhookSubscriptionFilter{
		ScopeType: req.ScopeType,
		ScopeID:   req.ScopeID,
		Preset:    req.Preset,
		Enabled:   optionalBool(enabled, hasEnabled),
	})
	if err != nil {
		return nil, err
	}
	visible := make([]repo.WebhookSubscriptionRecord, 0, len(items))
	for _, item := range items {
		ok, err := l.canAccessWebhookScope(types.WebhookScope{Type: item.ScopeType, ID: item.ScopeID}, false)
		if err != nil {
			return nil, err
		}
		if ok {
			visible = append(visible, item)
		}
	}
	return &types.WebhookSubscriptionListResp{
		Items:    mapWebhookSubscriptions(paginateSubscriptions(visible, req.Page, req.PageSize)),
		Page:     page(req.Page),
		PageSize: pageSize(req.PageSize),
		Total:    int64(len(visible)),
	}, nil
}

func (l *WebhookLogic) GetSubscription(id string) (*types.WebhookSubscriptionDTO, error) {
	repository, err := l.repo()
	if err != nil {
		return nil, err
	}
	rec, err := repository.FindSubscription(l.ctx, id)
	if err != nil {
		return nil, err
	}
	if err := l.requireWebhookScopeAccess(types.WebhookScope{Type: rec.ScopeType, ID: rec.ScopeID}, false); err != nil {
		return nil, err
	}
	dto := mapWebhookSubscription(rec)
	return &dto, nil
}

func (l *WebhookLogic) CreateSubscription(req types.CreateWebhookSubscriptionReq) (*types.WebhookSubscriptionDTO, error) {
	if err := validateWebhookSecretInput(req.Auth.Secret, l.svcCtx.Conf().Webhook.SecretEncryptionKey); err != nil {
		return nil, err
	}
	if err := validateWebhookHeaders(req.Target.Headers, firstNonEmpty(req.Preset, repo.WebhookPresetCustom)); err != nil {
		return nil, err
	}
	if err := l.requireWebhookScopeAccess(req.Scope, true); err != nil {
		return nil, err
	}
	repository, err := l.repo()
	if err != nil {
		return nil, err
	}
	rec := subscriptionRecordFromCreate(req)
	if err := applyWebhookSecret(&rec, req.Auth.Secret, l.svcCtx.Conf().Webhook.SecretEncryptionKey); err != nil {
		return nil, err
	}
	if err := l.validateWebhookTarget(rec.URL, "create_platform", ""); err != nil {
		return nil, err
	}
	if err := validateWebhookRecord(rec); err != nil {
		return nil, err
	}
	created, err := repository.CreateSubscription(l.ctx, rec)
	if err != nil {
		return nil, err
	}
	dto := mapWebhookSubscription(created)
	return &dto, nil
}

func (l *WebhookLogic) PatchSubscription(id string, req types.PatchWebhookSubscriptionReq) (*types.WebhookSubscriptionDTO, error) {
	if req.Auth != nil {
		if err := validateWebhookSecretInput(req.Auth.Secret, l.svcCtx.Conf().Webhook.SecretEncryptionKey); err != nil {
			return nil, err
		}
	}
	repository, err := l.repo()
	if err != nil {
		return nil, err
	}
	rec, err := repository.FindSubscription(l.ctx, id)
	if err != nil {
		return nil, err
	}
	if err := l.requireWebhookScopeAccess(types.WebhookScope{Type: rec.ScopeType, ID: rec.ScopeID}, true); err != nil {
		return nil, err
	}
	effectivePreset := rec.Preset
	if req.Preset != nil {
		effectivePreset = strings.TrimSpace(*req.Preset)
	}
	if req.Target != nil {
		if err := validateWebhookHeaders(req.Target.Headers, effectivePreset); err != nil {
			return nil, err
		}
	}
	patchSubscriptionRecord(&rec, req)
	if err := l.requireWebhookScopeAccess(types.WebhookScope{Type: rec.ScopeType, ID: rec.ScopeID}, true); err != nil {
		return nil, err
	}
	if req.Auth != nil {
		if err := applyWebhookSecret(&rec, req.Auth.Secret, l.svcCtx.Conf().Webhook.SecretEncryptionKey); err != nil {
			return nil, err
		}
	}
	if err := l.validateWebhookTarget(rec.URL, "update_platform", id); err != nil {
		return nil, err
	}
	if err := validateWebhookRecord(rec); err != nil {
		return nil, err
	}
	updated, err := repository.UpdateSubscription(l.ctx, rec)
	if err != nil {
		return nil, err
	}
	dto := mapWebhookSubscription(updated)
	return &dto, nil
}

func (l *WebhookLogic) DeleteSubscription(id string) error {
	repository, err := l.repo()
	if err != nil {
		return err
	}
	rec, err := repository.FindSubscription(l.ctx, id)
	if err != nil {
		return err
	}
	if err := l.requireWebhookScopeAccess(types.WebhookScope{Type: rec.ScopeType, ID: rec.ScopeID}, true); err != nil {
		return err
	}
	return repository.DeleteSubscription(l.ctx, id)
}

func (l *WebhookLogic) RotateSecret(id string, req types.RotateWebhookSecretReq) (*types.WebhookSubscriptionDTO, error) {
	if strings.TrimSpace(req.Secret) == "" {
		return nil, fmt.Errorf("secret is required")
	}
	if err := validateWebhookSecretInput(req.Secret, l.svcCtx.Conf().Webhook.SecretEncryptionKey); err != nil {
		return nil, err
	}
	repository, err := l.repo()
	if err != nil {
		return nil, err
	}
	rec, err := repository.FindSubscription(l.ctx, id)
	if err != nil {
		return nil, err
	}
	if err := l.requireWebhookScopeAccess(types.WebhookScope{Type: rec.ScopeType, ID: rec.ScopeID}, true); err != nil {
		return nil, err
	}
	if err := applyWebhookSecret(&rec, req.Secret, l.svcCtx.Conf().Webhook.SecretEncryptionKey); err != nil {
		return nil, err
	}
	updated, err := repository.UpdateSubscription(l.ctx, rec)
	if err != nil {
		return nil, err
	}
	dto := mapWebhookSubscription(updated)
	return &dto, nil
}

func (l *WebhookLogic) TestSubscription(id string, req types.TestWebhookSubscriptionReq) (*types.WebhookDeliveryDTO, error) {
	repository, err := l.repo()
	if err != nil {
		return nil, err
	}
	rec, err := repository.FindSubscription(l.ctx, id)
	if err != nil {
		return nil, err
	}
	if err := l.requireWebhookScopeAccess(types.WebhookScope{Type: rec.ScopeType, ID: rec.ScopeID}, false); err != nil {
		return nil, err
	}
	eventType := strings.TrimSpace(req.EventType)
	if eventType == "" && len(jsonStringSlice(rec.Events)) > 0 {
		eventType = jsonStringSlice(rec.Events)[0]
	}
	if eventType == "" {
		// 一个事件都没订阅时也要能测通——新建出来就是这个状态（D22），
		// 而"先测通再决定订阅什么"恰恰是开发者最自然的顺序。
		eventType = webhook.TestPingEventType
	}
	if _, ok := allowedWebhookEvents[eventType]; !ok && eventType != webhook.TestPingEventType {
		return nil, fmt.Errorf("unsupported eventType: %s", eventType)
	}
	eventID := "test_" + uuid.NewString()
	objectID := firstNonEmpty(req.SampleObjectID, "test_object")
	envelope := webhook.BuildTestEnvelope(eventID, eventType, objectID)
	envelope.OccurredAt = time.Now().UTC().Format(time.RFC3339)
	payloadTemplate := jsonMap(rec.PayloadTemplate)
	rawBody, err := webhook.MarshalDeliveryBody(rec.Preset, envelope, payloadTemplate, rec.PayloadMode)
	if err != nil {
		return nil, err
	}
	outcome := webhookSendOutcome{Accepted: true}
	if !req.DryRun {
		outcome = l.sendWebhook(rec, eventID, eventType, eventID, "", rawBody)
	}
	deliveryStatus := repo.WebhookDeliverySucceeded
	if req.DryRun {
		outcome.ErrorMessage = "dry run - not sent"
	} else if !outcome.Accepted {
		// 判据换成"对方收没收下"，而不是"状态码是不是 2xx"：
		// Lark 群机器人失败也回 200，只看状态码会把一条都没进群记成成功。
		deliveryStatus = repo.WebhookDeliveryFailedFinal
	}
	created, err := repository.CreateDeliveryWithAttempt(l.ctx, repo.CreateWebhookDeliveryInput{
		SubscriptionID:      rec.ID,
		EventID:             eventID,
		EventType:           eventType,
		ObjectType:          stringValue(envelope.Object["type"]),
		ObjectID:            objectID,
		Status:              deliveryStatus,
		RequestHash:         webhook.SHA256Hex(rawBody),
		RequestBodyExcerpt:  truncateRequestExcerpt(string(rawBody)),
		ResponseStatus:      outcome.StatusCode,
		ResponseBodyHash:    outcome.ResponseHash,
		ResponseBodyExcerpt: outcome.Excerpt,
		ErrorMessage:        outcome.ErrorMessage,
		TraceID:             eventID,
	})
	if err != nil {
		return nil, err
	}
	dto := mapWebhookDelivery(created)
	return &dto, nil
}

func (l *WebhookLogic) ListDeliveries(req types.WebhookDeliveryListReq) (*types.WebhookDeliveryListResp, error) {
	repository, err := l.repo()
	if err != nil {
		return nil, err
	}
	if req.SubscriptionID != "" {
		rec, err := repository.FindSubscription(l.ctx, req.SubscriptionID)
		if err != nil {
			return nil, err
		}
		if err := l.requireWebhookScopeAccess(types.WebhookScope{Type: rec.ScopeType, ID: rec.ScopeID}, false); err != nil {
			return nil, err
		}
	}
	if req.Status != "" && !isAllowedDeliveryStatus(req.Status) {
		return nil, fmt.Errorf("invalid delivery status: %s", req.Status)
	}
	if req.EventType != "" && !isAllowedWebhookEvent(req.EventType) {
		return nil, fmt.Errorf("invalid eventType: %s", req.EventType)
	}
	createdFrom, err := parseWebhookFilterTime(req.CreatedFrom)
	if err != nil {
		return nil, fmt.Errorf("createdFrom is invalid: %w", err)
	}
	createdTo, err := parseWebhookFilterEndTime(req.CreatedTo)
	if err != nil {
		return nil, fmt.Errorf("createdTo is invalid: %w", err)
	}
	if req.SubscriptionID != "" {
		items, total, err := repository.ListDeliveries(l.ctx, repo.WebhookDeliveryFilter{
			SubscriptionID: req.SubscriptionID,
			EventType:      req.EventType,
			Status:         req.Status,
			ObjectID:       req.ObjectID,
			CreatedFrom:    createdFrom,
			CreatedTo:      createdTo,
			Page:           req.Page,
			PageSize:       req.PageSize,
		})
		if err != nil {
			return nil, err
		}
		return &types.WebhookDeliveryListResp{Items: mapWebhookDeliveries(items), Page: page(req.Page), PageSize: pageSize(req.PageSize), Total: total}, nil
	}
	items, err := repository.ListAllDeliveries(l.ctx, repo.WebhookDeliveryFilter{
		SubscriptionID: req.SubscriptionID,
		EventType:      req.EventType,
		Status:         req.Status,
		ObjectID:       req.ObjectID,
		CreatedFrom:    createdFrom,
		CreatedTo:      createdTo,
	})
	if err != nil {
		return nil, err
	}
	visible := make([]repo.WebhookDeliveryRecord, 0, len(items))
	for _, item := range items {
		ok, err := l.canAccessWebhookSubscription(repository, item.SubscriptionID, false)
		if err != nil {
			return nil, err
		}
		if ok {
			visible = append(visible, item)
		}
	}
	return &types.WebhookDeliveryListResp{
		Items:    mapWebhookDeliveries(paginateDeliveries(visible, req.Page, req.PageSize)),
		Page:     page(req.Page),
		PageSize: pageSize(req.PageSize),
		Total:    int64(len(visible)),
	}, nil
}

func parseWebhookFilterTime(value string) (time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, nil
	}
	if parsed, err := time.Parse(time.RFC3339, value); err == nil {
		return parsed.UTC(), nil
	}
	if parsed, err := time.Parse(time.DateOnly, value); err == nil {
		return parsed.UTC(), nil
	}
	return time.Time{}, fmt.Errorf("expected RFC3339 or YYYY-MM-DD")
}

func parseWebhookFilterEndTime(value string) (time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, nil
	}
	if parsed, err := time.Parse(time.RFC3339, value); err == nil {
		return parsed.UTC(), nil
	}
	if parsed, err := time.Parse(time.DateOnly, value); err == nil {
		return parsed.UTC().AddDate(0, 0, 1), nil
	}
	return time.Time{}, fmt.Errorf("expected RFC3339 or YYYY-MM-DD")
}

func (l *WebhookLogic) ReplayDelivery(id string) (*types.ReplayWebhookDeliveryResp, error) {
	repository, err := l.repo()
	if err != nil {
		return nil, err
	}
	delivery, err := repository.FindDelivery(l.ctx, id)
	if err != nil {
		return nil, err
	}
	if err := l.requireWebhookSubscriptionAccess(repository, delivery.SubscriptionID, true); err != nil {
		return nil, err
	}
	rec, err := repository.ReplayDelivery(l.ctx, id)
	if err != nil {
		return nil, err
	}
	return &types.ReplayWebhookDeliveryResp{ID: rec.ID, Status: rec.Status}, nil
}

func (l *WebhookLogic) GetMetrics() (*types.WebhookMetricsResp, error) {
	repository, err := l.repo()
	if err != nil {
		return nil, err
	}
	if err := l.requireSystemWebhookAdmin(); err != nil {
		return nil, err
	}
	metrics, err := repository.GetMetrics(l.ctx)
	if err != nil {
		return nil, err
	}
	return &types.WebhookMetricsResp{
		PendingEvents:            metrics.PendingEvents,
		RetryWaitDeliveries:      metrics.RetryWaitDeliveries,
		FailedFinalDeliveries:    metrics.FailedFinalDeliveries,
		PausedSubscriptions:      metrics.PausedSubscriptions,
		OldestPendingAgeSeconds:  metrics.OldestPendingAgeSeconds,
		DeliveryLatencyP95Millis: metrics.DeliveryLatencyP95Millis,
		SuccessRate:              metrics.SuccessRate,
		NexusPresetFailureRate:   metrics.NexusPresetFailureRate,
	}, nil
}

// webhookSendOutcome 一次投递的完整结果。
//
// 原来这里返回 (状态码, 响应体哈希, 错误信息) 三个裸值，调用方靠 `2xx` 判成败。
// 而 Lark 群机器人**失败也回 200**——实测 21 条假「已送达」就是这么来的。
// 现在把"收没收下"和"我们能不能确认"变成显式字段，调用方不再需要自己解读状态码。
type webhookSendOutcome struct {
	StatusCode   int
	ResponseHash string
	// Excerpt 对方回的话（截断）。存下来，"回了 2xx 但其实没收下"才在页面上可见。
	Excerpt      string
	ErrorMessage string
	// Accepted 对方收下了。
	Accepted bool
	// Confirmed 我们**有能力**确认 Accepted 这个判断。
	// false = "只知道对方应答了 2xx，不知道它收没收下"，页面必须如实这么说。
	Confirmed bool
	// Retryable 这次不成功是不是暂时的。配置类错误重试只会把失败计数刷满。
	Retryable bool
}

// truncateRequestExcerpt 我们发出去的请求体。通用信封通常 1–3KB，整条能放下；
// 超长 payload（大对象快照）留头部——排查要看的信封字段全在头部。按 rune 截，不劈汉字。
func truncateRequestExcerpt(raw string) string {
	const maxRunes = 4000
	runes := []rune(raw)
	if len(runes) <= maxRunes {
		return raw
	}
	return string(runes[:maxRunes]) + "…（后续省略）"
}

// truncateResponseExcerpt 对方响应体最多读 64KB，一整页 HTML 会把投递记录撑爆；
// 有用的线索基本在开头。按 rune 截，避免把一个汉字劈成乱码。
func truncateResponseExcerpt(raw string) string {
	const maxRunes = 1000
	raw = strings.TrimSpace(raw)
	runes := []rune(raw)
	if len(runes) <= maxRunes {
		return raw
	}
	return string(runes[:maxRunes]) + "…（后续省略）"
}

func (l *WebhookLogic) sendWebhook(rec repo.WebhookSubscriptionRecord, eventID, eventType, traceID, deliveryID string, rawBody []byte) webhookSendOutcome {
	timeout := time.Duration(rec.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	req, err := http.NewRequestWithContext(l.ctx, firstNonEmpty(rec.Method, http.MethodPost), rec.URL, bytes.NewReader(rawBody))
	if err != nil {
		return webhookSendOutcome{ErrorMessage: err.Error(), Confirmed: true, Retryable: false}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Codrive-Event", eventType)
	req.Header.Set("X-Codrive-Event-Id", eventID)
	req.Header.Set("X-Codrive-Trace-Id", firstNonEmpty(traceID, eventID))
	req.Header.Set("Idempotency-Key", "codrive:"+eventID)
	// 对标 GitLab 的 X-Gitlab-Event-UUID / User-Agent：收件方报障时报一个投递 ID，
	// 我们在投递记录里一秒定位到那一条；User-Agent 让对方的访问日志认得出是谁。
	if id := strings.TrimSpace(deliveryID); id != "" {
		req.Header.Set("X-Codrive-Delivery-Id", id)
	}
	req.Header.Set("User-Agent", "Codrive-Webhook/1")
	timestamp := webhook.Timestamp(time.Now())
	req.Header.Set("X-Codrive-Timestamp", timestamp)
	if rec.SecretRef != "" || rec.SecretCiphertext != "" {
		secret := l.resolveWebhookSecret(rec)
		if secret == "" {
			// 密钥拿不到是我们这边的配置问题，重试不会变好。
			return webhookSendOutcome{ErrorMessage: "webhook secret is not available", Confirmed: true, Retryable: false}
		}
		req.Header.Set(firstNonEmpty(rec.SignatureHeader, "X-Codrive-Signature"), webhook.SignHMACSHA256(secret, timestamp, eventID, rawBody))
	}
	for key, value := range jsonStringMap(rec.Headers) {
		if !allowConfiguredWebhookHeader(rec, key) {
			continue
		}
		req.Header.Set(key, value)
	}
	client := webhook.NewTargetPolicy(l.svcCtx.Conf().Webhook.AllowedPrivateOrigins).Client(timeout)
	if l.httpClient != nil {
		client = l.httpClient
	}
	resp, err := client.Do(req)
	if err != nil {
		// 传输层失败（连不上/超时/断流）是典型的暂时性故障，值得重试。
		message := "webhook delivery connection failed"
		if reason, ok := webhook.TargetFailureMessage(err); ok {
			message = reason
			l.Errorf("[webhook] target validation rejected stage=send subscription_id=%s delivery_id=%s event_id=%s callback_url=%q reason=%q", rec.ID, deliveryID, eventID, webhook.TargetLogURL(rec.URL), reason)
		}
		return webhookSendOutcome{ErrorMessage: message, Confirmed: true, Retryable: !errors.Is(err, webhook.ErrUnsafeTarget)}
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	outcome := webhookSendOutcome{
		StatusCode:   resp.StatusCode,
		ResponseHash: webhook.SHA256Hex(body),
		Excerpt:      truncateResponseExcerpt(string(body)),
		Confirmed:    true,
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		message := strings.TrimSpace(string(body))
		if message == "" {
			message = http.StatusText(resp.StatusCode)
		}
		outcome.ErrorMessage = message
		outcome.Retryable = isRetryableWebhookStatus(resp.StatusCode)
		return outcome
	}
	// 2xx 不等于对方收下了。有输出格式判据的（如 Lark 群消息）在这里真判一次；
	// 没有判据的原始 JSON 视为成功，但 Confirmed=false，页面不许写成「已送达」。
	verdict := webhook.JudgeBody(rec.Preset, body)
	outcome.Accepted = verdict.Accepted
	outcome.Confirmed = verdict.Confirmed
	if !verdict.Accepted {
		outcome.ErrorMessage = verdict.Reason
		outcome.Retryable = verdict.Retryable
	}
	return outcome
}

func allowConfiguredWebhookHeader(rec repo.WebhookSubscriptionRecord, key string) bool {
	return allowWebhookHeaderForPreset(rec.Preset, key)
}

func allowWebhookHeaderForPreset(preset string, key string) bool {
	normalized := strings.ToLower(strings.TrimSpace(key))
	if normalized == "" {
		return false
	}
	if strings.TrimSpace(preset) == repo.WebhookPresetNexusPlatform && (normalized == "x-api-key" || normalized == "authorization") {
		return true
	}
	return !isSensitiveHeader(key)
}

func (l *WebhookLogic) repo() (repo.WebhookRepository, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.WebhookRepo == nil {
		return nil, fmt.Errorf("webhook repository is not configured")
	}
	return l.svcCtx.WebhookRepo, nil
}

func validateWebhookSubscription(req types.CreateWebhookSubscriptionReq) error {
	if err := validateWebhookHeaders(req.Target.Headers, firstNonEmpty(req.Preset, repo.WebhookPresetCustom)); err != nil {
		return err
	}
	rec := subscriptionRecordFromCreate(req)
	return validateWebhookRecord(rec)
}

// isUserWebhookPreset 个人 Webhook 允许的输出格式。
//
// 与 isSupportedWebhookPreset 的区别：那个管"系统里存在哪些 preset"，
// 这个管"个人订阅能选哪几种"。nexus-platform 是平台自己用的，不在其列。
func isUserWebhookPreset(preset string) bool {
	switch strings.TrimSpace(preset) {
	case repo.WebhookPresetCustom, repo.WebhookPresetLarkBot:
		return true
	default:
		return false
	}
}

// isSupportedWebhookPreset 允许的 preset 白名单。
//
// **加新 preset 时这里是必须同步的第一处**——2026-09-15 加 lark-bot 时就漏了，
// 单测全绿（它们不走这个校验），一到真实环境保存就 400。
// 有守卫单测钉住：白名单必须覆盖全部已定义的 preset 常量。
func isSupportedWebhookPreset(preset string) bool {
	switch strings.TrimSpace(preset) {
	case repo.WebhookPresetCustom, repo.WebhookPresetNexusPlatform, repo.WebhookPresetLarkBot:
		return true
	default:
		return false
	}
}

func validateWebhookRecord(rec repo.WebhookSubscriptionRecord) error {
	if strings.TrimSpace(rec.Name) == "" {
		return fmt.Errorf("name is required")
	}
	if !validWebhookScope(rec.ScopeType, rec.ScopeID) {
		return fmt.Errorf("invalid scope")
	}
	if !isSupportedWebhookPreset(rec.Preset) {
		return fmt.Errorf("unsupported preset: %s", rec.Preset)
	}
	// 个人 Webhook 只能用「输出格式」这一类 preset，不能用系统预置的 nexus-platform
	// （那条是平台自己发给 Nexus 的，带独立的鉴权头白名单与 transformed 模式）。
	//
	// 原来这里写死成"一律 custom"，注释引用 D21。2026-09-15 的 C′ 修订了 D21：
	// 平台只管推、不替你过滤的内核不变，但承认**推给程序和推给人需要不同的包装**，
	// 于是 lark-bot 成为合法的输出格式。改的是"允许哪几种包装"，不是"要不要过滤"。
	if strings.TrimSpace(rec.ScopeType) == repo.WebhookScopeTypeUser && !isUserWebhookPreset(rec.Preset) {
		return fmt.Errorf("个人 Webhook 的输出格式只能是原始 JSON 或 Lark 群消息")
	}
	if _, err := url.ParseRequestURI(rec.URL); err != nil {
		return fmt.Errorf("target.url is invalid")
	}
	if rec.TimeoutSeconds <= 0 || rec.TimeoutSeconds > 60 {
		return fmt.Errorf("target.timeoutSeconds must be between 1 and 60")
	}
	events := jsonStringSlice(rec.Events)
	// 个人 Webhook 允许"建了但一个事件都没勾"：建的时候只填名字和地址，
	// 勾事件是之后在编辑抽屉里做的事（D22/Q6）。预置与管理员范围仍然必须有事件。
	if len(events) == 0 && strings.TrimSpace(rec.ScopeType) != repo.WebhookScopeTypeUser {
		return fmt.Errorf("events is required")
	}
	for _, event := range events {
		if _, ok := allowedWebhookEvents[event]; !ok {
			return fmt.Errorf("unsupported event: %s", event)
		}
	}
	if rec.PayloadMode == repo.WebhookPayloadModeTransformed && rec.Preset != repo.WebhookPresetNexusPlatform {
		return fmt.Errorf("payloadMode=transformed requires nexus-platform preset")
	}
	if rec.Preset == repo.WebhookPresetNexusPlatform && rec.PayloadMode != repo.WebhookPayloadModeTransformed {
		return fmt.Errorf("nexus-platform preset requires payloadMode=transformed")
	}
	if rec.PayloadMode != repo.WebhookPayloadModeStandard && rec.PayloadMode != repo.WebhookPayloadModeTransformed {
		return fmt.Errorf("unsupported payloadMode: %s", rec.PayloadMode)
	}
	if err := validateWebhookPayloadTemplateStatic(jsonMap(rec.PayloadTemplate)); err != nil {
		return err
	}
	if rec.SignatureAlgo != "" && rec.SignatureAlgo != repo.WebhookSignatureAlgoHMACSHA256 {
		return fmt.Errorf("unsupported auth.type: %s", rec.SignatureAlgo)
	}
	for key := range jsonStringMap(rec.Headers) {
		if !allowWebhookHeaderForPreset(rec.Preset, key) {
			return fmt.Errorf("target.headers contains sensitive header: %s", key)
		}
	}
	if rec.Preset == repo.WebhookPresetNexusPlatform {
		template := jsonMap(rec.PayloadTemplate)
		provider := stringValue(template["provider"])
		if !isCodriveProvider(provider) {
			return fmt.Errorf("nexus preset requires provider=Codrive")
		}
		if stringValue(template["connectionId"]) != "" || stringValue(template["workspaceId"]) != "" {
			return fmt.Errorf("nexus preset must not include connectionId or workspaceId")
		}
		if stringValue(template["transform"]) != "nexus-codrive-v1" {
			return fmt.Errorf("nexus preset requires payloadTemplate.transform=nexus-codrive-v1")
		}
		parsedURL, err := url.Parse(rec.URL)
		path := strings.TrimRight(parsedURL.EscapedPath(), "/")
		expectedProvider := "Codrive"
		if err != nil || path != "/webhook/integration/providers/"+url.PathEscape(expectedProvider) {
			return fmt.Errorf("nexus preset url must target /webhook/integration/providers/%s", expectedProvider)
		}
	}
	return nil
}

func validateWebhookPayloadTemplateStatic(template map[string]any) error {
	for key, value := range template {
		if isExecutablePayloadTemplateKey(key) {
			return fmt.Errorf("payloadTemplate.%s is not allowed; only static metadata is supported", key)
		}
		switch nested := value.(type) {
		case map[string]any:
			if err := validateWebhookPayloadTemplateStatic(nested); err != nil {
				return err
			}
		case []any:
			for _, item := range nested {
				if child, ok := item.(map[string]any); ok {
					if err := validateWebhookPayloadTemplateStatic(child); err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}

func isExecutablePayloadTemplateKey(key string) bool {
	normalized := strings.ToLower(strings.NewReplacer("-", "", "_", "", " ", "").Replace(strings.TrimSpace(key)))
	switch normalized {
	case "script", "scripts", "javascript", "js", "eval", "function", "handler", "transformscript", "webhookscript", "payloadscript":
		return true
	default:
		return false
	}
}

func isCodriveProvider(value string) bool {
	return strings.EqualFold(strings.TrimSpace(value), "codrive")
}

func subscriptionRecordFromCreate(req types.CreateWebhookSubscriptionReq) repo.WebhookSubscriptionRecord {
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	authType := firstNonEmpty(req.Auth.Type, "hmac-sha256")
	preset := firstNonEmpty(req.Preset, repo.WebhookPresetCustom)
	return repo.WebhookSubscriptionRecord{
		ID:                   uuid.NewString(),
		Name:                 strings.TrimSpace(req.Name),
		ScopeType:            strings.TrimSpace(req.Scope.Type),
		ScopeID:              strings.TrimSpace(req.Scope.ID),
		Preset:               preset,
		URL:                  strings.TrimSpace(req.Target.URL),
		Method:               firstNonEmpty(req.Target.Method, http.MethodPost),
		TimeoutSeconds:       req.Target.TimeoutSeconds,
		Events:               repo.MustJSON(compactStrings(req.Events)),
		Filters:              repo.MustJSON(req.Filters),
		Headers:              repo.MustJSON(persistedWebhookHeaders(req.Target.Headers, preset)),
		SignatureAlgo:        authType,
		SignatureHeader:      firstNonEmpty(req.Auth.Header, "X-Codrive-Signature"),
		PayloadMode:          firstNonEmpty(req.PayloadMode, defaultWebhookPayloadMode(preset)),
		PayloadTemplate:      repo.MustJSON(req.PayloadTemplate),
		MaxConcurrency:       req.MaxConcurrency,
		MaxRequestsPerMinute: req.MaxRequestsPerMinute,
		Enabled:              enabled,
	}
}

func defaultWebhookPayloadMode(preset string) string {
	if strings.TrimSpace(preset) == repo.WebhookPresetNexusPlatform {
		return repo.WebhookPayloadModeTransformed
	}
	return repo.WebhookPayloadModeStandard
}

func patchSubscriptionRecord(rec *repo.WebhookSubscriptionRecord, req types.PatchWebhookSubscriptionReq) {
	if req.Name != nil {
		rec.Name = strings.TrimSpace(*req.Name)
	}
	if req.Scope != nil {
		rec.ScopeType = strings.TrimSpace(req.Scope.Type)
		rec.ScopeID = strings.TrimSpace(req.Scope.ID)
	}
	if req.Preset != nil {
		rec.Preset = strings.TrimSpace(*req.Preset)
	}
	if req.Target != nil {
		rec.URL = strings.TrimSpace(req.Target.URL)
		rec.Method = firstNonEmpty(req.Target.Method, http.MethodPost)
		rec.TimeoutSeconds = req.Target.TimeoutSeconds
		rec.Headers = repo.MustJSON(persistedWebhookHeaders(req.Target.Headers, rec.Preset))
	}
	if req.Events != nil {
		rec.Events = repo.MustJSON(compactStrings(req.Events))
	}
	if req.Filters != nil {
		rec.Filters = repo.MustJSON(req.Filters)
	}
	if req.Auth != nil {
		rec.SignatureAlgo = firstNonEmpty(req.Auth.Type, rec.SignatureAlgo)
		rec.SignatureHeader = firstNonEmpty(req.Auth.Header, rec.SignatureHeader)
	}
	if req.PayloadMode != nil {
		rec.PayloadMode = strings.TrimSpace(*req.PayloadMode)
	}
	if req.PayloadTemplate != nil {
		rec.PayloadTemplate = repo.MustJSON(req.PayloadTemplate)
	}
	if req.MaxConcurrency != nil {
		rec.MaxConcurrency = *req.MaxConcurrency
	}
	if req.MaxRequestsPerMinute != nil {
		rec.MaxRequestsPerMinute = *req.MaxRequestsPerMinute
	}
	if req.Enabled != nil {
		rec.Enabled = *req.Enabled
		if *req.Enabled {
			rec.PausedBySystem = false
			rec.PausedReason = ""
			rec.ConsecutiveFailures = 0
		}
	}
}

func mapWebhookSubscriptions(items []repo.WebhookSubscriptionRecord) []types.WebhookSubscriptionDTO {
	out := make([]types.WebhookSubscriptionDTO, 0, len(items))
	for _, item := range items {
		out = append(out, mapWebhookSubscription(item))
	}
	return out
}

func mapWebhookSubscription(rec repo.WebhookSubscriptionRecord) types.WebhookSubscriptionDTO {
	return types.WebhookSubscriptionDTO{
		ID:     rec.ID,
		Name:   rec.Name,
		Scope:  types.WebhookScope{Type: rec.ScopeType, ID: rec.ScopeID},
		Preset: rec.Preset,
		Target: types.WebhookTarget{
			URL:            rec.URL,
			Method:         rec.Method,
			Headers:        sanitizedHeaders(jsonStringMap(rec.Headers)),
			TimeoutSeconds: rec.TimeoutSeconds,
		},
		Events:               jsonStringSlice(rec.Events),
		Filters:              jsonMap(rec.Filters),
		Auth:                 types.WebhookAuth{Type: rec.SignatureAlgo, Header: rec.SignatureHeader, SecretConfigured: rec.SecretRef != "" || rec.SecretCiphertext != ""},
		PayloadMode:          rec.PayloadMode,
		PayloadTemplate:      jsonMap(rec.PayloadTemplate),
		MaxConcurrency:       rec.MaxConcurrency,
		MaxRequestsPerMinute: rec.MaxRequestsPerMinute,
		Enabled:              rec.Enabled,
		PausedBySystem:       rec.PausedBySystem,
		PausedReason:         rec.PausedReason,
		ConsecutiveFailures:  rec.ConsecutiveFailures,
		LastDeliveryStatus:   rec.LastDeliveryStatus,
		LastDeliveredAt:      formatTime(rec.LastDeliveredAt),
		CreatedAt:            formatTime(rec.CreatedAt),
		UpdatedAt:            formatTime(rec.UpdatedAt),
	}
}

func mapWebhookDeliveries(items []repo.WebhookDeliveryRecord) []types.WebhookDeliveryDTO {
	out := make([]types.WebhookDeliveryDTO, 0, len(items))
	for _, item := range items {
		out = append(out, mapWebhookDelivery(item))
	}
	return out
}

func mapWebhookDelivery(rec repo.WebhookDeliveryRecord) types.WebhookDeliveryDTO {
	return types.WebhookDeliveryDTO{
		ID:                  rec.ID,
		SubscriptionID:      rec.SubscriptionID,
		EventID:             rec.EventID,
		EventType:           rec.EventType,
		ObjectType:          rec.ObjectType,
		ObjectID:            rec.ObjectID,
		Status:              rec.Status,
		AttemptCount:        rec.AttemptCount,
		NextAttemptAt:       formatTime(rec.NextAttemptAt),
		RequestHash:         rec.RequestHash,
		ResponseStatus:      rec.ResponseStatus,
		ResponseBodyHash:    rec.ResponseBodyHash,
		RequestBodyExcerpt:  rec.RequestBodyExcerpt,
		ResponseBodyExcerpt: rec.ResponseBodyExcerpt,
		ErrorMessage:        rec.ErrorMessage,
		TraceID:             rec.TraceID,
		CreatedAt:           formatTime(rec.CreatedAt),
		UpdatedAt:           formatTime(rec.UpdatedAt),
	}
}

func validWebhookScope(scopeType, scopeID string) bool {
	switch strings.TrimSpace(scopeType) {
	case "global":
		return strings.TrimSpace(scopeID) == ""
	case "space", "project", "requirement_template", repo.WebhookScopeTypeUser:
		return strings.TrimSpace(scopeID) != ""
	default:
		return false
	}
}

func jsonStringSlice(raw []byte) []string {
	var values []string
	_ = json.Unmarshal(raw, &values)
	return compactStrings(values)
}

func jsonStringMap(raw []byte) map[string]string {
	var values map[string]string
	_ = json.Unmarshal(raw, &values)
	if values == nil {
		return map[string]string{}
	}
	return values
}

func jsonMap(raw []byte) map[string]any {
	var values map[string]any
	_ = json.Unmarshal(raw, &values)
	if values == nil {
		return map[string]any{}
	}
	return values
}

func parseOptionalBool(value string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "true", "1", "yes":
		return true, true
	case "false", "0", "no":
		return false, true
	default:
		return false, false
	}
}

func optionalBool(value bool, ok bool) *bool {
	if !ok {
		return nil
	}
	return &value
}

func paginateSubscriptions(items []repo.WebhookSubscriptionRecord, pageValue int, pageSizeValue int) []repo.WebhookSubscriptionRecord {
	start, end := pageWindow(len(items), pageValue, pageSizeValue)
	return items[start:end]
}

func paginateDeliveries(items []repo.WebhookDeliveryRecord, pageValue int, pageSizeValue int) []repo.WebhookDeliveryRecord {
	start, end := pageWindow(len(items), pageValue, pageSizeValue)
	return items[start:end]
}

func pageWindow(total int, pageValue int, pageSizeValue int) (int, int) {
	size := pageSize(pageSizeValue)
	start := (page(pageValue) - 1) * size
	if start > total {
		start = total
	}
	end := start + size
	if end > total {
		end = total
	}
	return start, end
}

func isAllowedWebhookEvent(eventType string) bool {
	_, ok := allowedWebhookEvents[strings.TrimSpace(eventType)]
	return ok
}

func isAllowedDeliveryStatus(status string) bool {
	switch strings.TrimSpace(status) {
	case repo.WebhookDeliveryPending,
		repo.WebhookDeliverySending,
		repo.WebhookDeliverySucceeded,
		repo.WebhookDeliveryRetryWait,
		repo.WebhookDeliveryFailedFinal:
		return true
	default:
		return false
	}
}

func isSensitiveHeader(key string) bool {
	key = strings.ToLower(strings.TrimSpace(key))
	key = strings.TrimPrefix(key, "x-")
	return key == "authorization" ||
		key == "proxy-authorization" ||
		key == "cookie" ||
		key == "set-cookie" ||
		key == "api-key" ||
		key == "apikey" ||
		strings.Contains(key, "token") ||
		strings.Contains(key, "secret") ||
		strings.Contains(key, "credential") ||
		strings.Contains(key, "password")
}

func validateWebhookHeaders(headers map[string]string, preset string) error {
	for key := range headers {
		if !allowWebhookHeaderForPreset(preset, key) {
			return fmt.Errorf("target.headers contains sensitive header: %s", key)
		}
	}
	return nil
}

func persistedWebhookHeaders(headers map[string]string, preset string) map[string]string {
	out := make(map[string]string, len(headers))
	for key, value := range headers {
		if strings.TrimSpace(key) == "" || !allowWebhookHeaderForPreset(preset, key) {
			continue
		}
		out[strings.TrimSpace(key)] = strings.TrimSpace(value)
	}
	return out
}

func validateWebhookSecretInput(secret string, encryptionKey string) error {
	secret = strings.TrimSpace(secret)
	if secret == "" {
		return nil
	}
	if strings.HasPrefix(secret, "env:") && strings.TrimSpace(strings.TrimPrefix(secret, "env:")) != "" {
		return nil
	}
	if strings.TrimSpace(encryptionKey) != "" {
		return nil
	}
	return fmt.Errorf("auth.secret must be an env:VARIABLE reference or Webhook.SecretEncryptionKey must be configured")
}

func sanitizedHeaders(headers map[string]string) map[string]string {
	out := make(map[string]string, len(headers))
	for key, value := range headers {
		if strings.TrimSpace(key) == "" || isSensitiveHeader(key) {
			continue
		}
		out[strings.TrimSpace(key)] = strings.TrimSpace(value)
	}
	return out
}

func (l *WebhookLogic) requireWebhookScopeAccess(scope types.WebhookScope, mutating bool) error {
	ok, err := l.canAccessWebhookScope(scope, mutating)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("permission_denied: webhook scope access denied")
	}
	return nil
}

func (l *WebhookLogic) canAccessWebhookScope(scope types.WebhookScope, mutating bool) (bool, error) {
	if l == nil || l.svcCtx == nil {
		return false, nil
	}
	if l.svcCtx.Conf().Auth.DisableMiddleware {
		return true, nil
	}
	userID := l.currentWebhookUserID()
	if userID == "" {
		return false, nil
	}
	// 个人推送（scope_type='user'）先判，且**不走管理员旁路**：
	// 这条订阅里存着本人的签名密钥与接收地址，属于个人凭证范畴，
	// 所有权就是唯一判据。管理员要运维个人订阅，走后台另说，不从这里开口子。
	// 放在系统管理员判定之前，否则管理员会连别人的个人推送一起能改。
	if strings.TrimSpace(scope.Type) == repo.WebhookScopeTypeUser {
		return strings.TrimSpace(scope.ID) == strings.TrimSpace(userID), nil
	}
	if l.contextHasWebhookSystemAdmin() {
		return true, nil
	}
	if l.svcCtx.RoleAssignmentsModel != nil {
		isSystemAdmin, err := l.svcCtx.RoleAssignmentsModel.IsSystemAdmin(l.ctx, userID)
		if err != nil {
			return false, err
		}
		if isSystemAdmin {
			return true, nil
		}
	}
	scope.Type = strings.TrimSpace(scope.Type)
	scope.ID = strings.TrimSpace(scope.ID)
	switch scope.Type {
	case repo.WebhookScopeTypeUser:
		// 已在上面处理；留一条 case 防止将来有人把上面的提前判定删掉后静默落到 default。
		return strings.TrimSpace(scope.ID) == strings.TrimSpace(userID), nil
	case "global", "requirement_template":
		return false, nil
	case "space":
		if mutating {
			return false, nil
		}
		return l.isWebhookSpaceAdmin(userID, scope.ID)
	case "project":
		return l.canAccessWebhookProjectScope(userID, scope.ID, mutating)
	default:
		return false, nil
	}
}

func (l *WebhookLogic) canAccessWebhookProjectScope(userID string, projectID string, mutating bool) (bool, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" || l.svcCtx.ProjectRepo == nil {
		return false, nil
	}
	project, err := l.svcCtx.ProjectRepo.Get(l.ctx, projectID)
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(project.OwnerUserID) == strings.TrimSpace(userID) {
		return true, nil
	}
	return l.isWebhookSpaceAdmin(userID, project.SpaceID)
}

func (l *WebhookLogic) isWebhookSpaceAdmin(userID string, spaceID string) (bool, error) {
	spaceID = strings.TrimSpace(spaceID)
	if spaceID == "" || l.svcCtx.RoleAssignmentsModel == nil {
		return false, nil
	}
	return l.svcCtx.RoleAssignmentsModel.IsSpaceAdmin(l.ctx, strings.TrimSpace(userID), spaceID)
}

func (l *WebhookLogic) requireWebhookSubscriptionAccess(repository repo.WebhookRepository, subscriptionID string, mutating bool) error {
	ok, err := l.canAccessWebhookSubscription(repository, subscriptionID, mutating)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("permission_denied: webhook subscription access denied")
	}
	return nil
}

func (l *WebhookLogic) canAccessWebhookSubscription(repository repo.WebhookRepository, subscriptionID string, mutating bool) (bool, error) {
	if repository == nil {
		return false, fmt.Errorf("webhook repository is not configured")
	}
	rec, err := repository.FindSubscription(l.ctx, subscriptionID)
	if err != nil {
		return false, err
	}
	return l.canAccessWebhookScope(types.WebhookScope{Type: rec.ScopeType, ID: rec.ScopeID}, mutating)
}

func (l *WebhookLogic) requireSystemWebhookAdmin() error {
	ok, err := l.canAccessWebhookScope(types.WebhookScope{Type: "global"}, true)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("permission_denied: system admin required")
	}
	return nil
}

func (l *WebhookLogic) currentWebhookUserID() string {
	if l == nil || l.ctx == nil {
		return ""
	}
	if v, ok := l.ctx.Value(ctxkey.UserIDKey).(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

func (l *WebhookLogic) contextHasWebhookSystemAdmin() bool {
	if l == nil || l.ctx == nil {
		return false
	}
	data, ok := l.ctx.Value(ctxkey.PermissionDataKey).(map[string]interface{})
	if !ok {
		return false
	}
	return truthyPermissionFlag(data["is_super_admin"]) || truthyPermissionFlag(data["is_system_admin"])
}

func applyWebhookSecret(rec *repo.WebhookSubscriptionRecord, secret string, encryptionKey string) error {
	secret = strings.TrimSpace(secret)
	if secret == "" {
		return nil
	}
	if strings.HasPrefix(secret, "env:") {
		rec.SecretRef = "env:" + strings.TrimSpace(strings.TrimPrefix(secret, "env:"))
		rec.SecretCiphertext = ""
		return nil
	}
	ciphertext, err := webhook.EncryptSecret(secret, encryptionKey)
	if err != nil {
		return err
	}
	rec.SecretRef = "encrypted:" + rec.ID
	rec.SecretCiphertext = ciphertext
	return nil
}

func (l *WebhookLogic) resolveWebhookSecret(rec repo.WebhookSubscriptionRecord) string {
	if rec.SecretCiphertext != "" {
		secret, err := webhook.DecryptSecret(rec.SecretCiphertext, l.svcCtx.Conf().Webhook.SecretEncryptionKey)
		if err != nil {
			l.Errorf("[webhook] decrypt subscription secret: %v", err)
			return ""
		}
		return secret
	}
	return webhook.ResolveSecret(rec.SecretRef)
}

func page(value int) int {
	if value <= 0 {
		return 1
	}
	return value
}

func pageSize(value int) int {
	if value <= 0 || value > 100 {
		return 20
	}
	return value
}

func stringValue(value any) string {
	text, _ := value.(string)
	return strings.TrimSpace(text)
}

func formatTime(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339)
}

func isWebhookNotFound(err error) bool {
	return err == gorm.ErrRecordNotFound
}
