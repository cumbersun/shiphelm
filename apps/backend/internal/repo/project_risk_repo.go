package repo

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
	ErrProjectRiskNotFound                = errors.New("project risk not found")
	ErrProjectRiskRepositoryNotConfigured = errors.New("project risk repository is not configured")
)

type ProjectRiskRepository interface {
	ListByProject(ctx context.Context, projectID, sortField, sortOrder string) ([]ProjectRiskRecord, error)
	Get(ctx context.Context, id string) (ProjectRiskRecord, error)
	Create(ctx context.Context, input CreateProjectRiskInput) (ProjectRiskRecord, error)
	Update(ctx context.Context, input UpdateProjectRiskInput) (ProjectRiskRecord, error)
	Delete(ctx context.Context, id, updatedBy string) error
}

type ProjectRiskRecord struct {
	ID               string
	ProjectID        string
	RiskDescription  string
	OwnerUserID      string
	RiskLevel        int
	SubmissionSource string
	CreatedAt        time.Time
	UpdatedAt        time.Time
	CreatedBy        string
	UpdatedBy        string
}

type CreateProjectRiskInput struct {
	ProjectID        string
	RiskDescription  string
	OwnerUserID      string
	RiskLevel        int
	SubmissionSource string
	CreatedBy        string
	UpdatedBy        string
}

type UpdateProjectRiskInput struct {
	ID               string
	RiskDescription  string
	OwnerUserID      string
	RiskLevel        int
	SubmissionSource string
	UpdatedBy        string
}

type projectRiskRow struct {
	ID               string         `gorm:"column:id"`
	ProjectID        string         `gorm:"column:project_id"`
	RiskDescription  string         `gorm:"column:risk_description"`
	OwnerUserID      string         `gorm:"column:owner_user_id"`
	RiskLevel        int            `gorm:"column:risk_level"`
	SubmissionSource string         `gorm:"column:submission_source"`
	CreatedAt        time.Time      `gorm:"column:created_at"`
	UpdatedAt        time.Time      `gorm:"column:updated_at"`
	CreatedBy        sql.NullString `gorm:"column:created_by"`
	UpdatedBy        sql.NullString `gorm:"column:updated_by"`
	DeletedAt        sql.NullTime   `gorm:"column:deleted_at"`
}

type sqlProjectRiskRepository struct {
	db *gorm.DB
}

func NewProjectRiskRepository(db *gorm.DB) ProjectRiskRepository {
	if db == nil {
		return nil
	}
	return &sqlProjectRiskRepository{db: db}
}

func (r *sqlProjectRiskRepository) ListByProject(ctx context.Context, projectID, sortField, sortOrder string) ([]ProjectRiskRecord, error) {
	if r == nil || r.db == nil {
		return nil, ErrProjectRiskRepositoryNotConfigured
	}
	sortExpr := "created_at DESC, id DESC"
	switch strings.ToLower(strings.TrimSpace(sortField)) {
	case "risklevel":
		if strings.EqualFold(strings.TrimSpace(sortOrder), "desc") {
			sortExpr = "risk_level DESC, created_at DESC, id DESC"
		} else {
			sortExpr = "risk_level ASC, created_at DESC, id DESC"
		}
	case "createdat":
		if strings.EqualFold(strings.TrimSpace(sortOrder), "asc") {
			sortExpr = "created_at ASC, id ASC"
		}
	}
	rows := make([]projectRiskRow, 0)
	if err := r.db.WithContext(ctx).
		Table("project_risks").
		Where("project_id = ? AND deleted_at IS NULL", strings.TrimSpace(projectID)).
		Order(sortExpr).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	result := make([]ProjectRiskRecord, 0, len(rows))
	for _, row := range rows {
		result = append(result, row.toRecord())
	}
	return result, nil
}

func (r *sqlProjectRiskRepository) Get(ctx context.Context, id string) (ProjectRiskRecord, error) {
	if r == nil || r.db == nil {
		return ProjectRiskRecord{}, ErrProjectRiskRepositoryNotConfigured
	}
	var row projectRiskRow
	err := r.db.WithContext(ctx).
		Table("project_risks").
		Where("id = ? AND deleted_at IS NULL", strings.TrimSpace(id)).
		Take(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ProjectRiskRecord{}, ErrProjectRiskNotFound
		}
		return ProjectRiskRecord{}, err
	}
	return row.toRecord(), nil
}

