package bugprogress

import (
	"context"
	"database/sql"
	"errors"
	"time"

	taskstore "gateai_aicp/apps/data-platform/internal/database/postgres/repository/taskengine"
	bugv1 "gateai_aicp/packages/data-platform-contract/bugprogress/v1"
)

// The independent Redis scan lock coordinates runners; this durable lease also
// fences checkpoints after expiry and resumes the oldest unfinished window.
func (s *Store) BeginScan(ctx context.Context, workspace string, window time.Time, owner string, lease time.Duration) (*ScanRun, error) {
	var run *ScanRun
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		now := s.now()
		r := ScanRun{WorkspaceID: workspace, Owner: owner}
		var until time.Time
		err := tx.QueryRowContext(ctx, `SELECT id::text,scan_at,upper_bound,cursor,lease_until FROM bug_progress_scan_runs WHERE workspace_id=$1 AND state='RUNNING' FOR UPDATE`, workspace).Scan(&r.ID, &r.ScanAt, &r.UpperBound, &r.Cursor, &until)
		if err == nil {
			if until.After(now) {
				return nil
			}
			if _, err = tx.ExecContext(ctx, `UPDATE bug_progress_scan_runs SET owner=$2,lease_until=$3,updated_at=$4 WHERE id=$1::uuid`, r.ID, owner, now.Add(lease), now); err != nil {
				return err
			}
			run = &r
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		r.ID = taskstore.NewID()
		r.ScanAt = window.Truncate(5 * time.Minute).UTC()
		result, err := tx.ExecContext(ctx, `INSERT INTO bug_progress_scan_runs(id,workspace_id,scan_at,owner,lease_until,updated_at) VALUES($1::uuid,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING`, r.ID, workspace, r.ScanAt, owner, now.Add(lease), now)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if n == 1 {
			run = &r
		}
		return err
	})
	return run, err
}
func (s *Store) CommitScanPage(ctx context.Context, run ScanRun, page bugv1.ScanResponse, lease time.Duration) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		var owner, state, cursor string
		var until time.Time
		err := tx.QueryRowContext(ctx, `SELECT owner,state,cursor,lease_until FROM bug_progress_scan_runs WHERE id=$1::uuid FOR UPDATE`, run.ID).Scan(&owner, &state, &cursor, &until)
		if err != nil {
			return err
		}
		if owner != run.Owner || state != "RUNNING" || !until.After(s.now()) || cursor != run.Cursor {
			return ErrLeaseLost
		}
		for _, item := range page.Items {
			if _, err = s.enqueue(ctx, tx, Trigger{Key: "scan:" + run.ID + ":" + item.BugID, BugID: item.BugID, WorkspaceID: item.WorkspaceID, Revision: item.ProgressRevision, Cause: bugv1.CauseScan, OnlyIfIdle: true, InitializeIfNew: true}); err != nil {
				return err
			}
		}
		if page.NextCursor == "" {
			state = "SUCCEEDED"
		}
		// Enqueuing a page can outlive the lease. Roll back both jobs and cursor
		// rather than extending an already expired owner's lease.
		now := s.now()
		if !until.After(now) {
			return ErrLeaseLost
		}
		_, err = tx.ExecContext(ctx, `UPDATE bug_progress_scan_runs SET upper_bound=$2,cursor=$3,state=$4,lease_until=$5,processed_count=processed_count+$6,updated_at=$7 WHERE id=$1::uuid`, run.ID, page.UpperBound, page.NextCursor, state, now.Add(lease), len(page.Items), now)
		return err
	})
}
