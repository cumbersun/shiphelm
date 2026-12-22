package repo

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	WebhookPresetCustom        = "custom"
	WebhookPresetNexusPlatform = "nexus-platform"
	// WebhookPresetLarkBot 输出格式 = Lark 群消息（C′）。
	// 值必须与 pkg/webhook.PresetLarkBot 一致，有守卫单测钉住；
	// 两个包互不依赖（repo 不 import pkg/webhook），只能靠测试保证不漂。
	WebhookPresetLarkBot = "lark-bot"
	// WebhookScopeTypeUser 个人范围：scope_id 即用户 id，所有权就是可见范围。
	// 与 global/space/project/requirement_template 并列，不另建表。
	WebhookScopeTypeUser = "user"

	// WebhookLaneUser 个人扇出写入 webhook_events/deliveries 时占的泳道，
	// 与预置（Nexus）订阅的 default 泳道隔离。
	WebhookLaneUser = "user"

	WebhookPayloadModeStandard    = "standard"
	WebhookPayloadModeTransformed = "transformed"

	// WebhookSignatureAlgoHMACSHA256 自定义地址的默认签名算法。
	WebhookSignatureAlgoHMACSHA256 = "hmac-sha256"
	// WebhookPauseReasonConsecutiveFailures 自动暂停的原因码。页面据此显示人话与"恢复"按钮。
	WebhookPauseReasonConsecutiveFailures = "consecutive_failures"

	WebhookEventPending    = "pending"
	WebhookEventDispatched = "dispatched"
	// WebhookEventStale 老路径回收的终止态：长时间无任何订阅匹配的事件不再每分钟回收。
	// 对应迁移 add_webhook_user_subscriptions.sql 放开的 chk_webhook_events_status。
	WebhookEventStale = "stale"

	WebhookDeliveryPending     = "pending"
	WebhookDeliverySending     = "sending"
	WebhookDeliverySucceeded   = "succeeded"
	WebhookDeliveryRetryWait   = "retry_wait"
	WebhookDeliveryFailedFinal = "failed_final"

	webhookSubscriptionDefaultMaxConcurrency       = 2
	webhookSubscriptionDefaultMaxRequestsPerMinute = 60
	webhookEventNoMatchRetryDelay                  = time.Minute
	// webhookEventNoMatchStaleAfterDefault 无匹配事件反复回收的上限（A8/Q4）。
	// 老路径原本是"每分钟重扫一次、永不放弃"：生产上约 1900 条从来没有订阅者的
	// 事件被无限回收，每天几十万次无效 UPDATE。超过这个时长就置 stale 收手。
	// 置 stale 不丢数据：行还在，只是不再参与调度；真有新订阅要补投，
	// 改回 pending 即可重新进入回收。
	webhookEventNoMatchStaleAfterDefault = 24 * time.Hour
)

type JSONBytes []byte

func (j JSONBytes) Value() (driver.Value, error) {
	if len(j) == 0 {
		return "null", nil
	}
	return string(j), nil
}

func (j *JSONBytes) Scan(value any) error {
	switch v := value.(type) {
	case nil:
		*j = nil
	case []byte:
		*j = append((*j)[:0], v...)
	case string:
		*j = append((*j)[:0], v...)
	default:
		return fmt.Errorf("unsupported JSON value type %T", value)
	}
	return nil
}

type WebhookSubscriptionRecord struct {
	ID                   string    `gorm:"column:id;primaryKey"`
	Name                 string    `gorm:"column:name"`
	ScopeType            string    `gorm:"column:scope_type"`
	ScopeID              string    `gorm:"column:scope_id"`
	Preset               string    `gorm:"column:preset"`
	URL                  string    `gorm:"column:url"`
	Method               string    `gorm:"column:method"`
	TimeoutSeconds       int       `gorm:"column:timeout_seconds"`
	Events               JSONBytes `gorm:"column:events"`
	Filters              JSONBytes `gorm:"column:filters"`
	Headers              JSONBytes `gorm:"column:headers"`
	SecretRef            string    `gorm:"column:secret_ref"`
	SecretCiphertext     string    `gorm:"column:secret_ciphertext"`
	SignatureAlgo        string    `gorm:"column:signature_algo"`
	SignatureHeader      string    `gorm:"column:signature_header"`
	PayloadMode          string    `gorm:"column:payload_mode"`
	PayloadTemplate      JSONBytes `gorm:"column:payload_template"`
	MaxConcurrency       int       `gorm:"column:max_concurrency"`
	MaxRequestsPerMinute int       `gorm:"column:max_requests_per_minute"`
	Enabled              bool      `gorm:"column:enabled"`
	PausedBySystem       bool      `gorm:"column:paused_by_system"`
	PausedReason         string    `gorm:"column:paused_reason"`
	ConsecutiveFailures  int       `gorm:"column:consecutive_failures"`
	CreatedBy            string    `gorm:"column:created_by"`
	UpdatedBy            string    `gorm:"column:updated_by"`
	CreatedAt            time.Time `gorm:"column:created_at"`
	UpdatedAt            time.Time `gorm:"column:updated_at"`
	LastDeliveryStatus   string    `gorm:"column:last_delivery_status;->"`
	LastDeliveredAt      time.Time `gorm:"column:last_delivered_at;->"`
}

func (WebhookSubscriptionRecord) TableName() string { return "webhook_subscriptions" }

type WebhookDeliveryRecord struct {
	ID               string    `gorm:"column:id;primaryKey"`
	SubscriptionID   string    `gorm:"column:subscription_id"`
	EventID          string    `gorm:"column:event_id"`
	EventType        string    `gorm:"column:event_type"`
	ObjectType       string    `gorm:"column:object_type"`
	ObjectID         string    `gorm:"column:object_id"`
	Status           string    `gorm:"column:status"`
	AttemptCount     int       `gorm:"column:attempt_count"`
	NextAttemptAt    time.Time `gorm:"column:next_attempt_at"`
	RequestHash      string    `gorm:"column:request_hash"`
	ResponseStatus   int       `gorm:"column:response_status"`
	ResponseBodyHash string    `gorm:"column:response_body_hash"`
	// RequestBodyExcerpt 我们当时真正发出去的请求体（截断）。
	// 排查的第一个问题永远是"你们发给我的是什么"；按现在的代码重算不是当时的字节。
	RequestBodyExcerpt string `gorm:"column:request_body_excerpt"`
	// ResponseBodyExcerpt 对方回的话（截断）。存它是为了让"回了 2xx 但其实没收下"可见。
	ResponseBodyExcerpt string    `gorm:"column:response_body_excerpt"`
	ErrorMessage        string    `gorm:"column:error_message"`
	TraceID             string    `gorm:"column:trace_id"`
	CreatedAt           time.Time `gorm:"column:created_at"`
	UpdatedAt           time.Time `gorm:"column:updated_at"`
}

func (WebhookDeliveryRecord) TableName() string { return "webhook_deliveries" }

type WebhookDeliveryAttemptRecord struct {
	ID               string     `gorm:"column:id;primaryKey"`
	DeliveryID       string     `gorm:"column:delivery_id"`
	AttemptNo        int        `gorm:"column:attempt_no"`
	RequestHash      string     `gorm:"column:request_hash"`
	ResponseStatus   int        `gorm:"column:response_status"`
	ResponseBodyHash string     `gorm:"column:response_body_hash"`
	ErrorMessage     string     `gorm:"column:error_message"`
	TraceID          string     `gorm:"column:trace_id"`
	StartedAt        time.Time  `gorm:"column:started_at"`
	FinishedAt       *time.Time `gorm:"column:finished_at"`
}

func (WebhookDeliveryAttemptRecord) TableName() string { return "webhook_delivery_attempts" }

type WebhookEventRecord struct {
	ID               string    `gorm:"column:id;primaryKey"`
	EventID          string    `gorm:"column:event_id"`
	EventType        string    `gorm:"column:event_type"`
	AggregateType    string    `gorm:"column:aggregate_type"`
	AggregateID      string    `gorm:"column:aggregate_id"`
	ObjectType       string    `gorm:"column:object_type"`
	ObjectID         string    `gorm:"column:object_id"`
	AggregateVersion int64     `gorm:"column:aggregate_version"`
	ScopeType        string    `gorm:"column:scope_type"`
	ScopeID          string    `gorm:"column:scope_id"`
	Payload          JSONBytes `gorm:"column:payload"`
	PayloadHash      string    `gorm:"column:payload_hash"`
	ActorUserID      string    `gorm:"column:actor_user_id"`
	Status           string    `gorm:"column:status"`
	Lane             string    `gorm:"column:lane"`
	TraceID          string    `gorm:"column:trace_id"`
	CorrelationID    string    `gorm:"column:correlation_id"`
	CausationID      string    `gorm:"column:causation_id"`
	OccurredAt       time.Time `gorm:"column:occurred_at"`
	AvailableAt      time.Time `gorm:"column:available_at"`
	CreatedAt        time.Time `gorm:"column:created_at"`
}

func (WebhookEventRecord) TableName() string { return "webhook_events" }

type WebhookSubscriptionFilter struct {
	ScopeType string
	ScopeID   string
	Preset    string
	Enabled   *bool
	Page      int
	PageSize  int
}

type WebhookDeliveryFilter struct {
	SubscriptionID string
	EventType      string
	Status         string
	ObjectID       string
	CreatedFrom    time.Time
	CreatedTo      time.Time
	Page           int
	PageSize       int
}

type WebhookMetricsRecord struct {
	PendingEvents            int64
	RetryWaitDeliveries      int64
	FailedFinalDeliveries    int64
	PausedSubscriptions      int64
	OldestPendingAgeSeconds  int64
	DeliveryLatencyP95Millis int64
	SuccessRate              float64
	NexusPresetFailureRate   float64
}

type WebhookRetentionCleanupRecord struct {
	DeletedEvents   int64
	DeletedAttempts int64
}

type CreateWebhookDeliveryInput struct {
	SubscriptionID      string
	EventID             string
	EventType           string
	ObjectType          string
	ObjectID            string
	Status              string
	RequestHash         string
	RequestBodyExcerpt  string
	ResponseStatus      int
	ResponseBodyHash    string
	ResponseBodyExcerpt string
	ErrorMessage        string
	TraceID             string
}

