package dispatcher

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"gateai_aicp/apps/event-consumer/internal/config"
	"gateai_aicp/apps/event-consumer/internal/contract"
	"gateai_aicp/apps/event-consumer/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const webhookMetricsWindow = time.Minute

type webhookLatencyMetrics struct {
	mu          sync.Mutex
	windowStart time.Time
	requests    int
	successes   int
	failures    int
	samples     []time.Duration
	nextSample  int
}

func (m *webhookLatencyMetrics) record(duration time.Duration, success bool) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.windowStart.IsZero() {
		m.windowStart = time.Now()
	}
	m.requests++
	if success {
		m.successes++
	} else {
		m.failures++
	}
	const maxSamples = 10000
	if len(m.samples) < maxSamples {
		m.samples = append(m.samples, duration)
		return
	}
	m.samples[m.nextSample] = duration
	m.nextSample = (m.nextSample + 1) % maxSamples
}

func (m *webhookLatencyMetrics) snapshotIfDue(now time.Time, interval time.Duration) (webhookLatencySnapshot, bool) {
	if m == nil {
		return webhookLatencySnapshot{}, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.windowStart.IsZero() {
		m.windowStart = now
		return webhookLatencySnapshot{}, false
	}
	if now.Sub(m.windowStart) < interval || m.requests == 0 {
		return webhookLatencySnapshot{}, false
	}
	snapshot := webhookLatencySnapshot{
		Window:    now.Sub(m.windowStart),
		Requests:  m.requests,
		Successes: m.successes,
		Failures:  m.failures,
		Samples:   append([]time.Duration(nil), m.samples...),
	}
	m.windowStart = now
	m.requests = 0
	m.successes = 0
	m.failures = 0
	m.samples = m.samples[:0]
	m.nextSample = 0
	return snapshot, true
}

type webhookLatencySnapshot struct {
	Window    time.Duration
	Requests  int
	Successes int
	Failures  int
	Samples   []time.Duration
}

func (s webhookLatencySnapshot) summary() (min, avg, p50, p95, p99, max time.Duration) {
	if len(s.Samples) == 0 {
		return
	}
	samples := append([]time.Duration(nil), s.Samples...)
	sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
	min, max = samples[0], samples[len(samples)-1]
	var total time.Duration
	for _, sample := range samples {
		total += sample
	}
	avg = total / time.Duration(len(samples))
	p50 = percentileDuration(samples, 50)
	p95 = percentileDuration(samples, 95)
	p99 = percentileDuration(samples, 99)
	return
}

func percentileDuration(sorted []time.Duration, percentile int) time.Duration {
	if len(sorted) == 0 {
		return 0
	}
	index := (percentile*len(sorted)+99)/100 - 1
	if index < 0 {
		index = 0
	}
	if index >= len(sorted) {
		index = len(sorted) - 1
	}
	return sorted[index]
}

// Dispatcher reads pending events from nexus_outbox and sends them to Nexus via HTTP.
type Dispatcher struct {
	db              *gorm.DB
	cfg             config.DispatcherConfig
	client          *http.Client
	env             string
	backfillLimiter *intervalLimiter
	latencyMetrics  webhookLatencyMetrics
}

// New creates a new Dispatcher.
func New(db *gorm.DB, cfg config.Config) *Dispatcher {
	backfillInterval := time.Duration(cfg.Dispatcher.BackfillIntervalMs) * time.Millisecond
	if backfillInterval <= 0 {
		backfillInterval = contract.DefaultPermissionBackfillInterval
	}
	return &Dispatcher{
		db:  db,
		cfg: cfg.Dispatcher,
		client: &http.Client{
			Timeout: cfg.Dispatcher.HTTPTimeout(),
		},
		env:             cfg.Worker.Env,
		latencyMetrics:  webhookLatencyMetrics{windowStart: time.Now()},
		backfillLimiter: newIntervalLimiter(backfillInterval),
	}
}

// Run starts the dispatch loop and emits one-minute webhook latency summaries.
func (d *Dispatcher) Run(ctx context.Context) {
	ticker := time.NewTicker(1 * time.Second)
	metricsTicker := time.NewTicker(webhookMetricsWindow)
	defer ticker.Stop()
	defer metricsTicker.Stop()

	log.Printf("dispatcher started (webhook=%s, timeout=%s, backfillInterval=%s)",
		d.cfg.WebhookUrl, d.cfg.HTTPTimeout(), d.backfillLimiter.interval)

	for {
		select {
		case <-ctx.Done():
			d.logLatencyMetrics(time.Now())
			log.Println("dispatcher stopped")
			return
		case <-ticker.C:
			d.dispatchBatch(ctx)
		case now := <-metricsTicker.C:
			d.logLatencyMetrics(now)
		}
	}
}

func (d *Dispatcher) logLatencyMetrics(now time.Time) {
	snapshot, ok := d.latencyMetrics.snapshotIfDue(now, webhookMetricsWindow)
	if !ok {
		return
	}
	min, avg, p50, p95, p99, max := snapshot.summary()
	log.Printf("webhook latency metrics window=%s requests=%d successes=%d failures=%d min=%s avg=%s p50=%s p95=%s p99=%s max=%s samples=%d",
		snapshot.Window.Round(time.Millisecond), snapshot.Requests, snapshot.Successes, snapshot.Failures,
		min.Round(time.Millisecond), avg.Round(time.Millisecond), p50.Round(time.Millisecond),
		p95.Round(time.Millisecond), p99.Round(time.Millisecond), max.Round(time.Millisecond), len(snapshot.Samples))
}

func (d *Dispatcher) recordWebhookResult(startedAt time.Time, err error) {
	d.latencyMetrics.record(time.Since(startedAt), err == nil)
}

func (d *Dispatcher) dispatchBatch(ctx context.Context) {
	// Realtime events keep their existing throughput and are never queued
	// behind a large permission reconciliation batch.
	events, err := d.claimBatch(ctx, 50, false)
	if err != nil {
		log.Printf("query nexus_outbox: %v", err)
		return
	}
	if len(events) > 0 {
		d.dispatchClaimed(ctx, events)
	}

	// Claim only one backfill record per tick. The interval limiter provides a
	// second guard when dispatch ticks or concurrent callers overlap.
	backfillEvents, err := d.claimBatch(ctx, 1, true)
	if err != nil {
		log.Printf("query backfill nexus_outbox: %v", err)
		return
	}
	if len(backfillEvents) > 0 {
		d.dispatchClaimed(ctx, backfillEvents)
	}
}

func (d *Dispatcher) dispatchClaimed(ctx context.Context, events []model.NexusOutbox) {
	dispatchEvents(events, d.cfg.DispatchConcurrency(), func(evt model.NexusOutbox) {
		startedAt := time.Now()
		err := d.sendEvent(ctx, evt)
		d.recordWebhookResult(startedAt, err)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Printf("dispatch event %s: %v", evt.EventID, err)
			d.handleFailure(evt, err)
		}
	})
}

