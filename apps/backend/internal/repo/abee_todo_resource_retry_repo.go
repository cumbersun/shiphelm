package repo

import (
	"context"
	"encoding/json"
	"fmt"
	"gorm.io/gorm"
	"time"
)

type AbeeTodoResourceRetry struct {
	ClaimToken           string
	ContinuationRunID    string
	ID                   string
	Environment          string
	AppID                string
	ChatID               string
	MembershipGeneration int
	RunKind              string
	DebugRunID           string
	WindowStart          time.Time
	WindowEnd            time.Time
	FailedSources        json.RawMessage
	AttemptCount         int
	ClaimedSources       json.RawMessage
	MaxAttempts          int
}

// This records a valid business decision, not a failed technical operation.
// Fresh clarifications are collected normally; no timer can invent identity.
const AbeeTodoAwaitingClarification = "AWAITING_CLARIFICATION"

// An applied, independently reviewed same-source edit owns the current version.
// Preserve the old-window record without asking a timer to recover its old text.
const AbeeTodoSourceVersionSuperseded = "SOURCE_VERSION_SUPERSEDED"

// A technical terminal state, distinct from business clarification. Preserve
// source identities/history, but never restart an exhausted immutable run on a timer.
const AbeeTodoInferenceBudgetExhausted = "INFERENCE_BUDGET_EXHAUSTED"

func abeeTodoRetryBusinessHold(code string) bool {
	return code == AbeeTodoAwaitingClarification || code == AbeeTodoSourceVersionSuperseded
}

func abeeTodoRetryAutomaticHold(code string) bool {
	return abeeTodoRetryBusinessHold(code) || code == AbeeTodoInferenceBudgetExhausted
}

func (r AbeeTodoResourceRetry) SourceIDs() []string {
	var failures map[string]string
	_ = json.Unmarshal(r.FailedSources, &failures)
	ids := make([]string, 0, len(failures))
	for id := range failures {
		ids = append(ids, id)
	}
	return ids
}

// Record commits source identities and bounded error codes before read coverage
// can advance. Existing backoff/claim ownership is retained on window replay.
func (r *AbeeTodoThreadRepository) RecordResourceFailures(ctx context.Context, scope AbeeTodoResourceRetry, failures map[string]string) error {
	if !r.validScope(scope.Environment, scope.AppID, scope.ChatID, scope.MembershipGeneration) || !scope.WindowStart.Before(scope.WindowEnd) || (scope.RunKind != "daily" && scope.RunKind != "debug") || (scope.RunKind == "debug") != (scope.DebugRunID != "") {
		return fmt.Errorf("invalid resource retry scope")
	}
	if len(failures) == 0 {
		return nil
	}
	for id, code := range failures {
		if id == "" || code == "" || len(code) > 80 {
			return fmt.Errorf("invalid resource failure identity")
		}
	}
	raw, err := json.Marshal(failures)
	if err != nil {
		return err
	}
	return r.db.WithContext(ctx).Exec(`INSERT INTO lark_abee_group_todo_resource_retries(environment,app_id,chat_id,membership_generation,run_kind,debug_run_id,window_start,window_end,failed_sources,failure_history)
 VALUES(?,?,?,?,?,?,?,?,?::jsonb,?::jsonb) ON CONFLICT(environment,app_id,chat_id,membership_generation,run_kind,debug_run_id,window_start,window_end)
 DO UPDATE SET source_attempts=
 (SELECT COALESCE(jsonb_object_agg(key,0),'{}'::jsonb) FROM jsonb_each(excluded.failed_sources)) ||
 (SELECT COALESCE(jsonb_object_agg(key,lark_abee_group_todo_resource_retries.attempt_count),'{}'::jsonb) FROM jsonb_each(lark_abee_group_todo_resource_retries.failed_sources)) || lark_abee_group_todo_resource_retries.source_attempts,
 failed_sources=lark_abee_group_todo_resource_retries.failed_sources || excluded.failed_sources ||
 (SELECT COALESCE(jsonb_object_agg(key,value),'{}'::jsonb) FROM jsonb_each_text(lark_abee_group_todo_resource_retries.failed_sources) WHERE value=?),
 failure_history=lark_abee_group_todo_resource_retries.failure_history || excluded.failure_history,status='PENDING',updated_at=now()`, scope.Environment, scope.AppID, scope.ChatID, scope.MembershipGeneration, scope.RunKind, scope.DebugRunID, scope.WindowStart, scope.WindowEnd, string(raw), string(raw), AbeeTodoInferenceBudgetExhausted).Error
}

