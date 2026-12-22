package consumer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"gateai_aicp/apps/event-consumer/internal/model"
	"gateai_aicp/apps/event-consumer/internal/realtime"
	"gateai_aicp/apps/event-consumer/internal/topology"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// WriteParams contains the data needed to write an outbox entry.
type WriteParams struct {
	EventType     string
	AggregateType string
	AggregateID   string
	ObjectType    string
	ObjectID      string
	ObjectVersion int64 // optional version captured before normalizing wire timestamps
	DedupeKey     string
	RequestEvent  model.RequestEvent
	ResourceCfg   *topology.ResourceConfig
	RouteCfg      *topology.RouteConfig
	Payload       map[string]any // nil = auto-build from request/response
	ContextVars   map[string]any // extractor target variables, e.g. {"aggregateId": "xxx"}
	Lane          string         // default or backfill; empty defaults to default
}

// OutboxWriter writes events to the nexus_outbox table.
type OutboxWriter struct {
	db *gorm.DB
	// realtime 是给浏览器的实时信号投递（REQ-3774 C-3）。可以为 nil（未启用）。
	// 挂在这一层而不是各调用点：所有 outbox 行——包括 emitChildren 级联出来的那些——
	// 都从这里落库，挂在这里才不会有"某条路径忘了发信号"的缝。
	realtime *realtime.Publisher
	env      string
}

// NewOutboxWriter creates a new OutboxWriter.
func NewOutboxWriter(db *gorm.DB, env string) *OutboxWriter {
	return &OutboxWriter{db: db, env: env}
}

// WithRealtime 挂上实时信号投递。传 nil 表示不启用。
func (w *OutboxWriter) WithRealtime(publisher *realtime.Publisher) *OutboxWriter {
	if w != nil {
		w.realtime = publisher
	}
	return w
}

// Write writes a single event to nexus_outbox.
func (w *OutboxWriter) Write(ctx context.Context, params WriteParams) error {
	payload := params.Payload
	if payload == nil {
		payload = buildPayload(params)
	}
	return w.write(ctx, params, payload)
}

// WriteWithPayload writes an outbox entry with a pre-built payload.
func (w *OutboxWriter) WriteWithPayload(ctx context.Context, params WriteParams) error {
	return w.write(ctx, params, params.Payload)
}

func (w *OutboxWriter) write(ctx context.Context, params WriteParams, payload map[string]any) error {
	businessPayloadJSON, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal payload: %w", err)
	}

	payloadHash := hashPayload(businessPayloadJSON)
	lane := params.Lane
	if lane == "" {
		lane = "default"
	}
	now := time.Now()
	occurredAt := params.RequestEvent.CompletedAt
	if occurredAt.IsZero() {
		occurredAt = now
	}
	objectType := params.ObjectType
	if objectType == "" {
		objectType = params.AggregateType
	}
	objectID := params.ObjectID
	if objectID == "" {
		objectID = params.AggregateID
	}
	operationID := strings.TrimSpace(params.RequestEvent.OperationID)
	if operationID == "" {
		operationID = strings.TrimSpace(params.RequestEvent.RequestID)
	}
	dedupeKey := strings.TrimSpace(params.DedupeKey)
	if dedupeKey == "" && operationID != "" {
		dedupeKey = strings.Join([]string{operationID, objectType, objectID, params.EventType}, ":")
	}
	eventID := uuid.New().String()
	version := params.ObjectVersion
	if version == 0 {
		version = aggregateVersionForRoute(payload, occurredAt, params.RouteCfg)
	}
	envelope := buildEnvelope(
		eventID,
		params.EventType,
		params.AggregateType,
		params.AggregateID,
		objectType,
		objectID,
		version,
		occurredAt,
		w.env,
		payload,
		params.ResourceCfg,
		params.RequestEvent,
	)
	envelopeJSON, err := json.Marshal(envelope)
	if err != nil {
		return fmt.Errorf("marshal event envelope: %w", err)
	}
	scopeType, scopeID := primaryScope(envelope.Scope)
	var requestEventID *int64
	if params.RequestEvent.ID > 0 {
		value := params.RequestEvent.ID
		requestEventID = &value
	}

	outbox := model.NexusOutbox{
		EventID:          eventID,
		RequestEventID:   requestEventID,
		EventType:        params.EventType,
		AggregateType:    params.AggregateType,
		AggregateID:      params.AggregateID,
		ObjectType:       objectType,
		ObjectID:         objectID,
		AggregateVersion: version,
		ScopeType:        scopeType,
		ScopeID:          scopeID,
		Payload:          string(envelopeJSON),
		PayloadHash:      payloadHash,
		DedupeKey:        dedupeKey,
		Status:           "pending",
		Lane:             lane,
		TraceID:          params.RequestEvent.TraceID,
		CorrelationID:    params.RequestEvent.RequestID,
		OccurredAt:       occurredAt,
		AvailableAt:      now,
		CreatedAt:        now,
	}

	if err := w.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&outbox).Error; err != nil {
		return err
	}
	// 事件已经落库了，剩下这一步是"顺便告诉正在看页面的浏览器一声"。
	// 它失败不影响任何东西：outbox 才是真相，浏览器还有 30 秒探针兜底（C-2）。
	w.publishRealtimeSignals(ctx, params, payload, objectType, objectID, occurredAt)
	return nil
}