type CompleteWebhookDeliveryAttemptInput struct {
	DeliveryID          string
	RequestHash         string
	RequestBodyExcerpt  string
	ResponseStatus      int
	ResponseBodyHash    string
	ResponseBodyExcerpt string
	ErrorMessage        string
	TraceID             string
	Status              string
	NextAttemptAt       time.Time
	StartedAt           time.Time
	FinishedAt          time.Time
	// Throttled 这次并没有真的发出去，只是被本端限流排队了。
	// 置 true 时不递增尝试次数、不计连续失败——否则一个被限流的高峰
	// 会把订阅推进"连续失败自动暂停"，而对方其实一次都没拒绝过我们。
	Throttled bool
	// AutoPauseAfterFailures 个人推送连续失败多少次后自动暂停；<=0 表示不自动暂停。
	// 由调用方从配置传入，仓库层不读配置。
	AutoPauseAfterFailures int
}

type WebhookRepository interface {
	ListSubscriptions(ctx context.Context, filter WebhookSubscriptionFilter) ([]WebhookSubscriptionRecord, int64, error)
	FindSubscription(ctx context.Context, id string) (WebhookSubscriptionRecord, error)
	CreateSubscription(ctx context.Context, rec WebhookSubscriptionRecord) (WebhookSubscriptionRecord, error)
	// 个人推送专用：带每人上限的并发安全创建、硬删、计数。见 webhook_user_repo.go。
	CreateUserSubscription(ctx context.Context, rec WebhookSubscriptionRecord, maxPerUser int) (WebhookSubscriptionRecord, error)
	DeleteUserSubscription(ctx context.Context, id string) error
	CountUserSubscriptions(ctx context.Context, userID string) (int64, error)
	// 个人扇出：读游标、读 nexus_outbox、列生效订阅、落库、空推进。见 webhook_user_fanout_repo.go。
	ReadUserFanoutOffset(ctx context.Context) (int64, error)
	ListOutboxAfter(ctx context.Context, afterID int64, limit int) ([]NexusOutboxRow, error)
	// FindPreviousObjectSnapshot 同一对象上一条事件的快照，作"变更前"；对象首条事件 ok=false。
	FindPreviousObjectSnapshot(ctx context.Context, objectType, objectID string, beforeID int64) (json.RawMessage, bool, error)
	ListEnabledUserSubscriptions(ctx context.Context) ([]WebhookSubscriptionRecord, error)
	CommitUserFanout(ctx context.Context, expectedOffset int64, plan WebhookFanoutPlan) (int, error)
	AdvanceUserFanoutOffset(ctx context.Context, expectedOffset, newOffset int64) error
	// RecordUserFanoutRun 把每轮扇出的结果写回游标行，让循环无法静默失败。
	RecordUserFanoutRun(ctx context.Context, outcome string, runErr error)
	// ResumeUserSubscription 解除自动暂停并清零连续失败计数。
	ResumeUserSubscription(ctx context.Context, id string) (WebhookSubscriptionRecord, error)
	UpdateSubscription(ctx context.Context, rec WebhookSubscriptionRecord) (WebhookSubscriptionRecord, error)
	DeleteSubscription(ctx context.Context, id string) error
	SyncConfiguredSubscriptions(ctx context.Context, records []WebhookSubscriptionRecord) error
	DisableConfiguredNexusSubscriptions(ctx context.Context) (int64, error)
	ListAllSubscriptions(ctx context.Context, filter WebhookSubscriptionFilter) ([]WebhookSubscriptionRecord, error)
	ListDeliveries(ctx context.Context, filter WebhookDeliveryFilter) ([]WebhookDeliveryRecord, int64, error)
	ListAllDeliveries(ctx context.Context, filter WebhookDeliveryFilter) ([]WebhookDeliveryRecord, error)
	FindDelivery(ctx context.Context, id string) (WebhookDeliveryRecord, error)
	CreateDeliveryWithAttempt(ctx context.Context, input CreateWebhookDeliveryInput) (WebhookDeliveryRecord, error)
	ReplayDelivery(ctx context.Context, id string) (WebhookDeliveryRecord, error)
	CreateEvent(ctx context.Context, rec WebhookEventRecord) (WebhookEventRecord, error)
	DispatchPendingEvents(ctx context.Context, limit int) (int, error)
	RecoverOrphanedDispatchedEvents(ctx context.Context, limit int) (int, error)
	ClaimDueDeliveries(ctx context.Context, limit int, maxConcurrency int, maxRequestsPerMinute int) ([]WebhookDeliveryRecord, error)
	RecoverStaleSendingDeliveries(ctx context.Context, staleAfter time.Duration, limit int) (int, error)
	FindEventByEventID(ctx context.Context, eventID string) (WebhookEventRecord, error)
	// FindEventsByEventIDs 批量取事件：投递列表要显示"是哪个对象"，逐条查 50 次不如一次。
	FindEventsByEventIDs(ctx context.Context, eventIDs []string) (map[string]WebhookEventRecord, error)
	// ListDeliveryAttempts 一条投递的逐次尝试，按次序。排查时要看"第几次、什么时候、结果"。
	ListDeliveryAttempts(ctx context.Context, deliveryID string) ([]WebhookDeliveryAttemptRecord, error)
	CompleteDeliveryAttempt(ctx context.Context, input CompleteWebhookDeliveryAttemptInput) (WebhookDeliveryRecord, error)
	GetMetrics(ctx context.Context) (WebhookMetricsRecord, error)
	CleanupRetention(ctx context.Context, eventRetentionDays int, attemptRetentionDays int, limit int) (WebhookRetentionCleanupRecord, error)
}

type GormWebhookRepository struct {
	db *gorm.DB
	// unmatchedEventStaleAfter 无匹配事件多久之后停止回收（A8/Q4）。
	// 零值走 webhookEventNoMatchStaleAfterDefault，由 svc 层按 Nacos 配置注入。
	unmatchedEventStaleAfter time.Duration
}

func NewWebhookRepository(db *gorm.DB) WebhookRepository {
	return &GormWebhookRepository{db: db}
}

// NewWebhookRepositoryWithStaleAfter 带"无匹配事件保留时长"的构造。
// 配置走配置中心，仓库层不自己读 Nacos，只接受注入。
func NewWebhookRepositoryWithStaleAfter(db *gorm.DB, staleAfter time.Duration) WebhookRepository {
	return &GormWebhookRepository{db: db, unmatchedEventStaleAfter: staleAfter}
}

func (r *GormWebhookRepository) staleAfter() time.Duration {
	if r.unmatchedEventStaleAfter > 0 {
		return r.unmatchedEventStaleAfter
	}
	return webhookEventNoMatchStaleAfterDefault
}

func (r *GormWebhookRepository) ListSubscriptions(ctx context.Context, filter WebhookSubscriptionFilter) ([]WebhookSubscriptionRecord, int64, error) {
	var items []WebhookSubscriptionRecord
	query := r.db.WithContext(ctx).Model(&WebhookSubscriptionRecord{})
	query = applySubscriptionFilter(query, filter)
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	query = withSubscriptionDeliverySummary(query)
	err := query.Order("created_at desc").Offset(offset(filter.Page, filter.PageSize)).Limit(pageSize(filter.PageSize)).Find(&items).Error
	return items, total, err
}

func (r *GormWebhookRepository) ListAllSubscriptions(ctx context.Context, filter WebhookSubscriptionFilter) ([]WebhookSubscriptionRecord, error) {
	var items []WebhookSubscriptionRecord
	query := r.db.WithContext(ctx).Model(&WebhookSubscriptionRecord{})
	query = applySubscriptionFilter(query, filter)
	query = withSubscriptionDeliverySummary(query)
	err := query.Order("created_at desc").Find(&items).Error
	return items, err
}

func (r *GormWebhookRepository) FindSubscription(ctx context.Context, id string) (WebhookSubscriptionRecord, error) {
	var rec WebhookSubscriptionRecord
	err := withSubscriptionDeliverySummary(r.db.WithContext(ctx).Model(&WebhookSubscriptionRecord{})).
		Where("id = ?", strings.TrimSpace(id)).
		First(&rec).Error
	return rec, err
}

// applyWebhookSubscriptionCreateDefaults 补齐建订阅时的默认值。
// 抽出来是为了让个人订阅那条路径（CreateUserSubscription，带上限校验）与这里
// 用同一份默认值，不会因为走了不同入口而拿到不同的 method/timeout/签名头。
func applyWebhookSubscriptionCreateDefaults(rec *WebhookSubscriptionRecord) {
	now := time.Now().UTC()
	rec.ID = firstNonEmpty(strings.TrimSpace(rec.ID), uuid.NewString())
	rec.CreatedAt = now
	rec.UpdatedAt = now
	if rec.Method == "" {
		rec.Method = "POST"
	}
	if rec.TimeoutSeconds <= 0 {
		rec.TimeoutSeconds = 10
	}
	if rec.PayloadMode == "" {
		rec.PayloadMode = WebhookPayloadModeStandard
		if rec.Preset == WebhookPresetNexusPlatform {
			rec.PayloadMode = WebhookPayloadModeTransformed
		}
	}
	if rec.SignatureAlgo == "" {
		rec.SignatureAlgo = WebhookSignatureAlgoHMACSHA256
	}
	if rec.SignatureHeader == "" {
		rec.SignatureHeader = "X-Codrive-Signature"
	}
}

func (r *GormWebhookRepository) CreateSubscription(ctx context.Context, rec WebhookSubscriptionRecord) (WebhookSubscriptionRecord, error) {
	// 个人订阅必须走 CreateUserSubscription：只有那条路径带每人上限的锁与计数。
	// 这里 fail-closed，免得将来有人图省事从这个口子建出第 4 条个人推送。
	if strings.TrimSpace(rec.ScopeType) == WebhookScopeTypeUser {
		return WebhookSubscriptionRecord{}, ErrWebhookNotUserScope
	}
	applyWebhookSubscriptionCreateDefaults(&rec)
	return rec, r.db.WithContext(ctx).Create(&rec).Error
}

func (r *GormWebhookRepository) UpdateSubscription(ctx context.Context, rec WebhookSubscriptionRecord) (WebhookSubscriptionRecord, error) {
	rec.UpdatedAt = time.Now().UTC()
	return rec, r.db.WithContext(ctx).Save(&rec).Error
}

func (r *GormWebhookRepository) DeleteSubscription(ctx context.Context, id string) error {
	return r.db.WithContext(ctx).Model(&WebhookSubscriptionRecord{}).
		Where("id = ?", strings.TrimSpace(id)).
		Updates(map[string]any{
			"enabled":    false,
			"updated_at": time.Now().UTC(),
		}).Error
}