// Fresh failures start ahead of repeatedly failing work. Each ten minutes
// overdue offsets one previous attempt so persisted old failures cannot starve.
func (r *AbeeTodoThreadRepository) ClaimResourceRetry(ctx context.Context, environment, app, kind, campaign string, chats []string, limits ...int) (*AbeeTodoResourceRetry, error) {
	if environment == "" || app == "" || len(chats) == 0 {
		return nil, fmt.Errorf("resource retry requires exact allowed scope")
	}
	maxAttempts := 4
	if len(limits) > 0 && limits[0] > 0 {
		maxAttempts = limits[0]
	}
	if maxAttempts > 20 {
		maxAttempts = 20
	}
	var rows []AbeeTodoResourceRetry
	err := r.db.WithContext(ctx).Raw(`WITH scopes AS (
 SELECT q.*, COALESCE((q.environment='test' AND q.run_kind='debug' AND q.attempt_count=4
 AND q.failure_history->'_test_debug_continuation'->>'state'='pending'
 AND (SELECT jsonb_object_agg(key,true) FROM jsonb_each(q.failed_sources))=q.failure_history->'_test_debug_continuation'->'sources'
 AND NOT EXISTS(SELECT 1 FROM lark_abee_group_todos i WHERE i.environment=q.environment AND i.app_id=q.app_id AND i.chat_id=q.chat_id AND jsonb_exists(q.failed_sources,i.source_message_id))),false) AS continuation
 FROM lark_abee_group_todo_resource_retries q WHERE environment=? AND app_id=? AND run_kind=? AND debug_run_id=? AND chat_id IN ?
 AND status='PENDING' AND next_retry_at<=now() AND (locked_until IS NULL OR locked_until<=now())
 ), candidate AS (
 SELECT r.id,s.continuation,CASE WHEN s.continuation THEN s.failed_sources ELSE
 (SELECT jsonb_object_agg(gap.key,gap.value) FROM jsonb_each_text(s.failed_sources) gap WHERE gap.value NOT IN (?,?,?) AND COALESCE((s.source_attempts->>gap.key)::int,s.attempt_count) < GREATEST(?, CASE WHEN s.environment='test' AND s.run_kind='debug' THEN LEAST(20,COALESCE((s.failure_history->'_test_fixed_source_cycle'->'ceilings'->>gap.key)::int,0)) ELSE 0 END)) END AS claimed_sources
 FROM lark_abee_group_todo_resource_retries r JOIN scopes s ON r.id=s.id
 WHERE s.continuation OR EXISTS(SELECT 1 FROM jsonb_each_text(s.failed_sources) gap WHERE gap.value NOT IN (?,?,?) AND COALESCE((s.source_attempts->>gap.key)::int,s.attempt_count) < GREATEST(?, CASE WHEN s.environment='test' AND s.run_kind='debug' THEN LEAST(20,COALESCE((s.failure_history->'_test_fixed_source_cycle'->'ceilings'->>gap.key)::int,0)) ELSE 0 END))
 ORDER BY GREATEST(0,r.attempt_count-floor(extract(epoch FROM (now()-r.next_retry_at))/600)),r.next_retry_at,r.id FOR UPDATE OF r SKIP LOCKED LIMIT 1)
 UPDATE lark_abee_group_todo_resource_retries r SET
 source_attempts=CASE WHEN c.continuation THEN r.source_attempts ELSE r.source_attempts || (SELECT jsonb_object_agg(key,COALESCE((r.source_attempts->>key)::int,r.attempt_count)+1) FROM jsonb_each(c.claimed_sources)) END,
 attempt_count=r.attempt_count+CASE WHEN c.continuation THEN 0 ELSE 1 END,
 failure_history=CASE WHEN c.continuation THEN jsonb_set(r.failure_history,'{_test_debug_continuation,state}','"claimed"') ELSE r.failure_history END,
 claim_token=gen_random_uuid()::text,locked_until=now()+interval '2 minutes',updated_at=now()
 FROM candidate c WHERE r.id=c.id AND (NOT c.continuation OR r.failure_history->'_test_debug_continuation'->>'state'='pending') RETURNING r.*,c.claimed_sources,
 CASE WHEN c.continuation THEN r.failure_history->'_test_debug_continuation'->>'partial_run' ELSE '' END AS continuation_run_id`,
		environment, app, kind, campaign, chats,
		AbeeTodoAwaitingClarification, AbeeTodoSourceVersionSuperseded, AbeeTodoInferenceBudgetExhausted, maxAttempts,
		AbeeTodoAwaitingClarification, AbeeTodoSourceVersionSuperseded, AbeeTodoInferenceBudgetExhausted, maxAttempts).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	var claimed map[string]string
	if err := json.Unmarshal(rows[0].ClaimedSources, &claimed); err != nil {
		return nil, err
	}
	for id, code := range claimed {
		if abeeTodoRetryAutomaticHold(code) {
			delete(claimed, id)
		}
	}
	rows[0].FailedSources, _ = json.Marshal(claimed)
	rows[0].MaxAttempts = maxAttempts
	return &rows[0], nil
}

