package repo

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"gorm.io/gorm"
)

func (r *AbeeTodoRepository) BeginDoneCompletion(ctx context.Context, p AbeeTodoDoneProof, start AbeeTodoCompletionStart) (string, bool, error) {
	action, err := strconv.ParseInt(p.Reaction.ActionTime, 10, 64)
	if err != nil || (p.Item.Status != "CREATED" && p.Item.Status != "COMPLETED") || p.Item.TaskGUID == "" || p.Item.SourceURL == "" || start.ActivationAt.IsZero() || start.AttemptAt.IsZero() || start.TaskUpdatedAt.IsZero() || action <= start.ActivationAt.UnixMilli() || action > start.AttemptAt.UnixMilli() || (!start.AlreadyDone && start.TaskUpdatedAt.UnixMilli() >= action) {
		return "", false, fmt.Errorf("invalid completion activation or remote pre-read")
	}
	if len(p.Item.OwnerIDs()) > 1 {
		all, ok := AbeeTodoOwnerDone(p.Item, p.Reactions)
		if !ok {
			return "", false, fmt.Errorf("missing all-owner completion proof")
		}
		first, _ := strconv.ParseInt(all[0].ActionTime, 10, 64)
		if first <= start.ActivationAt.UnixMilli() || (!start.AlreadyDone && first <= start.TaskUpdatedAt.UnixMilli()) {
			return "", false, fmt.Errorf("stale shared completion proof")
		}
	}
	var id string
	ok, err := r.withDoneEvidence(ctx, p, true, func(tx *gorm.DB, ms int64) (bool, error) {
		var row struct{ ID string }
		// The item lock serializes all declarations for this task. An unresolved
		// earlier request blocks a new declaration as well as replay of the old one.
		result := tx.Raw(`INSERT INTO lark_abee_group_todo_completion_intents(todo_id,source_version,actor_open_id,reaction_id,action_time_ms,snapshot_version,reaction_generation,task_guid,item_revision,task_updated_at,activation_at,attempted_at,observed_done_before_attempt) SELECT ?::uuid,?,?,?,?,?,?,?,?,?,?,?,? WHERE NOT EXISTS(SELECT 1 FROM lark_abee_group_todo_completion_intents WHERE todo_id=?::uuid AND status IN ('EXECUTING','UNKNOWN')) ON CONFLICT(todo_id,source_version,actor_open_id,reaction_id,action_time_ms) DO NOTHING RETURNING id`, p.Item.ID, p.Item.SourceVersion, p.Reaction.Operator.OperatorID, p.Reaction.ReactionID, ms, p.SnapshotVersion, p.ReactionGeneration, p.Item.TaskGUID, p.Item.Revision, start.TaskUpdatedAt.UTC(), start.ActivationAt.UTC(), start.AttemptAt.UTC(), start.AlreadyDone, p.Item.ID).Scan(&row)
		id = row.ID
		return result.RowsAffected == 1, result.Error
	})
	return id, ok, err
}

// FinishDoneCompletion records only a remote read fact. Cancellation wins the
// local lifecycle race; the receipt still preserves what the GET actually saw.
func (r *AbeeTodoRepository) FinishDoneCompletion(ctx context.Context, id string, item AbeeTodoItem, status string, completed *time.Time) (bool, error) {
	if r == nil || r.db == nil || id == "" || item.ID == "" || item.Environment == "" || item.AppID == "" || item.TaskGUID == "" || (status != "UNKNOWN" && status != "VERIFIED" && status != "OBSERVED_DONE" && status != "INVALIDATED") || ((status == "UNKNOWN" || status == "INVALIDATED") != (completed == nil)) || (completed != nil && completed.IsZero()) {
		return false, fmt.Errorf("invalid completion result")
	}
	var applied bool
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var locked struct{ ID string }
		result := tx.Raw(`SELECT id FROM lark_abee_group_todos WHERE id=?::uuid AND environment=? AND app_id=? AND task_guid=? FOR UPDATE`, item.ID, item.Environment, item.AppID, item.TaskGUID).Scan(&locked)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return nil
		}
		result = tx.Exec(`UPDATE lark_abee_group_todo_completion_intents SET status=CASE WHEN observed_done_before_attempt AND ?='VERIFIED' THEN 'OBSERVED_DONE' ELSE ? END,remote_completed_at=?,verified_at=CASE WHEN ?::timestamptz IS NOT NULL THEN clock_timestamp() ELSE NULL END,updated_at=clock_timestamp() WHERE id=?::uuid AND todo_id=?::uuid AND task_guid=? AND source_version=? AND status IN ('EXECUTING','UNKNOWN') AND (?<>'OBSERVED_DONE' OR observed_done_before_attempt)`, status, status, completed, completed, id, item.ID, item.TaskGUID, item.SourceVersion, status)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return nil
		}
		if completed != nil {
			if err := tx.Exec(`UPDATE lark_abee_group_todos SET status='COMPLETED',completed_at=?,revision=revision+1,updated_at=now() WHERE id=?::uuid AND source_version=? AND status IN ('CREATED','COMPLETED') AND task_guid=?`, completed, item.ID, item.SourceVersion, item.TaskGUID).Error; err != nil {
				return err
			}
		}
		applied = true
		return nil
	})
	return applied, err
}
