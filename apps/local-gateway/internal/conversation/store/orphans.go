package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"gateai_aicp/packages/local-conversation-contract/protocol"
)

const orphanKeyPrefix = "pending_orphan:"

// RecordOrphan commits the recovery report together with removing the process
// ledger. A crash before the next hello must not lose the platform transition.
func (s *Store) RecordOrphan(ctx context.Context, orphan protocol.OrphanedRun) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		var bootID string
		err := tx.QueryRowContext(ctx, `SELECT execution_boot_id FROM active_run_ledger WHERE run_id=?`, orphan.RunID).Scan(&bootID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil // Already recovered or completed; never replace a terminal outcome.
		}
		if err != nil {
			return err
		}
		if bootID != orphan.ExecutionBootID {
			return errors.New("orphan execution identity mismatch")
		}
		body, err := json.Marshal(orphan)
		if err != nil {
			return err
		}
		now := timeText(time.Now())
		if _, err = tx.ExecContext(ctx, `INSERT INTO meta(key,value,updated_at) VALUES(?,?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value,updated_at=excluded.updated_at`, orphanKeyPrefix+orphan.RunID, string(body), now); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE local_runs SET local_state=?,updated_at=? WHERE run_id=?`, StateInterrupted, now, orphan.RunID); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM active_run_ledger WHERE run_id=?`, orphan.RunID)
		return err
	})
}

func (s *Store) PendingOrphans(ctx context.Context) ([]protocol.OrphanedRun, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT value FROM meta WHERE substr(key,1,?)=? ORDER BY key`, len(orphanKeyPrefix), orphanKeyPrefix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	orphans := make([]protocol.OrphanedRun, 0)
	for rows.Next() {
		var body string
		var orphan protocol.OrphanedRun
		if err := rows.Scan(&body); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(body), &orphan); err != nil {
			return nil, err
		}
		orphans = append(orphans, orphan)
	}
	return orphans, rows.Err()
}

// AckOrphan removes only the exact report sent on this connection, and only
// when the platform confirms a terminal outcome. Older servers may omit it.
func (s *Store) AckOrphan(ctx context.Context, orphan protocol.OrphanedRun, platformStatus string) error {
	switch platformStatus {
	case StateInterrupted, StateCompleted, StateFailed, StateStopped:
	default:
		return nil
	}
	body, err := json.Marshal(orphan)
	if err != nil {
		return err
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM meta WHERE key=? AND value=?`, orphanKeyPrefix+orphan.RunID, string(body))
		return err
	})
}