// publishRealtimeSignals 把这次变更推给可能正在看它的浏览器。
//
// 关键的一点：**除了对象自己，还要推给它的归属对象**。
// 浏览器订阅的是"我正在看的这个页面对应的对象"——需求详情页订的是
// requirement:<id>。而一次产物上传发出的是 artifact.created，对象是 artifact:<产物 id>，
// 页面根本没订这个频道，信号就永远到不了。产物、工作项、节点都是这个形状：
// 它们各自有 id，但用户是在需求页上看它们。
//
// 所以按 payload 里的归属字段再推一份到 requirement / bug 频道。代价是同一次变更
// 最多推三帧，而帧只是"去重新拉一次"的提示，重复触发本来就是安全的。
func (w *OutboxWriter) publishRealtimeSignals(
	ctx context.Context,
	params WriteParams,
	payload map[string]any,
	objectType, objectID string,
	occurredAt time.Time,
) {
	if w == nil || w.realtime == nil {
		return
	}
	signal := realtime.Signal{
		Event:      params.EventType,
		ObjectType: objectType,
		ObjectID:   objectID,
		ChangedAt:  occurredAt.UTC().Format(time.RFC3339),
		Source:     changeSource(params.RequestEvent.Path),
	}
	sent := make(map[string]struct{}, 3)
	publish := func(targetType, targetID string) {
		targetType, targetID = strings.TrimSpace(targetType), strings.TrimSpace(targetID)
		if targetType == "" || targetID == "" {
			return
		}
		key := targetType + ":" + targetID
		if _, duplicated := sent[key]; duplicated {
			return
		}
		sent[key] = struct{}{}
		scoped := signal
		scoped.ObjectType, scoped.ObjectID = targetType, targetID
		w.realtime.Publish(ctx, scoped)
	}
	publish(objectType, objectID)
	publish("requirement", nonEmptyString(payload["requirementId"]))
	publish("bug", nonEmptyString(payload["bugId"]))
	publish("work_item", nonEmptyString(payload["workItemId"]))
}

// changeSource 区分这次变更来自 Agent 还是人工。
// 前端不据此改行为，但排查"页面没刷新"时，第一个要问的就是这条信号到底来没来、谁发的。
func changeSource(path string) string {
	if strings.HasPrefix(strings.TrimSpace(path), "/api/agent/") {
		return "agent"
	}
	return "human"
}
func aggregateVersionForRoute(payload map[string]any, fallback time.Time, route *topology.RouteConfig) int64 {
	if route != nil && route.VersionSource == "occurredAt" {
		if fallback.IsZero() {
			fallback = time.Now()
		}
		return fallback.UnixNano()
	}
	return aggregateVersion(payload, fallback)
}

// aggregateVersion returns the business object's update version when the
// payload contains one. Request completion time is only a fallback: it is a
// transport timestamp and can otherwise make an older snapshot look newer.
func aggregateVersion(payload map[string]any, fallback time.Time) int64 {
	for _, key := range []string{"updatedAt", "updated_at"} {
		if version, ok := timestampVersion(payload[key]); ok {
			return version
		}
	}
	if fallback.IsZero() {
		fallback = time.Now()
	}
	return fallback.UnixNano()
}

func timestampVersion(value any) (int64, bool) {
	switch typed := value.(type) {
	case time.Time:
		if typed.IsZero() {
			return 0, false
		}
		return typed.UnixNano(), true
	case int:
		return normalizeTimestampVersion(int64(typed))
	case int32:
		return normalizeTimestampVersion(int64(typed))
	case int64:
		return normalizeTimestampVersion(typed)
	case uint:
		return normalizeTimestampVersion(int64(typed))
	case uint32:
		return normalizeTimestampVersion(int64(typed))
	case uint64:
		if typed > uint64(^uint64(0)>>1) {
			return 0, false
		}
		return normalizeTimestampVersion(int64(typed))
	case float32:
		return normalizeTimestampVersion(int64(typed))
	case float64:
		return normalizeTimestampVersion(int64(typed))
	case json.Number:
		parsed, err := typed.Int64()
		if err != nil {
			return 0, false
		}
		return normalizeTimestampVersion(parsed)
	case string:
		text := strings.TrimSpace(typed)
		if text == "" {
			return 0, false
		}
		if parsed, err := strconv.ParseInt(text, 10, 64); err == nil {
			return normalizeTimestampVersion(parsed)
		}
		if parsed, err := time.Parse(time.RFC3339Nano, text); err == nil {
			return parsed.UnixNano(), true
		}
	}
	return 0, false
}

func normalizeTimestampVersion(value int64) (int64, bool) {
	if value <= 0 {
		return 0, false
	}
	if value < 1_000_000_000_000 {
		return value * int64(time.Second), true
	}
	if value < 1_000_000_000_000_000 {
		return value * int64(time.Millisecond), true
	}
	return value, true
}

// buildPayload constructs a fallback payload when no declarative columns exist.
func buildPayload(params WriteParams) map[string]any {
	var respData map[string]any
	if params.RequestEvent.ResponseBody != "" {
		json.Unmarshal([]byte(params.RequestEvent.ResponseBody), &respData)
	}

	var reqData map[string]any
	if params.RequestEvent.RequestBody != "" {
		json.Unmarshal([]byte(params.RequestEvent.RequestBody), &reqData)
	}

	// Start with response data, merge request data for DELETE (which has empty response).
	payload := respData
	if len(payload) == 0 && len(reqData) > 0 {
		payload = reqData
	}
	if payload == nil {
		payload = make(map[string]any)
	}

	return payload
}

// hashPayload creates a SHA256 hash of the payload JSON.
func hashPayload(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}
