package repo

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type RequirementTagRepository interface {
	ListByRequirementID(ctx context.Context, requirementID string) ([]TagRecord, error)
	ListByRequirementIDs(ctx context.Context, requirementIDs []string) (map[string][]TagRecord, error)
	Replace(ctx context.Context, requirementID string, tagIDs []string, createdBy string) error
}

type sqlRequirementTagRepository struct{ db *gorm.DB }

func NewRequirementTagRepository(db *gorm.DB) RequirementTagRepository {
	if db == nil {
		return nil
	}
	return &sqlRequirementTagRepository{db: db}
}

type requirementTagRow struct {
	ID            string     `gorm:"column:id"`
	RequirementID string     `gorm:"column:requirement_id"`
	TagID         string     `gorm:"column:tag_id"`
	CreatedBy     *string    `gorm:"column:created_by"`
	CreatedAt     time.Time  `gorm:"column:created_at"`
	DeletedAt     *time.Time `gorm:"column:deleted_at"`
}

type requirementTagJoinRow struct {
	RequirementID string    `gorm:"column:requirement_id"`
	ID            string    `gorm:"column:id"`
	SpaceID       string    `gorm:"column:space_id"`
	Name          string    `gorm:"column:name"`
	Code          *string   `gorm:"column:code"`
	Kind          string    `gorm:"column:kind"`
	CreatedBy     *string   `gorm:"column:created_by"`
	UpdatedBy     *string   `gorm:"column:updated_by"`
	CreatedAt     time.Time `gorm:"column:created_at"`
	UpdatedAt     time.Time `gorm:"column:updated_at"`
}

func (r requirementTagJoinRow) toRecord() TagRecord {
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

func (r *sqlRequirementTagRepository) ListByRequirementID(ctx context.Context, requirementID string) ([]TagRecord, error) {
	byReq, err := r.ListByRequirementIDs(ctx, []string{requirementID})
	if err != nil {
		return nil, err
	}
	return byReq[strings.TrimSpace(requirementID)], nil
}

func (r *sqlRequirementTagRepository) ListByRequirementIDs(ctx context.Context, requirementIDs []string) (map[string][]TagRecord, error) {
	out := make(map[string][]TagRecord, len(requirementIDs))
	ids := make([]string, 0, len(requirementIDs))
	seen := map[string]struct{}{}
	for _, id := range requirementIDs {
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
	var rows []requirementTagJoinRow
	err := r.db.WithContext(ctx).
		Table("requirement_tags rt").
		Select("rt.requirement_id, t.id, t.space_id, t.name, t.code, t.kind, t.created_by, t.updated_by, t.created_at, t.updated_at").
		Joins("INNER JOIN tags t ON t.id = rt.tag_id AND t.deleted_at IS NULL").
		Where("rt.requirement_id IN ? AND rt.deleted_at IS NULL", ids).
		Order("t.name ASC").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.RequirementID] = append(out[row.RequirementID], row.toRecord())
	}
	return out, nil
}

func (r *sqlRequirementTagRepository) Replace(ctx context.Context, requirementID string, tagIDs []string, createdBy string) error {
	requirementID = strings.TrimSpace(requirementID)
	if requirementID == "" {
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
		var rows []requirementTagRow
		if err := tx.Table("requirement_tags").
			Where("requirement_id = ?", requirementID).
			Find(&rows).Error; err != nil {
			return err
		}

		activeByTag := map[string]requirementTagRow{}
		deletedByTag := map[string]requirementTagRow{}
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
			if err := tx.Table("requirement_tags").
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
				if err := tx.Table("requirement_tags").
					Where("id = ?", old.ID).
					Updates(map[string]any{"deleted_at": nil}).Error; err != nil {
					return err
				}
				continue
			}
			row := requirementTagRow{
				ID:            uuid.NewString(),
				RequirementID: requirementID,
				TagID:         tagID,
				CreatedBy:     optionalTagUser(createdBy),
				CreatedAt:     now,
			}
			if err := tx.Table("requirement_tags").Create(&row).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
