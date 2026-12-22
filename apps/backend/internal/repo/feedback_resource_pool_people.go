package repo

import (
	"context"
	"strings"

	"gorm.io/gorm"
)

// Feedback snapshots read the current resource-pool role and multi-module
// relations. They do not depend on the retired profile role override columns.
type FeedbackResourcePoolPeopleReader struct{ db *gorm.DB }

func NewFeedbackResourcePoolPeopleReader(db *gorm.DB) *FeedbackResourcePoolPeopleReader {
	return &FeedbackResourcePoolPeopleReader{db: db}
}

func (r *FeedbackResourcePoolPeopleReader) ListPeople(ctx context.Context, query ResourcePoolPeopleQuery) (ResourcePoolPeopleResult, error) {
	result := ResourcePoolPeopleResult{List: []ResourcePoolPerson{}}
	if r == nil || r.db == nil {
		return result, ErrResourcePoolRepositoryNotConfigured
	}
	spaceID, businesses := strings.TrimSpace(query.SpaceID), cleanStringIDs(query.BusinessIDs)
	if spaceID == "" || len(businesses) == 0 {
		return result, nil
	}
	var rows []resourcePoolPersonRow
	err := r.db.WithContext(ctx).Raw(`SELECT p.user_id::text AS user_id,
		rb.business_id::text AS business_id,
		COALESCE(active_role.role_key, '') AS effective_role,
		(active_role.role_key IS NOT NULL) AS has_role,
		COALESCE(m.id::text, '') AS module_id,
		COALESCE(m.business_id::text, '') AS module_business_id
	FROM resource_pool_profiles p
	JOIN users u ON u.id = p.user_id AND u.deleted_at IS NULL AND LOWER(u.status) = 'active'
	JOIN resource_pool_businesses rb ON rb.user_id = p.user_id AND rb.space_id = ? AND rb.business_id IN ?
	JOIN business b ON b.id = rb.business_id AND b.deleted_at IS NULL AND b.status = 'ACTIVE'
	JOIN space_business sb ON sb.business_id = rb.business_id AND sb.space_id = rb.space_id AND sb.deleted_at IS NULL
	LEFT JOIN LATERAL (
		SELECT r.role_key FROM user_roles ur JOIN roles r ON r.id = ur.role_id
		WHERE ur.user_id = p.user_id AND ur.deleted_at IS NULL AND r.deleted_at IS NULL AND r.status = 'ACTIVE'
		ORDER BY ur.created_at DESC NULLS LAST, ur.id DESC LIMIT 1
	) active_role ON TRUE
	LEFT JOIN resource_pool_profile_modules rpm ON rpm.user_id = p.user_id
	LEFT JOIN business_modules m ON m.id = rpm.module_id AND m.space_id = rb.space_id
		AND m.business_id = rb.business_id AND m.deleted_at IS NULL AND m.status = 'ACTIVE'
	WHERE p.in_sync_scope = TRUE AND p.employment_status = 'ACTIVE'
	ORDER BY p.user_id, rb.business_id, rpm.position, rpm.module_id`, spaceID, businesses).Scan(&rows).Error
	if err != nil {
		return result, err
	}
	// Preserve every module row until node assignment checks the selected module.
	// feedbackInitialParticipants deduplicates the resulting role/user pairs.
	for _, row := range rows {
		person := ResourcePoolPerson{UserID: row.UserID, Businesses: []ResourcePoolBusinessRef{{ID: row.BusinessID}}}
		if row.HasRole {
			role := row.Role
			person.Role = &role
		}
		if row.ModuleID != "" {
			person.Module = &ResourcePoolModuleRef{ID: row.ModuleID, BusinessID: row.ModuleBusinessID}
		}
		result.List = append(result.List, person)
	}
	// Resolve each role at its nearest valid Owner level: the selected child
	// business before its root. Project only that level onto the selected line;
	// a role missing at every level stays empty rather than using general members.
	var defaults []struct {
		UserID     string
		Role       string
		BusinessID string
	}
	err = r.db.WithContext(ctx).Raw(`WITH RECURSIVE ancestors AS (
	  SELECT b.id AS selected_id, b.id, b.parent_id, ARRAY[b.id] AS path, 0 AS distance
  FROM business b JOIN space_business sb ON sb.business_id=b.id AND sb.space_id=? AND sb.deleted_at IS NULL
  WHERE b.id IN ? AND b.deleted_at IS NULL AND b.status='ACTIVE'
  UNION ALL
	  SELECT a.selected_id,b.id,b.parent_id,a.path || b.id,a.distance+1 FROM ancestors a
  JOIN business b ON b.id=a.parent_id AND b.deleted_at IS NULL AND b.status='ACTIVE'
  JOIN space_business sb ON sb.business_id=b.id AND sb.space_id=? AND sb.deleted_at IS NULL
  WHERE NOT b.id=ANY(a.path)
	 ), candidates AS (
	  SELECT o.user_id,a.selected_id AS business_id,a.distance FROM ancestors a
	  JOIN resource_pool_business_owners o ON o.business_id=a.id
	 ), valid_owners AS (
	 SELECT p.user_id, active_role.role_key AS role, c.business_id,c.distance
 FROM resource_pool_profiles p
 JOIN users u ON u.id=p.user_id AND u.deleted_at IS NULL AND LOWER(u.status)='active'
 JOIN LATERAL (
  SELECT r.role_key FROM user_roles ur JOIN roles r ON r.id=ur.role_id
  WHERE ur.user_id=p.user_id AND ur.deleted_at IS NULL AND r.deleted_at IS NULL AND r.status='ACTIVE'
  ORDER BY ur.created_at DESC NULLS LAST,ur.id DESC LIMIT 1
 ) active_role ON TRUE
 JOIN candidates c ON c.user_id=p.user_id
 WHERE p.in_sync_scope=TRUE AND p.employment_status='ACTIVE'
 AND EXISTS (SELECT 1 FROM resource_pool_businesses rb JOIN business b ON b.id=rb.business_id AND b.deleted_at IS NULL AND b.status='ACTIVE'
	 JOIN space_business sb ON sb.business_id=b.id AND sb.space_id=rb.space_id AND sb.deleted_at IS NULL WHERE rb.user_id=p.user_id AND rb.space_id=?)
	 ), ranked_owners AS (
	 SELECT user_id,role,business_id,DENSE_RANK() OVER (PARTITION BY business_id,UPPER(role) ORDER BY distance) AS owner_rank
	 FROM valid_owners
	 )
	 SELECT DISTINCT user_id::text AS user_id,role,business_id::text AS business_id
	 FROM ranked_owners WHERE owner_rank=1
 ORDER BY user_id,business_id`, spaceID, businesses, spaceID, spaceID).Scan(&defaults).Error
	if err != nil {
		return result, err
	}
	for _, p := range defaults {
		role := p.Role
		person := ResourcePoolPerson{UserID: p.UserID, Role: &role}
		if p.BusinessID != "" {
			person.Businesses = []ResourcePoolBusinessRef{{ID: p.BusinessID, IsOwner: true}}
		}
		result.List = append(result.List, person)
	}
	return result, nil
}