func (r *GormWebhookRepository) SyncConfiguredSubscriptions(ctx context.Context, records []WebhookSubscriptionRecord) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now().UTC()
		for _, rec := range records {
			rec.ID = strings.TrimSpace(rec.ID)
			if rec.ID == "" {
				return fmt.Errorf("configured webhook subscription id is required")
			}
			rec.CreatedBy = firstNonEmpty(strings.TrimSpace(rec.CreatedBy), "config")
			rec.UpdatedBy = firstNonEmpty(strings.TrimSpace(rec.UpdatedBy), "config")
			rec.CreatedAt = now
			rec.UpdatedAt = now
			if err := tx.Clauses(clause.OnConflict{
				Columns: []clause.Column{{Name: "id"}},
				DoUpdates: clause.AssignmentColumns([]string{
					"name",
					"scope_type",
					"scope_id",
					"preset",
					"url",
					"method",
					"timeout_seconds",
					"events",
					"filters",
					"headers",
					"secret_ref",
					"secret_ciphertext",
					"signature_algo",
					"signature_header",
					"payload_mode",
					"payload_template",
					"max_concurrency",
					"max_requests_per_minute",
					"enabled",
					"paused_by_system",
					"paused_reason",
					"consecutive_failures",
					"updated_by",
					"updated_at",
				}),
			}).Create(&rec).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *GormWebhookRepository) DisableConfiguredNexusSubscriptions(ctx context.Context) (int64, error) {
	result := r.db.WithContext(ctx).Model(&WebhookSubscriptionRecord{}).
		Where("preset = ? AND created_by = ? AND enabled = ?", WebhookPresetNexusPlatform, "config", true).
		Updates(map[string]any{
			"enabled":              false,
			"paused_by_system":     true,
			"paused_reason":        "nexus webhook config disabled or incomplete",
			"updated_by":           "config",
			"updated_at":           time.Now().UTC(),
			"consecutive_failures": 0,
		})
	return result.RowsAffected, result.Error
}

func (r *GormWebhookRepository) ListDeliveries(ctx context.Context, filter WebhookDeliveryFilter) ([]WebhookDeliveryRecord, int64, error) {
	var items []WebhookDeliveryRecord
	query := r.db.WithContext(ctx).Model(&WebhookDeliveryRecord{})
	query = applyDeliveryFilter(query, filter)
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	err := query.Order("created_at desc").Offset(offset(filter.Page, filter.PageSize)).Limit(pageSize(filter.PageSize)).Find(&items).Error
	return items, total, err
}

func (r *GormWebhookRepository) ListAllDeliveries(ctx context.Context, filter WebhookDeliveryFilter) ([]WebhookDeliveryRecord, error) {
	var items []WebhookDeliveryRecord
	query := r.db.WithContext(ctx).Model(&WebhookDeliveryRecord{})
	query = applyDeliveryFilter(query, filter)
	err := query.Order("created_at desc").Find(&items).Error
	return items, err
}

func (r *GormWebhookRepository) FindDelivery(ctx context.Context, id string) (WebhookDeliveryRecord, error) {
	var rec WebhookDeliveryRecord
	err := r.db.WithContext(ctx).Where("id = ?", strings.TrimSpace(id)).First(&rec).Error
	return rec, err
}

func (r *GormWebhookRepository) CreateDeliveryWithAttempt(ctx context.Context, input CreateWebhookDeliveryInput) (WebhookDeliveryRecord, error) {
	var out WebhookDeliveryRecord
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now().UTC()
		hasAttempt := strings.TrimSpace(input.Status) != WebhookDeliveryPending ||
			input.ResponseStatus != 0 ||
			strings.TrimSpace(input.ResponseBodyHash) != "" ||
			strings.TrimSpace(input.ErrorMessage) != ""
		attemptCount := 0
		if hasAttempt {
			attemptCount = 1
		}
		out = WebhookDeliveryRecord{
			ID:                  uuid.NewString(),
			SubscriptionID:      strings.TrimSpace(input.SubscriptionID),
			EventID:             strings.TrimSpace(input.EventID),
			EventType:           strings.TrimSpace(input.EventType),
			ObjectType:          strings.TrimSpace(input.ObjectType),
			ObjectID:            strings.TrimSpace(input.ObjectID),
			Status:              firstNonEmpty(input.Status, WebhookDeliveryPending),
			AttemptCount:        attemptCount,
			NextAttemptAt:       now,
			RequestHash:         input.RequestHash,
			RequestBodyExcerpt:  input.RequestBodyExcerpt,
			ResponseStatus:      input.ResponseStatus,
			ResponseBodyHash:    input.ResponseBodyHash,
			ResponseBodyExcerpt: input.ResponseBodyExcerpt,
			ErrorMessage:        input.ErrorMessage,
			TraceID:             input.TraceID,
			CreatedAt:           now,
			UpdatedAt:           now,
		}
		if err := tx.Create(&out).Error; err != nil {
			return err
		}
		if !hasAttempt {
			return nil
		}
		finished := now
		attempt := WebhookDeliveryAttemptRecord{
			ID:               uuid.NewString(),
			DeliveryID:       out.ID,
			AttemptNo:        1,
			RequestHash:      input.RequestHash,
			ResponseStatus:   input.ResponseStatus,
			ResponseBodyHash: input.ResponseBodyHash,
			ErrorMessage:     input.ErrorMessage,
			TraceID:          input.TraceID,
			StartedAt:        now,
			FinishedAt:       &finished,
		}
		return tx.Create(&attempt).Error
	})
	return out, err
}

// IsTestDeliveryEventID 判断这条投递是不是"发一条测试"造出来的。
//
// 测试件的 event_id 以 test_ 开头，背后没有真事件，重发时组不出包，所以一律不给重发。
//
// 这条判据和 ReplayableDeliveryStatus 一起，**既是服务端的门禁，也是页面按钮的依据**：
// 两边共用同一个函数，按钮才不会给出一个点了必然报错的动作。
func IsTestDeliveryEventID(eventID string) bool {
	return strings.HasPrefix(strings.TrimSpace(eventID), "test_")
}

// ReplayableDeliveryStatus 只有"已经不会再自己动了"的投递才允许手动重发。
//
// 排队中 / 正在发送 / 等待重试这三种，平台本来就会再试一次；
// 允许手动插一脚只会打乱退避节奏，还会造出两条并发的同名投递。
func ReplayableDeliveryStatus(status string) bool {
	switch strings.TrimSpace(status) {
	case WebhookDeliveryFailedFinal, WebhookDeliverySucceeded:
		return true
	default:
		return false
	}
}

func (r *GormWebhookRepository) ReplayDelivery(ctx context.Context, id string) (WebhookDeliveryRecord, error) {
	var rec WebhookDeliveryRecord
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", strings.TrimSpace(id)).First(&rec).Error; err != nil {
			return err
		}
		if IsTestDeliveryEventID(rec.EventID) {
			return fmt.Errorf("test deliveries cannot be replayed")
		}
		if !ReplayableDeliveryStatus(rec.Status) {
			return fmt.Errorf("delivery cannot be replayed from status %s", rec.Status)
		}
		now := time.Now().UTC()
		rec.Status = WebhookDeliveryPending
		rec.NextAttemptAt = now
		rec.UpdatedAt = now
		rec.ErrorMessage = ""
		if err := resumeSubscriptionForReplay(tx, rec.SubscriptionID); err != nil {
			return err
		}
		return tx.Save(&rec).Error
	})
	return rec, err
}

func (r *GormWebhookRepository) CreateEvent(ctx context.Context, rec WebhookEventRecord) (WebhookEventRecord, error) {
	if !webhookPublishEnabled.Load() {
		return rec, nil
	}
	now := time.Now().UTC()
	// id 改为应用侧生成 UUID（与 DB 的 gen_random_uuid 默认一致），不再依赖 BIGSERIAL 序列。
	rec.ID = firstNonEmpty(strings.TrimSpace(rec.ID), uuid.NewString())
	rec.EventID = firstNonEmpty(rec.EventID, uuid.NewString())
	rec.Status = firstNonEmpty(rec.Status, WebhookEventPending)
	rec.Lane = firstNonEmpty(rec.Lane, "default")
	rec.TraceID = firstNonEmpty(rec.TraceID, rec.CorrelationID, rec.EventID)
	if rec.OccurredAt.IsZero() {
		rec.OccurredAt = now
	}
	if rec.AvailableAt.IsZero() {
		rec.AvailableAt = now
	}
	rec.CreatedAt = now
	rec.PayloadHash = firstNonEmpty(rec.PayloadHash, hashBytes(rec.Payload))
	tx := r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "event_type"},
			{Name: "aggregate_type"},
			{Name: "aggregate_id"},
			{Name: "aggregate_version"},
			{Name: "lane"},
			{Name: "payload_hash"},
		},
		DoNothing: true,
	}).Create(&rec)
	if tx.Error != nil {
		return rec, tx.Error
	}
	if tx.RowsAffected == 0 {
		var existing WebhookEventRecord
		err := r.db.WithContext(ctx).
			Where("event_type = ? AND aggregate_type = ? AND aggregate_id = ? AND aggregate_version = ? AND lane = ? AND payload_hash = ?", rec.EventType, rec.AggregateType, rec.AggregateID, rec.AggregateVersion, rec.Lane, rec.PayloadHash).
			First(&existing).Error
		return existing, err
	}
	return rec, nil
}

func (r *GormWebhookRepository) FindEventsByEventIDs(ctx context.Context, eventIDs []string) (map[string]WebhookEventRecord, error) {
	out := make(map[string]WebhookEventRecord, len(eventIDs))
	ids := make([]string, 0, len(eventIDs))
	for _, id := range eventIDs {
		if id = strings.TrimSpace(id); id != "" {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	var rows []WebhookEventRecord
	// event_id 列是 uuid，而投递表里的 event_id 是 text，且测试件是 test_ 前缀不是 uuid——
	// 直接 IN 会在第一条测试件上炸 22P02。按文本比较，测试件自然查不到（它本来就没有事件）。
	if err := r.db.WithContext(ctx).Where("event_id::text IN ?", ids).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.EventID] = row
	}
	return out, nil
}

func (r *GormWebhookRepository) ListDeliveryAttempts(ctx context.Context, deliveryID string) ([]WebhookDeliveryAttemptRecord, error) {
	var rows []WebhookDeliveryAttemptRecord
	err := r.db.WithContext(ctx).
		Where("delivery_id = ?", strings.TrimSpace(deliveryID)).
		Order("attempt_no ASC").
		Find(&rows).Error
	return rows, err
}

func (r *GormWebhookRepository) FindEventByEventID(ctx context.Context, eventID string) (WebhookEventRecord, error) {
	var rec WebhookEventRecord
	err := r.db.WithContext(ctx).Where("event_id = ?", strings.TrimSpace(eventID)).First(&rec).Error
	return rec, err
}

