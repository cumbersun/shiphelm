package repo

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type AbeeTodoEditIntent struct {
	SupplementEvidenceLegacy                                                      bool `gorm:"-"`
	SupplementParameters                                                          []byte
	MutationKind, MutationKey                                                     string
	SupplementEvidence                                                            []byte
	ExecuteAfter                                                                  *time.Time
	ID, ItemID, RunID, Environment, AppID, ChatID, SourceMessageID, SourceVersion string
	EvidenceDigest, ReviewDigest, Status, LeaseID                                 string
	MembershipGeneration                                                          int
	ItemRevision, SourceCheckRevision                                             int64
	Before, After                                                                 AbeeTodoItem `gorm:"-"`
}

type abeeTodoEditRow struct {
	AbeeTodoEditIntent
	BeforeValue, AfterValue []byte
}

func loadAbeeTodoEdit(db *gorm.DB, query string, args ...any) (*AbeeTodoEditIntent, error) {
	var row abeeTodoEditRow
	result := db.Raw(`SELECT *,coalesce(lease_id::text,'') AS lease_id FROM lark_abee_group_todo_edits WHERE `+query, args...).Scan(&row)
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, nil
	}
	if json.Unmarshal(row.BeforeValue, &row.Before) != nil || json.Unmarshal(row.AfterValue, &row.After) != nil {
		return nil, fmt.Errorf("invalid stored source edit snapshots")
	}
	if row.MutationKind == "supplement" {
		// JSONB rewrites object key order. New receipts store the approved JSON
		// as a JSON string, retaining its exact bytes and original digest.
		var exact string
		if json.Unmarshal(row.SupplementEvidence, &exact) == nil {
			if !json.Valid([]byte(exact)) || !strings.HasPrefix(strings.TrimSpace(exact), "{") {
				return nil, fmt.Errorf("invalid exact supplement evidence")
			}
			row.SupplementEvidence = []byte(exact)
		} else {
			row.SupplementEvidenceLegacy = true
		}
	}
	return &row.AbeeTodoEditIntent, nil
}

func (r *AbeeTodoRepository) SourceEditForVersion(ctx context.Context, itemID, environment, appID, version string) (*AbeeTodoEditIntent, error) {
	if r == nil || r.db == nil || itemID == "" || environment == "" || appID == "" || version == "" {
		return nil, fmt.Errorf("source edit lookup requires exact scope")
	}
	return loadAbeeTodoEdit(r.db.WithContext(ctx), `item_id=?::uuid AND environment=? AND app_id=? AND source_version=? AND mutation_kind='source_edit'`, itemID, environment, appID, version)
}
func (r *AbeeTodoRepository) ActiveSourceEdit(ctx context.Context, itemID, environment, appID string) (*AbeeTodoEditIntent, error) {
	if r == nil || r.db == nil || itemID == "" || environment == "" || appID == "" {
		return nil, fmt.Errorf("active source edit requires exact scope")
	}
	return loadAbeeTodoEdit(r.db.WithContext(ctx), `item_id=?::uuid AND environment=? AND app_id=? AND status IN ('PREPARED','PRECHECKING','PATCH_UNKNOWN')`, itemID, environment, appID)
}

// Read at most two rows: more than one historical item in this join generation is ambiguous.
func (r *AbeeTodoRepository) SourceEditItems(ctx context.Context, s AbeeTodoSourceRecheck) ([]AbeeTodoItem, error) {
	if r == nil || r.db == nil || s.Environment == "" || s.AppID == "" || s.ChatID == "" || s.SourceMessageID == "" || s.MembershipGeneration < 1 {
		return nil, fmt.Errorf("source edit requires exact source scope")
	}
	var ids []struct{ ID string }
	err := r.db.WithContext(ctx).Raw(`SELECT id FROM lark_abee_group_todos WHERE environment=? AND app_id=? AND chat_id=? AND source_message_id=? AND membership_generation=? ORDER BY id LIMIT 2`, s.Environment, s.AppID, s.ChatID, s.SourceMessageID, s.MembershipGeneration).Scan(&ids).Error
	if err != nil {
		return nil, err
	}
	items := make([]AbeeTodoItem, 0, len(ids))
	for _, id := range ids {
		item, ok, e := r.Load(ctx, id.ID, s.Environment, s.AppID)
		if e != nil {
			return nil, e
		}
		if !ok {
			return nil, fmt.Errorf("source edit item disappeared")
		}
		items = append(items, item)
	}
	return items, nil
}
func sourceEditClaim(i AbeeTodoEditIntent) AbeeTodoSourceRecheck {
	return AbeeTodoSourceRecheck{Environment: i.Environment, AppID: i.AppID, ChatID: i.ChatID, SourceMessageID: i.SourceMessageID, MembershipGeneration: i.MembershipGeneration, Revision: i.SourceCheckRevision}
}

