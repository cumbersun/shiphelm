package repo

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
)

type AbeeDailyEditorCheckpoint struct {
	Receipt   string
	Trace     string
	Attempts  int
	ElapsedMS int64
}
type AbeeDailyEditorCheckpointRepository interface {
	LoadEditorCheckpoint(context.Context, AbeeDailySummaryJob, string) (*AbeeDailyEditorCheckpoint, error)
	SaveEditorCheckpoint(context.Context, AbeeDailySummaryJob, string, AbeeDailyEditorCheckpoint) (bool, error)
}

func (r *abeeDailySummaryJobRepository) LoadEditorCheckpoint(ctx context.Context, j AbeeDailySummaryJob, digest string) (*AbeeDailyEditorCheckpoint, error) {
	if r == nil || r.db == nil || validateClaimedAbeeDailySummaryJob(j) != nil || !abeeTodoDigestPattern.MatchString(digest) {
		return nil, fmt.Errorf("editor checkpoint requires exact claimed job and input digest")
	}
	var rows []struct {
		Receipt   string
		Trace     string
		Digest    string
		Attempts  int
		ElapsedMS int64
	}
	err := r.db.WithContext(ctx).Raw(`SELECT c.receipt,c.trace,c.receipt_digest AS digest,c.editor_attempts AS attempts,c.editor_elapsed_ms AS elapsed_ms
 FROM lark_abee_daily_editor_checkpoints c JOIN lark_abee_daily_summary_jobs j ON j.id=c.job_id
 WHERE j.id=?::uuid AND j.environment=? AND j.app_id=? AND j.chat_id=? AND j.group_scope=? AND j.run_kind=? AND j.debug_run_id=?
 AND j.membership_generation=? AND j.window_start=? AND j.window_end=? AND j.status='CLAIMED' AND j.attempt_count=? AND j.locked_until>now() AND c.input_digest=?`, j.ID, j.Environment, j.AppID, j.ChatID, j.GroupScope, j.RunKind, j.DebugRunID, j.MembershipGeneration, j.WindowStart, j.WindowEnd, j.AttemptCount, digest).Scan(&rows).Error
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	v := rows[0]
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(v.Receipt+"\x00"+v.Trace)))
	if hash != v.Digest || (!json.Valid([]byte(v.Receipt)) || !json.Valid([]byte(v.Trace))) || v.Attempts < 1 || v.Attempts > 2 || v.ElapsedMS < 0 {
		return nil, fmt.Errorf("invalid editor checkpoint receipt")
	}
	return &AbeeDailyEditorCheckpoint{Receipt: v.Receipt, Trace: v.Trace, Attempts: v.Attempts, ElapsedMS: v.ElapsedMS}, nil
}
func (r *abeeDailySummaryJobRepository) SaveEditorCheckpoint(ctx context.Context, j AbeeDailySummaryJob, digest string, v AbeeDailyEditorCheckpoint) (bool, error) {
	if r == nil || r.db == nil || validateClaimedAbeeDailySummaryJob(j) != nil || !abeeTodoDigestPattern.MatchString(digest) || (!json.Valid([]byte(v.Receipt)) || !json.Valid([]byte(v.Trace))) || len(v.Receipt) > 2<<20 || v.Attempts < 1 || v.Attempts > 2 || v.ElapsedMS < 0 {
		return false, fmt.Errorf("invalid validated editor checkpoint")
	}
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(v.Receipt+"\x00"+v.Trace)))
	result := r.db.WithContext(ctx).Exec(`INSERT INTO lark_abee_daily_editor_checkpoints(job_id,input_digest,receipt,trace,receipt_digest,editor_attempts,editor_elapsed_ms)
 SELECT j.id,?,?,?,?,?,? FROM lark_abee_daily_summary_jobs j
 WHERE j.id=?::uuid AND j.environment=? AND j.app_id=? AND j.chat_id=? AND j.group_scope=? AND j.run_kind=? AND j.debug_run_id=?
 AND j.membership_generation=? AND j.window_start=? AND j.window_end=? AND j.status='CLAIMED' AND j.attempt_count=? AND j.locked_until>now()
 ON CONFLICT(job_id,input_digest) DO NOTHING`, digest, v.Receipt, v.Trace, hash, v.Attempts, v.ElapsedMS, j.ID, j.Environment, j.AppID, j.ChatID, j.GroupScope, j.RunKind, j.DebugRunID, j.MembershipGeneration, j.WindowStart, j.WindowEnd, j.AttemptCount)
	if result.Error != nil {
		return false, result.Error
	}
	if result.RowsAffected == 1 {
		return true, nil
	}
	prior, err := r.LoadEditorCheckpoint(ctx, j, digest)
	return err == nil && prior != nil && prior.Receipt == v.Receipt && prior.Trace == v.Trace, err
}
