package backfill

import (
	"context"
	"fmt"
	"log"
	"time"

	"gateai_aicp/apps/event-consumer/internal/config"
	"gateai_aicp/apps/event-consumer/internal/consumer"
	"gateai_aicp/apps/event-consumer/internal/model"
	"gateai_aicp/apps/event-consumer/internal/topology"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Scanner performs backfill by scanning business tables and writing missing events.
type Scanner struct {
	db       *gorm.DB
	topology *topology.Topology
	cfg      config.BackfillConfig
	env      string
	consumer *consumer.Consumer
}

// NewScanner creates a new backfill scanner.
func NewScanner(db *gorm.DB, t *topology.Topology, cfg config.Config, eventConsumer *consumer.Consumer) *Scanner {
	return &Scanner{
		db:       db,
		topology: t,
		cfg:      cfg.Backfill,
		env:      cfg.Worker.Env,
		consumer: eventConsumer,
	}
}

// Run starts the backfill scan loop (only runs if autoScan is enabled).
func (s *Scanner) Run(ctx context.Context) {
	if !s.cfg.IsAutoBackfillEnabled() {
		log.Println("backfill disabled (autoScan=false or since not configured)")
		return
	}

	ticker := time.NewTicker(s.cfg.PollInterval())
	defer ticker.Stop()

	since, _ := time.Parse(time.RFC3339, s.cfg.Since)
	log.Printf("backfill started (since=%s, window=%dm, interval=%ds)",
		s.cfg.Since, s.cfg.WindowMinutes, s.cfg.PollIntervalSec)

	for {
		select {
		case <-ctx.Done():
			log.Println("backfill stopped")
			return
		case <-ticker.C:
			s.scanOnce(ctx, since)
		}
	}
}

func (s *Scanner) scanOnce(ctx context.Context, since time.Time) {
	for resourceName, resCfg := range s.topology.Resources {
		if resCfg.Backfill.Enabled != nil && !*resCfg.Backfill.Enabled {
			continue
		}
		// Get last scan time from progress.
		var progress model.BackfillProgress
		err := s.db.Where("resource = ?", resourceName).First(&progress).Error
		lastScan := since
		if err == nil && !progress.LastScanAt.IsZero() {
			if progress.Status == "completed" {
				continue // Already fully backfilled.
			}
			lastScan = progress.LastScanAt
		}

		window := time.Duration(s.cfg.WindowMinutes) * time.Minute
		until := lastScan.Add(window)
		if until.After(time.Now()) {
			until = time.Now()
		}
		if !until.After(lastScan) {
			continue // Nothing to scan yet.
		}

		count, err := s.scanResource(ctx, resourceName, resCfg, lastScan, until)
		if err != nil {
			log.Printf("backfill %s [%s ~ %s]: %v", resourceName, lastScan, until, err)
			continue
		}

		// Update progress.
		s.db.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "resource"}},
			DoUpdates: clause.AssignmentColumns([]string{"last_scan_at", "status", "processed_count", "updated_at"}),
		}).Create(&model.BackfillProgress{
			Resource:       resourceName,
			LastScanAt:     until,
			Status:         "running",
			ProcessedCount: int64(count),
			UpdatedAt:      time.Now(),
		})

		if count > 0 {
			log.Printf("backfill %s: %d records scanned [%s ~ %s]", resourceName, count, lastScan, until)
		}
	}
}

func (s *Scanner) scanResource(ctx context.Context, name string, resCfg *topology.ResourceConfig, from, to time.Time) (int, error) {
	updatedAt := resCfg.Backfill.UpdatedAt
	if updatedAt == "" {
		updatedAt = "updated_at"
	}

	var records []map[string]any
	err := s.db.Table(resCfg.Backfill.Table).
		Select("*").
		Where(updatedAt+" >= ? AND "+updatedAt+" < ?", from, to).
		Order(updatedAt + " ASC").
		Find(&records).Error
	if err != nil {
		return 0, err
	}

	if len(records) == 0 {
		return 0, nil
	}

	// Filter out deleted records.
	var activeRecords []map[string]any
	for _, r := range records {
		if status, ok := r["status"].(string); ok && status == "deleted" {
			continue
		}
		activeRecords = append(activeRecords, r)
	}

	count := 0
	for _, record := range activeRecords {
		resourceID := toString(record["id"])
		if resourceID == "" {
			continue
		}

		// Compare with the newest event from either real-time or backfill.
		var existing model.NexusOutbox
		err := s.db.
			Where("aggregate_type = ? AND aggregate_id = ?", resCfg.EntityType, resourceID).
			Order("occurred_at DESC").
			First(&existing).Error
		operation := "created"
		if err == nil {
			recordUpdatedAt, ok := record[updatedAt].(time.Time)
			if !ok || !recordUpdatedAt.After(existing.OccurredAt) {
				continue
			}
			operation = "updated"
		} else if err != gorm.ErrRecordNotFound {
			return count, err
		}

		if err := s.consumer.ProcessRecord(ctx, name, record, operation, "backfill"); err != nil {
			return count, fmt.Errorf("write %s %s: %w", name, resourceID, err)
		}
		count++
	}

	return count, nil
}

func toString(v any) string {
	switch val := v.(type) {
	case string:
		return val
	case []byte:
		return string(val)
	case int:
		return fmt.Sprint(val)
	case int64:
		return fmt.Sprint(val)
	case uint64:
		return fmt.Sprint(val)
	default:
		return ""
	}
}
