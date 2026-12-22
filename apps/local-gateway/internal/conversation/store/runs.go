/**
 * @file apps/local-gateway/internal/conversation/store/runs.go
 * @module local-gateway/conversation/store
 * @description Run dispatch、活动进程账本、Outbox seq、terminal 和累计 ACK 的原子 SQLite 操作。
 * @owner Snow-Web3-BE
 */
package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"gateai_aicp/packages/local-conversation-contract/protocol"
)

func timeText(value time.Time) string { return value.UTC().Format(time.RFC3339Nano) }

func parseTime(value string) time.Time {
	parsed, _ := time.Parse(time.RFC3339Nano, value)
	return parsed
}

func (s *Store) AcceptDispatch(ctx context.Context, dispatch DispatchRecord) (result AcceptResult, err error) {
	err = s.write(ctx, func(tx *sql.Tx) error {
		var version int
		var hash []byte
		var state string
		err := tx.QueryRowContext(ctx, `SELECT dispatch_version, dispatch_payload_sha256, local_state FROM local_runs WHERE run_id=?`, dispatch.RunID).Scan(&version, &hash, &state)
		if err == nil {
			if version != dispatch.DispatchVersion || !bytes.Equal(hash, dispatch.PayloadSHA256) {
				return ErrDuplicateConflict
			}
			result = AcceptResult{Duplicate: true, State: state}
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		now := timeText(time.Now())
		if _, err := tx.ExecContext(ctx, `INSERT INTO local_runs
			(run_id, conversation_id, dispatch_version, dispatch_payload_sha256, execution_boot_id, provider, provider_session_id_before, workspace_ref, local_state, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, dispatch.RunID, dispatch.ConversationID, dispatch.DispatchVersion, dispatch.PayloadSHA256, dispatch.ExecutionBootID, dispatch.Provider, dispatch.ProviderSessionIDBefore, dispatch.WorkspaceRef, StateStarting, now, now); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO active_run_ledger
			(run_id, execution_boot_id, workspace_ref, state, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`, dispatch.RunID, dispatch.ExecutionBootID, dispatch.WorkspaceRef, StateStarting, now, now)
		result = AcceptResult{State: StateStarting}
		return err
	})
	return result, err
}

func insertEvent(ctx context.Context, tx *sql.Tx, runID string, eventType protocol.EventType, name protocol.EventName, data []byte, emittedAt time.Time) (protocol.RunEvent, error) {
	if !json.Valid(data) {
		return protocol.RunEvent{}, errors.New("event payload is not valid JSON")
	}
	var seq int64
	var bootID string
	if err := tx.QueryRowContext(ctx, `SELECT next_seq, execution_boot_id FROM local_runs WHERE run_id=?`, runID).Scan(&seq, &bootID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return protocol.RunEvent{}, ErrRunNotFound
		}
		return protocol.RunEvent{}, err
	}
	digest := sha256.Sum256(data)
	now := timeText(time.Now())
	if _, err := tx.ExecContext(ctx, `INSERT INTO event_outbox
		(run_id, seq, event_type, event_name, execution_boot_id, payload_json, payload_sha256, emitted_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, runID, seq, eventType, name, bootID, data, digest[:], timeText(emittedAt), now); err != nil {
		return protocol.RunEvent{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE local_runs SET next_seq=next_seq+1, updated_at=? WHERE run_id=?`, now, runID); err != nil {
		return protocol.RunEvent{}, err
	}
	return protocol.RunEvent{Seq: seq, EventType: eventType, Name: name, ExecutionBootID: bootID, EmittedAt: protocol.RFC3339Time{Time: emittedAt.UTC()}, Data: append(json.RawMessage(nil), data...)}, nil
}

func (s *Store) MarkStarted(ctx context.Context, runID string, process ProcessIdentity, data []byte) (event protocol.RunEvent, err error) {
	err = s.write(ctx, func(tx *sql.Tx) error {
		now := timeText(time.Now())
		result, err := tx.ExecContext(ctx, `UPDATE active_run_ledger SET pid=?, pgid=?, process_started_at=?, executable_identity=?, state=?, updated_at=? WHERE run_id=?`, process.PID, process.PGID, timeText(process.StartedAt), process.ExecutableIdentity, StateRunning, now, runID)
		if err != nil {
			return err
		}
		if affected, _ := result.RowsAffected(); affected != 1 {
			return ErrRunNotFound
		}
		if _, err := tx.ExecContext(ctx, `UPDATE local_runs SET local_state=?, updated_at=? WHERE run_id=?`, StateRunning, now, runID); err != nil {
			return err
		}
		event, err = insertEvent(ctx, tx, runID, protocol.EventLifecycle, protocol.EventRunStarted, data, time.Now())
		return err
	})
	return event, err
}

