package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"time"
)

func insertTerminal(ctx context.Context, tx *sql.Tx, runID string, name protocol.EventName, data []byte, at time.Time) (protocol.RunEvent, error) {
	var seq int64
	var boot string
	if err := tx.QueryRowContext(ctx, `SELECT next_seq,execution_boot_id FROM local_runs WHERE run_id=?`, runID).Scan(&seq, &boot); err != nil {
		return protocol.RunEvent{}, err
	}
	events, err := protocol.ExpandTerminal(protocol.RunEvent{Seq: seq, ExecutionBootID: boot, EventType: protocol.EventLifecycle, Name: name, Data: data, EmittedAt: protocol.RFC3339Time{Time: at.UTC()}})
	if err != nil {
		return protocol.RunEvent{}, err
	}
	var last protocol.RunEvent
	for _, e := range events {
		last, err = insertEvent(ctx, tx, runID, e.EventType, e.Name, e.Data, at)
		if err != nil {
			return last, err
		}
	}
	return last, nil
}

// Only the oversized final suffix can be rewritten. The old server rejects
// this event before any document write. A fresh remote ACK must fence its prefix.
// Keep the exact original bytes/seq/hash for recovery and diagnostics.
func (s *Store) RecoverOversizedTerminal(ctx context.Context, runID string, remoteThrough int64) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		var next, acked int64
		var state string
		if err := tx.QueryRowContext(ctx, `SELECT next_seq,last_acked_seq,local_state FROM local_runs WHERE run_id=?`, runID).Scan(&next, &acked, &state); err != nil {
			return err
		}
		if remoteThrough != acked || next != remoteThrough+2 || (state != StateCompleted && state != StateFailed && state != StateStopped) {
			return errors.New("oversized recovery requires confirmed terminal suffix")
		}
		var e protocol.RunEvent
		var raw, hash []byte
		var at string
		if err := tx.QueryRowContext(ctx, `SELECT seq,event_type,event_name,execution_boot_id,payload_json,payload_sha256,emitted_at FROM event_outbox WHERE run_id=? AND seq=?`, runID, remoteThrough+1).Scan(&e.Seq, &e.EventType, &e.Name, &e.ExecutionBootID, &raw, &hash, &at); err != nil {
			return err
		}
		e.Data = json.RawMessage(raw)
		e.EmittedAt = protocol.RFC3339Time{Time: parseTime(at)}
		if protocol.ValidateRunEvents([]protocol.RunEvent{e}) == nil {
			return errors.New("cannot rewrite an uploadable event")
		}
		if _, err := protocol.ExpandTerminal(e); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO oversized_result_archive(run_id,seq,payload_json,payload_sha256,event_name,execution_boot_id,emitted_at) VALUES(?,?,?,?,?,?,?) ON CONFLICT(run_id,seq) DO NOTHING`, runID, e.Seq, raw, hash, e.Name, e.ExecutionBootID, at); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM event_outbox WHERE run_id=? AND seq=?`, runID, e.Seq); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE local_runs SET next_seq=? WHERE run_id=?`, e.Seq, runID); err != nil {
			return err
		}
		_, err := insertTerminal(ctx, tx, runID, e.Name, raw, e.EmittedAt.Time)
		return err
	})
}
