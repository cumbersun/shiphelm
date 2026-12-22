package repo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"
)

var ErrAbeeTodoSourceReconciliation = errors.New("Abee TODO source already has items; reconcile its edit before creating more")

type AbeeTodoSourceReconciliationError struct{ SourceMessageID string }

func (e *AbeeTodoSourceReconciliationError) Error() string {
	return ErrAbeeTodoSourceReconciliation.Error() + ": " + e.SourceMessageID
}
func (e *AbeeTodoSourceReconciliationError) Unwrap() error { return ErrAbeeTodoSourceReconciliation }

// AbeeTodoSubmission carries one independently reviewed action. CandidateHandle
// is only stable inside a frozen run; the repository derives the durable key.
type AbeeTodoSubmission struct {
	SupplementSourceIDs []string
	CandidateHandle     string
	EvidenceQuote       string
	DeferredCandidates  []AbeeTodoCandidateReceipt
	Item                AbeeTodoItem
}

func abeeTodoRunItemKey(runID, handle string) string {
	sum := sha256.Sum256([]byte(runID + "\x00" + handle))
	return hex.EncodeToString(sum[:])
}

// SubmitReviewedRun commits the ready review receipt and all accepted items
// together. Source row locks
// serialize competing submissions and recall tombstones. An edited source
// with any earlier item is deferred for explicit reconciliation, never matched
// by title or order. Lark message freshness must be checked by the caller.
func (r *AbeeTodoRepository) SubmitReviewedRun(ctx context.Context, runID, environment, appID, evidenceDigest, reviewDigest string, submissions []AbeeTodoSubmission) ([]AbeeTodoItem, error) {
	return r.submitReviewedRun(ctx, runID, environment, appID, evidenceDigest, reviewDigest, submissions, nil)
}

func (r *AbeeTodoRepository) SubmitReviewedRunWithSupplements(ctx context.Context, runID, environment, appID, evidenceDigest, reviewDigest string, submissions []AbeeTodoSubmission, supplements []AbeeTodoSupplementSubmission) ([]AbeeTodoItem, error) {
	return r.submitReviewedRun(ctx, runID, environment, appID, evidenceDigest, reviewDigest, submissions, supplements)
}

