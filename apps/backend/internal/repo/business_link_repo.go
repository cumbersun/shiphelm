package repo

import (
	"context"
	"strings"
	"time"

	"gorm.io/gorm"
)

// BusinessLinkRepository 管理需求/项目与业务线的多对多关联。
type BusinessLinkRepository interface {
	// ReplaceRequirementBusinesses 替换需求关联的业务线（事务：先删后加）。
	ReplaceRequirementBusinesses(ctx context.Context, requirementID string, businessIDs []string) error
	// GetRequirementBusinessIDs 获取单个需求关联的所有业务线 ID。
	GetRequirementBusinessIDs(ctx context.Context, requirementID string) ([]string, error)
	// BatchGetRequirementBusinessIDs 批量获取多个需求关联的业务线 ID。
	BatchGetRequirementBusinessIDs(ctx context.Context, requirementIDs []string) (map[string][]string, error)

	// ReplaceProjectBusinesses 替换项目关联的业务线（事务：先删后加）。
	ReplaceProjectBusinesses(ctx context.Context, projectID string, businessIDs []string) error
	// GetProjectBusinessIDs 获取单个项目关联的所有业务线 ID。
	GetProjectBusinessIDs(ctx context.Context, projectID string) ([]string, error)
	// BatchGetProjectBusinessIDs 批量获取多个项目关联的业务线 ID。
	BatchGetProjectBusinessIDs(ctx context.Context, projectIDs []string) (map[string][]string, error)
}

type sqlBusinessLinkRepository struct {
	db *gorm.DB
}

func NewBusinessLinkRepository(db *gorm.DB) BusinessLinkRepository {
	if db == nil {
		return nil
	}
	return &sqlBusinessLinkRepository{db: db}
}

// --- 需求 ---

type requirementBusinessRow struct {
	RequirementID string    `gorm:"column:requirement_id"`
	BusinessID    string    `gorm:"column:business_id"`
	CreatedAt     time.Time `gorm:"column:created_at"`
}

func (r *sqlBusinessLinkRepository) ReplaceRequirementBusinesses(ctx context.Context, requirementID string, businessIDs []string) error {
	if r == nil || r.db == nil {
		return ErrProjectRepositoryNotConfigured
	}
	requirementID = strings.TrimSpace(requirementID)
	if requirementID == "" {
		return nil
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 先删
		if err := tx.Table("requirement_business").Where("requirement_id = ?", requirementID).Delete(nil).Error; err != nil {
			return err
		}
		// 后加
		now := time.Now().UTC()
		for _, bid := range businessIDs {
			bid = strings.TrimSpace(bid)
			if bid == "" {
				continue
			}
			row := requirementBusinessRow{
				RequirementID: requirementID,
				BusinessID:    bid,
				CreatedAt:     now,
			}
			if err := tx.Table("requirement_business").Create(&row).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *sqlBusinessLinkRepository) GetRequirementBusinessIDs(ctx context.Context, requirementID string) ([]string, error) {
	if r == nil || r.db == nil {
		return nil, ErrProjectRepositoryNotConfigured
	}
	requirementID = strings.TrimSpace(requirementID)
	if requirementID == "" {
		return nil, nil
	}
	var ids []string
	err := r.db.WithContext(ctx).
		Table("requirement_business").
		Select("business_id").
		Where("requirement_id = ?", requirementID).
		Scan(&ids).Error
	if err != nil {
		return nil, err
	}
	return ids, nil
}

func (r *sqlBusinessLinkRepository) BatchGetRequirementBusinessIDs(ctx context.Context, requirementIDs []string) (map[string][]string, error) {
	if r == nil || r.db == nil {
		return nil, ErrProjectRepositoryNotConfigured
	}
	if len(requirementIDs) == 0 {
		return map[string][]string{}, nil
	}
	type row struct {
		RequirementID string `gorm:"column:requirement_id"`
		BusinessID    string `gorm:"column:business_id"`
	}
	var rows []row
	err := r.db.WithContext(ctx).
		Table("requirement_business").
		Select("requirement_id, business_id").
		Where("requirement_id IN ?", requirementIDs).
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	result := make(map[string][]string, len(requirementIDs))
	for _, rw := range rows {
		result[rw.RequirementID] = append(result[rw.RequirementID], rw.BusinessID)
	}
	return result, nil
}

// --- 项目 ---

type projectBusinessRow struct {
	ProjectID string    `gorm:"column:project_id"`
	BusinessID string   `gorm:"column:business_id"`
	CreatedAt  time.Time `gorm:"column:created_at"`
}

func (r *sqlBusinessLinkRepository) ReplaceProjectBusinesses(ctx context.Context, projectID string, businessIDs []string) error {
	if r == nil || r.db == nil {
		return ErrProjectRepositoryNotConfigured
	}
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 先删
		if err := tx.Table("project_business").Where("project_id = ?", projectID).Delete(nil).Error; err != nil {
			return err
		}
		// 后加
		now := time.Now().UTC()
		for _, bid := range businessIDs {
			bid = strings.TrimSpace(bid)
			if bid == "" {
				continue
			}
			row := projectBusinessRow{
				ProjectID:  projectID,
				BusinessID: bid,
				CreatedAt:  now,
			}
			if err := tx.Table("project_business").Create(&row).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *sqlBusinessLinkRepository) GetProjectBusinessIDs(ctx context.Context, projectID string) ([]string, error) {
	if r == nil || r.db == nil {
		return nil, ErrProjectRepositoryNotConfigured
	}
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, nil
	}
	var ids []string
	err := r.db.WithContext(ctx).
		Table("project_business").
		Select("business_id").
		Where("project_id = ?", projectID).
		Scan(&ids).Error
	if err != nil {
		return nil, err
	}
	return ids, nil
}

func (r *sqlBusinessLinkRepository) BatchGetProjectBusinessIDs(ctx context.Context, projectIDs []string) (map[string][]string, error) {
	if r == nil || r.db == nil {
		return nil, ErrProjectRepositoryNotConfigured
	}
	if len(projectIDs) == 0 {
		return map[string][]string{}, nil
	}
	type row struct {
		ProjectID  string `gorm:"column:project_id"`
		BusinessID string `gorm:"column:business_id"`
	}
	var rows []row
	err := r.db.WithContext(ctx).
		Table("project_business").
		Select("project_id, business_id").
		Where("project_id IN ?", projectIDs).
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	result := make(map[string][]string, len(projectIDs))
	for _, rw := range rows {
		result[rw.ProjectID] = append(result[rw.ProjectID], rw.BusinessID)
	}
	return result, nil
}
