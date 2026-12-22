package repo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"regexp"
	"strings"
	"time"
)

// A single operator-approved test recovery cycle after a verified code fix.
// It appends finite per-source ceilings; existing counters and run receipts
// never decrease or change. Normal workers still collect and independently audit.
type AbeeTodoDebugRecheck struct {
	Environment, AppID, ChatID, Campaign, RetryID, RunID, Fix string
	Start, End                                                time.Time
	EvidenceJSON                                              []byte
	SourceIDs                                                 []string
	PendingItemIDs                                            []string
}

func (r *AbeeTodoThreadRepository) GrantDebugRecheck(ctx context.Context, in AbeeTodoDebugRecheck) (bool, error) {
	if r == nil || r.db == nil || in.Environment != "test" || in.AppID == "" || !strings.HasPrefix(in.ChatID, "oc_") || !ordinarySafeRunID.MatchString(in.Campaign) || !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(in.Fix) || in.Start.IsZero() || !in.Start.Before(time.Now()) || !time.Now().Before(in.End) || in.End.Sub(in.Start) > 120*time.Hour || len(in.SourceIDs) == 0 {
		return false, fmt.Errorf("recheck requires exact live test scope and verified fix")
	}
	if _, err := uuid.Parse(in.RetryID); err != nil {
		return false, err
	}
	if _, err := uuid.Parse(in.RunID); err != nil {
		return false, err
	}
	var proof struct {
		ChatID     string `json:"chat_id"`
		Generation int    `json:"membership_generation"`
		Start      string `json:"window_start"`
		End        string `json:"window_end"`
		Sources    []struct {
			Handle  string `json:"source_handle"`
			Version string `json:"source_version"`
		} `json:"sources"`
		Unavailable map[string]string `json:"unavailable_sources"`
	}
	if err := json.Unmarshal(in.EvidenceJSON, &proof); err != nil {
		return false, err
	}
	start, e1 := time.Parse(time.RFC3339, proof.Start)
	end, e2 := time.Parse(time.RFC3339, proof.End)
	if e1 != nil || e2 != nil || proof.ChatID != in.ChatID || proof.Generation < 1 || start.Before(in.Start) || end.After(in.End) || !start.Before(end) || end.After(time.Now()) {
		return false, fmt.Errorf("recheck evidence scope mismatch")
	}
	witnessed := map[string]bool{}
	versions := map[string]string{}
	for _, s := range proof.Sources {
		witnessed[s.Handle] = true
		versions[s.Handle] = s.Version
	}
	for id := range proof.Unavailable {
		witnessed[id] = true
	}
	selected := map[string]bool{}
	for _, id := range in.SourceIDs {
		if !strings.HasPrefix(id, "om_") || !witnessed[id] || selected[id] {
			return false, fmt.Errorf("recheck sources must belong to original frozen evidence")
		}
		selected[id] = true
	}
	if len(in.PendingItemIDs) > 100 {
		return false, fmt.Errorf("too many original pending intents")
	}
	pendingIDs := map[string]bool{}
	for _, id := range in.PendingItemIDs {
		if _, err := uuid.Parse(id); err != nil || pendingIDs[id] {
			return false, fmt.Errorf("pending intents require exact unique UUIDs")
		}
		pendingIDs[id] = true
	}
	h := sha256.Sum256(in.EvidenceJSON)
	digest := hex.EncodeToString(h[:])
	granted := false
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var q struct {
			AbeeTodoResourceRetry
			SourceAttempts, FailureHistory json.RawMessage
			LastErrorCode                  string
		}
		found := tx.Raw(`SELECT q.* FROM lark_abee_group_todo_resource_retries q JOIN lark_abee_group_todo_runs u ON u.id=?::uuid
 WHERE q.id=?::uuid AND q.environment='test' AND q.app_id=? AND q.chat_id=? AND q.debug_run_id=? AND q.run_kind='debug'
 AND q.membership_generation=? AND q.window_start=? AND q.window_end=? AND q.status='PENDING' AND q.attempt_count>=4 AND q.attempt_count<=20
 AND (q.locked_until IS NULL OR q.locked_until<=now()) AND u.environment=q.environment AND u.app_id=q.app_id AND u.chat_id=q.chat_id
 AND u.membership_generation=q.membership_generation AND u.run_kind=q.run_kind AND u.debug_run_id=q.debug_run_id
 AND u.window_start=q.window_start AND u.window_end=q.window_end AND u.evidence_digest=? AND u.review_disposition IN('ready','deferred','no_todo')
 FOR UPDATE OF q`, in.RunID, in.RetryID, in.AppID, in.ChatID, in.Campaign, proof.Generation, start, end, digest).Scan(&q)
		if found.Error != nil {
			return found.Error
		}
		if found.RowsAffected != 1 {
			return nil
		}
		var history map[string]json.RawMessage
		var failures map[string]string
		var attempts map[string]int
		if json.Unmarshal(q.FailureHistory, &history) != nil || json.Unmarshal(q.FailedSources, &failures) != nil || json.Unmarshal(q.SourceAttempts, &attempts) != nil {
			return fmt.Errorf("invalid stored recheck history")
		}
		for _, key := range []string{"_test_fixed_source_cycle", "_test_debug_repair", "_test_debug_continuation"} {
			if history[key] != nil {
				return nil
			}
		}
		var intents int64
		for _, table := range []string{"lark_abee_group_todos", "lark_abee_group_todo_edits"} {
			query := tx.Table(table).Where("environment=? AND app_id=? AND chat_id=?", in.Environment, in.AppID, in.ChatID)
			if table == "lark_abee_group_todos" && len(pendingIDs) > 0 {
				var original []AbeeTodoItem
				if err := query.Where("source_message_id IN ?", in.SourceIDs).Clauses(clause.Locking{Strength: "UPDATE"}).Find(&original).Error; err != nil {
					return err
				}
				if len(original) != len(pendingIDs) {
					return nil
				}
				for _, item := range original {
					if !pendingIDs[item.ID] || item.RunID != in.RunID || item.MembershipGeneration != proof.Generation || item.RunKind != "debug" || item.DebugRunID != in.Campaign || item.Status != "PRECHECK_BLOCKED" || !abeeTodoPrecheckReviewRefreshable(item.LastErrorCode) || item.TaskGUID != "" || item.LockedUntil != nil || item.FulfilledAt != nil || item.CompletedAt != nil || item.CancelledAt != nil || item.DeletedAt != nil || item.SourceItemKey == "" || item.CreateToken == "" || versions[item.SourceMessageID] == "" || item.SourceVersion != versions[item.SourceMessageID] {
						return nil
					}
				}
				// These exact unsent intents remain untouched. The normal resource
				// worker must obtain a new independent review before rebinding them.
				continue
			}
			if table == "lark_abee_group_todo_edits" {
				// The row source names the original Task; the authored follow-up
				// is stored in the frozen mutation parameters. Include every
				// state, and refuse an unattributable legacy unknown PATCH.
				query = query.Where("(source_message_id IN ? OR (mutation_kind='supplement' AND (supplement_parameters->>'SourceMessageID' IN ? OR (supplement_parameters IS NULL AND status='PATCH_UNKNOWN'))))", in.SourceIDs, in.SourceIDs)
			} else {
				query = query.Where("source_message_id IN ?", in.SourceIDs)
			}
			if err := query.Count(&intents).Error; err != nil {
				return err
			}
			if intents != 0 {
				return nil
			}
		}
		ceilings := map[string]int{}
		for id := range selected {
			code, existing := failures[id]
			n, known := attempts[id]
			if existing {
				if abeeTodoRetryAutomaticHold(code) {
					return nil
				}
				if !known {
					n = q.AttemptCount
				}
				if n < 4 || n > 18 {
					return nil
				}
			} else {
				// An omitted source has never consumed a retry. Previously
				// resolved counters are historical evidence, not a refundable gap.
				if known {
					return nil
				}
				n = 0
				failures[id] = "REVIEW_COVERAGE_GAP"
			}
			attempts[id] = n
			ceiling := n + 2
			if ceiling < 4 {
				ceiling = 4
			}
			ceilings[id] = ceiling
		}
		marker, _ := json.Marshal(map[string]any{"run_id": in.RunID, "evidence_digest": digest, "fix": in.Fix, "at": time.Now().UTC(), "ceilings": ceilings, "prior_error": q.LastErrorCode, "pending_item_ids": in.PendingItemIDs})
		history["_test_fixed_source_cycle"] = marker
		fb, _ := json.Marshal(failures)
		ab, _ := json.Marshal(attempts)
		hb, _ := json.Marshal(history)
		result := tx.Exec(`UPDATE lark_abee_group_todo_resource_retries SET failed_sources=?::jsonb,source_attempts=?::jsonb,failure_history=?::jsonb,next_retry_at=now(),last_error_code='TEST_FIXED_SOURCE_CYCLE',updated_at=now() WHERE id=?::uuid`, string(fb), string(ab), string(hb), q.ID)
		granted = result.RowsAffected == 1
		return result.Error
	})
	return granted, err
}
