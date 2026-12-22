package bugprogress

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	taskstore "gateai_aicp/apps/data-platform/internal/database/postgres/repository/taskengine"
	bugv1 "gateai_aicp/packages/data-platform-contract/bugprogress/v1"
)

var ErrLeaseLost = errors.New("bug progress lease or generation lost")

type Trigger struct {
	Key, BugID, WorkspaceID, Cause, Traceparent string
	Revision                                    int64
	OnlyIfIdle, InitializeIfNew                 bool
}
type Job struct {
	ID, BugID, WorkspaceID, Cause, Traceparent, LeaseToken string
	Revision, Generation                                   int64
	Attempts                                               int
	Request                                                *bugv1.ResultRequest
}
type ScanRun struct {
	ID, WorkspaceID, UpperBound, Cursor, Owner string
	ScanAt                                     time.Time
}
type Store struct {
	db  *sql.DB
	now func() time.Time
}

func NewStore(db *sql.DB) (*Store, error) {
	if db == nil {
		return nil, errors.New("Bug progress PostgreSQL database is required")
	}
	return &Store{db: db, now: func() time.Time { return time.Now().UTC() }}, nil
}
func (s *Store) Ready(ctx context.Context) error {
	// Fail startup if migrations have not been applied, before consuming events.
	_, err := s.db.ExecContext(ctx, `SELECT 1 FROM bug_progress_subjects,bug_progress_jobs,bug_progress_scan_runs LIMIT 0`)
	return err
}
func (s *Store) transaction(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Store) Enqueue(ctx context.Context, tr Trigger) (bool, error) {
	if tr.Key == "" || tr.BugID == "" || tr.WorkspaceID == "" || tr.Revision < 1 || tr.Cause == "" {
		return false, errors.New("invalid Bug progress trigger")
	}
	var queued bool
	err := s.transaction(ctx, func(tx *sql.Tx) error { var err error; queued, err = s.enqueue(ctx, tx, tr); return err })
	return queued, err
}

func (s *Store) enqueue(ctx context.Context, tx *sql.Tx, tr Trigger) (bool, error) {
	now := s.now()
	if _, err := tx.ExecContext(ctx, `INSERT INTO bug_progress_subjects(bug_id,workspace_id) VALUES($1::uuid,$2::uuid) ON CONFLICT DO NOTHING`, tr.BugID, tr.WorkspaceID); err != nil {
		return false, err
	}
	var revision, generation, completed int64
	if err := tx.QueryRowContext(ctx, `SELECT source_revision,generation,completed_generation FROM bug_progress_subjects WHERE bug_id=$1::uuid FOR UPDATE`, tr.BugID).Scan(&revision, &generation, &completed); err != nil {
		return false, err
	}
	var duplicate bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM bug_progress_jobs WHERE trigger_key=$1)`, tr.Key).Scan(&duplicate); err != nil {
		return false, err
	}
	if duplicate || tr.Revision < revision || (tr.OnlyIfIdle && tr.Revision == revision && generation > completed) {
		return false, nil
	}
	if generation == 0 && tr.InitializeIfNew {
		tr.Cause = bugv1.CauseInitialize
	} else if tr.Revision > revision && tr.Cause == bugv1.CauseScan {
		tr.Cause = bugv1.CauseFieldChanged
	}
	generation++
	if _, err := tx.ExecContext(ctx, `UPDATE bug_progress_jobs SET state='SUPERSEDED',lease_token='',lease_until=NULL,updated_at=$2 WHERE bug_id=$1::uuid AND state IN ('READY','RUNNING','RETRY_WAIT')`, tr.BugID, now); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO bug_progress_jobs(id,trigger_key,bug_id,workspace_id,source_revision,generation,cause,traceparent,due_at,created_at,updated_at)
		VALUES($1::uuid,$2,$3::uuid,$4::uuid,$5,$6,$7,$8,$9,$9,$9)`, taskstore.NewID(), tr.Key, tr.BugID, tr.WorkspaceID, tr.Revision, generation, tr.Cause, tr.Traceparent, now); err != nil {
		return false, err
	}
	_, err := tx.ExecContext(ctx, `UPDATE bug_progress_subjects SET workspace_id=$2::uuid,source_revision=$3,generation=$4,next_evaluation_at=NULL,next_cause='',updated_at=$5 WHERE bug_id=$1::uuid`, tr.BugID, tr.WorkspaceID, tr.Revision, generation, now)
	return err == nil, err
}

