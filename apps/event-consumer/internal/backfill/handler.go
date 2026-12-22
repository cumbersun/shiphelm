package backfill

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"gateai_aicp/apps/event-consumer/internal/consumer"
	"gateai_aicp/apps/event-consumer/internal/topology"

	"gorm.io/gorm"
)

// ReprocessRequest is the body for POST /internal/v1/backfill/reprocess.
type ReprocessRequest struct {
	Resource   string   `json:"resource"`
	Since      string   `json:"since,omitempty"`
	Until      string   `json:"until,omitempty"`
	EventTypes []string `json:"eventTypes,omitempty"`
	Dedup      *bool    `json:"dedup,omitempty"`
}

// ReprocessResult is the response.
type ReprocessResult struct {
	Resource  string `json:"resource"`
	Processed int    `json:"processed"`
	Skipped   int    `json:"skipped"`
}

// Handler provides HTTP handlers for backfill operations.
type Handler struct {
	db            *gorm.DB
	topology      *topology.Topology
	eventConsumer *consumer.Consumer
}

// NewHandler creates a new backfill handler.
func NewHandler(db *gorm.DB, t *topology.Topology, eventConsumer *consumer.Consumer) *Handler {
	return &Handler{db: db, topology: t, eventConsumer: eventConsumer}
}

// Reprocess handles POST /internal/v1/backfill/reprocess.
func (h *Handler) Reprocess(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req ReprocessRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	if req.Resource == "" {
		http.Error(w, "resource is required", http.StatusBadRequest)
		return
	}

	resCfg, ok := h.topology.Resources[req.Resource]
	if !ok {
		http.Error(w, "unknown resource: "+req.Resource, http.StatusBadRequest)
		return
	}

	// Parse time window.
	since := time.Time{}
	if req.Since != "" {
		var err error
		since, err = time.Parse(time.RFC3339, req.Since)
		if err != nil {
			http.Error(w, "invalid since: "+err.Error(), http.StatusBadRequest)
			return
		}
	}

	until := time.Now()
	if req.Until != "" {
		var err error
		until, err = time.Parse(time.RFC3339, req.Until)
		if err != nil {
			http.Error(w, "invalid until: "+err.Error(), http.StatusBadRequest)
			return
		}
	}

	dedup := true
	if req.Dedup != nil {
		dedup = *req.Dedup
	}

	result, err := h.reprocessResource(
		r.Context(),
		resCfg,
		req.Resource,
		since,
		until,
		req.EventTypes,
		dedup,
	)
	if err != nil {
		http.Error(w, "reprocess failed: "+err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result)
}

func (h *Handler) reprocessResource(
	ctx context.Context,
	resCfg *topology.ResourceConfig,
	name string,
	since, until time.Time,
	eventTypes []string,
	dedup bool,
) (*ReprocessResult, error) {
	updatedAt := resCfg.Backfill.UpdatedAt
	if updatedAt == "" {
		updatedAt = "updated_at"
	}

	var records []map[string]any
	err := h.db.Table(resCfg.Backfill.Table).
		Select("*").
		Where(updatedAt+" >= ? AND "+updatedAt+" < ?", since, until).
		Order(updatedAt + " ASC").
		Find(&records).Error
	if err != nil {
		return nil, err
	}

	processed := 0
	skipped := 0
	operation := selectOperation(eventTypes)
	eventType := resCfg.Events[operation]

	for _, record := range records {
		// Filter out deleted records.
		if status, ok := record["status"].(string); ok && status == "deleted" {
			skipped++
			continue
		}

		resourceID := toString(record["id"])
		if resourceID == "" {
			skipped++
			continue
		}

		// Dedup check.
		if dedup {
			var count int64
			h.db.Table("nexus_outbox").
				Where("aggregate_type = ? AND aggregate_id = ? AND lane = 'backfill' AND event_type = ?",
					resCfg.EntityType, resourceID, eventType).
				Count(&count)
			if count > 0 {
				skipped++
				continue
			}
		}

		if err := h.eventConsumer.ProcessRecord(ctx, name, record, operation, "backfill"); err != nil {
			return nil, fmt.Errorf("write %s %s: %w", name, resourceID, err)
		}
		processed++
	}

	return &ReprocessResult{
		Resource:  name,
		Processed: processed,
		Skipped:   skipped,
	}, nil
}

func selectOperation(eventTypes []string) string {
	for _, eventType := range eventTypes {
		switch eventType {
		case "updated", "deleted":
			return eventType
		case "created":
			return "created"
		}
	}
	return "created"
}
