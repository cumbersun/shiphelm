package auto

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/event-consumer/internal/builder"
	"gorm.io/gorm"
)

func init() {
	builder.Register("resource_pool_business_permission", buildResourcePoolBusinessPermission)
}

type resourcePoolBusinessBinding struct {
	BusinessID string `json:"businessId"`
	SpaceID    string `json:"spaceId"`
}

func buildResourcePoolBusinessPermission(ctx context.Context, bctx *builder.BuilderContext, userID, _ string, _ map[string]any) (map[string]any, error) {
	var payload map[string]any
	err := bctx.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		payload, err = loadResourcePoolPersonSnapshot(tx, userID)
		return err
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	return payload, err
}

func loadResourcePoolPersonSnapshot(tx *gorm.DB, userID string) (map[string]any, error) {
	var rows []struct {
		BusinessID       string
		SpaceID          string
		Manual           bool
		UserKey          string
		Username         string
		Status           string
		InSyncScope      bool
		EmploymentStatus string
		IsOwner          bool
		Version          int64
		UpdatedAt        time.Time
	}
	err := tx.Table("resource_pool_profiles AS profile").
		Select(`COALESCE(u.user_key, '') AS user_key, COALESCE(u.username, '') AS username,
			CASE WHEN u.deleted_at IS NULL THEN u.status ELSE 'DELETED' END AS status,
			profile.in_sync_scope, profile.employment_status, profile.is_owner, profile.version, profile.updated_at,
			binding.business_id, binding.space_id, binding.updated_by IS NOT NULL AS manual`).
		Joins("JOIN users u ON u.id = profile.user_id").
		Joins("LEFT JOIN resource_pool_businesses binding ON binding.user_id = profile.user_id").
		Where("profile.user_id = ?", userID).
		Order("binding.space_id, binding.business_id").Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("load resource pool business snapshot: %w", err)
	}
	if len(rows) == 0 || rows[0].Version <= 0 || rows[0].UpdatedAt.IsZero() {
		return nil, fmt.Errorf("resource pool profile revision unavailable for %s", userID)
	}
	bindings := make([]resourcePoolBusinessBinding, 0, len(rows))
	readBindings := make([]resourcePoolBusinessBinding, 0, len(rows))
	person := rows[0]
	status := strings.ToLower(person.Status)
	if status == "active" && (!person.InSyncScope || !strings.EqualFold(person.EmploymentStatus, "active")) {
		status = "inactive"
	}
	for _, row := range rows {
		if row.BusinessID == "" && row.SpaceID == "" {
			continue
		}
		if row.BusinessID == "" || row.SpaceID == "" {
			return nil, fmt.Errorf("incomplete resource pool business binding for %s", userID)
		}
		binding := resourcePoolBusinessBinding{BusinessID: row.BusinessID, SpaceID: row.SpaceID}
		bindings = append(bindings, binding)
		// Directory defaults are copied from existing group grants. Saving a
		// roster manually makes it an independent authorization source.
		if row.Manual && status == "active" {
			readBindings = append(readBindings, binding)
		}
	}
	roleKeys, moduleIDs, ownerBusinessIDs := make([]string, 0), make([]string, 0), make([]string, 0)
	if err := tx.Table("user_roles ur").Distinct("r.role_key").
		Joins("JOIN roles r ON r.id = ur.role_id AND r.deleted_at IS NULL AND r.status = 'ACTIVE'").
		Where("ur.user_id = ? AND ur.deleted_at IS NULL", userID).Order("r.role_key").Pluck("r.role_key", &roleKeys).Error; err != nil {
		return nil, fmt.Errorf("load resource pool roles: %w", err)
	}
	if err := tx.Table("resource_pool_profile_modules").Where("user_id = ?", userID).
		Order("position, module_id").Pluck("module_id", &moduleIDs).Error; err != nil {
		return nil, fmt.Errorf("load resource pool modules: %w", err)
	}
	if err := tx.Table("resource_pool_business_owners").Where("user_id = ?", userID).
		Order("business_id").Pluck("business_id", &ownerBusinessIDs).Error; err != nil {
		return nil, fmt.Errorf("load resource pool owners: %w", err)
	}
	return map[string]any{
		"userId": userID, "userKey": person.UserKey, "username": person.Username,
		"status": status, "businessRevision": person.Version,
		"updatedAt": person.UpdatedAt, "sourceTimeMs": person.UpdatedAt.UnixMilli(),
		"businessBindings": bindings, "readBusinessBindings": readBindings,
		"roleKeys": roleKeys, "moduleIds": moduleIDs, "ownerBusinessIds": ownerBusinessIDs,
		"isOwner": person.IsOwner, "inSyncScope": person.InSyncScope, "employmentStatus": strings.ToLower(person.EmploymentStatus),
	}, nil
}
