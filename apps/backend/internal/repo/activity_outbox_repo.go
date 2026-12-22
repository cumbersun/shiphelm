package repo

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

var (
	ErrActivityOutboxNotFound                = errors.New("activity outbox item not found")
	ErrActivityOutboxRepositoryNotConfigured = errors.New("activity outbox repository is not configured")
)

const (
	ActivityOutboxStatusPending    = "pending"
	ActivityOutboxStatusProcessing = "processing"
	ActivityOutboxStatusDone       = "done"
	ActivityOutboxStatusFailed     = "failed"
)

type ActivityOutboxRecord struct {
	ID           string          `json:"id"`
	OperationID  string          `json:"operationId"`
	EventPayload json.RawMessage `json:"eventPayload"`
	Status       string          `json:"status"`
	RetryCount   int             `json:"retryCount"`
	NextRetryAt  time.Time       `json:"nextRetryAt"`
	LastError    string          `json:"lastError,omitempty"`
	CreatedAt    time.Time       `json:"createdAt"`
	UpdatedAt    time.Time       `json:"updatedAt"`
}

type CreateActivityOutboxInput struct {
	OperationID  string
	EventPayload json.RawMessage
}

type ActivityOutboxRepository interface {
	Create(ctx context.Context, input CreateActivityOutboxInput) (ActivityOutboxRecord, error)
	CreateInTx(ctx context.Context, tx *gorm.DB, input CreateActivityOutboxInput) (ActivityOutboxRecord, error)
	FetchPending(ctx context.Context, limit int, now time.Time) ([]ActivityOutboxRecord, error)
	MarkProcessing(ctx context.Context, id string) error
	MarkDone(ctx context.Context, id string) error
	MarkFailed(ctx context.Context, id string, lastErr error, nextRetryAt time.Time, finalFail bool) error
}

type activityOutboxRow struct {
	ID           string    `gorm:"column:id" db:"id"`
	OperationID  string    `gorm:"column:operation_id" db:"operation_id"`
	EventPayload JSONBytes `gorm:"column:event_payload" db:"event_payload"`
	Status       string    `gorm:"column:status" db:"status"`
	RetryCount   int       `gorm:"column:retry_count" db:"retry_count"`
	NextRetryAt  time.Time `gorm:"column:next_retry_at" db:"next_retry_at"`
	LastError    *string   `gorm:"column:last_error" db:"last_error"`
	CreatedAt    time.Time `gorm:"column:created_at" db:"created_at"`
	UpdatedAt    time.Time `gorm:"column:updated_at" db:"updated_at"`
}

func (activityOutboxRow) TableName() string {
	return "activity_outbox"
}

func (r activityOutboxRow) toRecord() ActivityOutboxRecord {
	rec := ActivityOutboxRecord{
		ID:           r.ID,
		OperationID:  r.OperationID,
		EventPayload: json.RawMessage(r.EventPayload),
		Status:       r.Status,
		RetryCount:   r.RetryCount,
		NextRetryAt:  r.NextRetryAt.UTC(),
		CreatedAt:    r.CreatedAt.UTC(),
		UpdatedAt:    r.UpdatedAt.UTC(),
	}
	if r.LastError != nil {
		rec.LastError = *r.LastError
	}
	return rec
}

type sqlActivityOutboxRepository struct {
	db *gorm.DB
}

func NewActivityOutboxRepository(db *gorm.DB) ActivityOutboxRepository {
	if db == nil {
		return nil
	}
	return &sqlActivityOutboxRepository{db: db}
}

func (r *sqlActivityOutboxRepository) Create(ctx context.Context, input CreateActivityOutboxInput) (ActivityOutboxRecord, error) {
	return r.CreateInTx(ctx, r.db, input)
}

