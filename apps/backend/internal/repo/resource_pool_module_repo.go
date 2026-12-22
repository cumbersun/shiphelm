package repo

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

var (
	ErrBusinessModuleNotFound              = errors.New("business module not found")
	ErrBusinessModuleDuplicate             = errors.New("business module name already exists")
	ErrBusinessModuleDeleteConflict        = errors.New("business module has dependencies")
	ErrBusinessModuleParentHasChildren     = errors.New("module parent business has children")
	ErrBusinessModuleBusinessNotFound      = errors.New("business module target business not found")
	ErrBusinessModuleBusinessSpaceMismatch = errors.New("business module and target business belong to different spaces")
)

type BusinessModuleInput struct {
	SpaceID, BusinessID, Name, Description string
	Status                                 BusinessModuleStatus
	UpdatedBy                              string
}
type BusinessModulePatch struct {
	BusinessID, Name, Description *string
	Status                        *BusinessModuleStatus
	UpdatedBy                     string
}
type BusinessModuleConflictCounts struct {
	ChildrenCount                  int64 `json:"childrenCount"`
	BusinessReferencesCount        int64 `json:"businessReferencesCount"`
	PersonnelModuleReferencesCount int64 `json:"personnelModuleReferencesCount"`
}

type BusinessModuleRepository interface {
	List(context.Context, string) ([]BusinessModule, error)
	ListByBusinessIDs(context.Context, []string) ([]BusinessModule, error)
	Get(context.Context, string) (BusinessModule, error)
	Create(context.Context, BusinessModuleInput) (BusinessModule, error)
	Update(context.Context, string, BusinessModulePatch) (BusinessModule, error)
	SetStatus(context.Context, string, BusinessModuleStatus, string) (BusinessModule, error)
	CheckDelete(context.Context, string, string) (BusinessModuleConflictCounts, error)
	Delete(context.Context, string, string) (BusinessModuleConflictCounts, error)
}
type businessModuleRepository struct{ db *gorm.DB }

