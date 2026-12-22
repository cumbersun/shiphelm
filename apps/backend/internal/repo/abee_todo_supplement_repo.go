package repo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type AbeeTodoSupplementSubmission struct {
	UpdateHandle, TargetItemID, TargetSourceMessageID, TargetSourceVersion  string
	SourceMessageID, SourceVersion, SourceSenderOpenID, DescriptionAddition string
	EvidenceJSON                                                            []byte
	RecognizedAt, CreateAfter                                               time.Time
}

func (r *AbeeTodoRepository) ActiveSupplementsForSource(ctx context.Context, s AbeeTodoSourceRecheck) ([]AbeeTodoEditIntent, error) {
	if r == nil || r.db == nil || s.Environment == "" || s.AppID == "" || s.ChatID == "" || s.SourceMessageID == "" || s.MembershipGeneration < 1 {
		return nil, fmt.Errorf("supplement lookup requires exact source scope")
	}
	var ids []struct{ ID string }
	if err := r.db.WithContext(ctx).Raw(`SELECT id FROM lark_abee_group_todo_edits WHERE environment=? AND app_id=? AND chat_id=? AND source_message_id=? AND membership_generation=? AND mutation_kind='supplement' AND status IN ('PREPARED','PRECHECKING','PATCH_UNKNOWN') ORDER BY created_at,id LIMIT 20`, s.Environment, s.AppID, s.ChatID, s.SourceMessageID, s.MembershipGeneration).Scan(&ids).Error; err != nil {
		return nil, err
	}
	var out []AbeeTodoEditIntent
	for _, id := range ids {
		v, err := loadAbeeTodoEdit(r.db.WithContext(ctx), `id=?::uuid AND environment=? AND app_id=?`, id.ID, s.Environment, s.AppID)
		if err != nil {
			return nil, err
		}
		if v != nil {
			out = append(out, *v)
		}
	}
	return out, nil
}

