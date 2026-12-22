package repo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrResourcePoolRepositoryNotConfigured = errors.New("resource pool repository is not configured")
	ErrResourcePoolProfileConflict         = errors.New("resource pool profile version conflict")
)

func HasLegacyOwnerRole(roleKeys []string) bool {
	for _, roleKey := range roleKeys {
		if strings.EqualFold(strings.TrimSpace(roleKey), "OWNER") {
			return true
		}
	}
	return false
}

type ResourcePoolProfile struct {
	UserID           uuid.UUID   `gorm:"column:user_id"`
	LarkUserID       *string     `gorm:"column:lark_user_id"`
	LarkOpenID       *string     `gorm:"column:lark_open_id"`
	LarkTenantID     *string     `gorm:"column:lark_tenant_id"`
	InSyncScope      bool        `gorm:"column:in_sync_scope"`
	EmploymentStatus string      `gorm:"column:employment_status"`
	IsOwner          bool        `gorm:"column:is_owner"`
	ModuleID         *uuid.UUID  `gorm:"column:module_id"`
	ModuleIDs        []uuid.UUID `gorm:"-" json:"moduleIds"`
	Version          int64       `gorm:"column:version"`
	LastSeenSyncID   *uuid.UUID  `gorm:"column:last_seen_sync_id"`
	CreatedAt        time.Time   `gorm:"column:created_at"`
	UpdatedAt        time.Time   `gorm:"column:updated_at"`
	UpdatedBy        *uuid.UUID  `gorm:"column:updated_by"`
}

func (ResourcePoolProfile) TableName() string { return "resource_pool_profiles" }

type ResourcePoolManualPatch struct {
	RoleSet   bool
	RoleKey   *string
	IsOwner   *bool
	ModuleSet bool
	ModuleID  *uuid.UUID
	UpdatedBy *uuid.UUID
}

type ResourcePoolProfileRepository interface {
	Get(ctx context.Context, userID uuid.UUID) (ResourcePoolProfile, error)
	IsHrOrPmo(ctx context.Context, userID uuid.UUID) (bool, error)
	// IsPmo reports whether an active resource-pool member holds the PMO role.
	// Unlike IsHrOrPmo it does not admit HR (REQ-9603: project creation).
	IsPmo(ctx context.Context, userID uuid.UUID) (bool, error)
	// Upsert applies only synchronization-owned fields. It never overwrites
	// owner, module, or manually maintained business-line bindings.
	Upsert(ctx context.Context, profile *ResourcePoolProfile) error
	ApplySnapshot(ctx context.Context, syncID uuid.UUID, entries []ResourcePoolSnapshotEntry, excludedBusinessBindingSpaceIDs ...string) (added, removed int, err error)
	UpdateManual(ctx context.Context, userID uuid.UUID, expectedVersion int64, patch ResourcePoolManualPatch) (ResourcePoolProfile, error)
}

type ResourcePoolSnapshotEntry struct {
	UserID           uuid.UUID
	LarkUserID       string
	LarkOpenID       string
	LarkTenantID     string
	LarkName         string
	EmploymentStatus string
	IsOwner          bool
}

type resourcePoolProfileRepository struct{ db *gorm.DB }

func NewResourcePoolProfileRepository(db *gorm.DB) ResourcePoolProfileRepository {
	if db == nil {
		return nil
	}
	return &resourcePoolProfileRepository{db: db}
}

func (r *resourcePoolProfileRepository) Get(ctx context.Context, userID uuid.UUID) (ResourcePoolProfile, error) {
	if r == nil || r.db == nil {
		return ResourcePoolProfile{}, ErrResourcePoolRepositoryNotConfigured
	}
	var profile ResourcePoolProfile
	err := r.db.WithContext(ctx).First(&profile, "user_id = ?", userID).Error
	return profile, err
}

// IsHrOrPmo uses the user's active platform role assignment. A missing
// resource-pool foundation table means the migration is not ready; deny access only.
func (r *resourcePoolProfileRepository) IsHrOrPmo(ctx context.Context, userID uuid.UUID) (bool, error) {
	active, err := r.isActiveMember(ctx, userID)
	if err != nil || !active {
		return false, err
	}
	var allowed bool
	err = r.db.WithContext(ctx).Raw(`SELECT EXISTS (
		SELECT 1
		FROM user_roles ur
		JOIN roles r ON r.id = ur.role_id
		WHERE ur.user_id = ?
		  AND ur.deleted_at IS NULL
		  AND r.deleted_at IS NULL
		  AND r.status = 'ACTIVE'
		  AND upper(trim(r.role_key)) IN ('PMO', 'HR')
	)`, userID).Scan(&allowed).Error
	return allowed, err
}