// dispatchEvents preserves ordering for one aggregate and for all events
// derived from the same request. The latter keeps parent events ahead of their
// emitted children (for example bug.created before work_item.created), while
// still allowing unrelated requests to make progress independently.
func dispatchEvents(events []model.NexusOutbox, maxConcurrency int, dispatch func(model.NexusOutbox)) {
	groups := groupEventsByAggregate(events)
	if len(groups) == 0 {
		return
	}
	if maxConcurrency <= 0 {
		maxConcurrency = 1
	}
	if maxConcurrency > len(groups) {
		maxConcurrency = len(groups)
	}

	jobs := make(chan []model.NexusOutbox)
	var workers sync.WaitGroup
	workers.Add(maxConcurrency)
	for range maxConcurrency {
		go func() {
			defer workers.Done()
			for group := range jobs {
				for _, evt := range group {
					dispatch(evt)
				}
			}
		}()
	}
	for _, group := range groups {
		jobs <- group
	}
	close(jobs)
	workers.Wait()
}

func groupEventsByAggregate(events []model.NexusOutbox) [][]model.NexusOutbox {
	parents := make([]int, len(events))
	for i := range parents {
		parents[i] = i
	}
	var find func(int) int
	find = func(index int) int {
		if parents[index] != index {
			parents[index] = find(parents[index])
		}
		return parents[index]
	}
	union := func(left, right int) {
		leftRoot, rightRoot := find(left), find(right)
		if leftRoot == rightRoot {
			return
		}
		if leftRoot < rightRoot {
			parents[rightRoot] = leftRoot
		} else {
			parents[leftRoot] = rightRoot
		}
	}

	aggregates := make(map[string]int, len(events))
	requests := make(map[int64]int, len(events))
	for index, evt := range events {
		if evt.AggregateType != "" && evt.AggregateID != "" {
			key := evt.AggregateType + "\x00" + evt.AggregateID
			if previous, ok := aggregates[key]; ok {
				union(index, previous)
			} else {
				aggregates[key] = index
			}
		}
		if evt.RequestEventID != nil && *evt.RequestEventID > 0 {
			if previous, ok := requests[*evt.RequestEventID]; ok {
				union(index, previous)
			} else {
				requests[*evt.RequestEventID] = index
			}
		}
	}

	groups := make([][]model.NexusOutbox, 0, len(events))
	groupIndexes := make(map[int]int, len(events))
	for index, evt := range events {
		root := find(index)
		groupIndex, ok := groupIndexes[root]
		if !ok {
			groupIndex = len(groups)
			groupIndexes[root] = groupIndex
			groups = append(groups, nil)
		}
		groups[groupIndex] = append(groups[groupIndex], evt)
	}
	return groups
}