// The same membership -> source -> item lock order is used by recall and edit commits.
func sourceEditGuard(ctx context.Context, tx *gorm.DB, s AbeeTodoSourceRecheck, maxAge time.Duration, exactAttempt bool) (bool, error) {
	if s.Environment == "" || s.AppID == "" || s.ChatID == "" || s.SourceMessageID == "" || s.MembershipGeneration < 1 || maxAge <= 0 || maxAge > 2*time.Hour {
		return false, fmt.Errorf("invalid source edit guard")
	}
	if e := tx.Exec(`SELECT pg_advisory_xact_lock(hashtext(?)::bigint)`, "abee-membership:"+s.Environment+":"+s.AppID).Error; e != nil {
		return false, e
	}
	status, e := NewAbeeGroupMembershipRepository(tx).Status(ctx, s.Environment, s.AppID, s.ChatID, time.Now(), maxAge)
	if e != nil {
		return false, e
	}
	var row struct {
		RecalledAt *time.Time
		Revision   int64
	}
	q := tx.Raw(`SELECT recalled_at,source_check_revision AS revision FROM lark_abee_group_todo_sources WHERE environment=? AND app_id=? AND chat_id=? AND source_message_id=? FOR UPDATE`, s.Environment, s.AppID, s.ChatID, s.SourceMessageID).Scan(&row)
	if q.Error != nil {
		return false, q.Error
	}
	return q.RowsAffected == 1 && row.RecalledAt == nil && status.State == AbeeGroupJoined && status.Generation == s.MembershipGeneration && (!exactAttempt || (s.Revision > 0 && row.Revision == s.Revision)), nil
}
func sameSourceEditBase(a, b AbeeTodoItem) bool {
	return a.ID == b.ID && a.Environment == b.Environment && a.AppID == b.AppID && a.ChatID == b.ChatID && a.SourceMessageID == b.SourceMessageID && a.MembershipGeneration == b.MembershipGeneration && a.SourceVersion == b.SourceVersion && a.SourceItemKey == b.SourceItemKey && a.RunID == b.RunID && a.TaskGUID == b.TaskGUID && a.SourceURL == b.SourceURL && SameAbeeTodoOwners(a, b) && a.Summary == b.Summary && a.Description == b.Description && a.DueDate == b.DueDate && abeeTodoSameDeadline(a.DueAt, b.DueAt) && a.ObjectType == b.ObjectType && a.ObjectID == b.ObjectID && a.ObjectReference == b.ObjectReference
}
func editableAbeeTodo(i AbeeTodoItem) bool {
	return (i.Status == "CREATED" || i.Status == "COMPLETED") && i.TaskGUID != "" && i.SourceURL != ""
}

// PendingSourceEditEligible excludes every state which may already have sent a
// create request. A failed preflight is safe only when no dispatch occurred.
func PendingSourceEditEligible(i AbeeTodoItem) bool {
	return i.TaskGUID == "" && i.LockedUntil == nil && i.CancelledAt == nil && i.DeletedAt == nil && i.FulfilledAt == nil && i.CompletedAt == nil &&
		(i.Status == "PENDING" || (i.Status == "PRECHECK_BLOCKED" && abeeTodoPrecheckReviewRefreshable(i.LastErrorCode)))
}

func loadLockedEditItem(ctx context.Context, tx *gorm.DB, id, env, app string) (AbeeTodoItem, error) {
	var locked string
	if e := tx.Raw(`SELECT id::text FROM lark_abee_group_todos WHERE id=?::uuid AND environment=? AND app_id=? FOR UPDATE`, id, env, app).Scan(&locked).Error; e != nil {
		return AbeeTodoItem{}, e
	}
	if locked == "" {
		return AbeeTodoItem{}, fmt.Errorf("source edit item absent")
	}
	item, found, e := NewAbeeTodoRepository(tx).Load(ctx, id, env, app)
	if e != nil || !found {
		return AbeeTodoItem{}, fmt.Errorf("source edit item unavailable")
	}
	return item, nil
}

