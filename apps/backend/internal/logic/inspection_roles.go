package logic

import (
	"context"
	"fmt"

	"gateai_aicp/apps/backend/internal/types"
	"gorm.io/gorm"
)

// The caller owns the users transaction. Omission preserves existing bindings.
// Replace only staff roles; administrative and OWNER bindings remain untouched.
func replaceInspectionRole(tx *gorm.DB, userID string, key *string) error {
	if key == nil {
		return nil
	}
	var role struct{ ID string }
	result := tx.Raw(`SELECT id FROM roles WHERE role_key = ? AND status = 'ACTIVE' AND deleted_at IS NULL FOR SHARE`, *key).Scan(&role)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("%w: role %q does not exist or is inactive", ErrInspectionUserInvalid, *key)
	}
	// Soft-delete old staff bindings, including inactive/deleted roles, keeping history.
	if err := tx.Exec(`UPDATE user_roles ur SET deleted_at = now(), updated_at = now()
        FROM roles r WHERE ur.role_id = r.id AND ur.user_id = ? AND ur.deleted_at IS NULL
        AND ur.role_id <> ? AND UPPER(TRIM(r.role_key)) NOT IN
        ('OWNER','ADMIN','SYSTEM_ADMIN','SPACE_ADMIN','SUPER_ADMIN')`, userID, role.ID).Error; err != nil {
		return err
	}
	return tx.Exec(`INSERT INTO user_roles (user_id, role_id) VALUES (?, ?)
        ON CONFLICT (user_id, role_id) WHERE deleted_at IS NULL DO NOTHING`, userID, role.ID).Error
}

// LoadInspectionRoles reads current PostgreSQL bindings, independent of credential caches.
func LoadInspectionRoles(ctx context.Context, db *gorm.DB, userIDs []string) (map[string][]types.InspectionRole, error) {
	out := make(map[string][]types.InspectionRole)
	ids := make([]string, 0, len(userIDs))
	for _, id := range userIDs {
		if _, ok := out[id]; ok {
			continue
		}
		out[id] = []types.InspectionRole{}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return out, nil
	}
	if db == nil {
		return nil, ErrInspectionStoreUnavailable
	}
	var rows []struct {
		UserID   string
		RoleKey  string
		RoleName string
	}
	err := db.WithContext(ctx).Table("user_roles ur").
		Joins("JOIN roles r ON r.id = ur.role_id").
		Where("ur.user_id IN ? AND ur.deleted_at IS NULL AND r.deleted_at IS NULL AND r.status = ?", ids, "ACTIVE").
		Select("ur.user_id, r.role_key, r.name AS role_name").
		Order("r.sort_order ASC, r.role_key ASC").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.UserID] = append(out[row.UserID], types.InspectionRole{RoleKey: row.RoleKey, RoleName: row.RoleName})
	}
	return out, nil
}