// IsPmo 判定「资源池里角色为 PMO」（REQ-9603，创建项目用）：档案在职，
// 且任一有效 user_roles 的角色归一后是 PMO（PM 是 rolecatalog 里 PMO 的历史别名）。
//
// 与 IsHrOrPmo 的区别只有一处：不放行 HR。
// 口径是"含 PMO 即可"，不是"资源池页面显示的那一个最新角色"——身兼多个角色的人
// 不应因为后来加了别的角色而丢掉 PMO 权限。
func (r *resourcePoolProfileRepository) IsPmo(ctx context.Context, userID uuid.UUID) (bool, error) {
	active, err := r.isActiveMember(ctx, userID)
	if err != nil || !active {
		return false, err
	}
	var allowed bool
	err = r.db.WithContext(ctx).Raw(`SELECT EXISTS (
		SELECT 1
		FROM user_roles ur
		JOIN roles r ON r.id = ur.role_id
		WHERE ur.user_id = ?
		  AND ur.deleted_at IS NULL
		  AND r.deleted_at IS NULL
		  AND r.status = 'ACTIVE'
		  AND upper(trim(r.role_key)) IN ('PMO', 'PM')
	)`, userID).Scan(&allowed).Error
	return allowed, err
}

// isActiveMember reports whether the user has an ACTIVE resource-pool profile.
func (r *resourcePoolProfileRepository) isActiveMember(ctx context.Context, userID uuid.UUID) (bool, error) {
	profile, err := r.Get(ctx, userID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		message := err.Error()
		// 与 webhook_event_publish.go 同惯例：迁移未就绪（表不存在）按无权限降级，
		// 其余 DB 错误必须上抛。errors.As(SQLState()) 抓不到 GORM 包装的非 *pgconn.PgError。
		if strings.Contains(message, `relation "resource_pool_profiles" does not exist`) ||
			strings.Contains(message, "SQLSTATE 42P01") {
			return false, nil
		}
		return false, err
	}
	return profile.EmploymentStatus == "ACTIVE", nil
}

func (r *resourcePoolProfileRepository) Upsert(ctx context.Context, profile *ResourcePoolProfile) error {
	if r == nil || r.db == nil {
		return ErrResourcePoolRepositoryNotConfigured
	}
	if profile == nil {
		return errors.New("resource pool profile is nil")
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var existing ResourcePoolProfile
		err := tx.First(&existing, "user_id = ?", profile.UserID).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if profile.Version == 0 {
				profile.Version = 1
			}
			return tx.Create(profile).Error
		}
		if err != nil {
			return err
		}
		updates := map[string]any{
			"lark_user_id": profile.LarkUserID, "lark_tenant_id": profile.LarkTenantID,
			"in_sync_scope": profile.InSyncScope, "employment_status": profile.EmploymentStatus,
			"last_seen_sync_id": profile.LastSeenSyncID,
			"version":           gorm.Expr("version + 1"), "updated_at": time.Now().UTC(), "updated_by": profile.UpdatedBy,
		}
		result := tx.Model(&ResourcePoolProfile{}).Where("user_id = ? AND version = ?", profile.UserID, existing.Version).Updates(updates)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrResourcePoolProfileConflict
		}
		profile.Version = existing.Version + 1
		profile.CreatedAt = existing.CreatedAt
		return nil
	})
}

func (r *resourcePoolProfileRepository) UpdateManual(ctx context.Context, userID uuid.UUID, expectedVersion int64, patch ResourcePoolManualPatch) (ResourcePoolProfile, error) {
	if r == nil || r.db == nil {
		return ResourcePoolProfile{}, ErrResourcePoolRepositoryNotConfigured
	}
	moduleIDs := []uuid.UUID{}
	if patch.ModuleID != nil {
		moduleIDs = append(moduleIDs, *patch.ModuleID)
	}
	return NewResourcePoolPeopleEditorRepository(r.db).UpdatePerson(ctx, userID, expectedVersion, ResourcePoolPeopleEditorPatch{
		RoleSet:    patch.RoleSet,
		RoleKey:    patch.RoleKey,
		IsOwner:    patch.IsOwner,
		ModulesSet: patch.ModuleSet,
		ModuleIDs:  moduleIDs,
		UpdatedBy:  patch.UpdatedBy,
	})
}