func (r *AbeeTodoRepository) submitReviewedRun(ctx context.Context, runID, environment, appID, evidenceDigest, reviewDigest string, submissions []AbeeTodoSubmission, supplements []AbeeTodoSupplementSubmission) ([]AbeeTodoItem, error) {
	if r == nil || r.db == nil || strings.TrimSpace(runID) == "" || strings.TrimSpace(environment) == "" ||
		strings.TrimSpace(appID) == "" || !abeeTodoDigestPattern.MatchString(evidenceDigest) ||
		!abeeTodoDigestPattern.MatchString(reviewDigest) || (len(submissions) == 0 && len(supplements) == 0) {
		return nil, fmt.Errorf("Abee TODO submission requires a ready reviewed run and items")
	}
	items := make([]AbeeTodoItem, len(submissions))
	handles := map[string]bool{}
	sources := map[string]bool{}
	for i, submission := range submissions {
		item := submission.Item
		item.SourceItemKey = abeeTodoRunItemKey(runID, submission.CandidateHandle)
		if !validAbeeTodoScope(item) || item.Environment != environment || item.AppID != appID ||
			strings.TrimSpace(submission.CandidateHandle) == "" || handles[submission.CandidateHandle] {
			return nil, fmt.Errorf("Abee TODO submission has invalid or duplicate candidate")
		}
		handles[submission.CandidateHandle] = true
		items[i] = item
		sources[item.SourceMessageID] = true
	}
	recognizedAt := time.Time{}
	if len(items) > 0 {
		recognizedAt = items[0].RecognizedAt
	}
	if len(supplements) > 0 {
		if recognizedAt.IsZero() {
			recognizedAt = supplements[0].RecognizedAt
		}
		for _, s := range supplements {
			if !s.RecognizedAt.Equal(recognizedAt) {
				return nil, fmt.Errorf("supplement review clocks disagree")
			}
		}
	}
	sourceIDs := make([]string, 0, len(sources))
	for sourceID := range sources {
		sourceIDs = append(sourceIDs, sourceID)
	}
	sort.Strings(sourceIDs)
	var committed []AbeeTodoItem
	var ledger []AbeeTodoCandidateReceipt
	var continuity []abeeTodoReviewContinuity
	priorReceipts := map[string][]AbeeTodoCandidateReceipt{}
	replayedSources := make(map[string]bool)
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var run AbeeTodoRun
		result := tx.Raw(`SELECT environment, app_id, chat_id, membership_generation, run_kind, debug_run_id, source_edit_message_id,
    window_end, resource_partition, evidence_digest, review_digest, review_disposition, reviewed_at, submitted_at FROM lark_abee_group_todo_runs
WHERE id = ?::uuid AND environment = ? AND app_id = ? FOR UPDATE`, runID, environment, appID).Scan(&run)
		if result.Error != nil {
			return fmt.Errorf("read frozen Abee TODO run: %w", result.Error)
		}
		if result.RowsAffected != 1 || run.SourceEditMessageID != "" || run.EvidenceDigest != evidenceDigest ||
			(run.ReviewDigest != "" && (run.ReviewDigest != reviewDigest || run.ReviewDisposition != "ready" || run.SubmittedAt == nil)) {
			return fmt.Errorf("Abee TODO run has a conflicting or missing review scope")
		}
		for _, item := range items {
			if item.ChatID != run.ChatID || item.MembershipGeneration != run.MembershipGeneration ||
				item.RunKind != run.RunKind || item.DebugRunID != run.DebugRunID ||
				item.RecognizedAt.Before(run.WindowEnd) || !item.RecognizedAt.Equal(items[0].RecognizedAt) ||
				(run.SubmittedAt != nil && !item.RecognizedAt.Equal(run.ReviewedAt)) {
				return fmt.Errorf("Abee TODO item does not match reviewed run scope")
			}
		}
		if len(supplements) > 0 {
			lockSet := map[string]bool{}
			for _, id := range sourceIDs {
				lockSet[id] = true
			}
			for _, p := range supplements {
				lockSet[p.SourceMessageID] = true
				lockSet[p.TargetSourceMessageID] = true
			}
			var lockIDs []string
			for id := range lockSet {
				if id == "" {
					return fmt.Errorf("supplement source lock has empty identity")
				}
				lockIDs = append(lockIDs, id)
			}
			sort.Strings(lockIDs)
			for _, id := range lockIDs {
				if err := tx.Exec(`INSERT INTO lark_abee_group_todo_sources(environment,app_id,chat_id,source_message_id) VALUES(?,?,?,?) ON CONFLICT(environment,app_id,chat_id,source_message_id) DO UPDATE SET recalled_at=lark_abee_group_todo_sources.recalled_at`, environment, appID, run.ChatID, id).Error; err != nil {
					return err
				}
			}
		}
		for _, supplement := range supplements {
			if err := stageAbeeTodoSupplement(ctx, tx, runID, run, environment, appID, evidenceDigest, reviewDigest, supplement); err != nil {
				return err
			}
		}
		for _, sourceID := range sourceIDs {
			var source struct {
				RecalledAt *time.Time `gorm:"column:recalled_at"`
			}
			result := tx.Raw(`INSERT INTO lark_abee_group_todo_sources (environment, app_id, chat_id, source_message_id)
VALUES (?, ?, ?, ?) ON CONFLICT (environment, app_id, chat_id, source_message_id)
DO UPDATE SET recalled_at = lark_abee_group_todo_sources.recalled_at RETURNING recalled_at`,
				environment, appID, run.ChatID, sourceID).Scan(&source)
			if result.Error != nil || result.RowsAffected != 1 || source.RecalledAt != nil {
				return fmt.Errorf("Abee TODO source is recalled or cannot be locked: %w", result.Error)
			}
			var existing []AbeeTodoItem
			if err := tx.Raw(`SELECT id, run_id, source_item_key, source_version, membership_generation,
    summary, description, assignee_open_id, assignee_open_ids, to_char(due_date, 'YYYY-MM-DD') AS due_date, due_at, object_type, object_id, object_reference, object_verified_at,
    recognized_at, create_after, status, task_guid, revision, last_error_code, locked_until,
    fulfilled_at, completed_at, cancelled_at, deleted_at
FROM lark_abee_group_todos WHERE environment = ? AND app_id = ? AND chat_id = ?
  AND source_message_id = ? AND run_kind = ? AND debug_run_id = ? FOR UPDATE`,
				environment, appID, run.ChatID, sourceID, run.RunKind, run.DebugRunID).Scan(&existing).Error; err != nil {
				return err
			}

			if len(existing) > 0 {
				receipts, e := abeeTodoCandidateReceipts(tx, environment, appID, run.ChatID, run.RunKind, run.DebugRunID, run.MembershipGeneration, []string{sourceID})
				if e != nil {
					return e
				}
				priorReceipts[sourceID] = receipts[sourceID]
				if len(receipts[sourceID]) > 0 {
					for i := range items {
						if items[i].SourceMessageID != sourceID {
							continue
						}
						key, e := MatchAbeeTodoCandidateReceipt(receipts[sourceID], items[i].SourceVersion, submissions[i].EvidenceQuote, items[i])
						if e != nil {
							return &AbeeTodoSourceReconciliationError{SourceMessageID: sourceID}
						}
						items[i].SourceItemKey = key
					}
				}
			}
			expected := map[string]AbeeTodoItem{}
			for _, item := range items {
				if item.SourceMessageID == sourceID {
					if _, duplicate := expected[item.SourceItemKey]; duplicate {
						return &AbeeTodoSourceReconciliationError{SourceMessageID: sourceID}
					}
					expected[item.SourceItemKey] = item
				}
			}
			// A different evidence window can repeat one unchanged source. Keep
			// its first frozen intent; candidate handles and model wording are
			// run-local, and must not create a second item or rewrite the first.
			// Multiple items and changed action identity still require reconciliation.
			if len(priorReceipts[sourceID]) == 0 && len(existing) == 1 && len(expected) == 1 {
				old := existing[0]
				for _, want := range expected {
					if old.RunID != runID && old.SourceVersion == want.SourceVersion &&
						old.MembershipGeneration == want.MembershipGeneration && SameAbeeTodoOwners(old, want) &&
						old.ObjectType == want.ObjectType && old.ObjectID == want.ObjectID && old.ObjectReference == want.ObjectReference &&
						old.DueDate == want.DueDate && abeeTodoSameDeadline(old.DueAt, want.DueAt) {
						replayedSources[sourceID] = true
					}
				}
				if replayedSources[sourceID] {
					continue
				}
			}
			for _, old := range existing {
				want, ok := expected[old.SourceItemKey]
				// The original item is still undispatched, but its old window no
				// longer reproduces. A new independently reviewed receipt can
				// rebind precisely the same quoted action; it cannot revive a
				// completion/cancellation or change owner/object/deadline. Keep
				// the original key/token. Exactly unchanged actions retain their served
				// buffer only with a durable same-action continuity receipt.
				if ok && len(priorReceipts[sourceID]) > 0 && old.RunID != runID &&
					old.Status == "PRECHECK_BLOCKED" && abeeTodoPrecheckReviewRefreshable(old.LastErrorCode) &&
					old.TaskGUID == "" && old.LockedUntil == nil && old.FulfilledAt == nil && old.CompletedAt == nil && old.CancelledAt == nil && old.DeletedAt == nil &&
					old.SourceVersion == want.SourceVersion && old.MembershipGeneration == want.MembershipGeneration &&
					SameAbeeTodoOwners(old, want) && old.ObjectType == want.ObjectType && old.ObjectID == want.ObjectID && old.ObjectReference == want.ObjectReference &&
					old.DueDate == want.DueDate && abeeTodoSameDeadline(old.DueAt, want.DueAt) &&
					want.RecognizedAt.After(old.RecognizedAt) && want.CreateAfter.Sub(want.RecognizedAt) >= old.CreateAfter.Sub(old.RecognizedAt) {
					recognized, createAfter := want.RecognizedAt, want.CreateAfter
					// Same quoted action and complete execution parameters, independently
					// reapproved under the new evidence. Wording changes remain conservative.
					oldForDigest := old
					oldForDigest.Environment, oldForDigest.AppID, oldForDigest.ChatID = environment, appID, run.ChatID
					oldForDigest.RunKind, oldForDigest.DebugRunID, oldForDigest.SourceMessageID = run.RunKind, run.DebugRunID, sourceID
					if abeeTodoActionDigest(oldForDigest) == abeeTodoActionDigest(want) {
						recognized, createAfter = old.RecognizedAt, old.CreateAfter
						continuity = append(continuity, abeeTodoReviewContinuity{ItemID: old.ID, PreviousRunID: old.RunID, SourceItemKey: old.SourceItemKey, SourceVersion: old.SourceVersion, RecognizedAt: recognized, CreateAfter: createAfter, ActionDigest: abeeTodoActionDigest(want)})
					}
					q := tx.Exec(`UPDATE lark_abee_group_todos SET run_id=?::uuid,summary=?,description=?,object_verified_at=?,recognized_at=?,create_after=?,status='PENDING',revision=revision+1,last_error_code='',updated_at=now()
WHERE id=?::uuid AND run_id=?::uuid AND status='PRECHECK_BLOCKED' AND last_error_code IN ('PRECHECK_FAILED','REVIEW_REFRESH_REQUIRED') AND revision=? AND task_guid IS NULL AND locked_until IS NULL AND fulfilled_at IS NULL AND completed_at IS NULL AND cancelled_at IS NULL AND deleted_at IS NULL`,
						runID, want.Summary, want.Description, want.ObjectVerifiedAt, recognized.UTC(), createAfter.UTC(), old.ID, old.RunID, old.Revision)
					if q.Error != nil {
						return q.Error
					}
					if q.RowsAffected != 1 {
						return &AbeeTodoSourceReconciliationError{SourceMessageID: sourceID}
					}
					delete(expected, old.SourceItemKey)
					continue
				}
				if len(priorReceipts[sourceID]) > 0 && old.RunID != runID {
					sourceVersion := ""
					for _, item := range items {
						if item.SourceMessageID == sourceID {
							sourceVersion = item.SourceVersion
							break
						}
					}
					if old.SourceVersion != sourceVersion || old.MembershipGeneration != run.MembershipGeneration {
						return &AbeeTodoSourceReconciliationError{SourceMessageID: sourceID}
					}
					if ok {
						delete(expected, old.SourceItemKey)
					}
					continue
				}
				// Idempotent replay of a continuity receipt keeps the persisted clock.
				replayItem := old
				replayItem.Environment, replayItem.AppID, replayItem.ChatID = environment, appID, run.ChatID
				replayItem.RunKind, replayItem.DebugRunID, replayItem.SourceMessageID = run.RunKind, run.DebugRunID, sourceID
				replayRun := run
				replayRun.ID = runID
				if old.RunID == runID && AbeeTodoReviewMatchesItem(replayRun, replayItem) && abeeTodoActionDigest(replayItem) == abeeTodoActionDigest(want) {
					want.RecognizedAt, want.CreateAfter = old.RecognizedAt, old.CreateAfter
				}
				if !ok || old.RunID != runID || old.SourceVersion != want.SourceVersion || old.MembershipGeneration != want.MembershipGeneration || old.Summary != want.Summary || old.Description != want.Description || !SameAbeeTodoOwners(old, want) || old.ObjectType != want.ObjectType || old.ObjectID != want.ObjectID || old.ObjectReference != want.ObjectReference || !abeeTodoSameDeadline(old.ObjectVerifiedAt, want.ObjectVerifiedAt) || old.DueDate != want.DueDate || !abeeTodoSameDeadline(old.DueAt, want.DueAt) || !old.RecognizedAt.Equal(want.RecognizedAt) || !old.CreateAfter.Equal(want.CreateAfter) {
					return &AbeeTodoSourceReconciliationError{SourceMessageID: sourceID}
				}
				delete(expected, old.SourceItemKey)
			}
			if len(existing) > 0 && len(expected) > 0 && len(priorReceipts[sourceID]) == 0 {
				return &AbeeTodoSourceReconciliationError{SourceMessageID: sourceID}
			}

			for _, item := range expected {
				if err := tx.Exec(`INSERT INTO lark_abee_group_todos (
    run_id, environment, app_id, chat_id, source_message_id, source_item_key, source_version,
    membership_generation, run_kind, debug_run_id, summary, description, assignee_open_id, assignee_open_ids,
    due_date, due_at, object_type, object_id, object_reference, object_verified_at, recognized_at, create_after
) VALUES (?::uuid, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?::jsonb, ?::date, ?, ?, ?, ?, ?, ?, ?)`,
					runID, item.Environment, item.AppID, item.ChatID, item.SourceMessageID, item.SourceItemKey,
					item.SourceVersion, item.MembershipGeneration, item.RunKind, item.DebugRunID,
					item.Summary, item.Description, item.AssigneeOpenID, item.AssigneeOpenIDs, item.DueDate, item.DueAt, item.ObjectType, item.ObjectID, item.ObjectReference, item.ObjectVerifiedAt,
					item.RecognizedAt.UTC(), item.CreateAfter.UTC()).Error; err != nil {
					return err
				}
			}
		}
		committed = make([]AbeeTodoItem, 0, len(items))
		for _, item := range items {
			if replayedSources[item.SourceMessageID] {
				continue
			}
			var row AbeeTodoItem
			result := tx.Raw(`SELECT id, run_id, source_item_key, status, create_token, recognized_at, create_after FROM lark_abee_group_todos
WHERE environment = ? AND app_id = ? AND chat_id = ? AND source_message_id = ?
  AND source_item_key = ? AND run_kind = ? AND debug_run_id = ?`,
				item.Environment, item.AppID, item.ChatID, item.SourceMessageID, item.SourceItemKey,
				item.RunKind, item.DebugRunID).Scan(&row)
			if result.Error != nil || result.RowsAffected != 1 {
				return fmt.Errorf("Abee TODO committed item missing: %w", result.Error)
			}
			item.ID, item.RunID, item.Status, item.CreateToken = row.ID, row.RunID, row.Status, row.CreateToken
			item.RecognizedAt, item.CreateAfter = row.RecognizedAt, row.CreateAfter
			if item.RunID != runID {
				continue
			}
			committed = append(committed, item)
		}
		for i, item := range items {
			if submissions[i].EvidenceQuote != "" {
				ledger = append(ledger, AbeeTodoCandidateReceipt{SourceMessageID: item.SourceMessageID, SourceVersion: item.SourceVersion, EvidenceQuote: submissions[i].EvidenceQuote, ItemKey: item.SourceItemKey, CandidateHandle: submissions[i].CandidateHandle, SupplementSourceIDs: append([]string(nil), submissions[i].SupplementSourceIDs...)})
			}
			for _, c := range submissions[i].DeferredCandidates {
				if old := priorReceipts[c.SourceMessageID]; len(old) > 0 {
					key, e := MatchAbeeTodoCandidateReceipt(old, c.SourceVersion, c.EvidenceQuote)
					if e != nil {
						continue
					}
					c.ItemKey = key
				} else if c.ItemKey == "" {
					c.ItemKey = abeeTodoRunItemKey(runID, c.CandidateHandle)
				}
				ledger = append(ledger, c)
			}
		}
		if len(ledger) > 0 && run.ReviewDigest == "" {
			raw, e := json.Marshal(ledger)
			if e != nil {
				return e
			}
			if e = tx.Exec(`UPDATE lark_abee_group_todo_runs SET resource_partition=resource_partition || jsonb_build_object('candidate_receipts',?::jsonb) WHERE id=?::uuid`, string(raw), runID).Error; e != nil {
				return e
			}
		}
		if len(continuity) > 0 && run.ReviewDigest == "" {
			raw, e := json.Marshal(continuity)
			if e != nil {
				return e
			}
			if e = tx.Exec(`UPDATE lark_abee_group_todo_runs SET resource_partition=resource_partition || jsonb_build_object('review_continuity',?::jsonb) WHERE id=?::uuid`, string(raw), runID).Error; e != nil {
				return e
			}
		}
		if run.ReviewDigest == "" {
			var receipt struct {
				ID string `gorm:"column:id"`
			}
			result := tx.Raw(`UPDATE lark_abee_group_todo_runs
SET review_digest = ?, review_disposition = 'ready', reviewed_at = ?, submitted_at = now()
WHERE id = ?::uuid AND environment = ? AND app_id = ? AND evidence_digest = ?
  AND review_digest IS NULL AND submitted_at IS NULL
RETURNING id`, reviewDigest, recognizedAt.UTC(), runID, environment, appID, evidenceDigest).Scan(&receipt)
			if result.Error != nil || result.RowsAffected != 1 || receipt.ID == "" {
				return fmt.Errorf("Abee TODO ready review receipt did not commit: %w", result.Error)
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("submit Abee TODO reviewed run: %w", err)
	}
	return committed, nil
}

func abeeTodoSameDeadline(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}
