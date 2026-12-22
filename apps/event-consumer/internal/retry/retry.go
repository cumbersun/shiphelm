package retry

import (
	"context"
	"log"
	"time"

	"gateai_aicp/apps/event-consumer/internal/model"

	"gorm.io/gorm"
)

type EventProcessor interface {
	ProcessEvent(context.Context, model.RequestEvent) error
}

// Retrier reads failed transformations from retry_queue and retries them.
type Retrier struct {
	db        *gorm.DB
	env       string
	processor EventProcessor
}

// New creates a new Retrier.
func New(db *gorm.DB, env string, processor EventProcessor) *Retrier {
	return &Retrier{db: db, env: env, processor: processor}
}

// Run starts the retry loop.
func (r *Retrier) Run(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()

	log.Println("retrier started")

	for {
		select {
		case <-ctx.Done():
			log.Println("retrier stopped")
			return
		case <-ticker.C:
			r.processBatch(ctx)
		}
	}
}

func (r *Retrier) processBatch(ctx context.Context) {
	var items []model.RetryQueue
	err := r.db.
		Where("env = ? AND next_retry_at <= NOW() AND retry_count < max_retries", r.env).
		Order("created_at ASC").
		Limit(50).
		Find(&items).Error

	if err != nil {
		log.Printf("query retry_queue: %v", err)
		return
	}

	if len(items) == 0 {
		return
	}

	for _, item := range items {
		maxRetries := item.MaxRetries
		if maxRetries <= 0 {
			maxRetries = 5
		}
		var event model.RequestEvent
		if err := r.db.
			Where("id = ? AND env = ?", item.RequestEventID, r.env).
			First(&event).Error; err != nil {
			log.Printf("retry item %d: request event %d unavailable: %v", item.ID, item.RequestEventID, err)
			r.db.Delete(&model.RetryQueue{}, item.ID)
			continue
		}

		if err := r.processor.ProcessEvent(ctx, event); err == nil {
			r.db.Delete(&model.RetryQueue{}, item.ID)
			log.Printf("retry item %d succeeded", item.ID)
			continue
		} else {
			nextCount := item.RetryCount + 1
			if nextCount >= maxRetries {
				log.Printf("retry item %d exhausted after %d attempts: %v", item.ID, nextCount, err)
				r.db.Delete(&model.RetryQueue{}, item.ID)
				continue
			}
			backoff := time.Duration(10*(1<<item.RetryCount)) * time.Second
			r.db.Model(&model.RetryQueue{}).
				Where("id = ?", item.ID).
				Updates(map[string]any{
					"error_msg":     err.Error(),
					"retry_count":   nextCount,
					"next_retry_at": time.Now().Add(backoff),
				})
			log.Printf("retry item %d failed (attempt %d/%d): %v", item.ID, nextCount, maxRetries, err)
		}
	}
}