// Timers live in PostgreSQL, including while the process is stopped. Activation
// locks the same subject as events/scans so a revision has only one active job.
func (s *Store) activateDue(ctx context.Context) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		var tr Trigger
		var due time.Time
		err := tx.QueryRowContext(ctx, `SELECT bug_id::text,workspace_id::text,source_revision,next_cause,next_evaluation_at FROM bug_progress_subjects
			WHERE next_evaluation_at<=$1 AND generation=completed_generation ORDER BY next_evaluation_at,bug_id LIMIT 1 FOR UPDATE SKIP LOCKED`, s.now()).Scan(&tr.BugID, &tr.WorkspaceID, &tr.Revision, &tr.Cause, &due)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		tr.Key = fmt.Sprintf("timer:%s:%d:%s:%s", tr.BugID, tr.Revision, tr.Cause, due.UTC().Format(time.RFC3339Nano))
		tr.OnlyIfIdle = true
		_, err = s.enqueue(ctx, tx, tr)
		return err
	})
}
func (s *Store) Claim(ctx context.Context, lease time.Duration) (*Job, error) {
	if err := s.activateDue(ctx); err != nil {
		return nil, err
	}
	now := s.now()
	var j Job
	var raw []byte
	err := s.db.QueryRowContext(ctx, `WITH candidate AS (SELECT id FROM bug_progress_jobs WHERE
		(state IN ('READY','RETRY_WAIT') AND due_at<=$1) OR (state='RUNNING' AND lease_until<=$1)
		ORDER BY due_at,id LIMIT 1 FOR UPDATE SKIP LOCKED)
		UPDATE bug_progress_jobs j SET state='RUNNING',lease_token=$2,lease_until=$3,attempts=attempts+1,updated_at=$1 FROM candidate c WHERE j.id=c.id
		RETURNING j.id::text,j.bug_id::text,j.workspace_id::text,j.source_revision,j.generation,j.cause,j.traceparent,j.lease_token,j.attempts,j.request_json`, now, taskstore.NewID(), now.Add(lease)).Scan(&j.ID, &j.BugID, &j.WorkspaceID, &j.Revision, &j.Generation, &j.Cause, &j.Traceparent, &j.LeaseToken, &j.Attempts, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(raw) > 0 {
		if err = json.Unmarshal(raw, &j.Request); err != nil {
			return nil, err
		}
	}
	return &j, nil
}
func requireChanged(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrLeaseLost
	}
	return nil
}

// A result is frozen before HTTP PUT. Retries after an ambiguous response send
// exactly the same calculation ID, timestamps and body, never a fresh evaluation.
func (s *Store) SaveRequest(ctx context.Context, j Job, r bugv1.ResultRequest) error {
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return requireChanged(s.db.ExecContext(ctx, `UPDATE bug_progress_jobs SET request_json=$1::jsonb,updated_at=$2 WHERE id=$3::uuid AND state='RUNNING'
		AND lease_token=$4 AND lease_until>$2 AND (request_json IS NULL OR request_json=$1::jsonb)`, string(raw), s.now(), j.ID, j.LeaseToken))
}
func (s *Store) Complete(ctx context.Context, j Job, r bugv1.ResultRequest, resultID string) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		var generation int64
		if err := tx.QueryRowContext(ctx, `SELECT generation FROM bug_progress_subjects WHERE bug_id=$1::uuid FOR UPDATE`, j.BugID).Scan(&generation); err != nil {
			return err
		}
		if generation != j.Generation {
			return ErrLeaseLost
		}
		if err := requireChanged(tx.ExecContext(ctx, `UPDATE bug_progress_jobs SET state='SUCCEEDED',result_id=$1,lease_token='',lease_until=NULL,last_error_code='',updated_at=$2
			WHERE id=$3::uuid AND state='RUNNING' AND lease_token=$4 AND lease_until>$2`, resultID, s.now(), j.ID, j.LeaseToken)); err != nil {
			return err
		}
		cause := bugv1.CauseDeadline
		if r.Result.RuleID == "B02" || r.Result.RuleID == "B03" {
			cause = bugv1.CauseSuspendedDay
		}
		_, err := tx.ExecContext(ctx, `UPDATE bug_progress_subjects SET completed_generation=$2,next_evaluation_at=$3,next_cause=$4,updated_at=$5 WHERE bug_id=$1::uuid`, j.BugID, j.Generation, r.Result.NextEvaluationAt, cause, s.now())
		return err
	})
}
func (s *Store) Retry(ctx context.Context, j Job, code string) error {
	now := s.now()
	delay := time.Second * time.Duration(1<<min(j.Attempts, 8))
	return requireChanged(s.db.ExecContext(ctx, `UPDATE bug_progress_jobs SET state='RETRY_WAIT',due_at=$1,last_error_code=$2,lease_token='',lease_until=NULL,updated_at=$3
		WHERE id=$4::uuid AND state='RUNNING' AND lease_token=$5 AND lease_until>$3`, now.Add(delay), code, now, j.ID, j.LeaseToken))
}