func (r *resourcePoolProfileRepository) ApplySnapshot(ctx context.Context, syncID uuid.UUID, entries []ResourcePoolSnapshotEntry, excludedBusinessBindingSpaceIDs ...string) (added, removed int, err error) {
	if r == nil || r.db == nil {
		return 0, 0, ErrResourcePoolRepositoryNotConfigured
	}
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var existing []ResourcePoolProfile
		// Match acceptance qualification readers before updating multiple people.
		// Caller/directory entry order must not reverse shared personnel locks.
		if err := tx.Order("user_id").Clauses(clause.Locking{Strength: "UPDATE"}).Find(&existing).Error; err != nil {
			return err
		}
		seen := make(map[uuid.UUID]struct{}, len(entries))
		for _, entry := range entries {
			seen[entry.UserID] = struct{}{}
			var row ResourcePoolProfile
			err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, "user_id = ?", entry.UserID).Error
			created := false
			switch {
			case errors.Is(err, gorm.ErrRecordNotFound):
				row = ResourcePoolProfile{UserID: entry.UserID, LarkUserID: strptr(entry.LarkUserID), LarkOpenID: strptr(entry.LarkOpenID), LarkTenantID: strptr(entry.LarkTenantID), InSyncScope: true, EmploymentStatus: entry.EmploymentStatus, IsOwner: entry.IsOwner, LastSeenSyncID: &syncID, Version: 1}
				if err := tx.Create(&row).Error; err != nil {
					return err
				}
				added++
				created = true
			case err != nil:
				return err
			default:
				updates := map[string]any{"lark_user_id": entry.LarkUserID, "lark_tenant_id": entry.LarkTenantID, "in_sync_scope": true, "employment_status": entry.EmploymentStatus, "last_seen_sync_id": syncID, "version": gorm.Expr("version + 1"), "updated_at": time.Now().UTC()}
				if openID := strings.TrimSpace(entry.LarkOpenID); openID != "" {
					updates["lark_open_id"] = openID
				}
				if row.UpdatedBy == nil {
					// Migrate the legacy OWNER role until someone edits this profile;
					// updated_by protects manual Owner changes, including an explicit clear.
					updates["is_owner"] = entry.IsOwner
				}
				if err := tx.Model(&ResourcePoolProfile{}).Where("user_id = ?", entry.UserID).Updates(updates).Error; err != nil {
					return err
				}
			}
			// Business links are HRBP-owned after the first manual edit.
			var addedBusinessBindings bool
			if created || row.UpdatedBy == nil {
				addedBusinessBindings, err = r.addDefaultBusinessBindings(ctx, tx, entry.UserID, excludedBusinessBindingSpaceIDs)
				if err != nil {
					return err
				}
			}
			if created || !row.InSyncScope || row.EmploymentStatus != entry.EmploymentStatus || addedBusinessBindings {
				if err := enqueueResourcePoolPersonSnapshot(tx, syncID, entry.UserID); err != nil {
					return err
				}
			}
		}
		for _, row := range existing {
			if _, ok := seen[row.UserID]; ok {
				continue
			}
			if !row.InSyncScope && row.EmploymentStatus == "INACTIVE" {
				continue
			}
			if err := tx.Model(&ResourcePoolProfile{}).Where("user_id = ?", row.UserID).Updates(map[string]any{"in_sync_scope": false, "employment_status": "INACTIVE", "version": gorm.Expr("version + 1"), "updated_at": time.Now().UTC()}).Error; err != nil {
				return err
			}
			if err := enqueueResourcePoolPersonSnapshot(tx, syncID, row.UserID); err != nil {
				return err
			}
			if row.InSyncScope && row.EmploymentStatus == "ACTIVE" {
				removed++
			}
		}
		return backfillResourcePoolUserNames(tx, entries)
	})
	return added, removed, err
}

// Queue the change in the same transaction as its authoritative profile.
func enqueueResourcePoolPersonSnapshot(tx *gorm.DB, syncID, userID uuid.UUID) error {
	env := os.Getenv("AICP_ENV")
	if env == "" {
		env = "default"
	}
	path := "/internal/v1/resource-pool/people/" + userID.String() + "/snapshot"
	if err := tx.Exec(`INSERT INTO request_events (request_id, trace_id, env, method, path, status_code, status, completed_at)
		VALUES (?, ?, ?, 'POST', ?, 200, 'completed', NOW())`, uuid.New(), syncID.String(), env, path).Error; err != nil {
		return fmt.Errorf("queue resource pool snapshot for %s: %w", userID, err)
	}
	return nil
}