func (r *sqlProjectRiskRepository) Create(ctx context.Context, input CreateProjectRiskInput) (ProjectRiskRecord, error) {
	if r == nil || r.db == nil {
		return ProjectRiskRecord{}, ErrProjectRiskRepositoryNotConfigured
	}
	now := time.Now().UTC()
	row := projectRiskRow{
		ID:               uuid.NewString(),
		ProjectID:        strings.TrimSpace(input.ProjectID),
		RiskDescription:  strings.TrimSpace(input.RiskDescription),
		OwnerUserID:      strings.TrimSpace(input.OwnerUserID),
		RiskLevel:        normalizeProjectRiskLevel(input.RiskLevel),
		SubmissionSource: normalizeProjectRiskSubmissionSource(input.SubmissionSource),
		CreatedAt:        now,
		UpdatedAt:        now,
		CreatedBy:        projectRiskNullString(strings.TrimSpace(input.CreatedBy)),
		UpdatedBy:        projectRiskNullString(strings.TrimSpace(input.UpdatedBy)),
	}
	if err := r.db.WithContext(ctx).Table("project_risks").Create(&row).Error; err != nil {
		return ProjectRiskRecord{}, err
	}
	return row.toRecord(), nil
}

func (r *sqlProjectRiskRepository) Update(ctx context.Context, input UpdateProjectRiskInput) (ProjectRiskRecord, error) {
	if r == nil || r.db == nil {
		return ProjectRiskRecord{}, ErrProjectRiskRepositoryNotConfigured
	}
	updates := map[string]any{
		"risk_description":  strings.TrimSpace(input.RiskDescription),
		"owner_user_id":     strings.TrimSpace(input.OwnerUserID),
		"risk_level":        normalizeProjectRiskLevel(input.RiskLevel),
		"submission_source": normalizeProjectRiskSubmissionSource(input.SubmissionSource),
		"updated_by":        projectRiskNullString(strings.TrimSpace(input.UpdatedBy)),
		"updated_at":        time.Now().UTC(),
	}
	result := r.db.WithContext(ctx).
		Table("project_risks").
		Where("id = ? AND deleted_at IS NULL", strings.TrimSpace(input.ID)).
		Updates(updates)
	if result.Error != nil {
		return ProjectRiskRecord{}, result.Error
	}
	if result.RowsAffected == 0 {
		return ProjectRiskRecord{}, ErrProjectRiskNotFound
	}
	return r.Get(ctx, input.ID)
}

func (r *sqlProjectRiskRepository) Delete(ctx context.Context, id, updatedBy string) error {
	if r == nil || r.db == nil {
		return ErrProjectRiskRepositoryNotConfigured
	}
	result := r.db.WithContext(ctx).
		Table("project_risks").
		Where("id = ? AND deleted_at IS NULL", strings.TrimSpace(id)).
		Updates(map[string]any{
			"deleted_at": time.Now().UTC(),
			"updated_at": time.Now().UTC(),
			"updated_by": projectRiskNullString(strings.TrimSpace(updatedBy)),
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrProjectRiskNotFound
	}
	return nil
}

func (r projectRiskRow) toRecord() ProjectRiskRecord {
	return ProjectRiskRecord{
		ID:               strings.TrimSpace(r.ID),
		ProjectID:        strings.TrimSpace(r.ProjectID),
		RiskDescription:  strings.TrimSpace(r.RiskDescription),
		OwnerUserID:      strings.TrimSpace(r.OwnerUserID),
		RiskLevel:        normalizeProjectRiskLevel(r.RiskLevel),
		SubmissionSource: normalizeProjectRiskSubmissionSource(r.SubmissionSource),
		CreatedAt:        r.CreatedAt,
		UpdatedAt:        r.UpdatedAt,
		CreatedBy:        projectRiskNullableStringValue(r.CreatedBy),
		UpdatedBy:        projectRiskNullableStringValue(r.UpdatedBy),
	}
}

func normalizeProjectRiskLevel(value int) int {
	switch value {
	case 1, 2, 3, 4:
		return value
	default:
		return 3
	}
}

func normalizeProjectRiskSubmissionSource(value string) string {
	switch strings.ToUpper(strings.TrimSpace(value)) {
	case "AI":
		return "AI"
	default:
		return "MANUAL"
	}
}

func projectRiskNullString(value string) sql.NullString {
	if value == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: value, Valid: true}
}

func projectRiskNullableStringValue(value sql.NullString) string {
	if !value.Valid {
		return ""
	}
	return strings.TrimSpace(value.String)
}
