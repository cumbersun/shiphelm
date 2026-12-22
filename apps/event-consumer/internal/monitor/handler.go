package monitor

import (
	"encoding/json"
	"net/http"
	"sort"
	"time"

	"gateai_aicp/apps/event-consumer/internal/topology"

	"gorm.io/gorm"
)

// Handler serves the local event-consumer dashboard and its read-only API.
type Handler struct {
	db                *gorm.DB
	topology          *topology.Topology
	env               string
	dispatcherEnabled bool
	webhookURL        string
	startedAt         time.Time
}

// NewHandler creates a local monitoring handler.
func NewHandler(
	db *gorm.DB,
	t *topology.Topology,
	env string,
	dispatcherEnabled bool,
	webhookURL string,
) *Handler {
	return &Handler{
		db:                db,
		topology:          t,
		env:               env,
		dispatcherEnabled: dispatcherEnabled,
		webhookURL:        webhookURL,
		startedAt:         time.Now(),
	}
}

// Dashboard renders the embedded monitoring page.
func (h *Handler) Dashboard(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(dashboardHTML))
}

// Summary returns a snapshot of consumer progress and recent events.
func (h *Handler) Summary(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	summary, err := h.loadSummary(r)
	if err != nil {
		http.Error(w, "load monitor summary: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(summary)
}

type summaryResponse struct {
	Environment       string           `json:"environment"`
	DispatcherEnabled bool             `json:"dispatcherEnabled"`
	WebhookURL        string           `json:"webhookUrl"`
	StartedAt         time.Time        `json:"startedAt"`
	ServerTime        time.Time        `json:"serverTime"`
	Input             inputSummary     `json:"input"`
	Outbox            map[string]int64 `json:"outbox"`
	RetryQueue        int64            `json:"retryQueue"`
	Offsets           []offsetSummary  `json:"offsets"`
	RecentEvents      []recentOutbox   `json:"recentEvents"`
	RecentRetries     []recentRetry    `json:"recentRetries"`
}

type inputSummary struct {
	Total    int64 `json:"total"`
	LatestID int64 `json:"latestId"`
}

type offsetSummary struct {
	Resource  string    `json:"resource"`
	Group     string    `json:"group"`
	OffsetID  int64     `json:"offsetId"`
	Backlog   int64     `json:"backlog"`
	UpdatedAt time.Time `json:"updatedAt,omitempty"`
}

type offsetRow struct {
	Resource  string
	GroupName string
	OffsetID  int64
	UpdatedAt time.Time
}

type statusCount struct {
	Status string
	Count  int64
}

type recentOutbox struct {
	EventID        string     `json:"eventId"`
	RequestEventID *int64     `json:"requestEventId,omitempty"`
	EventType      string     `json:"eventType"`
	AggregateType  string     `json:"aggregateType"`
	AggregateID    string     `json:"aggregateId"`
	Status         string     `json:"status"`
	Lane           string     `json:"lane"`
	RetryCount     int        `json:"retryCount"`
	LastError      string     `json:"lastError"`
	CreatedAt      time.Time  `json:"createdAt"`
	DispatchedAt   *time.Time `json:"dispatchedAt,omitempty"`
	NextRetryAt    *time.Time `json:"nextRetryAt,omitempty"`
}

type recentRetry struct {
	ID             int64     `json:"id"`
	RequestEventID int64     `json:"requestEventId"`
	Method         string    `json:"method"`
	Path           string    `json:"path"`
	ErrorMsg       string    `json:"error"`
	RetryCount     int       `json:"retryCount"`
	MaxRetries     int       `json:"maxRetries"`
	NextRetryAt    time.Time `json:"nextRetryAt"`
}

func (h *Handler) loadSummary(r *http.Request) (*summaryResponse, error) {
	ctx := r.Context()
	result := &summaryResponse{
		Environment:       h.env,
		DispatcherEnabled: h.dispatcherEnabled,
		WebhookURL:        h.webhookURL,
		StartedAt:         h.startedAt,
		ServerTime:        time.Now(),
		Outbox: map[string]int64{
			"pending":    0,
			"dispatched": 0,
			"failed":     0,
		},
		RecentEvents:  []recentOutbox{},
		RecentRetries: []recentRetry{},
	}

	if err := h.db.WithContext(ctx).Raw(
		`SELECT COUNT(*) AS total, COALESCE(MAX(id), 0) AS latest_id
		 FROM request_events WHERE env = ?`,
		h.env,
	).Scan(&result.Input).Error; err != nil {
		return nil, err
	}

	var counts []statusCount
	if err := h.db.WithContext(ctx).Raw(
		`SELECT status, COUNT(*) AS count
		 FROM nexus_outbox
		 WHERE payload->'source'->>'environment' = ?
		 GROUP BY status`,
		h.env,
	).Scan(&counts).Error; err != nil {
		return nil, err
	}
	for _, count := range counts {
		result.Outbox[count.Status] = count.Count
	}

	if err := h.db.WithContext(ctx).Table("retry_queue").
		Where("env = ?", h.env).
		Count(&result.RetryQueue).Error; err != nil {
		return nil, err
	}

	var offsetRows []offsetRow
	if err := h.db.WithContext(ctx).Table("consumer_offsets").
		Select("resource, group_name, offset_id, updated_at").
		Where("env = ?", h.env).
		Scan(&offsetRows).Error; err != nil {
		return nil, err
	}
	offsetByResource := make(map[string]offsetRow, len(offsetRows))
	for _, row := range offsetRows {
		offsetByResource[row.Resource] = row
	}
	resourceNames := make([]string, 0, len(h.topology.Resources))
	for name := range h.topology.Resources {
		resourceNames = append(resourceNames, name)
	}
	sort.Strings(resourceNames)
	for _, name := range resourceNames {
		row := offsetByResource[name]
		group := h.topology.Resources[name].Group
		backlog := result.Input.LatestID - row.OffsetID
		if backlog < 0 {
			backlog = 0
		}
		result.Offsets = append(result.Offsets, offsetSummary{
			Resource:  name,
			Group:     group,
			OffsetID:  row.OffsetID,
			Backlog:   backlog,
			UpdatedAt: row.UpdatedAt,
		})
	}

	if err := h.db.WithContext(ctx).Raw(
		`SELECT event_id, request_event_id, event_type, aggregate_type, aggregate_id, status, lane,
		        retry_count, last_error, created_at, dispatched_at, next_retry_at
		 FROM nexus_outbox
		 WHERE payload->'source'->>'environment' = ?
		 ORDER BY created_at DESC
		 LIMIT 50`,
		h.env,
	).Scan(&result.RecentEvents).Error; err != nil {
		return nil, err
	}

	if err := h.db.WithContext(ctx).Raw(
		`SELECT rq.id, rq.request_event_id, re.method, re.path, rq.error_msg,
		        rq.retry_count, rq.max_retries, rq.next_retry_at
		 FROM retry_queue rq
		 JOIN request_events re ON re.id = rq.request_event_id
		 WHERE rq.env = ?
		 ORDER BY rq.created_at DESC
		 LIMIT 20`,
		h.env,
	).Scan(&result.RecentRetries).Error; err != nil {
		return nil, err
	}

	return result, nil
}
