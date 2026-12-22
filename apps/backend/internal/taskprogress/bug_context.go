package taskprogress

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	bugv1 "gateai_aicp/packages/data-platform-contract/bugprogress/v1"
	"gorm.io/gorm"
)

// The chosen ownership relation is authoritative. A broken requirement must
// not fall through to a different project's or business's space.
const BugCanonicalSpaceSQL = `CASE
	WHEN b.space_id IS NOT NULL THEN b.space_id::text
	WHEN b.requirement_id IS NOT NULL THEN (SELECT p.space_id::text FROM requirements r
		JOIN projects p ON p.id=r.project_id AND p.deleted_at IS NULL WHERE r.id=b.requirement_id AND r.deleted_at IS NULL)
	WHEN b.project_id IS NOT NULL THEN (SELECT p.space_id::text FROM projects p WHERE p.id=b.project_id AND p.deleted_at IS NULL)
	ELSE COALESCE((SELECT sb.space_id::text FROM space_business sb
		WHERE sb.business_id::text=b.primary_business_id AND sb.deleted_at IS NULL ORDER BY sb.created_at DESC LIMIT 1),
		(SELECT pb.space_id::text FROM parent_business_info pb
		WHERE pb.business_id::text=b.primary_business_id OR pb.id::text=b.primary_business_id LIMIT 1)) END`

// BugSnapshot is internal mutation state; PrimaryBusinessID is intentionally
// absent from the rule context because it only affects ownership/invalidations.
type BugSnapshot struct {
	Context           bugv1.Context
	PrimaryBusinessID string
	UpdatedAt         time.Time
}

type bugSourceRow struct {
	BugID             string
	BugNo             string
	WorkspaceID       string
	Status            string
	Severity          string
	DiscoveryPhase    string
	CreatedAt         time.Time
	UpdatedAt         time.Time
	LastSuspendedAt   *time.Time
	ProgressRevision  int64
	RequirementID     string
	ProjectID         string
	PrimaryBusinessID string
	DeletedAt         *time.Time
	Assignees         []byte
}

func (s *Service) GetBugContext(ctx context.Context, bugID string) (*bugv1.Context, error) {
	if !s.Available() {
		return nil, ErrNotConfigured
	}
	snapshot, err := readBugSnapshot(ctx, s.db, bugID, s.now())
	if err != nil {
		return nil, err
	}
	c := snapshot.Context
	if c.DeletedAt != nil {
		c = bugv1.Context{BugID: c.BugID, WorkItemType: "bug", WorkspaceID: c.WorkspaceID, Status: c.Status,
			ProgressRevision: c.ProgressRevision, DeletedAt: c.DeletedAt, AssigneeUserIDs: []string{}, Timezone: "Asia/Shanghai", FetchedAt: c.FetchedAt}
	}
	return &c, nil
}

func readBugSnapshot(ctx context.Context, db *gorm.DB, bugID string, now time.Time) (*BugSnapshot, error) {
	var row bugSourceRow
	err := db.WithContext(ctx).Raw(`SELECT b.id::text AS bug_id, b.bug_no,
		COALESCE(`+BugCanonicalSpaceSQL+`, '') AS workspace_id,
		b.status,b.severity,b.discovery_phase,b.created_at,b.updated_at,b.last_suspended_at,b.progress_revision,
		COALESCE(b.requirement_id::text,'') AS requirement_id, COALESCE(b.project_id::text,'') AS project_id,
		b.primary_business_id,b.deleted_at,
		COALESCE((SELECT jsonb_agg(a.user_id ORDER BY a.user_id) FROM (
			SELECT DISTINCT wi.assignee_user_id::text AS user_id FROM bug_work_items bw
			JOIN work_items wi ON wi.id=bw.work_item_id AND wi.deleted_at IS NULL
			WHERE bw.bug_id=b.id AND NULLIF(wi.assignee_user_id::text,'') IS NOT NULL
		) a), '[]'::jsonb) AS assignees
		FROM bugs b WHERE b.id::text=?`, strings.TrimSpace(bugID)).Scan(&row).Error
	if err != nil {
		return nil, err
	}
	if row.BugID == "" {
		return nil, ErrNotFound
	}
	if row.WorkspaceID == "" {
		return nil, fmt.Errorf("%w: bug has no canonical workspace", ErrInvalidResult)
	}
	var ids []string
	if err := json.Unmarshal(row.Assignees, &ids); err != nil {
		return nil, fmt.Errorf("decode bug assignees: %w", err)
	}
	c := bugv1.Context{BugID: row.BugID, BugNo: row.BugNo, WorkItemType: "bug", WorkspaceID: row.WorkspaceID,
		Status: row.Status, Severity: row.Severity, Priority: bugv1.Priority(row.Severity), DiscoveryPhase: row.DiscoveryPhase, IsOnline: bugv1.IsOnline(row.DiscoveryPhase),
		CreatedAt: row.CreatedAt, LastSuspendedAt: row.LastSuspendedAt, AssigneeUserIDs: bugv1.CanonicalIDs(ids), ProgressRevision: row.ProgressRevision,
		Timezone: "Asia/Shanghai", FetchedAt: now, RequirementID: row.RequirementID, ProjectID: row.ProjectID, DeletedAt: row.DeletedAt}
	return &BugSnapshot{Context: c, PrimaryBusinessID: row.PrimaryBusinessID, UpdatedAt: row.UpdatedAt}, nil
}

func lockBug(ctx context.Context, db *gorm.DB, bugID string) error {
	var id string
	if err := db.WithContext(ctx).Raw("SELECT id::text FROM bugs WHERE id::text=? FOR UPDATE", bugID).Scan(&id).Error; err != nil {
		return err
	}
	if id == "" {
		return ErrNotFound
	}
	return nil
}
