package model

import (
	"context"
	"errors"
	"strings"

	"gorm.io/gorm"
)

var ErrIterationNotFound = errors.New("iteration not found")

type IterationModel struct {
	db *gorm.DB
}

func NewIterationModel(db *gorm.DB) *IterationModel {
	if db == nil {
		return nil
	}
	return &IterationModel{db: db}
}

func (m *IterationModel) FindByID(ctx context.Context, id string) (*Iteration, error) {
	if m == nil || m.db == nil {
		return nil, errors.New("iteration model not configured")
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, ErrIterationNotFound
	}
	var row Iteration
	err := m.db.WithContext(ctx).
		Where("id = ? AND deleted_at IS NULL", id).
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrIterationNotFound
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}
