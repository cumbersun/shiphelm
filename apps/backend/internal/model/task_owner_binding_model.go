package model

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

var (
	ErrTaskOwnerBindingNotFound = errors.New("task owner binding not found")
	ErrTaskOwnerBindingConflict = errors.New("task owner binding conflict")
)

// TaskOwnerBindingStore 执行任务归属映射，对应表 task_owner_bindings。
// 只回答「这个 task 属于 requirement 还是 mission」，不承载物料。
type TaskOwnerBindingStore interface {
	EnsureOwner(ctx context.Context, taskID, ownerType, ownerID, actorID string) error
	ExistsOwner(ctx context.Context, taskID, ownerType, ownerID string) (bool, error)
	FindByTaskID(ctx context.Context, taskID string) (*TaskOwnerBinding, error)
	ListTaskIDsByOwner(ctx context.Context, ownerType, ownerID string) ([]string, error)
}

// TaskOwnerBinding 执行任务归属行：给 mission 创建本地执行任务时写入此表。
type TaskOwnerBinding struct {
	ID        string         `gorm:"column:id;primaryKey"`
	TaskID    string         `gorm:"column:task_id"`
	OwnerType string         `gorm:"column:owner_type"`
	OwnerID   string         `gorm:"column:owner_id"`
	CreatedBy sql.NullString `gorm:"column:created_by"`
	UpdatedBy sql.NullString `gorm:"column:updated_by"`
	CreatedAt time.Time      `gorm:"column:created_at"`
	UpdatedAt time.Time      `gorm:"column:updated_at"`
	DeletedAt sql.NullTime   `gorm:"column:deleted_at"`
}

func (TaskOwnerBinding) TableName() string {
	// 执行任务归属表，与物料归属表 artifacts_owner_bindings 分工。
	return "task_owner_bindings"
}

type TaskOwnerBindingModel struct {
	db *gorm.DB
}

func NewTaskOwnerBindingModel(db *gorm.DB) *TaskOwnerBindingModel {
	if db == nil {
		return nil
	}
	return &TaskOwnerBindingModel{db: db}
}

func (m *TaskOwnerBindingModel) EnsureOwner(ctx context.Context, taskID, ownerType, ownerID, actorID string) error {
	if m == nil || m.db == nil {
		return errors.New("task owner binding model not configured")
	}
	taskID = strings.TrimSpace(taskID)
	ownerType = strings.TrimSpace(strings.ToLower(ownerType))
	ownerID = strings.TrimSpace(ownerID)
	actorID = strings.TrimSpace(actorID)
	if taskID == "" || ownerType == "" || ownerID == "" {
		return errors.New("task owner binding requires task_id, owner_type and owner_id")
	}

	var row TaskOwnerBinding
	err := m.db.WithContext(ctx).
		Where("task_id = ? AND deleted_at IS NULL", taskID).
		Take(&row).Error
	if err == nil {
		if strings.EqualFold(strings.TrimSpace(row.OwnerType), ownerType) && strings.TrimSpace(row.OwnerID) == ownerID {
			return nil
		}
		return ErrTaskOwnerBindingConflict
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}

	now := time.Now().UTC()
	record := TaskOwnerBinding{
		ID:        uuid.NewString(),
		TaskID:    taskID,
		OwnerType: ownerType,
		OwnerID:   ownerID,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if actorID != "" {
		record.CreatedBy = sql.NullString{String: actorID, Valid: true}
		record.UpdatedBy = sql.NullString{String: actorID, Valid: true}
	}
	return m.db.WithContext(ctx).Create(&record).Error
}

func (m *TaskOwnerBindingModel) ExistsOwner(ctx context.Context, taskID, ownerType, ownerID string) (bool, error) {
	if m == nil || m.db == nil {
		return false, errors.New("task owner binding model not configured")
	}
	taskID = strings.TrimSpace(taskID)
	ownerType = strings.TrimSpace(strings.ToLower(ownerType))
	ownerID = strings.TrimSpace(ownerID)
	if taskID == "" || ownerType == "" || ownerID == "" {
		return false, nil
	}
	var count int64
	err := m.db.WithContext(ctx).
		Model(&TaskOwnerBinding{}).
		Where("task_id = ? AND owner_type = ? AND owner_id = ? AND deleted_at IS NULL", taskID, ownerType, ownerID).
		Count(&count).Error
	return count > 0, err
}

func (m *TaskOwnerBindingModel) FindByTaskID(ctx context.Context, taskID string) (*TaskOwnerBinding, error) {
	if m == nil || m.db == nil {
		return nil, errors.New("task owner binding model not configured")
	}
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return nil, ErrTaskOwnerBindingNotFound
	}
	var row TaskOwnerBinding
	err := m.db.WithContext(ctx).
		Where("task_id = ? AND deleted_at IS NULL", taskID).
		Take(&row).Error
	if err == nil {
		return &row, nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrTaskOwnerBindingNotFound
	}
	return nil, err
}

func (m *TaskOwnerBindingModel) ListTaskIDsByOwner(ctx context.Context, ownerType, ownerID string) ([]string, error) {
	if m == nil || m.db == nil {
		return nil, errors.New("task owner binding model not configured")
	}
	ownerType = strings.TrimSpace(strings.ToLower(ownerType))
	ownerID = strings.TrimSpace(ownerID)
	if ownerType == "" || ownerID == "" {
		return []string{}, nil
	}
	rows := make([]TaskOwnerBinding, 0)
	if err := m.db.WithContext(ctx).
		Where("owner_type = ? AND owner_id = ? AND deleted_at IS NULL", ownerType, ownerID).
		Order("created_at DESC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]string, 0, len(rows))
	seen := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		taskID := strings.TrimSpace(row.TaskID)
		if taskID == "" {
			continue
		}
		if _, ok := seen[taskID]; ok {
			continue
		}
		seen[taskID] = struct{}{}
		out = append(out, taskID)
	}
	return out, nil
}