func (r *AbeeTodoRepository) StageSourceEdit(ctx context.Context, s AbeeTodoSourceRecheck, runID, evidenceDigest, reviewDigest string, proposal AbeeTodoSubmission, maxAge time.Duration) (AbeeTodoEditIntent, error) {
	var out AbeeTodoEditIntent
	if r == nil || r.db == nil || runID == "" || !abeeTodoDigestPattern.MatchString(evidenceDigest) || !abeeTodoDigestPattern.MatchString(reviewDigest) || proposal.CandidateHandle == "" {
		return out, fmt.Errorf("source edit requires reviewed proposal")
	}
	desired := proposal.Item
	desired.RecognizedAt = desired.RecognizedAt.UTC().Truncate(time.Microsecond)
	desired.CreateAfter = desired.CreateAfter.UTC().Truncate(time.Microsecond)
	desired.SourceItemKey = abeeTodoRunItemKey(runID, proposal.CandidateHandle)
	if !validAbeeTodoScope(desired) || desired.Environment != s.Environment || desired.AppID != s.AppID || desired.ChatID != s.ChatID || desired.SourceMessageID != s.SourceMessageID || desired.MembershipGeneration != s.MembershipGeneration {
		return out, fmt.Errorf("source edit proposal escaped scope")
	}
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		qualified, e := sourceEditGuard(ctx, tx, s, maxAge, true)
		if e != nil {
			return e
		}
		if !qualified {
			return fmt.Errorf("source edit source or membership changed")
		}
		items, e := NewAbeeTodoRepository(tx).SourceEditItems(ctx, s)
		if e != nil {
			return e
		}
		if len(items) != 1 {
			return fmt.Errorf("source edit requires exactly one source item")
		}
		before, e := loadLockedEditItem(ctx, tx, items[0].ID, s.Environment, s.AppID)
		if e != nil {
			return e
		}
		existing, e := loadAbeeTodoEdit(tx, `item_id=?::uuid AND source_version=? AND mutation_kind='source_edit' FOR UPDATE`, before.ID, desired.SourceVersion)
		if e != nil {
			return e
		}
		if existing != nil {
			if existing.RunID != runID || existing.EvidenceDigest != evidenceDigest || existing.ReviewDigest != reviewDigest || existing.After.SourceItemKey != desired.SourceItemKey || !SameAbeeTodoOwners(existing.After, desired) || existing.After.ObjectType != desired.ObjectType || existing.After.ObjectID != desired.ObjectID || existing.After.ObjectReference != desired.ObjectReference || existing.After.RunKind != desired.RunKind || existing.After.DebugRunID != desired.DebugRunID || existing.After.Summary != desired.Summary || existing.After.Description != desired.Description || existing.After.DueDate != desired.DueDate || !abeeTodoSameDeadline(existing.After.DueAt, desired.DueAt) || !existing.After.RecognizedAt.Equal(desired.RecognizedAt) || (existing.After.TaskGUID == "" && !existing.After.CreateAfter.Equal(desired.CreateAfter)) {
				return fmt.Errorf("source edit replay changed proposal")
			}
			out = *existing
			return nil
		}
		pending := PendingSourceEditEligible(before)
		if (!editableAbeeTodo(before) && !pending) || before.SourceVersion == desired.SourceVersion || !SameAbeeTodoOwners(before, desired) || before.ObjectType != desired.ObjectType || before.ObjectID != desired.ObjectID || before.ObjectReference != desired.ObjectReference || before.RunKind != desired.RunKind || before.DebugRunID != desired.DebugRunID {
			return fmt.Errorf("source edit identity, owner or object changed")
		}
		active, e := loadAbeeTodoEdit(tx, `item_id=?::uuid AND status IN ('PREPARED','PRECHECKING','PATCH_UNKNOWN')`, before.ID)
		if e != nil {
			return e
		}
		if active != nil {
			return fmt.Errorf("source edit has unresolved earlier PATCH")
		}
		run, e := NewAbeeTodoRunRepository(tx).Load(ctx, runID, s.Environment, s.AppID)
		if e != nil {
			return e
		}
		if run.ChatID != s.ChatID || run.MembershipGeneration != s.MembershipGeneration || run.SourceEditMessageID != s.SourceMessageID || run.EvidenceDigest != evidenceDigest || run.RunKind != before.RunKind || run.DebugRunID != before.DebugRunID || run.SubmittedAt != nil || run.ReviewDigest != "" || desired.RecognizedAt.Before(run.WindowEnd) {
			return fmt.Errorf("source edit review disagrees with frozen run")
		}
		if pending {
			if !desired.CreateAfter.After(desired.RecognizedAt) || !desired.RecognizedAt.After(before.RecognizedAt) {
				return fmt.Errorf("pending source edit requires fresh review and buffer")
			}
			if before.RunKind == "debug" {
				buffer := before.CreateAfter.Sub(before.RecognizedAt)
				if (buffer != 5*time.Minute && buffer != 10*time.Minute) || desired.CreateAfter.Sub(desired.RecognizedAt) != buffer {
					return fmt.Errorf("pending source edit changed configured debug buffer")
				}
			}
		}
		after := before
		after.SourceVersion = desired.SourceVersion
		after.SourceItemKey = desired.SourceItemKey
		after.Summary = desired.Summary
		after.Description = desired.Description
		after.DueDate = desired.DueDate
		after.DueAt = desired.DueAt
		after.ObjectVerifiedAt = desired.ObjectVerifiedAt
		after.RunID = runID
		after.RecognizedAt = desired.RecognizedAt
		if pending {
			after.CreateAfter = desired.CreateAfter
			// Navigation from a previous preflight must be verified again.
			after.SourceURL = ""
			after.Status = "PENDING"
			after.LastErrorCode = ""
			after.Revision++
		}
		oldJSON, e := json.Marshal(before)
		if e != nil {
			return e
		}
		newJSON, e := json.Marshal(after)
		if e != nil {
			return e
		}
		out = AbeeTodoEditIntent{ID: uuid.NewString(), ItemID: before.ID, RunID: runID, Environment: s.Environment, AppID: s.AppID, ChatID: s.ChatID, SourceMessageID: s.SourceMessageID, SourceVersion: desired.SourceVersion, MembershipGeneration: s.MembershipGeneration, EvidenceDigest: evidenceDigest, ReviewDigest: reviewDigest, Status: "PREPARED", ItemRevision: before.Revision, SourceCheckRevision: s.Revision, Before: before, After: after}
		if pending {
			out.Status = "APPLIED"
		}
		if e = tx.Exec(`INSERT INTO lark_abee_group_todo_edits(id,item_id,run_id,environment,app_id,chat_id,source_message_id,source_version,membership_generation,evidence_digest,review_digest,before_value,after_value,item_revision,source_check_revision,status) VALUES (?::uuid,?::uuid,?::uuid,?,?,?,?,?,?,?,?,?::jsonb,?::jsonb,?,?,?)`, out.ID, out.ItemID, runID, s.Environment, s.AppID, s.ChatID, s.SourceMessageID, out.SourceVersion, s.MembershipGeneration, evidenceDigest, reviewDigest, string(oldJSON), string(newJSON), before.Revision, s.Revision, out.Status).Error; e != nil {
			return e
		}
		if pending {
			q := tx.Exec(`UPDATE lark_abee_group_todos SET run_id=?::uuid,source_item_key=?,source_version=?,summary=?,description=?,due_date=?::date,due_at=?,object_verified_at=?,recognized_at=?,create_after=?,source_url=NULL,status='PENDING',last_error_code='',revision=revision+1,updated_at=now() WHERE id=?::uuid AND revision=? AND status=? AND task_guid IS NULL`, runID, after.SourceItemKey, after.SourceVersion, after.Summary, after.Description, after.DueDate, after.DueAt, after.ObjectVerifiedAt, after.RecognizedAt, after.CreateAfter, before.ID, before.Revision, before.Status)
			if q.Error != nil {
				return q.Error
			}
			if q.RowsAffected != 1 {
				return fmt.Errorf("pending source edit lost original item")
			}
		}
		receipt := tx.Exec(`UPDATE lark_abee_group_todo_runs SET review_digest=?,review_disposition='ready',reviewed_at=?,submitted_at=now() WHERE id=?::uuid AND environment=? AND app_id=? AND evidence_digest=? AND review_digest IS NULL AND submitted_at IS NULL`, reviewDigest, after.RecognizedAt, runID, s.Environment, s.AppID, evidenceDigest)
		if receipt.Error != nil {
			return receipt.Error
		}
		if receipt.RowsAffected != 1 {
			return fmt.Errorf("source edit review changed concurrently")
		}
		return nil
	})
	return out, err
}

