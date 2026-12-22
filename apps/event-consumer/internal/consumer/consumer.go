package consumer

import (
	"context"
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/event-consumer/internal/builder"
	"gateai_aicp/apps/event-consumer/internal/config"
	"gateai_aicp/apps/event-consumer/internal/model"
	"gateai_aicp/apps/event-consumer/internal/realtime"
	"gateai_aicp/apps/event-consumer/internal/topology"
	"log"
	"sort"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Consumer reads request_events and converts them to nexus_outbox entries.
type Consumer struct {
	db         *gorm.DB
	builderCtx *builder.BuilderContext
	topology   *topology.Topology
	cfg        config.ConsumerConfig
	workerCfg  config.WorkerConfig
	env        string
	retryMax   int
	outbox     *OutboxWriter
	children   *EmitChildrenHandler
}

// New creates a new Consumer.
func New(db *gorm.DB, t *topology.Topology, cfg config.Config) *Consumer {
	// REQ-3774 C-3：实时信号投递挂在 outbox 写入器上，所有 outbox 行都从那里落库。
	// 未配置或关闭时 New 返回 nil，Publish 对 nil 安全，整条链路无声降级。
	outbox := NewOutboxWriter(db, cfg.Worker.Env).WithRealtime(realtime.New(cfg.Realtime))
	result := &Consumer{
		db:         db,
		builderCtx: builder.NewBuilderContext(db),
		topology:   t,
		cfg:        cfg.Consumer,
		workerCfg:  cfg.Worker,
		env:        cfg.Worker.Env,
		retryMax:   cfg.Dispatcher.MaxRetries,
		outbox:     outbox,
	}
	result.children = NewEmitChildrenHandler(db, t, result.processMatchedEvent)
	return result
}

// Run starts the consumer loop.
func (c *Consumer) Run(ctx context.Context) {
	ticker := time.NewTicker(c.cfg.PollInterval())
	defer ticker.Stop()

	log.Printf("consumer started (env=%s, batch=%d, interval=%s)",
		c.env, c.cfg.BatchSize, c.cfg.PollInterval())
	c.logStartupOffsets()
	for {
		select {
		case <-ctx.Done():
			log.Println("consumer stopped")
			return
		case <-ticker.C:
			c.pollOnce(ctx)
		}
	}
}

func (c *Consumer) logStartupOffsets() {
	if c == nil || c.db == nil || c.topology == nil {
		return
	}
	var latestID int64
	if err := c.db.Model(&model.RequestEvent{}).
		Where("env = ?", c.env).
		Select("COALESCE(MAX(id), 0)").
		Scan(&latestID).Error; err != nil {
		log.Printf("consumer startup offset snapshot failed env=%s error=%v", c.env, err)
		return
	}

	resources := make([]string, 0, len(c.topology.Resources))
	for resourceName := range c.topology.Resources {
		resources = append(resources, resourceName)
	}
	sort.Strings(resources)
	for _, resourceName := range resources {
		resource := c.topology.Resources[resourceName]
		var offset model.ConsumerOffset
		err := c.db.
			Where("resource = ? AND group_name = ? AND env = ?", resourceName, resource.Group, c.env).
			First(&offset).Error
		if err == gorm.ErrRecordNotFound {
			log.Printf("consumer startup offset resource=%s group=%s env=%s state=missing offset_id=0 latest_id=%d backlog=%d enabled=%v", resourceName, resource.Group, c.env, latestID, latestID, c.workerCfg.IsResourceEnabled(resourceName))
			continue
		}
		if err != nil {
			log.Printf("consumer startup offset resource=%s group=%s env=%s state=error error=%v enabled=%v", resourceName, resource.Group, c.env, err, c.workerCfg.IsResourceEnabled(resourceName))
			continue
		}
		backlog := latestID - offset.OffsetID
		if backlog < 0 {
			backlog = 0
		}
		log.Printf("consumer startup offset resource=%s group=%s env=%s state=existing offset_id=%d latest_id=%d backlog=%d enabled=%v", resourceName, resource.Group, c.env, offset.OffsetID, latestID, backlog, c.workerCfg.IsResourceEnabled(resourceName))
	}
}

func (c *Consumer) pollOnce(ctx context.Context) {
	resources := c.topology.Resources
	for resourceName, resCfg := range resources {
		if !c.workerCfg.IsResourceEnabled(resourceName) {
			continue
		}
		groupName := resCfg.Group
		offset, err := c.getOffset(resourceName, groupName)
		if err != nil {
			log.Printf("get offset for %s: %v", resourceName, err)
			continue
		}

		// Fetch batch of completed events (all env-filtered, topology-matched later).
		var events []model.RequestEvent
		query := c.db.
			Where("env = ? AND status = 'completed' AND id > ?", c.env, offset).
			Order("id ASC").
			Limit(c.cfg.BatchSize).
			Find(&events)

		if query.Error != nil {
			log.Printf("query request_events for %s: %v", resourceName, query.Error)
			continue
		}

		if len(events) == 0 {
			continue
		}

		processed := 0
		for _, evt := range events {
			match := c.topology.MatchRouteForResource(resourceName, evt.Method, evt.Path)
			if match == nil {
				continue
			}
			if err := c.processMatchedEvent(ctx, evt, match); err != nil {
				log.Printf("process event %d (%s %s): %v", evt.ID, evt.Method, evt.Path, err)
				if retryErr := c.enqueueRetry(evt.ID, err); retryErr != nil {
					log.Printf("enqueue retry for event %d: %v", evt.ID, retryErr)
				}
				continue
			}
			processed++
		}

		// Update offset to the max ID in this batch.
		maxID := events[len(events)-1].ID
		if err := c.updateOffset(resourceName, groupName, maxID); err != nil {
			log.Printf("update offset for %s: %v", resourceName, err)
		}

		if processed > 0 {
			log.Printf("processed %d events for %s (up to id=%d)", processed, resourceName, maxID)
		}
	}
}

// ProcessEvent transforms one request event without advancing offsets.
// It is used by the retry worker as well as tests.
func (c *Consumer) ProcessEvent(ctx context.Context, evt model.RequestEvent) error {
	match := c.topology.MatchRoute(evt.Method, evt.Path)
	if match == nil {
		return nil
	}
	return c.processMatchedEvent(ctx, evt, match)
}

func (c *Consumer) processMatchedEvent(ctx context.Context, evt model.RequestEvent, match *topology.RouteMatch) error {
	return c.processMatchedEventInLane(ctx, evt, match, "default", true)
}

// ProcessRecord runs a business-table row through the same payload pipeline as
// a real-time event. Backfill uses this entry point.
func (c *Consumer) ProcessRecord(
	ctx context.Context,
	resourceName string,
	record map[string]any,
	operation string,
	lane string,
) error {
	resourceCfg, ok := c.topology.Resources[resourceName]
	if !ok {
		return fmt.Errorf("unknown resource %q", resourceName)
	}
	body, err := json.Marshal(record)
	if err != nil {
		return fmt.Errorf("marshal record: %w", err)
	}
	method := "POST"
	if operation == "updated" {
		method = "PATCH"
	} else if operation == "deleted" {
		method = "DELETE"
	}
	occurredAt := time.Now()
	for _, field := range []string{resourceCfg.Backfill.UpdatedAt, "updated_at", "created_at"} {
		if value, ok := record[field].(time.Time); ok && !value.IsZero() {
			occurredAt = value
			break
		}
	}
	event := model.RequestEvent{
		Env:          c.env,
		Method:       method,
		ResponseBody: string(body),
		StatusCode:   200,
		Status:       "completed",
		CompletedAt:  occurredAt,
	}
	route := &topology.RouteConfig{Event: operation}
	match := &topology.RouteMatch{
		Resource:    resourceName,
		ResourceCfg: resourceCfg,
		RouteCfg:    route,
	}
	return c.processMatchedEventInLane(ctx, event, match, lane, false)
}

// processMatchedEventInLane 把一次请求变成事件。
//
// 一次请求可以对应多个对象：批量写接口一次带 N 条就建出 N 个对象，此时抽取器返回
// N 个 id，这里一条条排队各发一条事件。单对象路由拿到的永远是一个 id，走的就是
// 下面同一段代码，行为与拆分前逐字一致。
//
// 中途失败会整条请求重试，已写过的那几条靠 nexus_outbox 的
// uq_nexus_outbox_dispatch 唯一索引 + OnConflict DoNothing 挡掉，不会重复投递。
func (c *Consumer) processMatchedEventInLane(
	ctx context.Context,
	evt model.RequestEvent,
	match *topology.RouteMatch,
	lane string,
	emitChildren bool,
) error {
	// test 分支上加的这道闸要留着：请求本身失败了就不该往下游发事件。
	// 它必须在抽取之前——抽取失败会整条请求重试，而失败的请求根本不该进来。
	if evt.StatusCode != 0 && (evt.StatusCode < 200 || evt.StatusCode >= 300) {
		return nil
	}
	// resourceName 已随本次重构挪进 processResourceInLane，这里不再需要。
	resourceIDs, err := ExtractResourceIDsWithDB(c.db, evt, match.RouteCfg, match.ResourceCfg)
	if err != nil {
		return fmt.Errorf("extract resource_id: %w", err)
	}
	for _, resourceID := range resourceIDs {
		if err := c.processResourceInLane(ctx, evt, match, lane, emitChildren, resourceID); err != nil {
			return err
		}
	}
	return nil
}

func (c *Consumer) processResourceInLane(
	ctx context.Context,
	evt model.RequestEvent,
	match *topology.RouteMatch,
	lane string,
	emitChildren bool,
	resourceID string,
) error {

	resourceName := match.Resource
	if !c.routeChangedDuringRequest(evt, match, resourceID) {
		return nil
	}

	// Build context variables from extractor target.
	targetName := match.ResourceCfg.ExtractorTarget()
	contextVars := map[string]any{targetName: resourceID}

	// Determine the route default first. A payload selector may refine it after
	// response/request/DB fields have been assembled.
	eventType := DetermineEventType(evt.Method, match.RouteCfg, match.ResourceCfg)

	// Build base payload from YAML columns/lookups (no objects yet).
	basePayload, err := BuildPayloadFromYAML(c.db, WriteParams{
		EventType:     eventType,
		AggregateType: resourceName,
		AggregateID:   resourceID,
		RequestEvent:  evt,
		ResourceCfg:   match.ResourceCfg,
		RouteCfg:      match.RouteCfg,
		ContextVars:   contextVars,
	})
	if err != nil {
		return fmt.Errorf("build declarative payload: %w", err)
	}
	selectorPayload := EventSelectorPayload(
		match.RouteCfg,
		evt.RequestBody,
		evt.ResponseBody,
		basePayload,
	)
	eventType = DetermineEventTypeFromPayload(evt.Method, match.RouteCfg, match.ResourceCfg, selectorPayload)

	// Apply the builder named by YAML (adds complex aggregations like members/cards/phases).
	enrichedPayload := basePayload
	if builderName := match.ResourceCfg.Payload.Builder; builderName != "" {
		var err error
		enrichedPayload, err = builder.Build(ctx, c.builderCtx, builderName, resourceID, eventType, basePayload)
		if err != nil {
			return fmt.Errorf("build payload: %w", err)
		}
	}

	finalPayload := enrichedPayload
	ApplyFinalPayloadConfig(finalPayload, match.ResourceCfg, match.RouteCfg)
	var objectVersion int64
	switch resourceName {
	case "requirement", "mission", "project", "resourcePoolBusinessPermission":
		// Keep personnel snapshot revisions before the wire timestamps are rounded to seconds.
		objectVersion = aggregateVersionForRoute(finalPayload, evt.CompletedAt, match.RouteCfg)
	}
	normalizePayloadValues(finalPayload)
	if match.ResourceCfg.Payload.Builder == "activity" {
		delete(finalPayload, "_requestBody")
		delete(finalPayload, "_responseBody")
		delete(finalPayload, "_resource")
	}

	// Write to outbox.
	objectID := resourceID
	if field := match.ResourceCfg.ObjectIDField; field != "" {
		if configuredID := nonEmptyString(finalPayload[field]); configuredID != "" {
			objectID = configuredID
		}
	}
	aggregateID := resourceID
	if field := match.ResourceCfg.AggregateIDField; field != "" {
		if configuredID := nonEmptyString(finalPayload[field]); configuredID != "" {
			aggregateID = configuredID
		}
	}
	params := WriteParams{
		EventType:     eventType,
		AggregateType: match.ResourceCfg.AggregateType,
		AggregateID:   aggregateID,
		ObjectType:    match.ResourceCfg.ObjectType,
		ObjectID:      objectID,
		ObjectVersion: objectVersion,
		DedupeKey:     activityDedupeKey(evt, eventType, objectID),
		RequestEvent:  evt,
		ResourceCfg:   match.ResourceCfg,
		RouteCfg:      match.RouteCfg,
		Payload:       finalPayload,
		ContextVars:   contextVars,
		Lane:          lane,
	}
	if err := c.outbox.WriteWithPayload(ctx, params); err != nil {
		return fmt.Errorf("write outbox: %w", err)
	}

	// Handle emitChildren.
	if emitChildren {
		if err := c.children.Process(ctx, params); err != nil {
			return fmt.Errorf("emit children: %w", err)
		}
	}

	return nil
}

func (c *Consumer) routeChangedDuringRequest(
	evt model.RequestEvent,
	match *topology.RouteMatch,
	resourceID string,
) bool {
	column := match.RouteCfg.ChangedAt
	if column == "" || evt.CreatedAt.IsZero() || evt.CompletedAt.IsZero() {
		return true
	}
	var count int64
	err := c.db.Table(match.ResourceCfg.Table).
		Where("id = ?", resourceID).
		Where(column+" BETWEEN ? AND ?", evt.CreatedAt, evt.CompletedAt).
		Count(&count).Error
	return err == nil && count > 0
}

func normalizePayloadValues(value any) any {
	switch typed := value.(type) {
	case time.Time:
		return typed.UTC().Unix()
	case map[string]any:
		for key, item := range typed {
			typed[key] = normalizePayloadValues(item)
		}
		return typed
	case []any:
		for i, item := range typed {
			typed[i] = normalizePayloadValues(item)
		}
		return typed
	case []map[string]any:
		for i, item := range typed {
			typed[i] = normalizePayloadValues(item).(map[string]any)
		}
		return typed
	default:
		return value
	}
}

func (c *Consumer) enqueueRetry(requestEventID int64, processErr error) error {
	maxRetries := c.retryMax
	if maxRetries <= 0 {
		maxRetries = 5
	}
	item := model.RetryQueue{}
	result := c.db.
		Where("request_event_id = ? AND env = ?", requestEventID, c.env).
		Attrs(model.RetryQueue{
			ErrorMsg:    processErr.Error(),
			RetryCount:  0,
			MaxRetries:  maxRetries,
			NextRetryAt: time.Now().Add(10 * time.Second),
			CreatedAt:   time.Now(),
		}).
		FirstOrCreate(&item, model.RetryQueue{
			RequestEventID: requestEventID,
			Env:            c.env,
		})
	return result.Error
}

// getOffset returns the current consumer offset for a (resource, group, env).
func (c *Consumer) getOffset(resource, groupName string) (int64, error) {
	var offset model.ConsumerOffset
	err := c.db.
		Where("resource = ? AND group_name = ? AND env = ?", resource, groupName, c.env).
		First(&offset).Error

	if err == gorm.ErrRecordNotFound {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return offset.OffsetID, nil
}

// updateOffset updates the consumer offset for a (resource, group, env).
func (c *Consumer) updateOffset(resource, groupName string, offsetID int64) error {
	now := time.Now()
	return c.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "group_name"}, {Name: "resource"}, {Name: "env"}},
		DoUpdates: clause.Assignments(map[string]any{
			"offset_id":  gorm.Expr("GREATEST(consumer_offsets.offset_id, EXCLUDED.offset_id)"),
			"updated_at": now,
		}),
	}).Create(&model.ConsumerOffset{
		GroupName: groupName,
		Resource:  resource,
		Env:       c.env,
		OffsetID:  offsetID,
		UpdatedAt: now,
	}).Error
}

func activityDedupeKey(evt model.RequestEvent, eventType, objectID string) string {
	operationID := evt.OperationID
	if operationID == "" {
		operationID = evt.RequestID
	}
	if operationID == "" || objectID == "" || eventType == "" {
		return ""
	}
	return operationID + ":activity:" + objectID + ":" + eventType
}