func maxAggregateDepth(events []model.NexusOutbox) int {
	maxDepth := 0
	for _, group := range groupEventsByAggregate(events) {
		if len(group) > maxDepth {
			maxDepth = len(group)
		}
	}
	return maxDepth
}

func (d *Dispatcher) claimBatch(ctx context.Context, limit int, backfill bool) ([]model.NexusOutbox, error) {
	var events []model.NexusOutbox
	err := d.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		query := tx.
			Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("status = 'pending' AND available_at <= NOW() AND (next_retry_at IS NULL OR next_retry_at <= NOW())")
		if backfill {
			query = query.Where("lane = ?", string(contract.PermissionBackfillLane))
		} else {
			query = query.Where("lane <> ?", string(contract.PermissionBackfillLane))
		}
		if err := query.
			Order("created_at ASC").
			Order("id ASC").
			Limit(limit).
			Find(&events).Error; err != nil {
			return err
		}
		if len(events) == 0 {
			return nil
		}
		ids := make([]int64, len(events))
		for i := range events {
			ids[i] = events[i].ID
		}
		leaseUntil := time.Now().Add(time.Duration(maxAggregateDepth(events))*d.cfg.HTTPTimeout() + 5*time.Second)
		return tx.Model(&model.NexusOutbox{}).
			Where("id IN ?", ids).
			Update("available_at", leaseUntil).Error
	})
	return events, err
}