func (r *AbeeTodoRepository) ClaimSourceEdit(ctx context.Context, id string, s AbeeTodoSourceRecheck, maxAge time.Duration) (AbeeTodoEditIntent, bool, error) {
	var out AbeeTodoEditIntent
	claimed := false
	if r == nil || r.db == nil || id == "" {
		return out, false, fmt.Errorf("source edit claim requires intent")
	}
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		ok, e := sourceEditGuard(ctx, tx, s, maxAge, true)
		if e != nil {
			return e
		}
		if !ok {
			return fmt.Errorf("source edit claim lost source scope")
		}
		intent, e := loadAbeeTodoEdit(tx, `id=?::uuid AND environment=? AND app_id=? AND chat_id=? AND source_message_id=? AND membership_generation=? FOR UPDATE`, id, s.Environment, s.AppID, s.ChatID, s.SourceMessageID, s.MembershipGeneration)
		if e != nil {
			return e
		}
		if intent == nil {
			return fmt.Errorf("source edit absent")
		}
		item, e := loadLockedEditItem(ctx, tx, intent.ItemID, s.Environment, s.AppID)
		if e != nil {
			return e
		}
		if !editableAbeeTodo(item) || !sameSourceEditBase(item, intent.Before) {
			return fmt.Errorf("source edit base changed")
		}
		lease := uuid.NewString()
		q := tx.Exec(`UPDATE lark_abee_group_todo_edits SET status='PRECHECKING',lease_id=?::uuid,locked_until=now()+interval '90 seconds',item_revision=?,source_check_revision=?,updated_at=now() WHERE id=?::uuid AND (execute_after IS NULL OR execute_after<=now()) AND (status='PREPARED' OR (status='PRECHECKING' AND locked_until<=now()))`, lease, item.Revision, s.Revision, id)
		if q.Error != nil {
			return q.Error
		}
		if q.RowsAffected == 0 {
			return nil
		}
		out = *intent
		out.Status = "PRECHECKING"
		out.LeaseID = lease
		out.ItemRevision = item.Revision
		out.SourceCheckRevision = s.Revision
		claimed = true
		return nil
	})
	return out, claimed, err
}

