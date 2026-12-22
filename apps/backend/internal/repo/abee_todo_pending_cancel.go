package repo

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// CancelReviewedPendingSource consumes a durable no_todo review of the exact
// latest source revision. It never tombstones a live message or deletes a Task;
// the original item/run/token and the immutable before/after audit are retained.
func (r *AbeeTodoRepository) CancelReviewedPendingSource(ctx context.Context, s AbeeTodoSourceRecheck, itemID, runID, version, evidenceDigest, reviewDigest string, maxAge time.Duration) (AbeeTodoEditIntent, error) {
	var out AbeeTodoEditIntent
	if r == nil || r.db == nil || itemID == "" || runID == "" || version == "" || !abeeTodoDigestPattern.MatchString(evidenceDigest) || !abeeTodoDigestPattern.MatchString(reviewDigest) {
		return out, fmt.Errorf("pending source cancellation requires exact reviewed scope")
	}
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		ok, err := sourceEditGuard(ctx, tx, s, maxAge, true)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("pending source cancellation lost source scope")
		}
		items, err := NewAbeeTodoRepository(tx).SourceEditItems(ctx, s)
		if err != nil {
			return err
		}
		if len(items) != 1 || items[0].ID != itemID {
			return fmt.Errorf("pending source cancellation requires one original item")
		}
		before, err := loadLockedEditItem(ctx, tx, itemID, s.Environment, s.AppID)
		if err != nil {
			return err
		}
		if before.ChatID != s.ChatID || before.SourceMessageID != s.SourceMessageID || before.MembershipGeneration != s.MembershipGeneration {
			return fmt.Errorf("pending source cancellation changed original identity")
		}
		existing, err := loadAbeeTodoEdit(tx, `item_id=?::uuid AND source_version=? AND mutation_kind='source_edit' FOR UPDATE`, itemID, version)
		if err != nil {
			return err
		}
		if existing != nil {
			if existing.Status != "APPLIED" || existing.After.Status != "CANCELLED" || existing.After.TaskGUID != "" || existing.RunID != runID || existing.EvidenceDigest != evidenceDigest || existing.ReviewDigest != reviewDigest {
				return fmt.Errorf("pending source cancellation replay changed review")
			}
			out = *existing
			return nil
		}
		if !PendingSourceEditEligible(before) || before.SourceVersion == version {
			return fmt.Errorf("pending source cancellation cannot affect a dispatched or unchanged item")
		}
		active, err := loadAbeeTodoEdit(tx, `item_id=?::uuid AND status IN ('PREPARED','PRECHECKING','PATCH_UNKNOWN')`, itemID)
		if err != nil {
			return err
		}
		if active != nil {
			return fmt.Errorf("pending source cancellation has an unresolved earlier edit")
		}
		run, err := NewAbeeTodoRunRepository(tx).Load(ctx, runID, s.Environment, s.AppID)
		if err != nil {
			return err
		}
		if run.ChatID != s.ChatID || run.MembershipGeneration != s.MembershipGeneration || run.SourceEditMessageID != s.SourceMessageID || run.RunKind != before.RunKind || run.DebugRunID != before.DebugRunID || run.EvidenceDigest != evidenceDigest || run.ReviewDigest != reviewDigest || run.ReviewDisposition != "no_todo" || run.ReviewedAt.IsZero() || run.ReviewedAt.Before(run.WindowEnd) || run.SubmittedAt != nil {
			return fmt.Errorf("pending source cancellation disagrees with frozen no_todo review")
		}
		after := before
		at := time.Now().UTC()
		after.SourceVersion, after.Status, after.LastErrorCode = version, "CANCELLED", ""
		after.CancelledAt = &at
		after.Revision++
		oldJSON, err := json.Marshal(before)
		if err != nil {
			return err
		}
		newJSON, err := json.Marshal(after)
		if err != nil {
			return err
		}
		out = AbeeTodoEditIntent{ID: uuid.NewString(), ItemID: itemID, RunID: runID, Environment: s.Environment, AppID: s.AppID, ChatID: s.ChatID, SourceMessageID: s.SourceMessageID, SourceVersion: version, MembershipGeneration: s.MembershipGeneration, EvidenceDigest: evidenceDigest, ReviewDigest: reviewDigest, Status: "APPLIED", ItemRevision: before.Revision, SourceCheckRevision: s.Revision, Before: before, After: after}
		if err := tx.Exec(`INSERT INTO lark_abee_group_todo_edits(id,item_id,run_id,environment,app_id,chat_id,source_message_id,source_version,membership_generation,evidence_digest,review_digest,before_value,after_value,item_revision,source_check_revision,status) VALUES (?::uuid,?::uuid,?::uuid,?,?,?,?,?,?,?,?,?::jsonb,?::jsonb,?,?,'APPLIED')`, out.ID, itemID, runID, s.Environment, s.AppID, s.ChatID, s.SourceMessageID, version, s.MembershipGeneration, evidenceDigest, reviewDigest, string(oldJSON), string(newJSON), before.Revision, s.Revision).Error; err != nil {
			return err
		}
		q := tx.Exec(`UPDATE lark_abee_group_todos SET source_version=?,status='CANCELLED',cancelled_at=?,last_error_code='',revision=revision+1,updated_at=now() WHERE id=?::uuid AND revision=? AND status=? AND task_guid IS NULL AND locked_until IS NULL`, version, at, itemID, before.Revision, before.Status)
		if q.Error != nil {
			return q.Error
		}
		if q.RowsAffected != 1 {
			return fmt.Errorf("pending source cancellation lost original item")
		}
		return nil
	})
	return out, err
}
