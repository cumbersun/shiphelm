package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"gorm.io/gorm"
)

var (
	ErrSpaceNotFound                = errors.New("space not found")
	ErrSpaceAlreadyExists           = errors.New("space already exists")
	ErrSpaceRepositoryNotConfigured = errors.New("space repository is not configured")
)

type SpaceRepository interface {
	List(ctx context.Context, filter SpaceListFilter) ([]SpaceRecord, int64, error)
	Create(ctx context.Context, input CreateSpaceInput) (SpaceRecord, error)
	Get(ctx context.Context, id string) (SpaceRecord, error)
	ListBusinesses(ctx context.Context, spaceID string) ([]SpaceBusinessRecord, error)
	Update(ctx context.Context, input UpdateSpaceInput) (SpaceRecord, error)
	Delete(ctx context.Context, id, updatedBy string) error
}

type SpaceListFilter struct {
	Status   string
	SpaceIDs []string // 新增：nil=不限制，空 slice=返回空列表，非空=WHERE IN
	Offset   int
	Limit    int
}

type CreateSpaceInput struct {
	Name        string
	Description string
	Status      string
	CreatedBy   string
	UpdatedBy   string
}

type UpdateSpaceInput struct {
	ID          string
	Name        string
	Description string
	Status      string
	UpdatedBy   string
}

type SpaceRecord struct {
	ID          string
	Name        string
	Description string
	Status      string
	// IsDefault 对应 spaces.is_default（试用空间标记）。
	IsDefault bool
	CreatedBy string
	UpdatedBy string
	CreatedAt time.Time
	UpdatedAt time.Time
}

type SpaceBusinessRecord struct {
	ID           string
	Name         string
	ConfiguredAt time.Time
}

type sqlSpaceRepository struct {
	db *gorm.DB
}

func NewSpaceRepository(db *gorm.DB) SpaceRepository {
	if db == nil {
		return nil
	}
	return &sqlSpaceRepository{db: db}
}

func (r *sqlSpaceRepository) List(ctx context.Context, filter SpaceListFilter) ([]SpaceRecord, int64, error) {
	if r == nil || r.db == nil {
		return nil, 0, ErrSpaceRepositoryNotConfigured
	}

	base := r.db.WithContext(ctx).Table("spaces").Where("deleted_at IS NULL")

	// 三支路处理：SpaceIDs 过滤
	if filter.SpaceIDs != nil {
		if len(filter.SpaceIDs) == 0 {
			// 空范围，直接返回空列表
			return []SpaceRecord{}, 0, nil
		}
		base = base.Where("id IN ?", filter.SpaceIDs)
	}

	if status := strings.TrimSpace(filter.Status); status != "" {
		base = base.Where("status = ?", status)
	}

	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	rows := make([]spaceRow, 0)
	query := base.Select("id, name, description, status, is_default, created_by, updated_by, created_at, updated_at").Order("created_at DESC, id DESC")
	if filter.Limit > 0 {
		query = query.Offset(filter.Offset).Limit(filter.Limit)
	}
	if err := query.Scan(&rows).Error; err != nil {
		return nil, 0, err
	}

	result := make([]SpaceRecord, 0, len(rows))
	for _, row := range rows {
		result = append(result, row.toRecord())
	}
	return result, total, nil
}

func (r *sqlSpaceRepository) Create(ctx context.Context, input CreateSpaceInput) (SpaceRecord, error) {
	if r == nil || r.db == nil {
		return SpaceRecord{}, ErrSpaceRepositoryNotConfigured
	}

	now := time.Now().UTC()
	row := spaceRow{
		ID:          uuid.NewString(),
		Name:        strings.TrimSpace(input.Name),
		Description: strings.TrimSpace(input.Description),
		Status:      strings.TrimSpace(input.Status),
		CreatedBy:   spaceNullString(strings.TrimSpace(input.CreatedBy)),
		UpdatedBy:   spaceNullString(strings.TrimSpace(input.UpdatedBy)),
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	if err := r.db.WithContext(ctx).Table("spaces").Create(&row).Error; err != nil {
		return SpaceRecord{}, normalizeSpaceRepoError(err)
	}
	return row.toRecord(), nil
}

func (r *sqlSpaceRepository) Get(ctx context.Context, id string) (SpaceRecord, error) {
	if r == nil || r.db == nil {
		return SpaceRecord{}, ErrSpaceRepositoryNotConfigured
	}

	var row spaceRow
	err := r.db.WithContext(ctx).
		Table("spaces").
		Select("id, name, description, status, created_by, updated_by, created_at, updated_at").
		Where("id = ? AND deleted_at IS NULL", strings.TrimSpace(id)).
		Take(&row).Error
	if err != nil {
		return SpaceRecord{}, normalizeSpaceRepoError(err)
	}
	return row.toRecord(), nil
}

func (r *sqlSpaceRepository) ListBusinesses(ctx context.Context, spaceID string) ([]SpaceBusinessRecord, error) {
	if r == nil || r.db == nil {
		return nil, ErrSpaceRepositoryNotConfigured
	}

	rows := make([]spaceBusinessRow, 0)
	err := r.db.WithContext(ctx).
		Table("parent_business_info").
		Select("id, business_name, date_created, date_updated").
		Where("space_id = ?", strings.TrimSpace(spaceID)).
		Order("date_created DESC, id DESC").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}

	result := make([]SpaceBusinessRecord, 0, len(rows))
	for _, row := range rows {
		configuredAt := row.DateUpdated
		if configuredAt.IsZero() {
			configuredAt = row.DateCreated
		}
		result = append(result, SpaceBusinessRecord{
			ID:           fmt.Sprintf("%d", row.ID),
			Name:         strings.TrimSpace(row.BusinessName),
			ConfiguredAt: configuredAt,
		})
	}
	return result, nil
}

