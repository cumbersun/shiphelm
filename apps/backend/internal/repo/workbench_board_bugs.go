package repo

import (
	"context"
	"fmt"
	"gorm.io/gorm"
	"strings"
	"time"

	platformtypes "gateai_aicp/apps/backend/internal/types"
)

func (r *workbenchBoardRepository) FindBoardBugs(ctx context.Context, userID string, completedSince time.Time) ([]WorkbenchBoardRow, error) {
	rows := []WorkbenchBoardRow{}
	userID = strings.TrimSpace(userID)
	if !r.Available() || userID == "" {
		return rows, nil
	}
	query := r.boardBugsQuery(ctx, userID, completedSince)

	err := query.Order("b.id ASC").Scan(&rows).Error
	return rows, err
}

func (r *workbenchBoardRepository) boardBugsQuery(ctx context.Context, userID string, completedSince time.Time) *gorm.DB {
	query := r.db.WithContext(ctx).Table("bugs AS b").Select(`
        b.id::text AS id, COALESCE(b.space_id::text,bp.space_id::text,rp.space_id::text) AS space_id, b.title, 'bug' AS work_item_type,
        b.id::text AS bug_id, b.bug_no, b.title AS bug_title,
        b.status AS bug_status, b.severity AS bug_severity,
        b.bug_type, b.client_type AS bug_client_type,
        b.discovery_method AS bug_discovery_method,
        b.discovery_phase AS bug_discovery_phase,
        b.primary_business_id AS bug_primary_business_id,
        u.id::text AS assignee_user_id, u.username AS assignee_name,
        u.avatar_url AS assignee_avatar_url,
        COALESCE((
            SELECT STRING_AGG(DISTINCT assigned.user_id, ',' ORDER BY assigned.user_id)
            FROM (
                SELECT b.assignee_user_id::text AS user_id
                WHERE b.assignee_user_id IS NOT NULL
                UNION ALL
                SELECT wi.assignee_user_id::text AS user_id
                FROM bug_work_items bw
                JOIN work_items wi ON wi.id = bw.work_item_id
                WHERE bw.bug_id = b.id AND wi.deleted_at IS NULL AND wi.assignee_user_id IS NOT NULL
            ) assigned
        ), '') AS assignee_user_ids,
        b.created_at, b.updated_at, b.closed_at AS completed_at,
        br.id::text AS requirement_id, br.title AS requirement_title,
        br.requirement_no AS requirement_no, br.summary AS requirement_summary`).
		Joins(`LEFT JOIN LATERAL (
            SELECT candidate.user_id
            FROM (
                SELECT b.assignee_user_id::text AS user_id, 0 AS priority
                WHERE b.assignee_user_id IS NOT NULL
                UNION
                SELECT wi.assignee_user_id::text AS user_id, 1 AS priority
                FROM bug_work_items bw
                JOIN work_items wi ON wi.id = bw.work_item_id
                WHERE bw.bug_id = b.id AND wi.deleted_at IS NULL AND wi.assignee_user_id IS NOT NULL
            ) candidate
            ORDER BY candidate.priority, candidate.user_id
            LIMIT 1
        ) selected_assignee ON TRUE`).
		Joins("LEFT JOIN users u ON u.id::text = selected_assignee.user_id").
		Joins("LEFT JOIN requirements br ON br.id = b.requirement_id AND br.deleted_at IS NULL").
		Joins("LEFT JOIN projects bp ON bp.id = b.project_id AND bp.deleted_at IS NULL").
		Joins("LEFT JOIN projects rp ON rp.id = br.project_id AND rp.deleted_at IS NULL").
		Where("b.deleted_at IS NULL").
		Where(`(b.assignee_user_id::text = ? OR b.created_by::text = ? OR b.watchers @> to_jsonb(?::text) OR EXISTS (
            SELECT 1 FROM bug_work_items bw JOIN work_items wi ON wi.id = bw.work_item_id
            WHERE bw.bug_id = b.id AND wi.deleted_at IS NULL AND wi.assignee_user_id = ?
        ))`, userID, userID, userID, userID).
		Where("b.status IN ?", []string{platformtypes.BugStatusNew, platformtypes.BugStatusReopened, platformtypes.BugStatusSuspended, platformtypes.BugStatusHandling, platformtypes.BugStatusResolved, platformtypes.BugStatusClosed}).
		Where("(b.status <> ? OR b.closed_at >= ?)", platformtypes.BugStatusClosed, completedSince)
	if len(r.excludedSpaceIDs) > 0 {
		query = query.Where("COALESCE(b.space_id::text, bp.space_id::text, rp.space_id::text, '') NOT IN ?", r.excludedSpaceIDs)
	}
	return query
}
func (r *workbenchBoardRepository) FindBoardBugsPage(ctx context.Context, userID string, since time.Time, status, after string, limit int) ([]WorkbenchBoardRow, int64, error) {
	if !r.Available() {
		return nil, 0, fmt.Errorf("bug board database unavailable")
	}
	base := r.db.WithContext(ctx).Table("(?) bb", r.boardBugsQuery(ctx, userID, since)).Where("CASE WHEN bug_status='closed' THEN 'completed' WHEN bug_status='resolved' THEN 'pending_review' WHEN bug_status='handling' THEN 'in_progress' ELSE 'pending' END = ?", status)
	var count int64
	if err := base.Session(&gorm.Session{}).Count(&count).Error; err != nil {
		return nil, 0, err
	}
	page := base.Session(&gorm.Session{})
	if after != "" {
		page = page.Where("id < ?", after)
	}
	rows := []WorkbenchBoardRow{}
	err := page.Order("id DESC").Limit(limit).Scan(&rows).Error
	return rows, count, err
}