func (r *GormWebhookRepository) DispatchPendingEvents(ctx context.Context, limit int) (int, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	dispatched := 0
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var events []WebhookEventRecord
		if err := tx.
			Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("status = ? AND available_at <= ?", WebhookEventPending, time.Now().UTC()).
			Where(`NOT EXISTS (
					SELECT 1
					FROM webhook_events earlier
					WHERE earlier.status = ?
						AND earlier.lane = webhook_events.lane
						AND earlier.aggregate_type = webhook_events.aggregate_type
						AND earlier.aggregate_id = webhook_events.aggregate_id
						AND earlier.aggregate_version < webhook_events.aggregate_version
			)`, WebhookEventPending).
			Order(webhookEventDispatchOrder()).
			Limit(limit).
			Find(&events).Error; err != nil {
			return err
		}
		if len(events) == 0 {
			return nil
		}
		subs, err := activeWebhookSubscriptions(ctx, tx)
		if err != nil {
			return err
		}
		batchScopeCache := newWebhookBatchScopeCache()
		if err := warmWebhookBatchScopeCache(ctx, tx, events, batchScopeCache); err != nil {
			return err
		}
		for _, event := range events {
			matches, err := matchingSubscriptionsFromCached(ctx, tx, event, subs, batchScopeCache)
			if err != nil {
				return err
			}
			if len(matches) == 0 {
				// Do not report an event as dispatched when no subscription matched
				// it. Keep it visible and retryable so a corrected subscription
				// allowlist can recover it without relying on a new source event.
				if err := markWebhookEventUnmatched(tx, event, time.Now().UTC(), r.staleAfter()); err != nil {
					return err
				}
				continue
			}
			for _, sub := range matches {
				delivery := WebhookDeliveryRecord{
					ID:             uuid.NewString(),
					SubscriptionID: sub.ID,
					EventID:        event.EventID,
					EventType:      event.EventType,
					ObjectType:     event.ObjectType,
					ObjectID:       event.ObjectID,
					Status:         WebhookDeliveryPending,
					AttemptCount:   0,
					NextAttemptAt:  time.Now().UTC(),
					RequestHash:    event.PayloadHash,
					TraceID:        firstNonEmpty(event.TraceID, event.CorrelationID, event.EventID),
					CreatedAt:      time.Now().UTC(),
					UpdatedAt:      time.Now().UTC(),
				}
				if err := tx.Where("subscription_id = ? AND event_id = ?", sub.ID, event.EventID).FirstOrCreate(&delivery).Error; err != nil {
					return err
				}
			}
			if err := tx.Model(&WebhookEventRecord{}).Where("id = ?", event.ID).Update("status", WebhookEventDispatched).Error; err != nil {
				return err
			}
			dispatched++
		}
		return nil
	})
	return dispatched, err
}

func (r *GormWebhookRepository) RecoverOrphanedDispatchedEvents(ctx context.Context, limit int) (int, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	scanLimit := limit * 10
	if scanLimit < limit {
		scanLimit = limit
	}
	if scanLimit > 1000 {
		scanLimit = 1000
	}
	recovered := 0
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now().UTC()
		var events []WebhookEventRecord
		if err := tx.
			Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("status = ? AND available_at <= ?", WebhookEventDispatched, now).
			Where(`EXISTS (
				SELECT 1
				FROM webhook_subscriptions ws
				WHERE ws.enabled = TRUE
					AND ws.paused_by_system = FALSE
					AND ws.preset = ?
					AND ws.events ? webhook_events.event_type
			)`, WebhookPresetNexusPlatform).
			Where(`NOT EXISTS (
				SELECT 1
				FROM webhook_deliveries wd
				JOIN webhook_subscriptions delivered_ws ON delivered_ws.id = wd.subscription_id
				WHERE wd.event_id = webhook_events.event_id::text
					AND delivered_ws.preset = ?
			)`, WebhookPresetNexusPlatform).
			Order("created_at DESC, id DESC").
			Limit(scanLimit).
			Find(&events).Error; err != nil {
			return err
		}
		if len(events) == 0 {
			return nil
		}
		subs, err := activeWebhookSubscriptions(ctx, tx)
		if err != nil {
			return err
		}
		subs = nexusPlatformSubscriptions(subs)
		existingDeliveries, err := existingDeliveriesForEvents(ctx, tx, events, subs)
		if err != nil {
			return err
		}
		batchScopeCache := newWebhookBatchScopeCache()
		if err := warmWebhookBatchScopeCache(ctx, tx, events, batchScopeCache); err != nil {
			return err
		}
		for _, event := range events {
			matches, err := matchingSubscriptionsFromCached(ctx, tx, event, subs, batchScopeCache)
			if err != nil {
				return err
			}
			if len(matches) == 0 {
				// A dispatched event with no matching Nexus subscription must not
				// monopolize every recovery scan. Delay it so later orphaned events
				// get a chance to be inspected as well.
				if err := markWebhookEventUnmatched(tx, event, now, r.staleAfter()); err != nil {
					return err
				}
				continue
			}
			missing := hasMissingDeliveryInSet(event, matches, existingDeliveries)
			if !missing {
				continue
			}
			if err := tx.Model(&WebhookEventRecord{}).
				Where("id = ?", event.ID).
				Updates(map[string]any{
					"status":       WebhookEventPending,
					"available_at": now,
				}).Error; err != nil {
				return err
			}
			recovered++
			if recovered >= limit {
				break
			}
		}
		return nil
	})
	return recovered, err
}

func nexusPlatformSubscriptions(subs []WebhookSubscriptionRecord) []WebhookSubscriptionRecord {
	nexusSubs := make([]WebhookSubscriptionRecord, 0, len(subs))
	for _, sub := range subs {
		if strings.TrimSpace(sub.Preset) == WebhookPresetNexusPlatform {
			nexusSubs = append(nexusSubs, sub)
		}
	}
	return nexusSubs
}

func existingDeliveriesForEvents(ctx context.Context, tx *gorm.DB, events []WebhookEventRecord, subs []WebhookSubscriptionRecord) (map[string]map[string]struct{}, error) {
	eventIDs := make([]string, 0, len(events))
	for _, event := range events {
		eventID := strings.TrimSpace(event.EventID)
		if eventID != "" {
			eventIDs = append(eventIDs, eventID)
		}
	}
	subscriptionIDs := subscriptionIDsFromRecords(subs)
	out := make(map[string]map[string]struct{}, len(eventIDs))
	if len(eventIDs) == 0 || len(subscriptionIDs) == 0 {
		return out, nil
	}
	var rows []struct {
		EventID        string `gorm:"column:event_id"`
		SubscriptionID string `gorm:"column:subscription_id"`
	}
	if err := tx.WithContext(ctx).
		Model(&WebhookDeliveryRecord{}).
		Select("event_id, subscription_id").
		Where("event_id IN ? AND subscription_id IN ?", eventIDs, subscriptionIDs).
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		eventID := strings.TrimSpace(row.EventID)
		subscriptionID := strings.TrimSpace(row.SubscriptionID)
		if eventID == "" || subscriptionID == "" {
			continue
		}
		if out[eventID] == nil {
			out[eventID] = make(map[string]struct{})
		}
		out[eventID][subscriptionID] = struct{}{}
	}
	return out, nil
}

func hasMissingDeliveryInSet(event WebhookEventRecord, subs []WebhookSubscriptionRecord, existing map[string]map[string]struct{}) bool {
	if len(subs) == 0 {
		return false
	}
	eventSet := existing[strings.TrimSpace(event.EventID)]
	for _, subscriptionID := range subscriptionIDsFromRecords(subs) {
		if _, ok := eventSet[subscriptionID]; !ok {
			return true
		}
	}
	return false
}

func hasMissingDeliveryForSubscriptions(ctx context.Context, tx *gorm.DB, event WebhookEventRecord, subs []WebhookSubscriptionRecord) (bool, error) {
	if len(subs) == 0 {
		return false, nil
	}
	subscriptionIDs := subscriptionIDsFromRecords(subs)
	if len(subscriptionIDs) == 0 {
		return false, nil
	}
	var existing []string
	if err := tx.WithContext(ctx).
		Model(&WebhookDeliveryRecord{}).
		Where("event_id = ? AND subscription_id IN ?", event.EventID, subscriptionIDs).
		Pluck("subscription_id", &existing).Error; err != nil {
		return false, err
	}
	existingSet := make(map[string]struct{}, len(existing))
	for _, subscriptionID := range existing {
		existingSet[strings.TrimSpace(subscriptionID)] = struct{}{}
	}
	for _, subscriptionID := range subscriptionIDs {
		if _, ok := existingSet[subscriptionID]; !ok {
			return true, nil
		}
	}
	return false, nil
}

func subscriptionIDsFromRecords(subs []WebhookSubscriptionRecord) []string {
	subscriptionIDs := make([]string, 0, len(subs))
	for _, sub := range subs {
		subscriptionID := strings.TrimSpace(sub.ID)
		if subscriptionID != "" {
			subscriptionIDs = append(subscriptionIDs, subscriptionID)
		}
	}
	return subscriptionIDs
}