func (r *sqlSpaceRepository) Update(ctx context.Context, input UpdateSpaceInput) (SpaceRecord, error) {
	if r == nil || r.db == nil {
		return SpaceRecord{}, ErrSpaceRepositoryNotConfigured
	}

	var updated SpaceRecord
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var existing spaceRow
		if err := tx.Table("spaces").Where("id = ? AND deleted_at IS NULL", strings.TrimSpace(input.ID)).Take(&existing).Error; err != nil {
			return normalizeSpaceRepoError(err)
		}

		now := time.Now().UTC()
		updates := map[string]any{
			"name":        strings.TrimSpace(input.Name),
			"description": strings.TrimSpace(input.Description),
			"status":      strings.TrimSpace(input.Status),
			"updated_by":  spaceNullString(strings.TrimSpace(input.UpdatedBy)),
			"updated_at":  now,
		}
		if err := tx.Table("spaces").Where("id = ? AND deleted_at IS NULL", strings.TrimSpace(input.ID)).Updates(updates).Error; err != nil {
			return normalizeSpaceRepoError(err)
		}

		if strings.TrimSpace(existing.Name) != strings.TrimSpace(input.Name) {
			if err := tx.Table("parent_business_info").Where("space_id = ?", strings.TrimSpace(input.ID)).Updates(map[string]any{
				"space_name":   strings.TrimSpace(input.Name),
				"date_updated": now,
				"updated_by":   strings.TrimSpace(input.UpdatedBy),
			}).Error; err != nil {
				return err
			}
		}

		var row spaceRow
		if err := tx.Table("spaces").Select("id, name, description, status, created_by, updated_by, created_at, updated_at").Where("id = ? AND deleted_at IS NULL", strings.TrimSpace(input.ID)).Take(&row).Error; err != nil {
			return normalizeSpaceRepoError(err)
		}
		updated = row.toRecord()
		return nil
	})
	if err != nil {
		return SpaceRecord{}, err
	}
	return updated, nil
}

func (r *sqlSpaceRepository) Delete(ctx context.Context, id, updatedBy string) error {
	if r == nil || r.db == nil {
		return ErrSpaceRepositoryNotConfigured
	}

	result := r.db.WithContext(ctx).Table("spaces").Where("id = ? AND deleted_at IS NULL", strings.TrimSpace(id)).Updates(map[string]any{
		"deleted_at": time.Now().UTC(),
		"updated_at": time.Now().UTC(),
		"updated_by": spaceNullString(strings.TrimSpace(updatedBy)),
	})
	if result.Error != nil {
		return normalizeSpaceRepoError(result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrSpaceNotFound
	}
	return nil
}

type spaceRow struct {
	ID          string         `gorm:"column:id"`
	Name        string         `gorm:"column:name"`
	Description string         `gorm:"column:description"`
	Status      string         `gorm:"column:status"`
	IsDefault   bool           `gorm:"column:is_default"`
	CreatedBy   sql.NullString `gorm:"column:created_by"`
	UpdatedBy   sql.NullString `gorm:"column:updated_by"`
	CreatedAt   time.Time      `gorm:"column:created_at"`
	UpdatedAt   time.Time      `gorm:"column:updated_at"`
	DeletedAt   sql.NullTime   `gorm:"column:deleted_at"`
}

func (spaceRow) TableName() string {
	return "spaces"
}

func (r spaceRow) toRecord() SpaceRecord {
	return SpaceRecord{
		ID:          strings.TrimSpace(r.ID),
		Name:        strings.TrimSpace(r.Name),
		Description: strings.TrimSpace(r.Description),
		Status:      strings.TrimSpace(r.Status),
		IsDefault:   r.IsDefault,
		CreatedBy:   spaceNullableStringValue(r.CreatedBy),
		UpdatedBy:   spaceNullableStringValue(r.UpdatedBy),
		CreatedAt:   r.CreatedAt,
		UpdatedAt:   r.UpdatedAt,
	}
}

type spaceBusinessRow struct {
	ID           int64     `gorm:"column:id"`
	BusinessName string    `gorm:"column:business_name"`
	DateCreated  time.Time `gorm:"column:date_created"`
	DateUpdated  time.Time `gorm:"column:date_updated"`
}

func spaceNullString(value string) sql.NullString {
	if value == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: value, Valid: true}
}

func spaceNullableStringValue(value sql.NullString) string {
	if !value.Valid {
		return ""
	}
	return strings.TrimSpace(value.String)
}

func normalizeSpaceRepoError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrSpaceNotFound
	}
	var pqErr *pq.Error
	if errors.As(err, &pqErr) {
		if pqErr.Code == "23505" {
			return ErrSpaceAlreadyExists
		}
	}
	return err
}