func (r *sqlActivityOutboxRepository) CreateInTx(ctx context.Context, tx *gorm.DB, input CreateActivityOutboxInput) (ActivityOutboxRecord, error) {
	if tx == nil {
		return ActivityOutboxRecord{}, ErrActivityOutboxRepositoryNotConfigured
	}

	id := uuid.New().String()
	now := time.Now().UTC()
	payload := JSONBytes(input.EventPayload)
	if len(payload) == 0 {
		payload = JSONBytes("{}")
	}

	row := activityOutboxRow{
		ID:           id,
		OperationID:  input.OperationID,
		EventPayload: payload,
		Status:       ActivityOutboxStatusPending,
		RetryCount:   0,
		NextRetryAt:  now,
		CreatedAt:    now,
		UpdatedAt:    now,
	}

	if err := tx.WithContext(ctx).Create(&row).Error; err != nil {
		return ActivityOutboxRecord{}, err
	}

	return row.toRecord(), nil
}

func (r *sqlActivityOutboxRepository) FetchPending(ctx context.Context, limit int, now time.Time) ([]ActivityOutboxRecord, error) {
	if r.db == nil {
		return nil, ErrActivityOutboxRepositoryNotConfigured
	}
	if limit <= 0 {
		limit = 50
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}

	var rows []activityOutboxRow
	err := r.db.WithContext(ctx).
		Where("(status = ? AND next_retry_at <= ?) OR (status = ? AND updated_at <= ?)",
			ActivityOutboxStatusPending, now,
			ActivityOutboxStatusProcessing, now.Add(-5*time.Minute)).
		Order("next_retry_at ASC, created_at ASC").
		Limit(limit).
		Find(&rows).Error
	if err != nil {
		return nil, err
	}

	records := make([]ActivityOutboxRecord, len(rows))
	for i, row := range rows {
		records[i] = row.toRecord()
	}
	return records, nil
}

func (r *sqlActivityOutboxRepository) MarkProcessing(ctx context.Context, id string) error {
	if r.db == nil {
		return ErrActivityOutboxRepositoryNotConfigured
	}
	now := time.Now().UTC()
	res := r.db.WithContext(ctx).
		Model(&activityOutboxRow{}).
		Where("id = ? AND status IN ?", id, []string{ActivityOutboxStatusPending, ActivityOutboxStatusProcessing}).
		Updates(map[string]any{
			"status":     ActivityOutboxStatusProcessing,
			"updated_at": now,
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrActivityOutboxNotFound
	}
	return nil
}

func (r *sqlActivityOutboxRepository) MarkDone(ctx context.Context, id string) error {
	if r.db == nil {
		return ErrActivityOutboxRepositoryNotConfigured
	}
	now := time.Now().UTC()
	res := r.db.WithContext(ctx).
		Model(&activityOutboxRow{}).
		Where("id = ? AND status = ?", id, ActivityOutboxStatusProcessing).
		Updates(map[string]any{
			"status":     ActivityOutboxStatusDone,
			"updated_at": now,
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrActivityOutboxNotFound
	}
	return nil
}

func (r *sqlActivityOutboxRepository) MarkFailed(ctx context.Context, id string, lastErr error, nextRetryAt time.Time, finalFail bool) error {
	if r.db == nil {
		return ErrActivityOutboxRepositoryNotConfigured
	}
	now := time.Now().UTC()
	if nextRetryAt.IsZero() {
		nextRetryAt = now.Add(30 * time.Second)
	}

	errMsg := ""
	if lastErr != nil {
		errMsg = lastErr.Error()
	}

	status := ActivityOutboxStatusPending
	if finalFail {
		status = ActivityOutboxStatusFailed
	}

	updates := map[string]any{
		"status":        status,
		"retry_count":   gorm.Expr("retry_count + 1"),
		"next_retry_at": nextRetryAt.UTC(),
		"last_error":    errMsg,
		"updated_at":    now,
	}

	res := r.db.WithContext(ctx).
		Model(&activityOutboxRow{}).
		Where("id = ? AND status = ?", id, ActivityOutboxStatusProcessing).
		Updates(updates)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrActivityOutboxNotFound
	}
	return nil
}