func (r *GormWebhookRepository) ClaimDueDeliveries(ctx context.Context, limit int, maxConcurrency int, maxRequestsPerMinute int) ([]WebhookDeliveryRecord, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	if maxConcurrency <= 0 {
		maxConcurrency = webhookSubscriptionDefaultMaxConcurrency
	}
	if maxRequestsPerMinute <= 0 {
		maxRequestsPerMinute = webhookSubscriptionDefaultMaxRequestsPerMinute
	}
	var deliveries []WebhookDeliveryRecord
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now().UTC()
		recentStartedAt := now.Add(-time.Minute)
		return tx.Raw(`
			WITH due_subscriptions AS (
				SELECT DISTINCT subscription_id
				FROM webhook_deliveries
				WHERE status IN ?
					AND next_attempt_at <= ?
					AND event_id NOT LIKE ?
			),
			locked_subscriptions AS (
				SELECT ws.id
				FROM webhook_subscriptions ws
				JOIN due_subscriptions due ON due.subscription_id = ws.id
				WHERE ws.enabled = TRUE
					AND ws.paused_by_system = FALSE
				ORDER BY ws.id
				FOR UPDATE OF ws SKIP LOCKED
			),
			ranked AS (
				SELECT
					wd.id,
					wd.next_attempt_at,
					CASE
						WHEN wd.event_type = 'requirement.created' THEN 0
						WHEN wd.event_type LIKE 'requirement.%' THEN 1
						WHEN wd.event_type LIKE 'node.%' THEN 2
						WHEN wd.event_type LIKE 'task.%' THEN 3
						ELSE 4
					END AS event_priority,
					wd.created_at,
					ROW_NUMBER() OVER (
						PARTITION BY wd.subscription_id
						ORDER BY
							CASE
								WHEN wd.event_type = 'requirement.created' THEN 0
								WHEN wd.event_type LIKE 'requirement.%' THEN 1
								WHEN wd.event_type LIKE 'node.%' THEN 2
								WHEN wd.event_type LIKE 'task.%' THEN 3
								ELSE 4
							END ASC,
							wd.next_attempt_at ASC,
							wd.created_at ASC,
							wd.id ASC
					) AS subscription_rank,
					COALESCE(sending.sending_count, 0) AS sending_count,
					COALESCE(recent.recent_count, 0) AS recent_count,
					COALESCE(NULLIF(ws.max_concurrency, 0), ?) AS max_concurrency,
					COALESCE(NULLIF(ws.max_requests_per_minute, 0), ?) AS max_requests_per_minute
				FROM webhook_deliveries wd
				JOIN webhook_subscriptions ws ON ws.id = wd.subscription_id
				JOIN locked_subscriptions ls ON ls.id = wd.subscription_id
				LEFT JOIN (
					SELECT subscription_id, COUNT(*) AS sending_count
					FROM webhook_deliveries
					WHERE status = ?
					GROUP BY subscription_id
				) sending ON sending.subscription_id = wd.subscription_id
				LEFT JOIN (
					SELECT wd_recent.subscription_id, COUNT(*) AS recent_count
					FROM webhook_delivery_attempts wda
					JOIN webhook_deliveries wd_recent ON wd_recent.id = wda.delivery_id
					WHERE wda.started_at >= ?
					GROUP BY wd_recent.subscription_id
				) recent ON recent.subscription_id = wd.subscription_id
				WHERE wd.status IN ?
					AND wd.next_attempt_at <= ?
					AND wd.event_id NOT LIKE ?
			),
			candidate_ids AS (
				SELECT wd.id
				FROM webhook_deliveries wd
				JOIN ranked ON ranked.id = wd.id
				WHERE ranked.subscription_rank <= GREATEST(ranked.max_concurrency - ranked.sending_count, 0)
					AND ranked.recent_count < ranked.max_requests_per_minute
					AND wd.status IN ?
				ORDER BY ranked.event_priority ASC, ranked.next_attempt_at ASC, ranked.created_at ASC, wd.id ASC
				LIMIT ?
				FOR UPDATE SKIP LOCKED
			),
			locked_ids AS (
				SELECT id
				FROM ranked
				WHERE id IN (SELECT id FROM candidate_ids)
			)
			UPDATE webhook_deliveries
			SET status = ?, updated_at = ?
			WHERE id IN (SELECT id FROM locked_ids)
				AND status IN ?
			RETURNING *
			`,
			[]string{WebhookDeliveryPending, WebhookDeliveryRetryWait},
			now,
			"test_%",
			maxConcurrency,
			maxRequestsPerMinute,
			WebhookDeliverySending,
			recentStartedAt,
			[]string{WebhookDeliveryPending, WebhookDeliveryRetryWait},
			now,
			"test_%",
			[]string{WebhookDeliveryPending, WebhookDeliveryRetryWait},
			limit,
			WebhookDeliverySending,
			now,
			[]string{WebhookDeliveryPending, WebhookDeliveryRetryWait},
		).Scan(&deliveries).Error
	})
	return deliveries, err
}

func (r *GormWebhookRepository) RecoverStaleSendingDeliveries(ctx context.Context, staleAfter time.Duration, limit int) (int, error) {
	if staleAfter <= 0 {
		staleAfter = 5 * time.Minute
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	cutoff := time.Now().UTC().Add(-staleAfter)
	ids := make([]string, 0, limit)
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var deliveries []WebhookDeliveryRecord
		if err := tx.
			Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("status = ? AND updated_at <= ?", WebhookDeliverySending, cutoff).
			Where("event_id NOT LIKE ?", "test_%").
			Order("updated_at asc, id asc").
			Limit(limit).
			Find(&deliveries).Error; err != nil {
			return err
		}
		for _, delivery := range deliveries {
			ids = append(ids, delivery.ID)
		}
		if len(deliveries) == 0 {
			return nil
		}
		now := time.Now().UTC()
		for _, delivery := range deliveries {
			if err := tx.Model(&WebhookDeliveryRecord{}).
				Where("id = ?", delivery.ID).
				Updates(map[string]any{
					"attempt_count":   gorm.Expr("attempt_count + 1"),
					"status":          WebhookDeliveryRetryWait,
					"next_attempt_at": now,
					"error_message":   "recovered stale sending delivery",
					"updated_at":      now,
				}).Error; err != nil {
				return err
			}
			attemptNo, err := nextDeliveryAttemptNo(tx, delivery.ID)
			if err != nil {
				return err
			}
			finished := now
			started := delivery.UpdatedAt
			if started.IsZero() {
				started = now
			}
			attempt := WebhookDeliveryAttemptRecord{
				ID:             uuid.NewString(),
				DeliveryID:     delivery.ID,
				AttemptNo:      attemptNo,
				ErrorMessage:   "recovered stale sending delivery",
				TraceID:        delivery.TraceID,
				ResponseStatus: 0,
				StartedAt:      started,
				FinishedAt:     &finished,
			}
			if err := tx.Create(&attempt).Error; err != nil {
				return err
			}
		}
		return nil
	})
	return len(ids), err
}

func (r *GormWebhookRepository) CompleteDeliveryAttempt(ctx context.Context, input CompleteWebhookDeliveryAttemptInput) (WebhookDeliveryRecord, error) {
	var rec WebhookDeliveryRecord
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", strings.TrimSpace(input.DeliveryID)).First(&rec).Error; err != nil {
			return err
		}
		if rec.Status != WebhookDeliverySending {
			return fmt.Errorf("delivery is no longer sending")
		}
		now := time.Now().UTC()
		started := input.StartedAt
		if started.IsZero() {
			started = now
		}
		finished := input.FinishedAt
		if finished.IsZero() {
			finished = now
		}
		status := firstNonEmpty(input.Status, WebhookDeliveryFailedFinal)
		if !input.Throttled {
			rec.AttemptCount++
		}
		rec.Status = status
		rec.RequestHash = input.RequestHash
		if strings.TrimSpace(input.RequestBodyExcerpt) != "" {
			rec.RequestBodyExcerpt = input.RequestBodyExcerpt
		}
		rec.ResponseStatus = input.ResponseStatus
		rec.ResponseBodyHash = input.ResponseBodyHash
		rec.ResponseBodyExcerpt = input.ResponseBodyExcerpt
		rec.ErrorMessage = input.ErrorMessage
		rec.UpdatedAt = now
		if !input.NextAttemptAt.IsZero() {
			rec.NextAttemptAt = input.NextAttemptAt
		}
		if err := tx.Save(&rec).Error; err != nil {
			return err
		}
		if !input.Throttled {
			if err := updateSubscriptionDeliveryHealth(tx, rec.SubscriptionID, status, input.AutoPauseAfterFailures); err != nil {
				return err
			}
		}
		attemptNo, err := nextDeliveryAttemptNo(tx, rec.ID)
		if err != nil {
			return err
		}
		attempt := WebhookDeliveryAttemptRecord{
			ID:               uuid.NewString(),
			DeliveryID:       rec.ID,
			AttemptNo:        attemptNo,
			RequestHash:      input.RequestHash,
			ResponseStatus:   input.ResponseStatus,
			ResponseBodyHash: input.ResponseBodyHash,
			ErrorMessage:     input.ErrorMessage,
			TraceID:          firstNonEmpty(input.TraceID, rec.TraceID),
			StartedAt:        started,
			FinishedAt:       &finished,
		}
		return tx.Create(&attempt).Error
	})
	return rec, err
}

func (r *GormWebhookRepository) GetMetrics(ctx context.Context) (WebhookMetricsRecord, error) {
	var out WebhookMetricsRecord
	if err := r.db.WithContext(ctx).Model(&WebhookEventRecord{}).Where("status = ?", WebhookEventPending).Count(&out.PendingEvents).Error; err != nil {
		return out, err
	}
	if err := r.db.WithContext(ctx).Model(&WebhookDeliveryRecord{}).Where("status = ?", WebhookDeliveryRetryWait).Count(&out.RetryWaitDeliveries).Error; err != nil {
		return out, err
	}
	if err := r.db.WithContext(ctx).Model(&WebhookDeliveryRecord{}).Where("status = ?", WebhookDeliveryFailedFinal).Count(&out.FailedFinalDeliveries).Error; err != nil {
		return out, err
	}
	if err := r.db.WithContext(ctx).Model(&WebhookSubscriptionRecord{}).Where("paused_by_system = ?", true).Count(&out.PausedSubscriptions).Error; err != nil {
		return out, err
	}
	var oldest sql.NullTime
	err := r.db.WithContext(ctx).Model(&WebhookEventRecord{}).
		Where("status = ?", WebhookEventPending).
		Select("MIN(available_at)").
		Scan(&oldest).Error
	if err != nil {
		return out, err
	}
	if oldest.Valid {
		out.OldestPendingAgeSeconds = int64(time.Since(oldest.Time).Seconds())
		if out.OldestPendingAgeSeconds < 0 {
			out.OldestPendingAgeSeconds = 0
		}
	}
	latencyMillis, err := r.deliveryAttemptLatencyMillis(ctx)
	if err != nil {
		return out, err
	}
	out.DeliveryLatencyP95Millis = p95WebhookDeliveryLatencyMillis(latencyMillis)
	successful, terminal, err := r.deliveryOutcomeCounts(ctx, "")
	if err != nil {
		return out, err
	}
	out.SuccessRate = webhookRate(successful, terminal)
	nexusSuccessful, nexusTerminal, err := r.deliveryOutcomeCounts(ctx, WebhookPresetNexusPlatform)
	if err != nil {
		return out, err
	}
	out.NexusPresetFailureRate = webhookFailureRate(nexusSuccessful, nexusTerminal)
	return out, nil
}

