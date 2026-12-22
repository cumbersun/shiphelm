package queryviews

import (
	"context"
	"fmt"
	"gorm.io/gorm"
	"slices"
)

// A business includes members of groups bound to it or to its parent.
// Group/user membership is evaluated on each read, never expanded into a saved snapshot.
const businessMemberJoins = `
 JOIN business granted ON (granted.id=b.id OR granted.id=b.parent_id)
 JOIN business_user_group_permissions permission ON permission.business_id=granted.id AND permission.deleted_at IS NULL
 JOIN user_groups ug ON ug.id=permission.user_group_id AND ug.deleted_at IS NULL
 JOIN user_group_members member ON member.user_group_id=ug.id AND member.deleted_at IS NULL
 LEFT JOIN business parent ON parent.id=b.parent_id`
const activeBusinessMembers = ` b.deleted_at IS NULL AND b.status='ACTIVE' AND granted.deleted_at IS NULL AND granted.status='ACTIVE'
 AND (b.parent_id IS NULL OR (parent.deleted_at IS NULL AND parent.status='ACTIVE'))`

func (s Store) ReadableBusinessViewIDs(ctx context.Context, userID, viewID string) ([]string, error) {
	ids := []string{}
	query := `SELECT DISTINCT s.view_id::text FROM query_view_settings s
 JOIN query_views v ON v.id=s.view_id AND v.deleted_at IS NULL
 JOIN business b ON COALESCE(s.settings->'readBusinessIds','[]'::jsonb) @> jsonb_build_array(b.id::text)` + businessMemberJoins + ` WHERE ` + activeBusinessMembers + ` AND member.user_id=?`
	args := []any{userID}
	if viewID != "" {
		query += ` AND s.view_id=?`
		args = append(args, viewID)
	}
	err := s.DB.WithContext(ctx).Raw(query, args...).Scan(&ids).Error
	return ids, err
}

func validateReadBusinesses(db *gorm.DB, space string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	unique := []string{}
	for _, id := range ids {
		if !slices.Contains(unique, id) {
			unique = append(unique, id)
		}
	}
	var count int64
	if err := db.Raw(`SELECT count(DISTINCT b.id)`+availableBusinessFrom+` AND b.id IN ?`, space, unique).Scan(&count).Error; err != nil {
		return err
	}
	if count != int64(len(unique)) {
		return fmt.Errorf("请选择当前空间有效的可见业务线")
	}
	return nil
}

func (s Store) ValidateReadBusinesses(ctx context.Context, space string, ids []string) error {
	return validateReadBusinesses(s.DB.WithContext(ctx), space, ids)
}

func (s Store) populateBusinessMembers(ctx context.Context, businesses []Business) error {
	if len(businesses) == 0 {
		return nil
	}
	ids := []string{}
	for i := range businesses {
		ids = append(ids, businesses[i].ID)
		businesses[i].MemberIDs = []string{}
	}
	var rows []struct{ BusinessID, UserID string }
	if err := s.DB.WithContext(ctx).Raw(`SELECT DISTINCT b.id::text AS business_id,member.user_id::text AS user_id FROM business b`+businessMemberJoins+` WHERE `+activeBusinessMembers+` AND b.id IN ?`, ids).Scan(&rows).Error; err != nil {
		return err
	}
	members := map[string][]string{}
	for _, row := range rows {
		members[row.BusinessID] = append(members[row.BusinessID], row.UserID)
	}
	for i := range businesses {
		businesses[i].MemberIDs = append(businesses[i].MemberIDs, members[businesses[i].ID]...)
	}
	return nil
}