// ReplaceActiveProcess updates the crash-recovery identity when an explicit
// provider resume rejection is rebuilt in the same Run. It deliberately does
// not append another run.started event.
func (s *Store) ReplaceActiveProcess(ctx context.Context, runID string, process ProcessIdentity) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		now := timeText(time.Now())
		result, err := tx.ExecContext(ctx, `UPDATE active_run_ledger
			SET pid=?, pgid=?, process_started_at=?, executable_identity=?, state=?, updated_at=?
			WHERE run_id=?`, process.PID, process.PGID, timeText(process.StartedAt), process.ExecutableIdentity, StateRunning, now, runID)
		if err != nil {
			return err
		}
		if affected, _ := result.RowsAffected(); affected != 1 {
			return ErrRunNotFound
		}
		return nil
	})
}

func (s *Store) AppendEvent(ctx context.Context, runID string, eventType protocol.EventType, name protocol.EventName, data []byte, emittedAt time.Time) (event protocol.RunEvent, err error) {
	err = s.write(ctx, func(tx *sql.Tx) error {
		var insertErr error
		event, insertErr = insertEvent(ctx, tx, runID, eventType, name, data, emittedAt)
		return insertErr
	})
	return event, err
}

func (s *Store) MarkStopping(ctx context.Context, runID string, data []byte) (event protocol.RunEvent, err error) {
	err = s.write(ctx, func(tx *sql.Tx) error {
		now := timeText(time.Now())
		result, err := tx.ExecContext(ctx, `UPDATE active_run_ledger SET state=?, updated_at=? WHERE run_id=?`, StateStopping, now, runID)
		if err != nil {
			return err
		}
		if affected, _ := result.RowsAffected(); affected != 1 {
			return ErrRunNotFound
		}
		if _, err := tx.ExecContext(ctx, `UPDATE local_runs SET local_state=?, updated_at=? WHERE run_id=?`, StateStopping, now, runID); err != nil {
			return err
		}
		event, err = insertEvent(ctx, tx, runID, protocol.EventLifecycle, protocol.EventRunStopping, data, time.Now())
		return err
	})
	return event, err
}

func (s *Store) UpdateProviderSession(ctx context.Context, runID, sessionID string) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE local_runs SET provider_session_id_after=?, updated_at=? WHERE run_id=?`, sessionID, timeText(time.Now()), runID)
		if err != nil {
			return err
		}
		if affected, _ := result.RowsAffected(); affected != 1 {
			return ErrRunNotFound
		}
		return nil
	})
}

func (s *Store) Complete(ctx context.Context, runID, terminalState string, name protocol.EventName, data []byte, emittedAt time.Time) (event protocol.RunEvent, err error) {
	if terminalState != StateCompleted && terminalState != StateFailed && terminalState != StateStopped {
		return event, errors.New("invalid terminal state")
	}
	err = s.write(ctx, func(tx *sql.Tx) error {
		var current string
		if err := tx.QueryRowContext(ctx, `SELECT local_state FROM local_runs WHERE run_id=?`, runID).Scan(&current); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrRunNotFound
			}
			return err
		}
		if current == StateCompleted || current == StateFailed || current == StateStopped || current == StateInterrupted {
			if current == terminalState {
				return nil
			}
			return errors.New("cannot replace terminal run outcome")
		}
		var insertErr error
		event, insertErr = insertTerminal(ctx, tx, runID, name, data, emittedAt)
		if insertErr != nil {
			return insertErr
		}
		now := timeText(time.Now())
		if _, err := tx.ExecContext(ctx, `UPDATE local_runs SET local_state=?, updated_at=? WHERE run_id=?`, terminalState, now, runID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM active_run_ledger WHERE run_id=?`, runID)
		return err
	})
	return event, err
}

func (s *Store) Ack(ctx context.Context, runID string, persistedThrough int64) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		var next, current int64
		if err := tx.QueryRowContext(ctx, `SELECT next_seq, last_acked_seq FROM local_runs WHERE run_id=?`, runID).Scan(&next, &current); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrRunNotFound
			}
			return err
		}
		if persistedThrough <= current {
			return nil
		}
		if persistedThrough >= next {
			persistedThrough = next - 1
		}
		if _, err := tx.ExecContext(ctx, `UPDATE local_runs SET last_acked_seq=?, updated_at=? WHERE run_id=?`, persistedThrough, timeText(time.Now()), runID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM event_outbox WHERE run_id=? AND seq<=?`, runID, persistedThrough)
		return err
	})
}