func (r *GormWebhookRepository) CleanupRetention(ctx context.Context, eventRetentionDays int, attemptRetentionDays int, limit int) (WebhookRetentionCleanupRecord, error) {
	var out WebhookRetentionCleanupRecord
	if eventRetentionDays <= 0 {
		eventRetentionDays = 90
	}
	if attemptRetentionDays <= 0 {
		attemptRetentionDays = 30
	}
	if limit <= 0 || limit > 10000 {
		limit = 1000
	}
	now := time.Now().UTC()
	attemptCutoff := now.AddDate(0, 0, -attemptRetentionDays)
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		attemptResult := tx.Exec(`
			DELETE FROM webhook_delivery_attempts
			WHERE id IN (
				SELECT id
				FROM webhook_delivery_attempts
				WHERE COALESCE(finished_at, started_at) < ?
				ORDER BY COALESCE(finished_at, started_at) ASC, id ASC
				LIMIT ?
			)
		`, attemptCutoff, limit)
		if attemptResult.Error != nil {
			return attemptResult.Error
		}
		out.DeletedAttempts = attemptResult.RowsAffected
		eventCutoff := now.AddDate(0, 0, -eventRetentionDays)
		eventResult := tx.Exec(`
			DELETE FROM webhook_events
			WHERE id IN (
				SELECT id
				FROM webhook_events
				WHERE status = ?
					AND created_at < ?
					AND event_id NOT IN (
						SELECT event_id
						FROM webhook_deliveries
						WHERE status IN (?, ?, ?)
					)
				ORDER BY created_at ASC, id ASC
				LIMIT ?
			)
		`, WebhookEventDispatched, eventCutoff, WebhookDeliveryPending, WebhookDeliverySending, WebhookDeliveryRetryWait, limit)
		if eventResult.Error != nil {
			return eventResult.Error
		}
		out.DeletedEvents = eventResult.RowsAffected
		return nil
	})
	return out, err
}

func (r *GormWebhookRepository) deliveryAttemptLatencyMillis(ctx context.Context) ([]float64, error) {
	rows, err := r.db.WithContext(ctx).Raw(`
		SELECT EXTRACT(EPOCH FROM (finished_at - started_at)) * 1000 AS latency_ms
		FROM webhook_delivery_attempts
		WHERE finished_at IS NOT NULL
			AND started_at IS NOT NULL
			AND finished_at >= started_at
	`).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := make([]float64, 0)
	for rows.Next() {
		var value sql.NullFloat64
		if err := rows.Scan(&value); err != nil {
			return nil, err
		}
		if value.Valid {
			values = append(values, value.Float64)
		}
	}
	return values, rows.Err()
}

func (r *GormWebhookRepository) deliveryOutcomeCounts(ctx context.Context, preset string) (int64, int64, error) {
	statuses := []string{WebhookDeliverySucceeded, WebhookDeliveryFailedFinal}
	query := r.db.WithContext(ctx).Model(&WebhookDeliveryRecord{}).
		Where("webhook_deliveries.event_id NOT LIKE ?", "test_%").
		Where("webhook_deliveries.status IN ?", statuses)
	if strings.TrimSpace(preset) != "" {
		query = query.Joins("JOIN webhook_subscriptions ws ON ws.id = webhook_deliveries.subscription_id").
			Where("ws.preset = ?", strings.TrimSpace(preset))
	}
	var terminal int64
	if err := query.Count(&terminal).Error; err != nil {
		return 0, 0, err
	}
	successQuery := r.db.WithContext(ctx).Model(&WebhookDeliveryRecord{}).
		Where("webhook_deliveries.event_id NOT LIKE ?", "test_%").
		Where("webhook_deliveries.status = ?", WebhookDeliverySucceeded)
	if strings.TrimSpace(preset) != "" {
		successQuery = successQuery.Joins("JOIN webhook_subscriptions ws ON ws.id = webhook_deliveries.subscription_id").
			Where("ws.preset = ?", strings.TrimSpace(preset))
	}
	var successful int64
	if err := successQuery.Count(&successful).Error; err != nil {
		return 0, 0, err
	}
	return successful, terminal, nil
}

func p95WebhookDeliveryLatencyMillis(values []float64) int64 {
	if len(values) == 0 {
		return 0
	}
	sort.Float64s(values)
	index := int(float64(len(values))*0.95+0.999999) - 1
	if index < 0 {
		index = 0
	}
	if index >= len(values) {
		index = len(values) - 1
	}
	return int64(values[index] + 0.5)
}

func webhookRate(numerator, denominator int64) float64 {
	if denominator <= 0 {
		return 0
	}
	return float64(numerator) / float64(denominator)
}

func webhookFailureRate(successful, terminal int64) float64 {
	if terminal <= 0 {
		return 0
	}
	return 1 - webhookRate(successful, terminal)
}

func applySubscriptionFilter(query *gorm.DB, filter WebhookSubscriptionFilter) *gorm.DB {
	if filter.ScopeType != "" {
		query = query.Where("scope_type = ?", filter.ScopeType)
	}
	if filter.ScopeID != "" {
		query = query.Where("scope_id = ?", filter.ScopeID)
	}
	if filter.Preset != "" {
		query = query.Where("preset = ?", filter.Preset)
	}
	if filter.Enabled != nil {
		query = query.Where("enabled = ?", *filter.Enabled)
	}
	return query
}

func withSubscriptionDeliverySummary(query *gorm.DB) *gorm.DB {
	return query.Select(`webhook_subscriptions.*,
		(SELECT wd.status FROM webhook_deliveries wd
		 WHERE wd.subscription_id = webhook_subscriptions.id
		 ORDER BY wd.updated_at DESC, wd.created_at DESC, wd.id DESC
		 LIMIT 1) AS last_delivery_status,
		(SELECT wd.updated_at FROM webhook_deliveries wd
		 WHERE wd.subscription_id = webhook_subscriptions.id AND wd.status = ?
		 ORDER BY wd.updated_at DESC, wd.created_at DESC, wd.id DESC
		 LIMIT 1) AS last_delivered_at`, WebhookDeliverySucceeded)
}

func applyDeliveryFilter(query *gorm.DB, filter WebhookDeliveryFilter) *gorm.DB {
	if filter.SubscriptionID != "" {
		query = query.Where("subscription_id = ?", filter.SubscriptionID)
	}
	if filter.EventType != "" {
		query = query.Where("event_type = ?", filter.EventType)
	}
	if filter.Status != "" {
		query = query.Where("status = ?", filter.Status)
	}
	if filter.ObjectID != "" {
		query = query.Where("object_id = ?", filter.ObjectID)
	}
	if !filter.CreatedFrom.IsZero() {
		query = query.Where("created_at >= ?", filter.CreatedFrom)
	}
	if !filter.CreatedTo.IsZero() {
		query = query.Where("created_at < ?", filter.CreatedTo)
	}
	return query
}

func MustJSON(value any) JSONBytes {
	raw, err := json.Marshal(value)
	if err != nil {
		return JSONBytes([]byte("{}"))
	}
	return JSONBytes(raw)
}

func hashBytes(value []byte) string {
	sum := sha256.Sum256(value)
	return hex.EncodeToString(sum[:])
}

func pageSize(value int) int {
	if value <= 0 || value > 100 {
		return 20
	}
	return value
}

func matchingSubscriptions(ctx context.Context, tx *gorm.DB, event WebhookEventRecord) ([]WebhookSubscriptionRecord, error) {
	subs, err := activeWebhookSubscriptions(ctx, tx)
	if err != nil {
		return nil, err
	}
	return matchingSubscriptionsFrom(ctx, tx, event, subs)
}

func activeWebhookSubscriptions(ctx context.Context, tx *gorm.DB) ([]WebhookSubscriptionRecord, error) {
	var subs []WebhookSubscriptionRecord
	if err := tx.WithContext(ctx).Where("enabled = ? AND paused_by_system = ?", true, false).Find(&subs).Error; err != nil {
		return nil, err
	}
	return subs, nil
}

func matchingSubscriptionsFrom(ctx context.Context, tx *gorm.DB, event WebhookEventRecord, subs []WebhookSubscriptionRecord) ([]WebhookSubscriptionRecord, error) {
	return matchingSubscriptionsFromCached(ctx, tx, event, subs, nil)
}

func matchingSubscriptionsFromCached(ctx context.Context, tx *gorm.DB, event WebhookEventRecord, subs []WebhookSubscriptionRecord, batchCache *webhookBatchScopeCache) ([]WebhookSubscriptionRecord, error) {
	cache := &webhookEventScopeCache{batch: batchCache}
	matches := make([]WebhookSubscriptionRecord, 0, len(subs))
	for _, sub := range subs {
		scopeMatches, err := subscriptionScopeMatchesCached(ctx, tx, sub, event, cache)
		if err != nil {
			return nil, err
		}
		if !scopeMatches || !stringSliceContains(jsonStrings(sub.Events), event.EventType) || !subscriptionFiltersMatch(sub, event) {
			continue
		}
		matches = append(matches, sub)
	}
	return matches, nil
}

type webhookEventScopeCache struct {
	spaceIDLoaded    bool
	spaceID          string
	templateIDLoaded bool
	templateID       string
	batch            *webhookBatchScopeCache
}

type webhookBatchScopeCache struct {
	projectSpaceIDs map[string]string
}

func newWebhookBatchScopeCache() *webhookBatchScopeCache {
	return &webhookBatchScopeCache{projectSpaceIDs: make(map[string]string)}
}

func warmWebhookBatchScopeCache(ctx context.Context, tx *gorm.DB, events []WebhookEventRecord, cache *webhookBatchScopeCache) error {
	if tx == nil || cache == nil || len(events) == 0 {
		return nil
	}
	projectIDs := make([]string, 0, len(events))
	seen := make(map[string]struct{}, len(events))
	for _, event := range events {
		scope, payload := webhookEventScopeAndPayload(event)
		if spaceID := firstNonEmpty(stringFromAny(scope["spaceId"]), stringFromAny(payload["spaceId"])); spaceID != "" {
			continue
		}
		projectID := webhookEventProjectID(event, scope, payload)
		if projectID == "" {
			continue
		}
		if _, ok := seen[projectID]; ok {
			continue
		}
		seen[projectID] = struct{}{}
		projectIDs = append(projectIDs, projectID)
		cache.projectSpaceIDs[projectID] = ""
	}
	if len(projectIDs) == 0 {
		return nil
	}
	var rows []struct {
		ID      string         `gorm:"column:id"`
		SpaceID sql.NullString `gorm:"column:space_id"`
	}
	if err := tx.WithContext(ctx).
		Table("projects").
		Select("id, space_id").
		Where("id IN ?", projectIDs).
		Scan(&rows).Error; err != nil {
		if strings.Contains(err.Error(), `column "space_id" does not exist`) || strings.Contains(err.Error(), "SQLSTATE 42703") {
			return nil
		}
		return err
	}
	for _, row := range rows {
		cache.projectSpaceIDs[strings.TrimSpace(row.ID)] = strings.TrimSpace(row.SpaceID.String)
	}
	return nil
}

func subscriptionScopeMatches(ctx context.Context, tx *gorm.DB, sub WebhookSubscriptionRecord, event WebhookEventRecord) (bool, error) {
	return subscriptionScopeMatchesCached(ctx, tx, sub, event, nil)
}

