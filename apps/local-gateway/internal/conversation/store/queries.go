/**
 * @file apps/local-gateway/internal/conversation/store/queries.go
 * @module local-gateway/conversation/store
 * @description SQLite Store 的并发只读 Run、活动账本和未 ACK Outbox 查询。
 * @owner Snow-Web3-BE
 */
package store

import (
	"context"
	"database/sql"
	"errors"

	"gateai_aicp/packages/local-conversation-contract/protocol"
)

func (s *Store) Run(ctx context.Context, runID string) (LocalRun, error) {
	var row LocalRun
	var created, updated string
	err := s.db.QueryRowContext(ctx, `SELECT run_id, conversation_id, dispatch_version, dispatch_payload_sha256, execution_boot_id, provider,
		provider_session_id_before, provider_session_id_after, workspace_ref, local_state, next_seq, last_acked_seq, created_at, updated_at
		FROM local_runs WHERE run_id=?`, runID).Scan(&row.RunID, &row.ConversationID, &row.DispatchVersion, &row.PayloadSHA256, &row.ExecutionBootID, &row.Provider,
		&row.ProviderSessionIDBefore, &row.ProviderSessionIDAfter, &row.WorkspaceRef, &row.LocalState, &row.NextSeq, &row.LastAckedSeq, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return row, ErrRunNotFound
	}
	row.CreatedAt, row.UpdatedAt = parseTime(created), parseTime(updated)
	return row, err
}

func (s *Store) PendingOutbox(ctx context.Context, runID string, afterSeq int64, limit int) ([]protocol.RunEvent, error) {
	if limit <= 0 || limit > protocol.MaxEventBatchCount {
		limit = protocol.MaxEventBatchCount
	}
	rows, err := s.db.QueryContext(ctx, `SELECT seq, event_type, event_name, execution_boot_id, payload_json, emitted_at
		FROM event_outbox WHERE run_id=? AND seq>? ORDER BY seq LIMIT ?`, runID, afterSeq, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var events []protocol.RunEvent
	for rows.Next() {
		var event protocol.RunEvent
		var emitted string
		if err := rows.Scan(&event.Seq, &event.EventType, &event.Name, &event.ExecutionBootID, &event.Data, &emitted); err != nil {
			return nil, err
		}
		event.EmittedAt = protocol.RFC3339Time{Time: parseTime(emitted)}
		events = append(events, event)
	}
	return events, rows.Err()
}

func (s *Store) ActiveRuns(ctx context.Context) ([]ActiveRun, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT r.run_id, r.conversation_id, r.execution_boot_id, r.local_state, r.next_seq-1, r.last_acked_seq,
		l.pid, l.pgid, l.process_started_at, l.executable_identity, l.workspace_ref, l.state
		FROM active_run_ledger l JOIN local_runs r ON r.run_id=l.run_id ORDER BY r.created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var active []ActiveRun
	for rows.Next() {
		var row ActiveRun
		var started *string
		if err := rows.Scan(&row.RunID, &row.ConversationID, &row.ExecutionBootID, &row.LocalState, &row.LastLocalSeq, &row.LastAckedSeq,
			&row.PID, &row.PGID, &started, &row.ExecutableIdentity, &row.WorkspaceRef, &row.LedgerState); err != nil {
			return nil, err
		}
		if started != nil {
			parsed := parseTime(*started)
			row.ProcessStartedAt = &parsed
		}
		active = append(active, row)
	}
	return active, rows.Err()
}

func (s *Store) OutboxRanges(ctx context.Context) ([]protocol.OutboxRange, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT run_id,MIN(seq),MAX(seq) FROM event_outbox GROUP BY run_id ORDER BY run_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ranges []protocol.OutboxRange
	for rows.Next() {
		var item protocol.OutboxRange
		if err := rows.Scan(&item.RunID, &item.FirstSeq, &item.LastSeq); err != nil {
			return nil, err
		}
		ranges = append(ranges, item)
	}
	return ranges, rows.Err()
}

func (s *Store) RunsWithOutbox(ctx context.Context) ([]LocalRun, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT r.run_id,r.conversation_id,r.dispatch_version,r.dispatch_payload_sha256,r.execution_boot_id,r.provider,
		r.provider_session_id_before,r.provider_session_id_after,r.workspace_ref,r.local_state,r.next_seq,r.last_acked_seq,r.created_at,r.updated_at
		FROM local_runs r WHERE EXISTS (SELECT 1 FROM event_outbox e WHERE e.run_id=r.run_id) ORDER BY r.created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []LocalRun
	for rows.Next() {
		var run LocalRun
		var created, updated string
		if err := rows.Scan(&run.RunID, &run.ConversationID, &run.DispatchVersion, &run.PayloadSHA256, &run.ExecutionBootID, &run.Provider,
			&run.ProviderSessionIDBefore, &run.ProviderSessionIDAfter, &run.WorkspaceRef, &run.LocalState, &run.NextSeq, &run.LastAckedSeq, &created, &updated); err != nil {
			return nil, err
		}
		run.CreatedAt, run.UpdatedAt = parseTime(created), parseTime(updated)
		result = append(result, run)
	}
	return result, rows.Err()
}
