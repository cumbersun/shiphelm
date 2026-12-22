package repo

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"gorm.io/gorm"
)

var (
	ErrTagNotFound  = errors.New("tag not found")
	ErrTagDuplicate = errors.New("已存在同名标签（名称大小写不敏感）")
)

type TagRecord struct {
	ID        string
	SpaceID   string
	Name      string
	Code      string
	Kind      string
	CreatedBy string
	UpdatedBy string
	CreatedAt time.Time
	UpdatedAt time.Time
}

type TagListFilter struct {
	SpaceID string
	Keyword string
	Kind    string
	Offset  int
	Limit   int
}

type CreateTagInput struct {
	SpaceID   string
	Name      string
	Kind      string
	CreatedBy string
}

type UpdateTagInput struct {
	ID        string
	Name      string
	Kind      string
	UpdatedBy string
}

type TagRepository interface {
	List(ctx context.Context, filter TagListFilter) ([]TagRecord, int64, error)
	Get(ctx context.Context, id string) (TagRecord, error)
	FindVisibleByName(ctx context.Context, spaceID, name string) (TagRecord, error)
	Create(ctx context.Context, input CreateTagInput) (TagRecord, error)
	Update(ctx context.Context, input UpdateTagInput) (TagRecord, error)
	SoftDelete(ctx context.Context, id string) error
}

type tagRow struct {
	ID        string     `gorm:"column:id"`
	SpaceID   *string    `gorm:"column:space_id"`
	Name      string     `gorm:"column:name"`
	Code      *string    `gorm:"column:code"`
	Kind      string     `gorm:"column:kind"`
	CreatedBy *string    `gorm:"column:created_by"`
	UpdatedBy *string    `gorm:"column:updated_by"`
	CreatedAt time.Time  `gorm:"column:created_at"`
	UpdatedAt time.Time  `gorm:"column:updated_at"`
	DeletedAt *time.Time `gorm:"column:deleted_at"`
}

func (r tagRow) toRecord() TagRecord {
	return TagRecord{
		ID:        r.ID,
		SpaceID:   derefTagUser(r.SpaceID),
		Name:      r.Name,
		Code:      derefTagUser(r.Code),
		Kind:      r.Kind,
		CreatedBy: derefTagUser(r.CreatedBy),
		UpdatedBy: derefTagUser(r.UpdatedBy),
		CreatedAt: r.CreatedAt,
		UpdatedAt: r.UpdatedAt,
	}
}

func derefTagUser(v *string) string {
	if v == nil {
		return ""
	}
	return strings.TrimSpace(*v)
}

func optionalTagUser(v string) *string {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil
	}
	return &v
}

type sqlTagRepository struct{ db *gorm.DB }

func NewTagRepository(db *gorm.DB) TagRepository {
	if db == nil {
		return nil
	}
	return &sqlTagRepository{db: db}
}

func (r *sqlTagRepository) base(ctx context.Context) *gorm.DB {
	return r.db.WithContext(ctx).Table("tags").Where("deleted_at IS NULL")
}

func (r *sqlTagRepository) scoped(ctx context.Context, filter TagListFilter) *gorm.DB {
	spaceID := strings.TrimSpace(filter.SpaceID)
	kind := strings.TrimSpace(filter.Kind)
	q := r.base(ctx)
	switch kind {
	case "SYSTEM":
		q = q.Where("kind = ? AND space_id IS NULL", kind)
	case "CUSTOM":
		q = q.Where("kind = ? AND space_id = ?", kind, spaceID)
	default:
		q = q.Where("(kind = 'SYSTEM' AND space_id IS NULL) OR (kind = 'CUSTOM' AND space_id = ?)", spaceID)
	}
	if kw := strings.TrimSpace(filter.Keyword); kw != "" {
		q = q.Where("name LIKE ?", "%"+kw+"%")
	}
	return q
}

func (r *sqlTagRepository) List(ctx context.Context, filter TagListFilter) ([]TagRecord, int64, error) {
	q := r.scoped(ctx, filter)
	var total int64
	if err := q.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	q = q.Order("kind DESC, name ASC")
	if filter.Limit > 0 {
		q = q.Offset(filter.Offset).Limit(filter.Limit)
	}
	var rows []tagRow
	if err := q.Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]TagRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.toRecord())
	}
	return out, total, nil
}