func subscriptionScopeMatchesCached(ctx context.Context, tx *gorm.DB, sub WebhookSubscriptionRecord, event WebhookEventRecord, cache *webhookEventScopeCache) (bool, error) {
	payloadScope, payload := webhookEventScopeAndPayload(event)
	switch strings.TrimSpace(sub.ScopeType) {
	case "global":
		return true, nil
	case "space":
		spaceID, err := cachedWebhookEventSpaceID(ctx, tx, event, payloadScope, payload, cache)
		return strings.TrimSpace(sub.ScopeID) == spaceID, err
	case "project":
		if strings.TrimSpace(event.ScopeType) == "project" && strings.TrimSpace(sub.ScopeID) == strings.TrimSpace(event.ScopeID) {
			return true, nil
		}
		return strings.TrimSpace(sub.ScopeID) == webhookEventProjectID(event, payloadScope, payload), nil
	case "requirement_template":
		if strings.TrimSpace(event.ScopeType) == "requirement_template" && strings.TrimSpace(sub.ScopeID) == strings.TrimSpace(event.ScopeID) {
			return true, nil
		}
		templateID, err := cachedWebhookEventTemplateID(ctx, tx, payloadScope, payload, cache)
		return strings.TrimSpace(sub.ScopeID) == templateID, err
	default:
		return false, nil
	}
}

func subscriptionScopeMatchesEnvelopeOnly(sub WebhookSubscriptionRecord, event WebhookEventRecord) bool {
	ok, _ := subscriptionScopeMatches(context.Background(), nil, sub, event)
	return ok
}

func subscriptionFiltersMatch(sub WebhookSubscriptionRecord, event WebhookEventRecord) bool {
	filters := jsonObject(sub.Filters)
	if value, ok := filters["includeDeleted"]; ok && strings.HasSuffix(event.EventType, ".deleted") && !boolFromAny(value) {
		return false
	}
	if len(filters) == 0 {
		return true
	}
	_, payload := webhookEventScopeAndPayload(event)
	if !filterStringSetMatches(filters["requirementStatus"], stringFromAny(payload["status"])) {
		return false
	}
	if !filterStringSetMatches(filters["nodeTypes"], firstNonEmpty(stringFromAny(payload["nodeType"]), stringFromAny(payload["nodeCode"]))) {
		return false
	}
	if !filterStringSetMatches(filters["skillKeys"], firstNonEmpty(stringFromAny(payload["skillKey"]), stringFromMetadata(payload["metadata"], "skillKey"))) {
		return false
	}
	return true
}

func webhookEventScopeAndPayload(event WebhookEventRecord) (map[string]any, map[string]any) {
	var envelope struct {
		Scope   map[string]any `json:"scope"`
		Payload map[string]any `json:"payload"`
	}
	_ = json.Unmarshal(event.Payload, &envelope)
	if envelope.Scope == nil {
		envelope.Scope = map[string]any{}
	}
	if envelope.Payload == nil {
		envelope.Payload = map[string]any{}
	}
	return envelope.Scope, envelope.Payload
}

func cachedWebhookEventSpaceID(ctx context.Context, tx *gorm.DB, event WebhookEventRecord, scope map[string]any, payload map[string]any, cache *webhookEventScopeCache) (string, error) {
	if cache == nil {
		return webhookEventSpaceID(ctx, tx, event, scope, payload)
	}
	if cache.spaceIDLoaded {
		return cache.spaceID, nil
	}
	spaceID, err := webhookEventSpaceIDCached(ctx, tx, event, scope, payload, cache.batch)
	if err != nil {
		return "", err
	}
	cache.spaceIDLoaded = true
	cache.spaceID = spaceID
	return spaceID, nil
}

func webhookEventSpaceID(ctx context.Context, tx *gorm.DB, event WebhookEventRecord, scope map[string]any, payload map[string]any) (string, error) {
	return webhookEventSpaceIDCached(ctx, tx, event, scope, payload, nil)
}

func webhookEventSpaceIDCached(ctx context.Context, tx *gorm.DB, event WebhookEventRecord, scope map[string]any, payload map[string]any, batchCache *webhookBatchScopeCache) (string, error) {
	// An explicit Bug identity is authoritative over generic project,
	// requirement, business, and stale outbox Space fields. A WorkItem id by
	// itself is not a Bug identity: requirement/node WorkItems share the same
	// table and must keep their own routing chain.
	bugID := firstNonEmpty(
		stringFromAny(scope["bugId"]),
		stringFromAny(payload["bugId"]),
		stringFromMetadata(payload["metadata"], "codriveBugId"),
	)
	workItemID := firstNonEmpty(
		stringFromAny(scope["workItemId"]),
		stringFromAny(payload["workItemId"]),
		stringFromMetadata(payload["metadata"], "codriveWorkItemId"),
	)
	if tx != nil && bugID != "" {
		spaceID, found, err := webhookBugSpaceID(ctx, tx, bugID, "")
		if err != nil {
			return "", err
		}
		if found {
			return spaceID, nil
		}
		if !strings.HasSuffix(strings.TrimSpace(event.EventType), ".deleted") {
			// A live event that explicitly claims a Bug must not fall through to
			// stale generic task/project fields when that Bug cannot be resolved.
			return "", nil
		}
	}
	if strings.TrimSpace(event.ScopeType) == "space" && strings.TrimSpace(event.ScopeID) != "" {
		return strings.TrimSpace(event.ScopeID), nil
	}
	if spaceID := firstNonEmpty(stringFromAny(scope["spaceId"]), stringFromAny(payload["spaceId"])); spaceID != "" {
		return spaceID, nil
	}
	if tx == nil {
		return "", nil
	}

	projectID := webhookEventProjectID(event, scope, payload)
	if projectID != "" {
		projectID = strings.TrimSpace(projectID)
		if batchCache != nil {
			if spaceID, ok := batchCache.projectSpaceIDs[projectID]; ok {
				if spaceID != "" {
					return spaceID, nil
				}
				projectID = ""
			}
		}
		if projectID != "" {
			var spaceID sql.NullString
			if err := tx.WithContext(ctx).Table("projects").Select("space_id").Where("id = ?", projectID).Scan(&spaceID).Error; err != nil {
				if strings.Contains(err.Error(), `column "space_id" does not exist`) || strings.Contains(err.Error(), "SQLSTATE 42703") {
					if batchCache != nil {
						batchCache.projectSpaceIDs[projectID] = ""
					}
				} else {
					return "", err
				}
			} else {
				resolved := strings.TrimSpace(spaceID.String)
				if batchCache != nil {
					batchCache.projectSpaceIDs[projectID] = resolved
				}
				if resolved != "" {
					return resolved, nil
				}
			}
		}
	}

	// Legacy artifact events may have been persisted as global even though the
	// owning Bug was attached to a Requirement. Resolve that routing relationship
	// before falling back to the Bug's business ownership.
	requirementID := firstNonEmpty(
		stringFromAny(scope["requirementId"]),
		stringFromAny(payload["requirementId"]),
		stringFromMetadata(payload["metadata"], "codriveRequirementId"),
	)
	if requirementID != "" {
		var spaceID sql.NullString
		if err := tx.WithContext(ctx).
			Table("requirements r").
			Select("s.id AS space_id").
			Joins("LEFT JOIN projects p ON p.id = r.project_id AND p.deleted_at IS NULL").
			Joins("LEFT JOIN spaces s ON s.id = p.space_id").
			Where("r.id::text = ? AND r.deleted_at IS NULL", requirementID).
			Limit(1).
			Scan(&spaceID).Error; err != nil {
			return "", err
		}
		if resolved := strings.TrimSpace(spaceID.String); resolved != "" {
			return resolved, nil
		}
	}

	businessID := firstNonEmpty(stringFromAny(scope["primaryBusinessId"]), stringFromAny(payload["primaryBusinessId"]))
	if businessID != "" {
		var spaceID sql.NullString
		if err := tx.WithContext(ctx).
			Table("space_business").
			Select("space_id").
			Where("business_id = ? AND deleted_at IS NULL", businessID).
			Order("created_at DESC").
			Limit(1).
			Scan(&spaceID).Error; err != nil {
			return "", err
		}
		if resolved := strings.TrimSpace(spaceID.String); resolved != "" {
			return resolved, nil
		}
		if err := tx.WithContext(ctx).
			Table("parent_business_info").
			Select("space_id").
			Where("business_id::text = ? OR id::text = ?", businessID, businessID).
			Limit(1).
			Scan(&spaceID).Error; err != nil {
			return "", err
		}
		if resolved := strings.TrimSpace(spaceID.String); resolved != "" {
			return resolved, nil
		}
	}

	// Legacy global events can contain only a WorkItem id. Resolve their type
	// first and query Bugs only when the row is explicitly a Bug WorkItem.
	// Requirement/node WorkItems must never be forced through Bug ownership.
	if workItemID != "" {
		workItemType := firstNonEmpty(
			stringFromAny(scope["workItemType"]),
			stringFromAny(payload["workItemType"]),
			stringFromMetadata(payload["metadata"], "codriveWorkItemType"),
		)
		if workItemType == "" {
			var err error
			workItemType, err = webhookWorkItemType(ctx, tx, workItemID)
			if err != nil {
				return "", err
			}
		}
		if strings.EqualFold(strings.TrimSpace(workItemType), "bug") {
			spaceID, found, err := webhookBugSpaceID(ctx, tx, "", workItemID)
			if err != nil {
				return "", err
			}
			if found {
				return spaceID, nil
			}
		}
	}

	return "", nil
}

func webhookWorkItemType(ctx context.Context, tx *gorm.DB, workItemID string) (string, error) {
	workItemID = strings.TrimSpace(workItemID)
	if tx == nil || workItemID == "" {
		return "", nil
	}
	var workItemType sql.NullString
	if err := tx.WithContext(ctx).
		Table("work_items").
		Select("work_item_type").
		Where("id::text = ?", workItemID).
		Limit(1).
		Scan(&workItemType).Error; err != nil {
		return "", err
	}
	return strings.TrimSpace(workItemType.String), nil
}

