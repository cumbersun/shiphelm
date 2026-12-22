package taskprogress

import (
	"context"
	"fmt"
	"strings"
	"time"

	bugv1 "gateai_aicp/packages/data-platform-contract/bugprogress/v1"
	"github.com/google/uuid"
)

func (s *Service) ScanBugs(ctx context.Context, r bugv1.ScanRequest) (*bugv1.ScanResponse, error) {
	if !s.Available() {
		return nil, ErrNotConfigured
	}
	if r.ScanAt.IsZero() || r.ScanAt.After(s.now().Add(time.Minute)) {
		return nil, fmt.Errorf("%w: invalid scan time", ErrInvalidResult)
	}
	if r.Limit <= 0 {
		r.Limit = 200
	}
	if r.Limit > 1000 {
		return nil, fmt.Errorf("%w: scan limit exceeds 1000", ErrInvalidResult)
	}
	for _, id := range []string{r.WorkspaceID, r.UpperBound, r.Cursor} {
		if id != "" {
			if _, err := uuid.Parse(id); err != nil {
				return nil, fmt.Errorf("%w: invalid scan locator", ErrInvalidResult)
			}
		}
	}
	if r.Cursor != "" && (r.UpperBound == "" || r.Cursor > r.UpperBound) {
		return nil, fmt.Errorf("%w: invalid scan cursor", ErrInvalidResult)
	}
	result := &bugv1.ScanResponse{ScanAt: r.ScanAt, UpperBound: r.UpperBound, Items: []bugv1.ScanCandidate{}}
	base := ` FROM bugs b LEFT JOIN bug_progress_current c ON c.bug_id=b.id WHERE b.created_at<=?
		AND COALESCE(` + BugCanonicalSpaceSQL + `, '')<>''`
	args := []any{r.ScanAt}
	if r.WorkspaceID != "" {
		base += ` AND (` + BugCanonicalSpaceSQL + `)=?`
		args = append(args, r.WorkspaceID)
	}
	// Scan all live subjects, not only recently updated rows. Data Platform can
	// restore a missing subject/timer even if Backend already has a valid result.
	base += ` AND ((b.deleted_at IS NULL AND b.status<>'closed') OR c.calculation_state<>'REMOVED'
		OR c.source_revision<>b.progress_revision OR c.next_evaluation_at IS NOT NULL
		OR EXISTS (SELECT 1 FROM bug_progress_abee_outbox a WHERE a.bug_id=b.id AND a.state IN ('PENDING','RUNNING','FAILED_RETRYABLE')))`
	if result.UpperBound == "" {
		if err := s.db.WithContext(ctx).Raw(`SELECT COALESCE(MAX(b.id::text),'')`+base, args...).Scan(&result.UpperBound).Error; err != nil {
			return nil, err
		}
	}
	if result.UpperBound == "" {
		return result, nil
	}
	query := `SELECT b.id::text AS bug_id, (` + BugCanonicalSpaceSQL + `) AS workspace_id,b.progress_revision,c.next_evaluation_at` + base + ` AND b.id<=?::uuid`
	args = append(args, result.UpperBound)
	if r.Cursor != "" {
		query += ` AND b.id>?::uuid`
		args = append(args, r.Cursor)
	}
	query += ` ORDER BY b.id LIMIT ?`
	args = append(args, r.Limit+1)
	if err := s.db.WithContext(ctx).Raw(query, args...).Scan(&result.Items).Error; err != nil {
		return nil, err
	}
	if len(result.Items) > r.Limit {
		result.Items = result.Items[:r.Limit]
		result.NextCursor = strings.TrimSpace(result.Items[len(result.Items)-1].BugID)
	}
	return result, nil
}
