package taskprogress

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/segmentio/kafka-go"
	"gorm.io/gorm"
)

type triggerOutboxRow struct {
	ID          string          `gorm:"column:id"`
	WorkspaceID string          `gorm:"column:workspace_id"`
	WorkItemID  string          `gorm:"column:work_item_id"`
	Payload     json.RawMessage `gorm:"column:event_payload"`
	Traceparent string          `gorm:"column:traceparent"`
	Attempts    int             `gorm:"column:attempts"`
	LockedBy    string          `gorm:"column:locked_by"`
}

type TriggerPublisher interface {
	Publish(context.Context, []byte, []byte, string) error
	Close() error
}

type KafkaTriggerPublisher struct {
	topic  string
	writer *kafka.Writer
}

func NewKafkaTriggerPublisher(brokers []string, topic string) (*KafkaTriggerPublisher, error) {
	if len(brokers) == 0 || strings.TrimSpace(topic) == "" {
		return nil, errors.New("TaskProgress Kafka brokers and topic are required")
	}
	return &KafkaTriggerPublisher{topic: strings.TrimSpace(topic), writer: &kafka.Writer{
		Addr: kafka.TCP(brokers...), Balancer: &kafka.Hash{}, RequiredAcks: kafka.RequireAll,
		Async: false, AllowAutoTopicCreation: false, BatchTimeout: 10 * time.Millisecond,
	}}, nil
}

func (publisher *KafkaTriggerPublisher) Publish(ctx context.Context, key, payload []byte, traceparent string) error {
	headers := []kafka.Header{}
	if strings.TrimSpace(traceparent) != "" {
		headers = append(headers, kafka.Header{Key: "traceparent", Value: []byte(strings.TrimSpace(traceparent))})
	}
	return publisher.writer.WriteMessages(ctx, kafka.Message{Topic: publisher.topic, Key: key, Value: payload, Headers: headers})
}

func (publisher *KafkaTriggerPublisher) Close() error {
	if publisher == nil || publisher.writer == nil {
		return nil
	}
	return publisher.writer.Close()
}

type TriggerWorker struct {
	db        *gorm.DB
	publisher TriggerPublisher
	timeout   time.Duration
	delivery  *asyncDelivery[triggerOutboxRow]
	close     sync.Once
	closeErr  error
}

func NewTriggerWorker(db *gorm.DB, publisher TriggerPublisher, timeout time.Duration, options ...DeliveryOptions) *TriggerWorker {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	worker := &TriggerWorker{db: db, publisher: publisher, timeout: timeout}
	worker.delivery = newAsyncDelivery(timeout, options, worker.publish, worker.storeFailure, worker.recoverBatch)
	return worker
}

func (worker *TriggerWorker) Start() {
	if worker == nil || worker.db == nil || worker.publisher == nil {
		return
	}
	worker.delivery.Start()
}

func (worker *TriggerWorker) publish(ctx context.Context, row triggerOutboxRow) error {
	return worker.publisher.Publish(ctx, []byte(triggerPartitionKey(row.WorkspaceID, row.WorkItemID)), row.Payload, row.Traceparent)
}

func (worker *TriggerWorker) storeFailure(ctx context.Context, row triggerOutboxRow, cause error) error {
	return worker.db.WithContext(ctx).Exec(`INSERT INTO task_progress_trigger_outbox
		(id, workspace_id, work_item_id, event_payload, traceparent, state, attempts, available_at, last_error, created_at, updated_at)
		VALUES (?::uuid, ?::uuid, ?::uuid, ?::jsonb, ?, 'FAILED_RETRYABLE', 0, NOW(), ?, NOW(), NOW())
		ON CONFLICT (id) DO NOTHING`, row.ID, row.WorkspaceID, row.WorkItemID, string(row.Payload), row.Traceparent, deliveryError(cause)).Error
}

func deliveryError(cause error) string {
	message := strings.ReplaceAll(cause.Error(), "\n", " ")
	if len(message) > 500 {
		message = message[:500]
	}
	return message
}

func (worker *TriggerWorker) recoverBatch(ctx context.Context) error {
	for i := 0; i < 50 && ctx.Err() == nil; i++ {
		attemptCtx, cancel := context.WithTimeout(ctx, worker.timeout)
		worked, err := worker.processOnce(attemptCtx)
		cancel()
		if err != nil || !worked {
			return err
		}
	}
	return ctx.Err()
}

func (worker *TriggerWorker) ProcessOnce(ctx context.Context) error {
	_, err := worker.processOnce(ctx)
	return err
}

func (worker *TriggerWorker) processOnce(ctx context.Context) (bool, error) {
	var row triggerOutboxRow
	owner := "backend-" + uuid.NewString()
	err := worker.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Raw(`SELECT id::text, workspace_id::text, work_item_id::text, event_payload, traceparent, attempts
			FROM task_progress_trigger_outbox WHERE state IN ('PENDING','FAILED_RETRYABLE','RUNNING') AND available_at <= NOW()
			AND (locked_until IS NULL OR locked_until < NOW()) ORDER BY created_at LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&row).Error; err != nil {
			return err
		}
		if row.ID == "" {
			return nil
		}
		return tx.Exec(`UPDATE task_progress_trigger_outbox SET state='RUNNING', attempts=attempts+1,
			locked_by=?, locked_until=NOW()+(? * INTERVAL '1 second'), updated_at=NOW() WHERE id=?::uuid`, owner, int(worker.timeout.Seconds())+30, row.ID).Error
	})
	if err != nil || row.ID == "" {
		return false, err
	}
	if err := worker.publish(ctx, row); err != nil {
		delay := 1 << min(row.Attempts, 8)
		if updateErr := worker.db.WithContext(ctx).Exec(`UPDATE task_progress_trigger_outbox SET state='FAILED_RETRYABLE',
			available_at=NOW()+(? * INTERVAL '1 second'), locked_by=NULL, locked_until=NULL, last_error=?, updated_at=NOW()
			WHERE id=?::uuid AND locked_by=?`, delay, deliveryError(err), row.ID, owner).Error; updateErr != nil {
			return true, errors.Join(err, updateErr)
		}
		return true, err
	}
	result := worker.db.WithContext(ctx).Exec(`DELETE FROM task_progress_trigger_outbox WHERE id=?::uuid AND locked_by=?`, row.ID, owner)
	if result.Error != nil {
		return true, result.Error
	}
	if result.RowsAffected != 1 {
		return true, fmt.Errorf("TaskProgress trigger outbox %s lost its lease", row.ID)
	}
	return true, nil
}

func triggerPartitionKey(workspaceID, workItemID string) string {
	return strings.TrimSpace(workspaceID) + ":" + strings.TrimSpace(workItemID)
}

func (worker *TriggerWorker) Stop(ctx context.Context) error {
	if worker == nil || worker.publisher == nil {
		return nil
	}
	err := worker.delivery.Stop(ctx)
	select {
	case <-worker.delivery.done:
		worker.close.Do(func() { worker.closeErr = worker.publisher.Close() })
		return errors.Join(err, worker.closeErr)
	default:
		return err
	}
}