func (d *Dispatcher) sendEvent(ctx context.Context, evt model.NexusOutbox) error {
	if evt.Lane == string(contract.PermissionBackfillLane) {
		if err := d.backfillLimiter.Wait(ctx); err != nil {
			return err
		}
	}
	log.Printf("dispatching Nexus webhook: outbox_id=%d event_id=%s event_type=%s aggregate_type=%s aggregate_id=%s lane=%s url=%s payload_bytes=%d", evt.ID, evt.EventID, evt.EventType, evt.AggregateType, evt.AggregateID, evt.Lane, d.cfg.WebhookUrl, len(evt.Payload))
	req, err := http.NewRequestWithContext(ctx, "POST", d.cfg.WebhookUrl, bytes.NewReader([]byte(evt.Payload)))
	if err != nil {
		log.Printf("Nexus webhook request build failed: outbox_id=%d event_id=%s error=%v", evt.ID, evt.EventID, err)
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", d.cfg.APIKey)
	req.Header.Set("Authorization", d.cfg.Authorization)
	req.Header.Set("X-Event-Type", evt.EventType)
	req.Header.Set("X-Event-ID", evt.EventID)
	if evt.TraceID != "" {
		req.Header.Set("X-Trace-ID", evt.TraceID)
	}

	requestStartedAt := time.Now()
	resp, err := d.client.Do(req)
	requestDuration := time.Since(requestStartedAt)
	if err != nil {
		log.Printf("Nexus webhook request failed: outbox_id=%d event_id=%s duration=%s error=%v", evt.ID, evt.EventID, requestDuration.Round(time.Millisecond), err)
		return err
	}
	defer resp.Body.Close()

	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if readErr != nil {
		log.Printf("Nexus webhook response read failed: outbox_id=%d event_id=%s status=%d duration=%s error=%v", evt.ID, evt.EventID, resp.StatusCode, requestDuration.Round(time.Millisecond), readErr)
		return &httpError{statusCode: resp.StatusCode, body: "read response body: " + readErr.Error()}
	}
	log.Printf("Nexus webhook response: outbox_id=%d event_id=%s status=%d duration=%s response=%q", evt.ID, evt.EventID, resp.StatusCode, requestDuration.Round(time.Millisecond), strings.TrimSpace(string(body)))

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return d.db.Model(&model.NexusOutbox{}).
			Where("id = ?", evt.ID).
			Updates(map[string]any{
				"status":        "dispatched",
				"dispatched_at": time.Now(),
				"last_error":    "",
			}).Error
	}

	return &httpError{statusCode: resp.StatusCode, body: strings.TrimSpace(string(body))}
}

type intervalLimiter struct {
	mu       sync.Mutex
	interval time.Duration
	next     time.Time
	now      func() time.Time
}

func newIntervalLimiter(interval time.Duration) *intervalLimiter {
	return &intervalLimiter{interval: interval, now: time.Now}
}

func (l *intervalLimiter) Wait(ctx context.Context) error {
	delay := l.reserve()
	if delay <= 0 {
		return nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (l *intervalLimiter) reserve() time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	allowedAt := now
	if l.next.After(now) {
		allowedAt = l.next
	}
	l.next = allowedAt.Add(l.interval)
	return allowedAt.Sub(now)
}

func (d *Dispatcher) handleFailure(evt model.NexusOutbox, err error) {
	nextCount := evt.RetryCount + 1
	maxRetries := d.cfg.MaxRetries
	if maxRetries <= 0 {
		maxRetries = 5
	}
	if nextCount >= maxRetries {
		d.db.Model(&model.NexusOutbox{}).
			Where("id = ?", evt.ID).
			Updates(map[string]any{
				"status":      "failed",
				"retry_count": nextCount,
				"last_error":  err.Error(),
			})
		return
	}
	base := d.cfg.BackoffBaseSec
	if base <= 0 {
		base = 10
	}
	backoff := time.Duration(base*(1<<evt.RetryCount)) * time.Second
	nextRetryAt := time.Now().Add(backoff)
	d.db.Model(&model.NexusOutbox{}).
		Where("id = ?", evt.ID).
		Updates(map[string]any{
			"retry_count":   nextCount,
			"next_retry_at": nextRetryAt,
			"available_at":  nextRetryAt,
			"last_error":    err.Error(),
		})
}

type httpError struct {
	statusCode int
	body       string
}

func (e *httpError) Error() string {
	message := "http status " + fmt.Sprint(e.statusCode)
	if e.body != "" {
		message += ": " + e.body
	}
	return message
}
