package competitormonitor

import (
	"context"

	"gorm.io/gorm"
)

// SQLDirectory deliberately uses exact Owner bindings, without the parent-role
// fallback used by other product features.
type SQLDirectory struct {
	DB *gorm.DB
}

func (d SQLDirectory) Resolve(ctx context.Context, m Monitor, key string) (Routing, error) {
	result := Routing{}
	route, _ := m.routeForTaxonomy(key)
	id := route.BusinessID
	if id == "" {
		return result, nil
	}
	if d.DB == nil {
		return result, ErrUnavailable
	}
	var business struct {
		ID   string
		Name string
	}
	q := d.DB.WithContext(ctx).Raw(`SELECT b.id,b.name FROM business b JOIN space_business sb ON sb.business_id=b.id AND sb.space_id=? AND sb.deleted_at IS NULL WHERE b.id=? AND b.deleted_at IS NULL AND b.status='ACTIVE'`, m.SpaceID, id).Scan(&business)
	if q.Error != nil {
		return result, q.Error
	}
	if business.ID == "" {
		return result, nil
	}
	result.BusinessID = business.ID
	result.BusinessName = business.Name
	var owners []Owner
	e := d.DB.WithContext(ctx).Raw(`SELECT DISTINCT u.id AS user_id,u.username AS name,COALESCE(p.lark_user_id,'') AS lark_user_id
FROM resource_pool_business_owners o
JOIN resource_pool_profiles p ON p.user_id=o.user_id
JOIN users u ON u.id=o.user_id AND u.deleted_at IS NULL AND LOWER(u.status)='active'
JOIN resource_pool_businesses rb ON rb.user_id=o.user_id AND rb.space_id=? AND rb.business_id=o.business_id
WHERE o.business_id=? AND p.in_sync_scope=TRUE AND p.employment_status='ACTIVE'
  AND (
    SELECT UPPER(TRIM(r.role_key)) FROM user_roles ur
    JOIN roles r ON r.id=ur.role_id AND r.deleted_at IS NULL AND r.status='ACTIVE'
    WHERE ur.user_id=u.id AND ur.deleted_at IS NULL
    ORDER BY ur.created_at DESC NULLS LAST,ur.id DESC LIMIT 1
  )='PD'
ORDER BY u.id`, m.SpaceID, id).Scan(&owners).Error
	if e != nil {
		return result, e
	}
	result.Owners = owners
	return result, nil
}

// CanRouteBusiness validates exact active membership in the authorized space,
// without resolving (or freezing) the resource-pool Owner.
func (d SQLDirectory) CanRouteBusiness(ctx context.Context, space, business string) (bool, error) {
	if d.DB == nil {
		return false, ErrUnavailable
	}
	var count int64
	err := d.DB.WithContext(ctx).Raw(`SELECT COUNT(*) FROM business b JOIN space_business sb ON sb.business_id=b.id AND sb.space_id=? AND sb.deleted_at IS NULL WHERE b.id=? AND b.deleted_at IS NULL AND b.status='ACTIVE'`, space, business).Scan(&count).Error
	return count > 0, err
}

// ResolveFallbackOwner looks up the configured Codrive user key and uses the
// synchronized Lark identity. The key itself is never sent as an @ mention.
func (d SQLDirectory) ResolveFallbackOwner(ctx context.Context, key string) (Owner, error) {
	if d.DB == nil {
		return Owner{}, ErrUnavailable
	}
	var rows []Owner
	err := d.DB.WithContext(ctx).Raw(`
SELECT u.id AS user_id, u.username AS name, COALESCE(p.lark_user_id, '') AS lark_user_id
FROM users u
JOIN resource_pool_profiles p ON p.user_id=u.id
WHERE LOWER(u.user_key)=LOWER(?) AND u.deleted_at IS NULL AND LOWER(u.status)='active'
  AND p.in_sync_scope=TRUE AND p.employment_status='ACTIVE'
LIMIT 2`, key).Scan(&rows).Error
	if err != nil {
		return Owner{}, err
	}
	if len(rows) != 1 {
		return Owner{}, ErrUnavailable
	}
	return rows[0], nil
}
