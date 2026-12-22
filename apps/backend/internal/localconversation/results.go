package localconversation

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"strings"

	"gorm.io/gorm"
)

// Resolve only the explicitly referenced contiguous result events. The PG
// watermark fences Mongo's possibly uncommitted tail; current-batch events are
// supplied directly. Terminal state and final message commit together afterwards.
func (r *sqlRepository) resolveFinalText(ctx context.Context, tx *gorm.DB, run Run, events []protocol.RunEvent, ref protocol.FinalTextRef, terminalSeq int64) (string, error) {
	if ref.FirstSeq <= 0 || ref.Count <= 0 || ref.FirstSeq+int64(ref.Count) != terminalSeq || ref.Bytes <= 0 || int64(ref.Bytes) > int64(ref.Count)*protocol.ResultChunkBytes || len(ref.SHA256) != 64 {
		return "", errors.New("invalid final result reference")
	}
	var result strings.Builder
	next := ref.FirstSeq
	index := 0
	appendChunk := func(seq int64, name string, boot string, data []byte) error {
		if seq != next || name != string(protocol.EventResultChunk) || (run.AcceptedBootID != nil && boot != *run.AcceptedBootID) {
			return errors.New("missing or mismatched result chunk")
		}
		var chunk protocol.ResultChunk
		if err := json.Unmarshal(data, &chunk); err != nil {
			return err
		}
		if chunk.Index != index || chunk.SHA256 != ref.SHA256 || len(chunk.Content) > protocol.ResultChunkBytes || len(chunk.Content) > ref.Bytes-result.Len() {
			return errors.New("invalid result chunk")
		}
		result.WriteString(chunk.Content)
		next++
		index++
		return nil
	}
	for next <= run.PersistedThroughSeq && next < terminalSeq {
		through := min(run.PersistedThroughSeq, terminalSeq-1)
		var rows []StoredEvent
		var err error
		if r.events != nil {
			fenced := run
			fenced.PersistedThroughSeq = through
			rows, err = readCommittedEvents(ctx, tx, r.events, fenced, next-1, 100)
		} else {
			err = tx.Where("run_id=? AND seq>=? AND seq<=?", run.ID, next, through).Order("seq ASC").Limit(100).Find(&rows).Error
		}
		if err != nil {
			return "", err
		}
		if len(rows) == 0 {
			return "", errors.New("missing persisted result chunk")
		}
		for _, row := range rows {
			if err := appendChunk(row.Seq, row.EventName, row.ExecutionBootID, row.Data); err != nil {
				return "", err
			}
		}
	}
	for _, e := range events {
		if e.Seq < next || e.Seq >= terminalSeq {
			continue
		}
		if err := appendChunk(e.Seq, string(e.Name), e.ExecutionBootID, e.Data); err != nil {
			return "", err
		}
	}
	sum := sha256.Sum256([]byte(result.String()))
	if next != terminalSeq || index != ref.Count || result.Len() != ref.Bytes || hex.EncodeToString(sum[:]) != ref.SHA256 {
		return "", errors.New("final result checksum mismatch")
	}
	return result.String(), nil
}
