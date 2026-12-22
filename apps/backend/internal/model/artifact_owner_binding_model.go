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
	ErrArtifactOwnerBindingNotFound = errors.New("artifact owner binding not found")
	ErrArtifactOwnerBindingConflict = errors.New("artifact owner binding conflict")
)

// ArtifactOwnerBindingStore 物料归属映射，对应表 artifacts_owner_bindings。
// 只回答「这条物料挂在哪个对象上」，不含 task_id。
type ArtifactOwnerBindingStore interface {
	EnsureOwner(ctx context.Context, artifactID, ownerType, ownerID, actorID string) error
	ExistsOwner(ctx context.Context, artifactID, ownerType, ownerID string) (bool, error)
	FindByArtifactID(ctx context.Context, artifactID string) (*ArtifactOwnerBinding, error)
	ListArtifactIDsByOwner(ctx context.Context, ownerType, ownerID string) ([]string, error)
}

// ArtifactOwnerBinding 物料归属行：人工上传的 mission 文档走这张表。
type ArtifactOwnerBinding struct {
	ID         string         `gorm:"column:id;primaryKey"`
	ArtifactID string         `gorm:"column:artifact_id"`
	OwnerType  string         `gorm:"column:owner_type"`
	OwnerID    string         `gorm:"column:owner_id"`
	CreatedBy  sql.NullString `gorm:"column:created_by"`
	UpdatedBy  sql.NullString `gorm:"column:updated_by"`
	CreatedAt  time.Time      `gorm:"column:created_at"`
	UpdatedAt  time.Time      `gorm:"column:updated_at"`
	DeletedAt  sql.NullTime   `gorm:"column:deleted_at"`
}

func (ArtifactOwnerBinding) TableName() string {
	return "artifacts_owner_bindings"
}

type ArtifactOwnerBindingModel struct {
	db *gorm.DB
}

func NewArtifactOwnerBindingModel(db *gorm.DB) *ArtifactOwnerBindingModel {
	if db == nil {
		return nil
	}
	return &ArtifactOwnerBindingModel{db: db}
}

func (m *ArtifactOwnerBindingModel) EnsureOwner(ctx context.Context, artifactID, ownerType, ownerID, actorID string) error {
	if m == nil || m.db == nil {
		return errors.New("artifact owner binding model not configured")
	}
	artifactID = strings.TrimSpace(artifactID)
	ownerType = strings.TrimSpace(strings.ToLower(ownerType))
	ownerID = strings.TrimSpace(ownerID)
	actorID = strings.TrimSpace(actorID)
	if artifactID == "" || ownerType == "" || ownerID == "" {
		return errors.New("artifact owner binding requires artifact_id, owner_type and owner_id")
	}
	var row ArtifactOwnerBinding
	err := m.db.WithContext(ctx).
		Where("artifact_id = ? AND deleted_at IS NULL", artifactID).
		Take(&row).Error
	if err == nil {
		if strings.EqualFold(strings.TrimSpace(row.OwnerType), ownerType) && strings.TrimSpace(row.OwnerID) == ownerID {
			return nil
		}
		return ErrArtifactOwnerBindingConflict
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	now := time.Now().UTC()
	record := ArtifactOwnerBinding{
		ID:         uuid.NewString(),
		ArtifactID: artifactID,
		OwnerType:  ownerType,
		OwnerID:    ownerID,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	if actorID != "" {
		record.CreatedBy = sql.NullString{String: actorID, Valid: true}
		record.UpdatedBy = sql.NullString{String: actorID, Valid: true}
	}
	return m.db.WithContext(ctx).Create(&record).Error
}

func (m *ArtifactOwnerBindingModel) FindByArtifactID(ctx context.Context, artifactID string) (*ArtifactOwnerBinding, error) {
	if m == nil || m.db == nil {
		return nil, errors.New("artifact owner binding model not configured")
	}
	artifactID = strings.TrimSpace(artifactID)
	if artifactID == "" {
		return nil, ErrArtifactOwnerBindingNotFound
	}
	var row ArtifactOwnerBinding
	err := m.db.WithContext(ctx).
		Where("artifact_id = ? AND deleted_at IS NULL", artifactID).
		Take(&row).Error
	if err == nil {
		return &row, nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrArtifactOwnerBindingNotFound
	}
	return nil, err
}

func (m *ArtifactOwnerBindingModel) ExistsOwner(ctx context.Context, artifactID, ownerType, ownerID string) (bool, error) {
	if m == nil || m.db == nil {
		return false, errors.New("artifact owner binding model not configured")
	}
	artifactID = strings.TrimSpace(artifactID)
	ownerType = strings.TrimSpace(strings.ToLower(ownerType))
	ownerID = strings.TrimSpace(ownerID)
	if artifactID == "" || ownerType == "" || ownerID == "" {
		return false, nil
	}
	var count int64
	err := m.db.WithContext(ctx).
		Model(&ArtifactOwnerBinding{}).
		Where("artifact_id = ? AND owner_type = ? AND owner_id = ? AND deleted_at IS NULL", artifactID, ownerType, ownerID).
		Count(&count).Error
	return count > 0, err
}

func (m *ArtifactOwnerBindingModel) ListArtifactIDsByOwner(ctx context.Context, ownerType, ownerID string) ([]string, error) {
	if m == nil || m.db == nil {
		return nil, errors.New("artifact owner binding model not configured")
	}
	ownerType = strings.TrimSpace(strings.ToLower(ownerType))
	ownerID = strings.TrimSpace(ownerID)
	if ownerType == "" || ownerID == "" {
		return []string{}, nil
	}
	rows := make([]ArtifactOwnerBinding, 0)
	if err := m.db.WithContext(ctx).
		Where("owner_type = ? AND owner_id = ? AND deleted_at IS NULL", ownerType, ownerID).
		Order("created_at DESC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]string, 0, len(rows))
	seen := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		artifactID := strings.TrimSpace(row.ArtifactID)
		if artifactID == "" {
			continue
		}
		if _, ok := seen[artifactID]; ok {
			continue
		}
		seen[artifactID] = struct{}{}
		out = append(out, artifactID)
	}
	return out, nil
}