func webhookBugSpaceID(ctx context.Context, tx *gorm.DB, bugID, workItemID string) (string, bool, error) {
	bugID = strings.TrimSpace(bugID)
	workItemID = strings.TrimSpace(workItemID)
	if tx == nil || (bugID == "" && workItemID == "") {
		return "", false, nil
	}
	var row struct {
		BugID   string         `gorm:"column:bug_id"`
		SpaceID sql.NullString `gorm:"column:space_id"`
	}
	query := tx.WithContext(ctx).
		Table("bugs b").
		Select(`b.id::text AS bug_id,
			case
				when b.requirement_id is not null then coalesce(requirement_space.id::text, '')
				when b.project_id is not null then coalesce(project_space.id::text, '')
				else coalesce(business_space.id::text, parent_business_space.id::text, '')
			end AS space_id`).
		Joins("LEFT JOIN bug_work_items bwi ON bwi.bug_id = b.id").
		Joins("LEFT JOIN projects direct_project ON direct_project.id = b.project_id AND direct_project.deleted_at IS NULL").
		Joins("LEFT JOIN spaces project_space ON project_space.id = direct_project.space_id").
		Joins("LEFT JOIN requirements parent_requirement ON parent_requirement.id = b.requirement_id AND parent_requirement.deleted_at IS NULL").
		Joins("LEFT JOIN projects requirement_project ON requirement_project.id = parent_requirement.project_id AND requirement_project.deleted_at IS NULL").
		Joins("LEFT JOIN spaces requirement_space ON requirement_space.id = requirement_project.space_id").
		Joins("LEFT JOIN space_business sb ON sb.business_id::text = b.primary_business_id::text AND sb.deleted_at IS NULL").
		Joins("LEFT JOIN spaces business_space ON business_space.id = sb.space_id").
		Joins("LEFT JOIN parent_business_info pbi ON pbi.business_id::text = b.primary_business_id::text OR pbi.id::text = b.primary_business_id::text").
		Joins("LEFT JOIN spaces parent_business_space ON parent_business_space.id::text = pbi.space_id").
		Where("b.deleted_at IS NULL").
		Order("sb.created_at DESC").
		Limit(1)
	if bugID != "" {
		query = query.Where("b.id::text = ?", bugID)
	} else {
		query = query.Where("bwi.work_item_id::text = ?", workItemID)
	}
	if err := query.Scan(&row).Error; err != nil {
		return "", false, err
	}
	return strings.TrimSpace(row.SpaceID.String), strings.TrimSpace(row.BugID) != "", nil
}

func webhookEventProjectID(event WebhookEventRecord, scope map[string]any, payload map[string]any) string {
	projectID := firstNonEmpty(
		stringFromAny(scope["projectId"]),
		stringFromAny(payload["projectId"]),
		stringFromAny(scope["routingProjectId"]),
		stringFromAny(payload["routingProjectId"]),
	)
	if projectID == "" && event.ScopeType == "project" {
		projectID = strings.TrimSpace(event.ScopeID)
	}
	return strings.TrimSpace(projectID)
}

func cachedWebhookEventTemplateID(ctx context.Context, tx *gorm.DB, scope map[string]any, payload map[string]any, cache *webhookEventScopeCache) (string, error) {
	if cache == nil {
		return webhookEventTemplateID(ctx, tx, scope, payload)
	}
	if cache.templateIDLoaded {
		return cache.templateID, nil
	}
	templateID, err := webhookEventTemplateID(ctx, tx, scope, payload)
	if err != nil {
		return "", err
	}
	cache.templateIDLoaded = true
	cache.templateID = templateID
	return templateID, nil
}

func webhookEventTemplateID(ctx context.Context, tx *gorm.DB, scope map[string]any, payload map[string]any) (string, error) {
	if templateID := firstNonEmpty(stringFromAny(payload["templateId"]), stringFromAny(payload["templateID"])); templateID != "" {
		return templateID, nil
	}
	requirementID := firstNonEmpty(stringFromAny(scope["requirementId"]), stringFromAny(payload["requirementId"]))
	if requirementID == "" || tx == nil {
		return "", nil
	}
	var templateID sql.NullString
	if err := tx.WithContext(ctx).Table("requirements").Select("template_id").Where("id = ?", requirementID).Scan(&templateID).Error; err != nil {
		return "", err
	}
	if templateID.Valid {
		return strings.TrimSpace(templateID.String), nil
	}
	return "", nil
}

func filterStringSetMatches(raw any, value string) bool {
	values := anyStringSlice(raw)
	if len(values) == 0 {
		return true
	}
	value = strings.TrimSpace(value)
	for _, item := range values {
		if strings.EqualFold(strings.TrimSpace(item), value) {
			return true
		}
	}
	return false
}

func anyStringSlice(raw any) []string {
	switch value := raw.(type) {
	case []string:
		return value
	case []any:
		out := make([]string, 0, len(value))
		for _, item := range value {
			if text := stringFromAny(item); text != "" {
				out = append(out, text)
			}
		}
		return out
	case string:
		if strings.TrimSpace(value) == "" {
			return nil
		}
		return []string{value}
	default:
		return nil
	}
}

func stringFromAny(value any) string {
	if value == nil {
		return ""
	}
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v)
	default:
		return strings.TrimSpace(fmt.Sprint(v))
	}
}

func stringFromMetadata(raw any, key string) string {
	metadata, ok := raw.(map[string]any)
	if !ok {
		return ""
	}
	return stringFromAny(metadata[key])
}

func boolFromAny(value any) bool {
	switch v := value.(type) {
	case bool:
		return v
	case string:
		return strings.EqualFold(strings.TrimSpace(v), "true")
	default:
		return false
	}
}

func jsonStrings(raw []byte) []string {
	var values []string
	_ = json.Unmarshal(raw, &values)
	return values
}

func jsonObject(raw []byte) map[string]any {
	var values map[string]any
	_ = json.Unmarshal(raw, &values)
	if values == nil {
		return map[string]any{}
	}
	return values
}

func stringSliceContains(values []string, needle string) bool {
	for _, value := range values {
		if strings.TrimSpace(value) == strings.TrimSpace(needle) {
			return true
		}
	}
	return false
}

func nextDeliveryAttemptNo(tx *gorm.DB, deliveryID string) (int, error) {
	var maxAttempt int
	err := tx.Model(&WebhookDeliveryAttemptRecord{}).
		Where("delivery_id = ?", strings.TrimSpace(deliveryID)).
		Select("COALESCE(MAX(attempt_no), 0)").
		Scan(&maxAttempt).Error
	if err != nil {
		return 0, err
	}
	return maxAttempt + 1, nil
}

func updateSubscriptionDeliveryHealth(tx *gorm.DB, subscriptionID string, deliveryStatus string, autoPauseAfterFailures int) error {
	subscriptionID = strings.TrimSpace(subscriptionID)
	if subscriptionID == "" {
		return nil
	}
	switch deliveryStatus {
	case WebhookDeliverySucceeded:
		return tx.Model(&WebhookSubscriptionRecord{}).
			Where("id = ?", subscriptionID).
			Updates(map[string]any{
				"consecutive_failures": 0,
				"paused_by_system":     false,
				"paused_reason":        "",
				"updated_at":           time.Now().UTC(),
			}).Error
	case WebhookDeliveryRetryWait, WebhookDeliveryFailedFinal:
		var sub WebhookSubscriptionRecord
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", subscriptionID).First(&sub).Error; err != nil {
			return err
		}
		// Record delivery health, but do not automatically disable the whole
		// subscription. A receiver-side outage or one bad response must not
		// stop unrelated future events; operators can still pause a subscription
		// explicitly through the existing control path.
		recordDeliveryFailure(&sub)
		// 个人推送是例外（REQ-3732 A4）：一个人把地址填错或者群机器人被删掉之后，
		// 没有"运维"会去管它，只能靠平台自己停下来并在页面上告诉他。
		// **只对 scope_type='user' 生效**，预置与管理员范围的订阅行为一个字不变。
		if autoPauseAfterFailures > 0 &&
			strings.TrimSpace(sub.ScopeType) == WebhookScopeTypeUser &&
			sub.ConsecutiveFailures >= autoPauseAfterFailures &&
			!sub.PausedBySystem {
			sub.PausedBySystem = true
			sub.PausedReason = WebhookPauseReasonConsecutiveFailures
		}
		return tx.Save(&sub).Error
	default:
		return nil
	}
}

func recordDeliveryFailure(sub *WebhookSubscriptionRecord) {
	sub.ConsecutiveFailures++
	sub.UpdatedAt = time.Now().UTC()
}

func resumeSubscriptionForReplay(tx *gorm.DB, subscriptionID string) error {
	subscriptionID = strings.TrimSpace(subscriptionID)
	if subscriptionID == "" {
		return nil
	}
	return tx.Model(&WebhookSubscriptionRecord{}).
		Where("id = ?", subscriptionID).
		Updates(map[string]any{
			"paused_by_system":     false,
			"paused_reason":        "",
			"consecutive_failures": 0,
			"updated_at":           time.Now().UTC(),
		}).Error
}

func webhookEventDispatchOrder() string {
	return "CASE WHEN lane = 'backfill' THEN 1 ELSE 0 END ASC, aggregate_type ASC, aggregate_id ASC, aggregate_version ASC, id ASC"
}

func offset(page, size int) int {
	if page <= 1 {
		return 0
	}
	return (page - 1) * pageSize(size)
}

// markWebhookEventUnmatched 处理"这条事件没有任何订阅匹配"。
//
// 两种结局：
//   - 还没超过 staleAfter：推迟一分钟再看一眼，给"订阅刚补上"留补投的机会；
//   - 已经超过：置 stale 收手，不再每分钟回来扫它。
//
// 用 created_at 而不是 available_at 判断时长：available_at 每轮都被推后，
// 拿它算就永远到不了上限。
func markWebhookEventUnmatched(tx *gorm.DB, event WebhookEventRecord, now time.Time, staleAfter time.Duration) error {
	if staleAfter > 0 && !event.CreatedAt.IsZero() && now.Sub(event.CreatedAt.UTC()) > staleAfter {
		return tx.Model(&WebhookEventRecord{}).
			Where("id = ?", event.ID).
			Updates(map[string]any{
				"status":       WebhookEventStale,
				"available_at": now,
			}).Error
	}
	return tx.Model(&WebhookEventRecord{}).
		Where("id = ?", event.ID).
		Update("available_at", now.Add(webhookEventNoMatchRetryDelay)).Error
}

// SubscriptionScopeMatchesEnvelopeOnlyForTest 暴露老循环的 scope 匹配给跨包守卫测试。
//
// 存在的理由：个人推送与预置订阅共用 webhook_events/webhook_deliveries 两张表，
// 隔离靠"老循环压根匹配不到 scope_type='user'"这条隐式性质。隐式性质必须显式测住，
// 否则将来有人给那个 switch 加一条 case，隔离就静默失效了。
func SubscriptionScopeMatchesEnvelopeOnlyForTest(sub WebhookSubscriptionRecord, event WebhookEventRecord) bool {
	return subscriptionScopeMatchesEnvelopeOnly(sub, event)
}