func backfillResourcePoolUserNames(tx *gorm.DB, entries []ResourcePoolSnapshotEntry) error {
	names := make(map[uuid.UUID]string)
	var ids []uuid.UUID
	for _, entry := range entries {
		if name := strings.TrimSpace(entry.LarkName); name != "" {
			names[entry.UserID] = name
			ids = append(ids, entry.UserID)
		}
	}
	if len(ids) == 0 {
		return nil
	}

	var users []struct {
		ID       uuid.UUID
		Username string
	}
	if err := tx.Table("users").Select("id, COALESCE(username, '') AS username").
		Where("id = ANY(?) AND deleted_at IS NULL", pq.Array(ids)).
		Order("id").Scan(&users).Error; err != nil {
		return err
	}
	for _, user := range users {
		if strings.TrimSpace(user.Username) != "" {
			continue
		}
		// A duplicate or overlong directory name must not abort the snapshot.
		err := tx.Transaction(func(savepoint *gorm.DB) error {
			return savepoint.Exec(`UPDATE users SET username = ?, updated_at = NOW()
				WHERE id = ? AND deleted_at IS NULL AND COALESCE(username, '') = ?`,
				names[user.ID], user.ID, user.Username).Error
		})
		if err != nil {
			var dbErr interface{ SQLState() string }
			if errors.As(err, &dbErr) && (dbErr.SQLState() == "23505" || dbErr.SQLState() == "22001") {
				continue
			}
			return err
		}
	}
	return nil
}

type resourcePoolBusinessBindingKey struct {
	SpaceID    uuid.UUID `gorm:"column:space_id"`
	BusinessID uuid.UUID `gorm:"column:business_id"`
}

// addDefaultBusinessBindings uses a local user's active group-to-business links
// as defaults. Existing assignments in a space are left untouched so sync does
// not overwrite HRBP edits; profile.updated_by also protects an explicit clear.
func (r *resourcePoolProfileRepository) addDefaultBusinessBindings(ctx context.Context, tx *gorm.DB, userID uuid.UUID, excludedSpaceIDs []string) (bool, error) {
	var bindings []resourcePoolBusinessBindingKey
	query := tx.WithContext(ctx).
		Table("user_group_members AS ugm").
		Select("DISTINCT ug.space_id, bugp.business_id").
		Joins("JOIN user_groups AS ug ON ug.id = ugm.user_group_id AND ug.deleted_at IS NULL").
		Joins("JOIN business_user_group_permissions AS bugp ON bugp.user_group_id = ug.id AND bugp.deleted_at IS NULL").
		Joins("JOIN space_business AS sb ON sb.space_id = ug.space_id AND sb.business_id = bugp.business_id AND sb.deleted_at IS NULL").
		Joins("JOIN business AS b ON b.id = bugp.business_id AND b.deleted_at IS NULL").
		Where("ugm.user_id = ? AND ugm.deleted_at IS NULL AND ug.space_id IS NOT NULL", userID)
	if len(excludedSpaceIDs) > 0 {
		query = query.Where("ug.space_id NOT IN ?", excludedSpaceIDs)
	}
	if err := query.Order("ug.space_id ASC, bugp.business_id ASC").Scan(&bindings).Error; err != nil {
		return false, err
	}
	if len(bindings) == 0 {
		return false, nil
	}

	var existingSpaceIDs []uuid.UUID
	if err := tx.Model(&ResourcePoolBusiness{}).
		Distinct("space_id").
		Where("user_id = ?", userID).
		Pluck("space_id", &existingSpaceIDs).Error; err != nil {
		return false, err
	}
	existingSpaces := make(map[uuid.UUID]struct{}, len(existingSpaceIDs))
	for _, spaceID := range existingSpaceIDs {
		existingSpaces[spaceID] = struct{}{}
	}

	now := time.Now().UTC()
	defaults := make([]ResourcePoolBusiness, 0, len(bindings))
	for _, binding := range bindings {
		if _, hasAssignment := existingSpaces[binding.SpaceID]; hasAssignment {
			continue
		}
		defaults = append(defaults, ResourcePoolBusiness{
			UserID: userID, SpaceID: binding.SpaceID, BusinessID: binding.BusinessID,
			CreatedAt: now, UpdatedAt: now,
		})
	}
	if len(defaults) == 0 {
		return false, nil
	}
	return true, tx.Create(&defaults).Error
}

func strptr(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}
