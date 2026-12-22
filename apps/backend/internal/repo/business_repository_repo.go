package repo

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrBusinessRepositoryBindingNotConfigured = errors.New("business repository binding repository is not configured")
	ErrBusinessRepositoryBindingNotFound      = errors.New("business repository binding not found")
)

type BusinessRepositoryBindingRepository interface {
	ListByBusinessIDs(ctx context.Context, businessIDs []string) ([]BusinessRepositoryRecord, error)
	CreateMany(ctx context.Context, inputs []CreateBusinessRepositoryInput) (int, error)
	SoftDelete(ctx context.Context, businessID, repositoryID string) error
}

type BusinessRepositoryRecord struct {
	ID         string
	BusinessID string
	RepoName   string
	RepoURL    string
	DevTags    []string
	CreatedBy  string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

type CreateBusinessRepositoryInput struct {
	BusinessID string
	RepoName   string
	RepoURL    string
	DevTags    []string
	CreatedBy  string
}

type businessRepositoryRow struct {
	ID         string          `gorm:"column:id"`
	BusinessID string          `gorm:"column:business_id"`
	RepoName   string          `gorm:"column:repo_name"`
	RepoURL    string          `gorm:"column:repo_url"`
	DevTags    json.RawMessage `gorm:"column:dev_tags"`
	CreatedBy  *string         `gorm:"column:created_by"`
	CreatedAt  time.Time       `gorm:"column:created_at"`
	UpdatedAt  time.Time       `gorm:"column:updated_at"`
}

type sqlBusinessRepositoryBindingRepository struct {
	db *gorm.DB
}

func NewBusinessRepositoryBindingRepository(db *gorm.DB) BusinessRepositoryBindingRepository {
	if db == nil {
		return nil
	}
	return &sqlBusinessRepositoryBindingRepository{db: db}
}

func (r *sqlBusinessRepositoryBindingRepository) ListByBusinessIDs(ctx context.Context, businessIDs []string) ([]BusinessRepositoryRecord, error) {
	if r == nil || r.db == nil {
		return nil, ErrBusinessRepositoryBindingNotConfigured
	}
	ids := uniqueTrimmedBusinessIDs(businessIDs)
	if len(ids) == 0 {
		return []BusinessRepositoryRecord{}, nil
	}
	rows := make([]businessRepositoryRow, 0)
	if err := r.db.WithContext(ctx).
		Table("business_repositories").
		Where("business_id IN ? AND deleted_at IS NULL", ids).
		Order("created_at DESC, id DESC").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	result := make([]BusinessRepositoryRecord, 0, len(rows))
	for _, row := range rows {
		var tags []string
		_ = json.Unmarshal(row.DevTags, &tags)
		createdBy := ""
		if row.CreatedBy != nil {
			createdBy = strings.TrimSpace(*row.CreatedBy)
		}
		result = append(result, BusinessRepositoryRecord{
			ID: row.ID, BusinessID: row.BusinessID, RepoName: row.RepoName, RepoURL: row.RepoURL,
			DevTags: tags, CreatedBy: createdBy, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
		})
	}
	return result, nil
}

func (r *sqlBusinessRepositoryBindingRepository) CreateMany(ctx context.Context, inputs []CreateBusinessRepositoryInput) (int, error) {
	if r == nil || r.db == nil {
		return 0, ErrBusinessRepositoryBindingNotConfigured
	}
	if len(inputs) == 0 {
		return 0, nil
	}
	now := time.Now().UTC()
	rows := make([]map[string]any, 0, len(inputs))
	for _, input := range inputs {
		tags, err := json.Marshal(input.DevTags)
		if err != nil {
			return 0, err
		}
		row := map[string]any{
			"id": uuid.NewString(), "business_id": input.BusinessID, "repo_name": input.RepoName,
			"repo_url": input.RepoURL, "dev_tags": string(tags), "created_at": now, "updated_at": now,
		}
		if actor := strings.TrimSpace(input.CreatedBy); actor != "" {
			row["created_by"] = actor
		}
		rows = append(rows, row)
	}
	result := r.db.WithContext(ctx).Table("business_repositories").
		Clauses(clause.OnConflict{DoNothing: true}).Create(&rows)
	if result.Error != nil {
		return 0, result.Error
	}
	return int(result.RowsAffected), nil
}

func (r *sqlBusinessRepositoryBindingRepository) SoftDelete(ctx context.Context, businessID, repositoryID string) error {
	if r == nil || r.db == nil {
		return ErrBusinessRepositoryBindingNotConfigured
	}
	result := r.db.WithContext(ctx).Table("business_repositories").
		Where("id = ? AND business_id = ? AND deleted_at IS NULL", strings.TrimSpace(repositoryID), strings.TrimSpace(businessID)).
		Updates(map[string]any{"deleted_at": time.Now().UTC(), "updated_at": time.Now().UTC()})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrBusinessRepositoryBindingNotFound
	}
	return nil
}