func (r *AbeeTodoRepository) MarkSourceEditDispatch(ctx context.Context, intent AbeeTodoEditIntent, maxAge time.Duration) (bool, error) {
	updated := false
	if r == nil || r.db == nil || intent.ID == "" || intent.LeaseID == "" {
		return false, fmt.Errorf("source edit dispatch requires lease")
	}
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		ok, e := sourceEditGuard(ctx, tx, sourceEditClaim(intent), maxAge, true)
		if e != nil {
			return e
		}
		if !ok {
			return nil
		}
		current, e := loadLockedEditItem(ctx, tx, intent.ItemID, intent.Environment, intent.AppID)
		if e != nil {
			return e
		}
		if !editableAbeeTodo(current) || current.Revision != intent.ItemRevision || !sameSourceEditBase(current, intent.Before) {
			return nil
		}
		q := tx.Exec(`UPDATE lark_abee_group_todo_edits SET status='PATCH_UNKNOWN',updated_at=now() WHERE id=?::uuid AND environment=? AND app_id=? AND status='PRECHECKING' AND lease_id=?::uuid AND locked_until>now() AND (execute_after IS NULL OR execute_after<=now()) AND item_revision=? AND source_check_revision=?`, intent.ID, intent.Environment, intent.AppID, intent.LeaseID, intent.ItemRevision, intent.SourceCheckRevision)
		updated = q.RowsAffected == 1
		return q.Error
	})
	return updated, err
}

