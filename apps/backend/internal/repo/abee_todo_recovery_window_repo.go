package repo

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// AuthorizeSourceRevisionWindow is read-only. It proves that this submitted
// one-source revision used an original scoped retry; it grants no extra attempt
// and cannot authorize another item, source, campaign or unreviewed short run.
func (r *AbeeTodoRunRepository) AuthorizeSourceRevisionWindow(ctx context.Context, run AbeeTodoRun, item AbeeTodoItem, created, updated time.Time) (bool, error) {
	var p struct {
		RetryAttempt       int      `json:"retry_attempt"`
		RetrySourceHandles []string `json:"retry_source_handles"`
	}
	if r == nil || r.db == nil || json.Unmarshal([]byte(run.ResourcePartition), &p) != nil || p.RetryAttempt < 1 || len(p.RetrySourceHandles) != 1 || p.RetrySourceHandles[0] != item.SourceMessageID || run.ID != item.RunID || run.Environment != item.Environment || run.AppID != item.AppID || run.ChatID != item.ChatID || run.MembershipGeneration != item.MembershipGeneration || run.RunKind != item.RunKind || run.DebugRunID != item.DebugRunID || run.SourceEditMessageID != "" || run.WindowEnd.Sub(run.WindowStart) != time.Second || !created.Before(run.WindowStart) || updated.Before(run.WindowStart) || !updated.Before(run.WindowEnd) {
		return false, fmt.Errorf("source revision window lacks original retry scope")
	}
	var allowed bool
	err := r.db.WithContext(ctx).Raw(`SELECT EXISTS (
 SELECT 1 FROM lark_abee_group_todo_runs u JOIN lark_abee_group_todo_resource_retries q
 ON q.environment=u.environment AND q.app_id=u.app_id AND q.chat_id=u.chat_id AND q.membership_generation=u.membership_generation
 AND q.run_kind=u.run_kind AND q.debug_run_id=u.debug_run_id
 WHERE u.id=?::uuid AND u.environment=? AND u.app_id=? AND u.chat_id=? AND u.membership_generation=?
 AND u.run_kind=? AND u.debug_run_id=? AND u.window_start=? AND u.window_end=?
 AND u.evidence_digest=? AND u.review_disposition='ready' AND u.submitted_at IS NOT NULL
 AND q.window_start<=? AND ?<q.window_end AND q.window_end<=?
 AND jsonb_exists(q.source_attempts,?) AND (q.source_attempts->>?)::int>=?
)`, run.ID, item.Environment, item.AppID, item.ChatID, item.MembershipGeneration, run.RunKind, run.DebugRunID, run.WindowStart, run.WindowEnd, run.EvidenceDigest, created, created, updated, item.SourceMessageID, item.SourceMessageID, p.RetryAttempt).Scan(&allowed).Error
	return allowed, err
}