func (r *sqlTagRepository) Get(ctx context.Context, id string) (TagRecord, error) {
	var row tagRow
	err := r.base(ctx).Where("id = ?", strings.TrimSpace(id)).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return TagRecord{}, ErrTagNotFound
	}
	if err != nil {
		return TagRecord{}, err
	}
	return row.toRecord(), nil
}

func (r *sqlTagRepository) FindVisibleByName(ctx context.Context, spaceID, name string) (TagRecord, error) {
	var row tagRow
	err := r.base(ctx).
		Where(
			"name = ? AND ((kind = 'SYSTEM' AND space_id IS NULL) OR (kind = 'CUSTOM' AND space_id = ?))",
			strings.TrimSpace(name),
			strings.TrimSpace(spaceID),
		).
		Order("CASE WHEN kind = 'SYSTEM' THEN 0 ELSE 1 END").
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return TagRecord{}, ErrTagNotFound
	}
	if err != nil {
		return TagRecord{}, err
	}
	return row.toRecord(), nil
}
func (r *sqlTagRepository) FindVisibleByCode(ctx context.Context, spaceID, code string) (TagRecord, error) {
	var row tagRow
	err := r.base(ctx).
		Where("code = ? AND ((kind = 'SYSTEM' AND space_id IS NULL) OR (kind = 'CUSTOM' AND space_id = ?))", strings.TrimSpace(code), strings.TrimSpace(spaceID)).
		Order("CASE WHEN kind = 'SYSTEM' THEN 0 ELSE 1 END").
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return TagRecord{}, ErrTagNotFound
	}
	if err != nil {
		return TagRecord{}, err
	}
	return row.toRecord(), nil
}

func (r *sqlTagRepository) Create(ctx context.Context, input CreateTagInput) (TagRecord, error) {
	now := time.Now().UTC()
	kind := strings.TrimSpace(input.Kind)
	row := tagRow{
		ID:        uuid.NewString(),
		Name:      strings.TrimSpace(input.Name),
		Kind:      kind,
		CreatedBy: optionalTagUser(input.CreatedBy),
		UpdatedBy: optionalTagUser(input.CreatedBy),
		CreatedAt: now,
		UpdatedAt: now,
	}
	if kind != "SYSTEM" {
		row.SpaceID = optionalTagUser(input.SpaceID)
	}
	if err := r.db.WithContext(ctx).Table("tags").Create(&row).Error; err != nil {
		return TagRecord{}, normalizeTagRepoError(err)
	}
	return row.toRecord(), nil
}

func (r *sqlTagRepository) Update(ctx context.Context, input UpdateTagInput) (TagRecord, error) {
	current, err := r.Get(ctx, input.ID)
	if err != nil {
		return TagRecord{}, err
	}
	kind := strings.TrimSpace(input.Kind)
	updates := map[string]any{
		"name":       strings.TrimSpace(input.Name),
		"kind":       kind,
		"updated_by": optionalTagUser(input.UpdatedBy),
		"updated_at": time.Now().UTC(),
	}
	if kind == "SYSTEM" {
		updates["space_id"] = nil
	}
	if err := r.db.WithContext(ctx).Table("tags").Where("id = ? AND deleted_at IS NULL", current.ID).Updates(updates).Error; err != nil {
		return TagRecord{}, normalizeTagRepoError(err)
	}
	return r.Get(ctx, current.ID)
}

func (r *sqlTagRepository) SoftDelete(ctx context.Context, id string) error {
	now := time.Now().UTC()
	res := r.db.WithContext(ctx).Table("tags").
		Where("id = ? AND deleted_at IS NULL", strings.TrimSpace(id)).
		Updates(map[string]any{"deleted_at": now, "updated_at": now})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrTagNotFound
	}
	return nil
}

func normalizeTagRepoError(err error) error {
	if err == nil {
		return nil
	}
	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == "23505" {
		return ErrTagDuplicate
	}
	if strings.Contains(err.Error(), "23505") {
		return ErrTagDuplicate
	}
	return err
}
