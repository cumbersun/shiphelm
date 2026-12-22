package repo

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

var ErrResourcePoolSyncRunsRepositoryNotConfigured = errors.New("resource pool sync runs repository is not configured")

// ResourcePoolSyncTrigger and ResourcePoolSyncStatus mirror the lower-case
// values stored by the E1 schema.
type ResourcePoolSyncTrigger string

const (
	ResourcePoolSyncTriggerScheduled ResourcePoolSyncTrigger = "scheduled"
	ResourcePoolSyncTriggerManual    ResourcePoolSyncTrigger = "manual"
)

type ResourcePoolSyncStatus string

const (
	ResourcePoolSyncStatusQueued    ResourcePoolSyncStatus = "queued"
	ResourcePoolSyncStatusRunning   ResourcePoolSyncStatus = "running"
	ResourcePoolSyncStatusSucceeded ResourcePoolSyncStatus = "succeeded"
	ResourcePoolSyncStatusFailed    ResourcePoolSyncStatus = "failed"
)

type ResourcePoolSyncRun struct {
	ID           uuid.UUID  `gorm:"column:id" json:"id"`
	Trigger      string     `gorm:"column:trigger" json:"trigger"`
	Status       string     `gorm:"column:status" json:"status"`
	StartedAt    *time.Time `gorm:"column:started_at" json:"startedAt"`
	CompletedAt  *time.Time `gorm:"column:completed_at" json:"completedAt"`
	AddedCount   int        `gorm:"column:added_count" json:"addedCount"`
	RemovedCount int        `gorm:"column:removed_count" json:"removedCount"`
	ErrorCode    *string    `gorm:"column:error_code" json:"errorCode"`
	ErrorMessage *string    `gorm:"column:error_message" json:"errorMessage"`
	SnapshotHash *string    `gorm:"column:snapshot_hash" json:"snapshotHash"`
	CreatedAt    time.Time  `gorm:"column:created_at" json:"createdAt"`
}

func (ResourcePoolSyncRun) TableName() string { return "resource_pool_sync_runs" }

type ResourcePoolSyncRunRepository interface {
	Get(ctx context.Context, id uuid.UUID) (ResourcePoolSyncRun, error)
	Create(ctx context.Context, run *ResourcePoolSyncRun) error
	Update(ctx context.Context, run *ResourcePoolSyncRun) error
	FindActive(ctx context.Context) (*ResourcePoolSyncRun, error)
	FindLatestSuccessful(ctx context.Context) (*ResourcePoolSyncRun, error)
}

type resourcePoolSyncRunRepository struct{ db *gorm.DB }

func NewResourcePoolSyncRunRepository(db *gorm.DB) ResourcePoolSyncRunRepository {
	if db == nil {
		return nil
	}
	return &resourcePoolSyncRunRepository{db: db}
}

func (r *resourcePoolSyncRunRepository) Get(ctx context.Context, id uuid.UUID) (ResourcePoolSyncRun, error) {
	if r == nil || r.db == nil {
		return ResourcePoolSyncRun{}, ErrResourcePoolSyncRunsRepositoryNotConfigured
	}
	var run ResourcePoolSyncRun
	err := r.db.WithContext(ctx).First(&run, "id = ?", id).Error
	return run, err
}

func (r *resourcePoolSyncRunRepository) Create(ctx context.Context, run *ResourcePoolSyncRun) error {
	if r == nil || r.db == nil {
		return ErrResourcePoolSyncRunsRepositoryNotConfigured
	}
	if run == nil {
		return errors.New("resource pool sync run is nil")
	}
	if run.ID == uuid.Nil {
		run.ID = uuid.New()
	}
	return r.db.WithContext(ctx).Create(run).Error
}

func (r *resourcePoolSyncRunRepository) Update(ctx context.Context, run *ResourcePoolSyncRun) error {
	if r == nil || r.db == nil {
		return ErrResourcePoolSyncRunsRepositoryNotConfigured
	}
	if run == nil || run.ID == uuid.Nil {
		return errors.New("resource pool sync run is invalid")
	}
	return r.db.WithContext(ctx).Model(&ResourcePoolSyncRun{}).Where("id = ?", run.ID).Updates(map[string]any{
		"status": run.Status, "started_at": run.StartedAt, "completed_at": run.CompletedAt,
		"added_count": run.AddedCount, "removed_count": run.RemovedCount,
		"error_code": run.ErrorCode, "error_message": run.ErrorMessage, "snapshot_hash": run.SnapshotHash,
	}).Error
}

func (r *resourcePoolSyncRunRepository) FindActive(ctx context.Context) (*ResourcePoolSyncRun, error) {
	if r == nil || r.db == nil {
		return nil, ErrResourcePoolSyncRunsRepositoryNotConfigured
	}
	var run ResourcePoolSyncRun
	err := r.db.WithContext(ctx).Where("status IN ?", []string{"queued", "running"}).Order("created_at DESC").First(&run).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &run, nil
}

func (r *resourcePoolSyncRunRepository) FindLatestSuccessful(ctx context.Context) (*ResourcePoolSyncRun, error) {
	if r == nil || r.db == nil {
		return nil, ErrResourcePoolSyncRunsRepositoryNotConfigured
	}
	var run ResourcePoolSyncRun
	err := r.db.WithContext(ctx).
		Where("completed_at IS NOT NULL AND status = ?", ResourcePoolSyncStatusSucceeded).
		Order("completed_at DESC, created_at DESC").
		First(&run).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &run, nil
}
