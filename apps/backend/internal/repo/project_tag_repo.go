package repo

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type ProjectTagRepository interface {
	ListByProjectID(ctx context.Context, projectID string) ([]TagRecord, error)
	ListByProjectIDs(ctx context.Context, projectIDs []string) (map[string][]TagRecord, error)
	Replace(ctx context.Context, projectID string, tagIDs []string, createdBy string) error
}

type sqlProjectTagRepository struct{ db *gorm.DB }

func NewProjectTagRepository(db *gorm.DB) ProjectTagRepository {
	if db == nil {
		return nil
	}
	return &sqlProjectTagRepository{db: db}
}

type projectTagRow struct {
	ID        string     `gorm:"column:id"`
	ProjectID string     `gorm:"column:project_id"`
	TagID     string     `gorm:"column:tag_id"`
	CreatedBy *string    `gorm:"column:created_by"`
	CreatedAt time.Time  `gorm:"column:created_at"`
	DeletedAt *time.Time `gorm:"column:deleted_at"`
}

type projectTagJoinRow struct {
	ProjectID string    `gorm:"column:project_id"`
	ID        string    `gorm:"column:id"`
	SpaceID   string    `gorm:"column:space_id"`
	Name      string    `gorm:"column:name"`
	Code      *string   `gorm:"column:code"`
	Kind      string    `gorm:"column:kind"`
	CreatedBy *string   `gorm:"column:created_by"`
	UpdatedBy *string   `gorm:"column:updated_by"`
	CreatedAt time.Time `gorm:"column:created_at"`
	UpdatedAt time.Time `gorm:"column:updated_at"`
}

func (r projectTagJoinRow) toRecord() TagRecord {
	return TagRecord{
		ID:        r.ID,
		SpaceID:   r.SpaceID,
		Name:      r.Name,
		Code:      derefTagUser(r.Code),
		Kind:      r.Kind,
		CreatedBy: derefTagUser(r.CreatedBy),
		UpdatedBy: derefTagUser(r.UpdatedBy),
		CreatedAt: r.CreatedAt,
		UpdatedAt: r.UpdatedAt,
	}
}

func (r *sqlProjectTagRepository) ListByProjectID(ctx context.Context, projectID string) ([]TagRecord, error) {
	byReq, err := r.ListByProjectIDs(ctx, []string{projectID})
	if err != nil {
		return nil, err
	}
	return byReq[strings.TrimSpace(projectID)], nil
}

func (r *sqlProjectTagRepository) ListByProjectIDs(ctx context.Context, projectIDs []string) (map[string][]TagRecord, error) {
	out := make(map[string][]TagRecord, len(projectIDs))
	ids := make([]string, 0, len(projectIDs))
	seen := map[string]struct{}{}
	for _, id := range projectIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
		out[id] = []TagRecord{}
	}
	if len(ids) == 0 {
		return out, nil
	}
	var rows []projectTagJoinRow
	err := r.db.WithContext(ctx).
		Table("project_tags pt").
		Select("pt.project_id, t.id, t.space_id, t.name, t.code, t.kind, t.created_by, t.updated_by, t.created_at, t.updated_at").
		Joins("INNER JOIN tags t ON t.id = pt.tag_id AND t.deleted_at IS NULL").
		Where("pt.project_id IN ? AND pt.deleted_at IS NULL", ids).
		Order("t.name ASC").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.ProjectID] = append(out[row.ProjectID], row.toRecord())
	}
	return out, nil
}

func (r *sqlProjectTagRepository) Replace(ctx context.Context, projectID string, tagIDs []string, createdBy string) error {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil
	}
	desired := make([]string, 0, len(tagIDs))
	seen := map[string]struct{}{}
	for _, id := range tagIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		desired = append(desired, id)
	}
	createdBy = strings.TrimSpace(createdBy)

	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var rows []projectTagRow
		if err := tx.Table("project_tags").
			Where("project_id = ?", projectID).
			Find(&rows).Error; err != nil {
			return err
		}

		activeByTag := map[string]projectTagRow{}
		deletedByTag := map[string]projectTagRow{}
		for _, row := range rows {
			if row.DeletedAt == nil {
				activeByTag[row.TagID] = row
				continue
			}
			prev, ok := deletedByTag[row.TagID]
			if !ok || row.CreatedAt.After(prev.CreatedAt) {
				deletedByTag[row.TagID] = row
			}
		}

		now := time.Now().UTC()
		for tagID, row := range activeByTag {
			if _, keep := seen[tagID]; keep {
				continue
			}
			if err := tx.Table("project_tags").
				Where("id = ?", row.ID).
				Updates(map[string]any{"deleted_at": now}).Error; err != nil {
				return err
			}
		}

		for _, tagID := range desired {
			if _, ok := activeByTag[tagID]; ok {
				continue
			}
			if old, ok := deletedByTag[tagID]; ok {
				if err := tx.Table("project_tags").
					Where("id = ?", old.ID).
					Updates(map[string]any{"deleted_at": nil}).Error; err != nil {
					return err
				}
				continue
			}
			row := projectTagRow{
				ID:        uuid.NewString(),
				ProjectID: projectID,
				TagID:     tagID,
				CreatedBy: optionalTagUser(createdBy),
				CreatedAt: now,
			}
			if err := tx.Table("project_tags").Create(&row).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
