package repo

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type BugTagRepository interface {
	ListByBugID(ctx context.Context, bugID string) ([]TagRecord, error)
	ListByBugIDs(ctx context.Context, bugIDs []string) (map[string][]TagRecord, error)
	Replace(ctx context.Context, bugID string, tagIDs []string, createdBy string) error
}

type sqlBugTagRepository struct{ db *gorm.DB }

func NewBugTagRepository(db *gorm.DB) BugTagRepository {
	if db == nil {
		return nil
	}
	return &sqlBugTagRepository{db: db}
}

type bugTagRow struct {
	ID        string     `gorm:"column:id"`
	BugID     string     `gorm:"column:bug_id"`
	TagID     string     `gorm:"column:tag_id"`
	CreatedBy *string    `gorm:"column:created_by"`
	CreatedAt time.Time  `gorm:"column:created_at"`
	DeletedAt *time.Time `gorm:"column:deleted_at"`
}

type bugTagJoinRow struct {
	BugID     string    `gorm:"column:bug_id"`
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

func (r bugTagJoinRow) toRecord() TagRecord {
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

func (r *sqlBugTagRepository) ListByBugID(ctx context.Context, bugID string) ([]TagRecord, error) {
	byBug, err := r.ListByBugIDs(ctx, []string{bugID})
	if err != nil {
		return nil, err
	}
	return byBug[strings.TrimSpace(bugID)], nil
}

func (r *sqlBugTagRepository) ListByBugIDs(ctx context.Context, bugIDs []string) (map[string][]TagRecord, error) {
	out := make(map[string][]TagRecord, len(bugIDs))
	ids := make([]string, 0, len(bugIDs))
	seen := map[string]struct{}{}
	for _, id := range bugIDs {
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
	var rows []bugTagJoinRow
	err := r.db.WithContext(ctx).
		Table("bug_tags bt").
		Select("bt.bug_id, t.id, t.space_id, t.name, t.code, t.kind, t.created_by, t.updated_by, t.created_at, t.updated_at").
		Joins("INNER JOIN tags t ON t.id = bt.tag_id AND t.deleted_at IS NULL").
		Where("bt.bug_id IN ? AND bt.deleted_at IS NULL", ids).
		Order("t.name ASC").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.BugID] = append(out[row.BugID], row.toRecord())
	}
	return out, nil
}

func (r *sqlBugTagRepository) Replace(ctx context.Context, bugID string, tagIDs []string, createdBy string) error {
	bugID = strings.TrimSpace(bugID)
	if bugID == "" {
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
		var rows []bugTagRow
		if err := tx.Table("bug_tags").
			Where("bug_id = ?", bugID).
			Find(&rows).Error; err != nil {
			return err
		}

		activeByTag := map[string]bugTagRow{}
		deletedByTag := map[string]bugTagRow{}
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
			if err := tx.Table("bug_tags").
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
				if err := tx.Table("bug_tags").
					Where("id = ?", old.ID).
					Updates(map[string]any{"deleted_at": nil}).Error; err != nil {
					return err
				}
				continue
			}
			row := bugTagRow{
				ID:        uuid.NewString(),
				BugID:     bugID,
				TagID:     tagID,
				CreatedBy: optionalTagUser(createdBy),
				CreatedAt: now,
			}
			if err := tx.Table("bug_tags").Create(&row).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