// Called inside the same transaction as new independent Tasks and the ready
// review receipt. A target-specific conflict is retained as DEFERRED, without
// discarding independently accepted new work or inventing another Task.
func stageAbeeTodoSupplement(ctx context.Context, tx *gorm.DB, runID string, run AbeeTodoRun, environment, appID, evidenceDigest, reviewDigest string, p AbeeTodoSupplementSubmission) error {
	if _, err := uuid.Parse(p.TargetItemID); err != nil {
		return fmt.Errorf("supplement target is not an item UUID")
	}
	if p.UpdateHandle == "" || p.SourceMessageID == "" || p.SourceVersion == "" || p.TargetSourceMessageID == "" || p.TargetSourceVersion == "" || p.SourceMessageID == p.TargetSourceMessageID || p.SourceSenderOpenID == "" || strings.TrimSpace(p.DescriptionAddition) == "" || p.RecognizedAt.Before(run.WindowEnd) || !p.CreateAfter.After(p.RecognizedAt) || (run.SubmittedAt != nil && !p.RecognizedAt.Equal(run.ReviewedAt)) {
		return fmt.Errorf("invalid supplement source or reviewed scope")
	}
	digest := sha256.Sum256(p.EvidenceJSON)
	if hex.EncodeToString(digest[:]) != evidenceDigest {
		return fmt.Errorf("supplement evidence differs from frozen review")
	}
	// A regrouped window or different model handle is still the same authored
	// supplement. Never append it twice merely because the run ID changed.
	key := abeeTodoRunItemKey(p.TargetItemID, p.SourceMessageID+"\x00"+p.SourceVersion)
	parameters, err := json.Marshal(AbeeTodoSupplementParameters{SourceMessageID: p.SourceMessageID, SourceVersion: p.SourceVersion, SourceSenderOpenID: p.SourceSenderOpenID, DescriptionAddition: p.DescriptionAddition})
	if err != nil {
		return err
	}
	existing, err := loadAbeeTodoEdit(tx, `item_id=?::uuid AND environment=? AND app_id=? AND mutation_kind='supplement' AND mutation_key=? FOR UPDATE`, p.TargetItemID, environment, appID, key)
	if err != nil {
		return err
	}
	if existing != nil {
		if existing.RunID != runID {
			var sameParameters bool
			if err := tx.Raw(`SELECT supplement_parameters=?::jsonb FROM lark_abee_group_todo_edits WHERE id=?::uuid`, string(parameters), existing.ID).Scan(&sameParameters).Error; err != nil {
				return err
			}
			if !sameParameters {
				return fmt.Errorf("same supplement source changed its approved append")
			}
			// Keep the first immutable review/attempt, including a deferred or
			// unknown result. A new run cannot authorize a blind retry.
			return nil
		}
		var equal bool
		if err := tx.Raw(`SELECT (CASE WHEN jsonb_typeof(supplement_evidence)='string' THEN (supplement_evidence #>> '{}')::jsonb ELSE supplement_evidence END)=?::jsonb AND supplement_parameters=?::jsonb FROM lark_abee_group_todo_edits WHERE id=?::uuid`, string(p.EvidenceJSON), string(parameters), existing.ID).Scan(&equal).Error; err != nil {
			return err
		}
		if !equal || existing.ExecuteAfter == nil || !existing.ExecuteAfter.Equal(p.CreateAfter) || existing.RunID != runID || existing.EvidenceDigest != evidenceDigest || existing.ReviewDigest != reviewDigest || existing.SourceMessageID != p.TargetSourceMessageID || existing.SourceVersion != p.TargetSourceVersion {
			return fmt.Errorf("supplement replay changed review")
		}
		return nil
	}
	// Lock original and supplement source tombstones in deterministic order.
	ids := []string{p.SourceMessageID, p.TargetSourceMessageID}
	if ids[0] > ids[1] {
		ids[0], ids[1] = ids[1], ids[0]
	}
	var revision int64
	code := ""
	for _, id := range ids {
		var row struct {
			RecalledAt *time.Time
			Revision   int64
		}
		q := tx.Raw(`INSERT INTO lark_abee_group_todo_sources(environment,app_id,chat_id,source_message_id) VALUES (?,?,?,?) ON CONFLICT(environment,app_id,chat_id,source_message_id) DO UPDATE SET recalled_at=lark_abee_group_todo_sources.recalled_at RETURNING recalled_at,source_check_revision AS revision`, environment, appID, run.ChatID, id).Scan(&row)
		if q.Error != nil {
			return q.Error
		}
		if row.RecalledAt != nil {
			code = "SOURCE_RECALLED"
		}
		if id == p.TargetSourceMessageID {
			revision = row.Revision
		}
	}
	before, err := loadLockedEditItem(ctx, tx, p.TargetItemID, environment, appID)
	if err != nil {
		return err
	}
	if before.ChatID != run.ChatID || before.MembershipGeneration != run.MembershipGeneration || before.RunKind != run.RunKind || before.DebugRunID != run.DebugRunID || before.SourceMessageID != p.TargetSourceMessageID {
		return fmt.Errorf("supplement target escaped reviewed scope")
	}
	if before.Status != "CREATED" || before.TaskGUID == "" || before.SourceURL == "" || before.SourceVersion != p.TargetSourceVersion {
		code = "TARGET_CHANGED"
	}
	active, err := loadAbeeTodoEdit(tx, `item_id=?::uuid AND status IN ('PREPARED','PRECHECKING','PATCH_UNKNOWN')`, before.ID)
	if err != nil {
		return err
	}
	if active != nil {
		code = "TARGET_MUTATION_BUSY"
	}
	after := before
	after.Description = strings.TrimSpace(before.Description + "\n" + p.DescriptionAddition)
	status := "PREPARED"
	if code != "" {
		status = "DEFERRED"
		after = before
	}
	oldJSON, err := json.Marshal(before)
	if err != nil {
		return err
	}
	newJSON, err := json.Marshal(after)
	if err != nil {
		return err
	}
	// Preserve the reviewed byte representation across JSONB persistence.
	// The digest above remains the original independently reviewed digest.
	exactProof, err := json.Marshal(string(p.EvidenceJSON))
	if err != nil {
		return err
	}
	return tx.Exec(`INSERT INTO lark_abee_group_todo_edits(id,item_id,run_id,environment,app_id,chat_id,source_message_id,source_version,membership_generation,evidence_digest,review_digest,before_value,after_value,item_revision,source_check_revision,status,mutation_kind,mutation_key,supplement_evidence,last_error_code,execute_after,supplement_parameters) VALUES (?::uuid,?::uuid,?::uuid,?,?,?,?,?,?,?,?,?::jsonb,?::jsonb,?,?,?,'supplement',?,?::jsonb,?,?,?::jsonb)`, uuid.NewString(), before.ID, runID, environment, appID, run.ChatID, before.SourceMessageID, before.SourceVersion, run.MembershipGeneration, evidenceDigest, reviewDigest, string(oldJSON), string(newJSON), before.Revision, revision, status, key, string(exactProof), code, p.CreateAfter.UTC(), string(parameters)).Error
}

// Frozen mutation parameters are server-validated, never Lark API arguments supplied by a model.
type AbeeTodoSupplementParameters struct{ SourceMessageID, SourceVersion, SourceSenderOpenID, DescriptionAddition string }