func NewBusinessModuleRepository(db *gorm.DB) BusinessModuleRepository {
	if db == nil {
		return nil
	}
	return &businessModuleRepository{db}
}
func (r *businessModuleRepository) List(ctx context.Context, businessID string) ([]BusinessModule, error) {
	if r == nil || r.db == nil {
		return nil, ErrResourcePoolRepositoryNotConfigured
	}
	var rows []BusinessModule
	err := r.db.WithContext(ctx).Where("business_id = ? AND deleted_at IS NULL", businessID).Order("name ASC, id ASC").Find(&rows).Error
	return rows, err
}
func (r *businessModuleRepository) ListByBusinessIDs(ctx context.Context, businessIDs []string) ([]BusinessModule, error) {
	if r == nil || r.db == nil {
		return nil, ErrResourcePoolRepositoryNotConfigured
	}
	ids := make([]string, 0, len(businessIDs))
	seen := make(map[string]struct{}, len(businessIDs))
	for _, id := range businessIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return []BusinessModule{}, nil
	}
	var rows []BusinessModule
	err := r.db.WithContext(ctx).
		Where("business_id IN ? AND deleted_at IS NULL", ids).
		Order("business_id ASC, name ASC, id ASC").
		Find(&rows).Error
	return rows, err
}
func (r *businessModuleRepository) Get(ctx context.Context, id string) (BusinessModule, error) {
	if r == nil || r.db == nil {
		return BusinessModule{}, ErrResourcePoolRepositoryNotConfigured
	}
	var row BusinessModule
	err := r.db.WithContext(ctx).Where("id = ? AND deleted_at IS NULL", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return BusinessModule{}, ErrBusinessModuleNotFound
	}
	return row, err
}
func normalizeModuleInput(in BusinessModuleInput) (BusinessModuleInput, error) {
	in.SpaceID = strings.TrimSpace(in.SpaceID)
	in.BusinessID = strings.TrimSpace(in.BusinessID)
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	if in.Name == "" {
		return in, errors.New("module name is required")
	}
	if _, e := uuid.Parse(in.SpaceID); e != nil {
		return in, errors.New("invalid spaceId")
	}
	if _, e := uuid.Parse(in.BusinessID); e != nil {
		return in, errors.New("invalid businessId")
	}
	if in.Status == "" {
		in.Status = BusinessModuleStatusActive
	}
	if in.Status != BusinessModuleStatusActive && in.Status != BusinessModuleStatusInactive {
		return in, errors.New("invalid module status")
	}
	return in, nil
}
func (r *businessModuleRepository) Create(ctx context.Context, in BusinessModuleInput) (BusinessModule, error) {
	if r == nil || r.db == nil {
		return BusinessModule{}, ErrResourcePoolRepositoryNotConfigured
	}
	var e error
	in, e = normalizeModuleInput(in)
	if e != nil {
		return BusinessModule{}, e
	}
	now := time.Now().UTC()
	row := BusinessModule{ID: uuid.New(), SpaceID: uuid.MustParse(in.SpaceID), BusinessID: uuid.MustParse(in.BusinessID), Name: in.Name, Description: in.Description, Status: in.Status, Version: 1, CreatedAt: now, UpdatedAt: now}
	if in.UpdatedBy != "" {
		if u, x := uuid.Parse(in.UpdatedBy); x == nil {
			row.UpdatedBy = &u
		}
	}
	if e = r.db.WithContext(ctx).Create(&row).Error; e != nil {
		if isUniqueViolation(e) {
			return BusinessModule{}, ErrBusinessModuleDuplicate
		}
		return BusinessModule{}, e
	}
	return row, nil
}
func (r *businessModuleRepository) Update(ctx context.Context, id string, p BusinessModulePatch) (BusinessModule, error) {
	if r == nil || r.db == nil {
		return BusinessModule{}, ErrResourcePoolRepositoryNotConfigured
	}
	var out BusinessModule
	e := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row BusinessModule
		if x := tx.Where("id = ? AND deleted_at IS NULL", id).First(&row).Error; x != nil {
			if errors.Is(x, gorm.ErrRecordNotFound) {
				return ErrBusinessModuleNotFound
			}
			return x
		}
		u := map[string]any{}
		if p.Name != nil {
			n := strings.TrimSpace(*p.Name)
			if n == "" {
				return errors.New("module name is required")
			}
			u["name"] = n
		}
		if p.Description != nil {
			u["description"] = strings.TrimSpace(*p.Description)
		}
		if p.Status != nil {
			if *p.Status != BusinessModuleStatusActive && *p.Status != BusinessModuleStatusInactive {
				return errors.New("invalid module status")
			}
			u["status"] = *p.Status
		}
		if p.BusinessID != nil && strings.TrimSpace(*p.BusinessID) != "" && strings.TrimSpace(*p.BusinessID) != row.BusinessID.String() {
			newID, x := uuid.Parse(strings.TrimSpace(*p.BusinessID))
			if x != nil {
				return errors.New("invalid businessId")
			}
			var target struct {
				ID             uuid.UUID `gorm:"column:id"`
				BelongsToSpace bool      `gorm:"column:belongs_to_space"`
			}
			if x = tx.Table("business AS b").
				Select("b.id, EXISTS (SELECT 1 FROM space_business AS sb WHERE sb.business_id = b.id AND sb.space_id = ? AND sb.deleted_at IS NULL) AS belongs_to_space", row.SpaceID).
				Where("b.id = ? AND b.deleted_at IS NULL", newID).
				Take(&target).Error; x != nil {
				if errors.Is(x, gorm.ErrRecordNotFound) {
					return ErrBusinessModuleBusinessNotFound
				}
				return x
			}
			if !target.BelongsToSpace {
				return ErrBusinessModuleBusinessSpaceMismatch
			}
			var children int64
			if x = tx.Table("business").Where("parent_id = ? AND deleted_at IS NULL", newID).Count(&children).Error; x != nil {
				return x
			}
			if children > 0 {
				return ErrBusinessModuleParentHasChildren
			}
			u["business_id"] = newID
			if x = tx.Exec(`DELETE FROM resource_pool_profile_modules rpm WHERE rpm.module_id = ? AND NOT EXISTS (SELECT 1 FROM resource_pool_businesses rb WHERE rb.user_id = rpm.user_id AND rb.business_id = ?)`, row.ID, newID).Error; x != nil {
				return x
			}
			if x = tx.Exec(`UPDATE resource_pool_profiles p SET module_id = (SELECT rpm.module_id FROM resource_pool_profile_modules rpm WHERE rpm.user_id = p.user_id ORDER BY rpm.position ASC, rpm.module_id ASC LIMIT 1), version = version + 1, updated_at = now() WHERE p.module_id = ? AND NOT EXISTS (SELECT 1 FROM resource_pool_profile_modules remaining WHERE remaining.user_id = p.user_id AND remaining.module_id = ?)`, row.ID, row.ID).Error; x != nil {
				return x
			}
		}
		if len(u) == 0 {
			out = row
			return nil
		}
		u["version"] = gorm.Expr("version + 1")
		u["updated_at"] = time.Now().UTC()
		if p.UpdatedBy != "" {
			if x, z := uuid.Parse(p.UpdatedBy); z == nil {
				u["updated_by"] = x
			}
		}
		if x := tx.Model(&BusinessModule{}).Where("id = ? AND deleted_at IS NULL", id).Updates(u).Error; x != nil {
			if isUniqueViolation(x) {
				return ErrBusinessModuleDuplicate
			}
			return x
		}
		return tx.Where("id = ?", id).First(&out).Error
	})
	return out, e
}
func (r *businessModuleRepository) SetStatus(ctx context.Context, id string, s BusinessModuleStatus, by string) (BusinessModule, error) {
	return r.Update(ctx, id, BusinessModulePatch{Status: &s, UpdatedBy: by})
}
func (r *businessModuleRepository) Delete(ctx context.Context, id, by string) (BusinessModuleConflictCounts, error) {
	if r == nil || r.db == nil {
		return BusinessModuleConflictCounts{}, ErrResourcePoolRepositoryNotConfigured
	}
	var c BusinessModuleConflictCounts
	e := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row BusinessModule
		if x := tx.Where("id = ? AND deleted_at IS NULL", id).First(&row).Error; x != nil {
			if errors.Is(x, gorm.ErrRecordNotFound) {
				return ErrBusinessModuleNotFound
			}
			return x
		}
		var countErr error
		c, countErr = moduleDeleteConflictCounts(tx, row)
		if countErr != nil {
			return countErr
		}
		if c.PersonnelModuleReferencesCount != 0 {
			return ErrBusinessModuleDeleteConflict
		}
		u := map[string]any{"deleted_at": time.Now().UTC(), "updated_at": time.Now().UTC(), "version": gorm.Expr("version + 1")}
		if by != "" {
			if x, z := uuid.Parse(by); z == nil {
				u["updated_by"] = x
			}
		}
		return tx.Model(&BusinessModule{}).Where("id = ? AND deleted_at IS NULL", id).Updates(u).Error
	})
	return c, e
}

func (r *businessModuleRepository) CheckDelete(ctx context.Context, businessID, moduleID string) (BusinessModuleConflictCounts, error) {
	if r == nil || r.db == nil {
		return BusinessModuleConflictCounts{}, ErrResourcePoolRepositoryNotConfigured
	}
	var row BusinessModule
	if err := r.db.WithContext(ctx).Where("id = ? AND business_id = ? AND deleted_at IS NULL", moduleID, businessID).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return BusinessModuleConflictCounts{}, ErrBusinessModuleNotFound
		}
		return BusinessModuleConflictCounts{}, err
	}
	return moduleDeleteConflictCounts(r.db.WithContext(ctx), row)
}

func moduleDeleteConflictCounts(db *gorm.DB, row BusinessModule) (BusinessModuleConflictCounts, error) {
	var c BusinessModuleConflictCounts
	if err := db.Raw(`SELECT count(*) FROM resource_pool_profile_modules WHERE module_id = ?`, row.ID).Scan(&c.PersonnelModuleReferencesCount).Error; err != nil {
		return BusinessModuleConflictCounts{}, err
	}
	return c, nil
}
func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "duplicate key") || strings.Contains(s, "unique constraint")
}
