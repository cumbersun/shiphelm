package model

import (
	"context"
	"fmt"
	"strings"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

// RecentRequirementSelection contains the latest requirement selections made by a creator.
type RecentRequirementSelection struct {
	LeadBusinessID string `db:"lead_business_id"`
	ProjectID      string `db:"project_id"`
	ProjectName    string `db:"project_name"`
}

// FindRecentLeadBusinessIDByCreatorAndSpace preserves the existing model API.
func (m *customRequirementsModel) FindRecentLeadBusinessIDByCreatorAndSpace(ctx context.Context, creatorID, spaceID string) (string, error) {
	creatorID = strings.TrimSpace(creatorID)
	if creatorID == "" {
		return "", nil
	}
	args := []any{creatorID}
	conds := []string{"r.created_by = $1", "r.lead_business_id is not null", "r.deleted_at is null"}
	if spaceID = strings.TrimSpace(spaceID); spaceID != "" {
		args = append(args, spaceID)
		conds = append(conds, fmt.Sprintf("p.space_id = $%d", len(args)))
	}
	query := fmt.Sprintf(`select r.lead_business_id from %s r join projects p on p.id = r.project_id where %s and p.deleted_at is null order by r.created_at desc limit 1`, m.table, strings.Join(conds, " and "))
	var leadBusinessID string
	switch err := m.conn.QueryRowCtx(ctx, &leadBusinessID, query, args...); err {
	case nil:
		return leadBusinessID, nil
	case sqlx.ErrNotFound:
		return "", nil
	default:
		return "", err
	}
}

// FindRecentRequirementSelectionByCreatorAndSpace returns the newest non-empty
// lead_business_id and selected project for requirements created by creatorID,
// optionally scoped to spaceID.
func (m *customRequirementsModel) FindRecentRequirementSelectionByCreatorAndSpace(ctx context.Context, creatorID, spaceID string) (RecentRequirementSelection, error) {
	creatorID = strings.TrimSpace(creatorID)
	if creatorID == "" {
		return RecentRequirementSelection{}, nil
	}

	args := []any{creatorID}
	conds := []string{"r.created_by = $1", "r.lead_business_id is not null", "r.deleted_at is null"}
	if spaceID = strings.TrimSpace(spaceID); spaceID != "" {
		args = append(args, spaceID)
		conds = append(conds, fmt.Sprintf("p.space_id = $%d", len(args)))
	}

	query := fmt.Sprintf(`
        select r.lead_business_id, p.id as project_id, p.name as project_name
        from %s r
        join projects p on p.id = r.project_id
        where %s
          and p.deleted_at is null
        order by r.created_at desc
        limit 1`, m.table, strings.Join(conds, " and "))

	var selection RecentRequirementSelection
	switch err := m.conn.QueryRowCtx(ctx, &selection, query, args...); err {
	case nil:
		return selection, nil
	case sqlx.ErrNotFound:
		return RecentRequirementSelection{}, nil
	default:
		return RecentRequirementSelection{}, err
	}
}