// A matching GET is required by the business caller. This method never sends PATCH.
func (r *AbeeTodoRepository) FinishSourceEdit(ctx context.Context, intent AbeeTodoEditIntent, maxAge time.Duration) (bool, error) {
	updated := false
	if r == nil || r.db == nil || intent.ID == "" {
		return false, fmt.Errorf("source edit result requires intent")
	}
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		qualified, e := sourceEditGuard(ctx, tx, sourceEditClaim(intent), maxAge, false)
		if e != nil {
			return e
		}
		stored, e := loadAbeeTodoEdit(tx, `id=?::uuid AND environment=? AND app_id=? FOR UPDATE`, intent.ID, intent.Environment, intent.AppID)
		if e != nil {
			return e
		}
		if stored == nil {
			return fmt.Errorf("source edit result absent")
		}
		if stored.Status == "APPLIED" {
			updated = true
			return nil
		}
		if stored.Status != "PATCH_UNKNOWN" {
			return fmt.Errorf("source edit was never dispatched")
		}
		item, e := loadLockedEditItem(ctx, tx, stored.ItemID, stored.Environment, stored.AppID)
		if e != nil {
			return e
		}
		if !qualified || !editableAbeeTodo(item) {
			return tx.Exec(`UPDATE lark_abee_group_todo_edits SET status='DEFERRED',last_error_code='SOURCE_OR_STATE_CHANGED',locked_until=NULL,updated_at=now() WHERE id=?::uuid`, stored.ID).Error
		}
		if !sameSourceEditBase(item, stored.Before) {
			return fmt.Errorf("source edit local fields changed during PATCH")
		}
		next := stored.After
		q := tx.Exec(`UPDATE lark_abee_group_todos SET run_id=?::uuid,source_item_key=?,source_version=?,summary=?,description=?,due_date=?::date,due_at=?,object_verified_at=?,recognized_at=?,revision=revision+1,updated_at=now() WHERE id=?::uuid AND environment=? AND app_id=? AND revision=? AND status IN ('CREATED','COMPLETED')`, next.RunID, next.SourceItemKey, next.SourceVersion, next.Summary, next.Description, next.DueDate, next.DueAt, next.ObjectVerifiedAt, next.RecognizedAt, item.ID, item.Environment, item.AppID, item.Revision)
		if q.Error != nil {
			return q.Error
		}
		if q.RowsAffected != 1 {
			return fmt.Errorf("source edit lost item revision")
		}
		if e = tx.Exec(`UPDATE lark_abee_group_todo_edits SET status='APPLIED',locked_until=NULL,last_error_code='',updated_at=now() WHERE id=?::uuid`, stored.ID).Error; e != nil {
			return e
		}
		updated = true
		return nil
	})
	return updated, err
}

func (r *AbeeTodoRepository) DeferSourceEdit(ctx context.Context, intent AbeeTodoEditIntent, code string) (bool, error) {
	if r == nil || r.db == nil || intent.ID == "" || !abeeTodoSourceCheckCode.MatchString(code) || strings.TrimSpace(code) == "" {
		return false, fmt.Errorf("source edit defer requires stable code")
	}
	q := r.db.WithContext(ctx).Exec(`UPDATE lark_abee_group_todo_edits SET status='DEFERRED',last_error_code=?,locked_until=NULL,updated_at=now() WHERE id=?::uuid AND environment=? AND app_id=? AND (status='PREPARED' OR (status='PRECHECKING' AND lease_id=?::uuid))`, code, intent.ID, intent.Environment, intent.AppID, nilUUID(intent.LeaseID))
	return q.RowsAffected == 1, q.Error
}
func nilUUID(value string) any {
	if value == "" {
		return nil
	}
	return value
}

// PendingSourceEditAuthorized permits creation only for an audited refresh of
// the same undispatched item. A standalone source-edit run cannot create items.
func (r *AbeeTodoRunRepository) PendingSourceEditAuthorized(ctx context.Context, item AbeeTodoItem) (bool, error) {
	if r == nil || r.db == nil || item.ID == "" || item.Environment == "" || item.AppID == "" || item.SourceVersion == "" || item.TaskGUID != "" || item.Status != "PRECHECKING" {
		return false, nil
	}
	audit, err := loadAbeeTodoEdit(r.db.WithContext(ctx), `item_id=?::uuid AND environment=? AND app_id=? AND source_version=? AND run_id=?::uuid AND status='APPLIED'`, item.ID, item.Environment, item.AppID, item.SourceVersion, item.RunID)
	if err != nil || audit == nil {
		return false, err
	}
	return PendingSourceEditEligible(audit.Before) && audit.After.Status == "PENDING" && audit.After.TaskGUID == "" &&
		audit.Before.ID == audit.After.ID && audit.Before.CreateToken != "" && audit.Before.CreateToken == audit.After.CreateToken &&
		sameSourceEditBase(item, audit.After) && item.RunKind == audit.After.RunKind && item.DebugRunID == audit.After.DebugRunID &&
		item.CreateToken == audit.After.CreateToken && item.RecognizedAt.Equal(audit.After.RecognizedAt) && item.CreateAfter.Equal(audit.After.CreateAfter), nil
}