// A fenced finish only resolves claimed source IDs after inference/submission
// succeeds. Failed inference, cancellation, or a lost Pod retains all work.
func (r *AbeeTodoThreadRepository) FinishResourceRetry(ctx context.Context, claim AbeeTodoResourceRetry, stillFailed map[string]string, succeeded bool) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var current struct {
			ClaimToken     string
			FailedSources  json.RawMessage
			AttemptCount   int
			SourceAttempts json.RawMessage
			FailureHistory json.RawMessage
		}
		result := tx.Raw(`SELECT claim_token,failed_sources,attempt_count,source_attempts,failure_history FROM lark_abee_group_todo_resource_retries WHERE id=?::uuid AND environment=? AND app_id=? FOR UPDATE`, claim.ID, claim.Environment, claim.AppID).Scan(&current)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 || current.AttemptCount != claim.AttemptCount || current.ClaimToken != claim.ClaimToken {
			return fmt.Errorf("resource retry claim was superseded")
		}
		var remaining map[string]string
		if err := json.Unmarshal(current.FailedSources, &remaining); err != nil {
			return err
		}
		if succeeded {
			var original map[string]string
			if err := json.Unmarshal(claim.FailedSources, &original); err != nil {
				return err
			}
			for _, id := range claim.SourceIDs() {
				// A concurrent fresh error must not be overwritten by an older claim.
				if remaining[id] != original[id] {
					continue
				}
				if stillFailed[id] == "" {
					delete(remaining, id)
				} else if stillFailed[id] == AbeeTodoSourceVersionSuperseded {
					remaining[id] = AbeeTodoSourceVersionSuperseded
				}
			}
		}
		raw, _ := json.Marshal(remaining)
		status := "PENDING"
		code := "RESOURCE_UNAVAILABLE"
		if len(remaining) == 0 && succeeded {
			status = "RESOLVED"
			code = ""
		} else if !succeeded {
			code = "RETRY_PROCESSING_FAILED"
		} else {
			code = AbeeTodoSourceVersionSuperseded
			for _, reason := range remaining {
				if reason == AbeeTodoInferenceBudgetExhausted {
					code = AbeeTodoInferenceBudgetExhausted
					continue
				}
				if !abeeTodoRetryBusinessHold(reason) {
					code = "RESOURCE_UNAVAILABLE"
					break
				}
				if reason == AbeeTodoAwaitingClarification && code != AbeeTodoInferenceBudgetExhausted {
					code = AbeeTodoAwaitingClarification
				}
			}
		}
		if claim.MaxAttempts > 0 && len(remaining) > 0 {
			var attempts map[string]int
			if err := json.Unmarshal(current.SourceAttempts, &attempts); err != nil {
				return err
			}
			var cycle struct {
				Ceilings map[string]int `json:"ceilings"`
			}
			if claim.Environment == "test" && claim.RunKind == "debug" {
				var history map[string]json.RawMessage
				if err := json.Unmarshal(current.FailureHistory, &history); err != nil {
					return err
				}
				if raw := history["_test_fixed_source_cycle"]; raw != nil {
					if err := json.Unmarshal(raw, &cycle); err != nil {
						return err
					}
				}
			}
			technical, eligible := false, false
			for id, reason := range remaining {
				if abeeTodoRetryAutomaticHold(reason) {
					continue
				}
				technical = true
				n, ok := attempts[id]
				if !ok {
					n = current.AttemptCount
				}
				limit := claim.MaxAttempts
				if ceiling := cycle.Ceilings[id]; ceiling > limit && ceiling <= 20 {
					limit = ceiling
				}
				if n < limit {
					eligible = true
				}
			}
			if technical && !eligible {
				code = "RETRY_BUDGET_EXHAUSTED"
			}
		}
		delay := time.Duration(claim.AttemptCount) * time.Minute
		if delay > 15*time.Minute {
			delay = 15 * time.Minute
		}
		return tx.Exec(`UPDATE lark_abee_group_todo_resource_retries SET failed_sources=?::jsonb,status=?,last_error_code=?,next_retry_at=now()+(? * interval '1 second'),locked_until=NULL,updated_at=now()
 WHERE id=?::uuid AND environment=? AND app_id=? AND attempt_count=?`, string(raw), status, code, int64(delay/time.Second), claim.ID, claim.Environment, claim.AppID, claim.AttemptCount).Error
	})
}

// Renew only the current counted execution. Losing the row fence cancels model
// work; a late callback cannot clear a newer execution with the same budget.
func (r *AbeeTodoThreadRepository) RenewResourceRetryClaim(ctx context.Context, claim AbeeTodoResourceRetry) error {
	if claim.ClaimToken == "" {
		return fmt.Errorf("resource retry requires execution fence")
	}
	result := r.db.WithContext(ctx).Exec(`UPDATE lark_abee_group_todo_resource_retries SET locked_until=now()+interval '2 minutes',updated_at=now() WHERE id=?::uuid AND environment=? AND app_id=? AND status='PENDING' AND attempt_count=? AND claim_token=? AND locked_until>now()`, claim.ID, claim.Environment, claim.AppID, claim.AttemptCount, claim.ClaimToken)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("resource retry execution lease lost")
	}
	return nil
}
