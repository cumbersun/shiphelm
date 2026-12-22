package taskprogress

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"gateai_aicp/apps/backend/internal/metrics"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type bugTriggerRow struct {
	ID           string
	BugID        string
	EventPayload []byte
	Traceparent  string
	Attempts     int
}

// BugTriggerWorker only consumes committed durable rows. It never accepts an
// in-memory event or shares the strict work-item topic.
type BugTriggerWorker struct {
	db        *gorm.DB
	publisher TriggerPublisher
	timeout   time.Duration
	start     sync.Once
	stop      sync.Once
	cancel    context.CancelFunc
	done      chan struct{}
}

func NewBugTriggerWorker(db *gorm.DB, publisher TriggerPublisher, timeout time.Duration) *BugTriggerWorker {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return &BugTriggerWorker{db: db, publisher: publisher, timeout: timeout, done: make(chan struct{})}
}

func (w *BugTriggerWorker) Start() {
	if w == nil || w.db == nil || w.publisher == nil {
		return
	}
	w.start.Do(func() {
		ctx, cancel := context.WithCancel(context.Background())
		w.cancel = cancel
		go func() {
			defer close(w.done)
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			for {
				for i := 0; i < 50 && ctx.Err() == nil; i++ {
					worked, err := w.ProcessOnce(ctx)
					if err != nil && ctx.Err() == nil {
						log.Printf("BugProgress trigger delivery: %v", err)
					}
					if err != nil || !worked {
						break
					}
				}
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				}
			}
		}()
	})
}

func (w *BugTriggerWorker) Stop(ctx context.Context) error {
	if w == nil {
		return nil
	}
	if w.cancel != nil {
		w.stop.Do(w.cancel)
		select {
		case <-w.done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if w.publisher != nil {
		return w.publisher.Close()
	}
	return nil
}

func (w *BugTriggerWorker) ProcessOnce(ctx context.Context) (bool, error) {
	if w == nil || w.db == nil || w.publisher == nil {
		return false, ErrNotConfigured
	}
	started := time.Now()
	ctx, cancel := context.WithTimeout(ctx, w.timeout)
	defer cancel()
	var row bugTriggerRow
	owner := uuid.NewString()
	err := w.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Raw(`SELECT id::text,bug_id::text,event_payload,traceparent,attempts FROM bug_progress_trigger_outbox
			WHERE available_at<=NOW() AND (locked_until IS NULL OR locked_until<NOW())
			ORDER BY created_at,id LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&row).Error; err != nil {
			return err
		}
		if row.ID == "" {
			return nil
		}
		return tx.Exec(`UPDATE bug_progress_trigger_outbox SET state='RUNNING',attempts=attempts+1,locked_by=?,
			locked_until=NOW()+(? * INTERVAL '1 second'),updated_at=NOW() WHERE id=?::uuid`, owner, int(w.timeout.Seconds())+30, row.ID).Error
	})
	if err != nil || row.ID == "" {
		if err != nil {
			metrics.ObserveBugDelivery("trigger", "claim_failed", time.Since(started))
		}
		return false, err
	}
	outcome := "failed"
	defer func() { metrics.ObserveBugDelivery("trigger", outcome, time.Since(started)) }()
	if err := w.publisher.Publish(ctx, []byte(row.BugID), row.EventPayload, row.Traceparent); err != nil {
		// A cancelled write leaves the lease for the next worker to recover.
		update := w.db.WithContext(ctx).Exec(`UPDATE bug_progress_trigger_outbox SET state='FAILED_RETRYABLE',
			available_at=NOW()+(? * INTERVAL '1 second'),last_error=?,locked_by=NULL,locked_until=NULL,updated_at=NOW()
			WHERE id=?::uuid AND locked_by=?`, 1<<min(row.Attempts, 8), deliveryError(err), row.ID, owner)
		if update.Error == nil {
			outcome = "retry"
			if update.RowsAffected != 1 {
				outcome = "lease_lost"
			}
		}
		return true, errors.Join(err, update.Error)
	}
	result := w.db.WithContext(ctx).Exec(`DELETE FROM bug_progress_trigger_outbox WHERE id=?::uuid AND locked_by=?`, row.ID, owner)
	if result.Error != nil {
		return true, result.Error
	}
	if result.RowsAffected != 1 {
		outcome = "lease_lost"
		return true, fmt.Errorf("bug trigger %s lost its lease", row.ID)
	}
	outcome = "published"
	return true, nil
}
