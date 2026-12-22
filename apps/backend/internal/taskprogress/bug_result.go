package taskprogress

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	bugv1 "gateai_aicp/packages/data-platform-contract/bugprogress/v1"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type bugCurrentRow struct {
	ResultID                  string
	BugID                     string
	SourceRevision            int64
	EngineGeneration          int64
	CalculationID             string
	RequestHash               string
	SemanticHash              string
	LastPublishedSemanticHash string
	AbeePublishedAt           *time.Time
	AbeeCommentID             string
	AbeeProjectionStatus      string
	EvaluatedAt               time.Time
}

func (s *Service) EnableBugAbee() {
	if s != nil {
		s.bugAbeeEnabled = true
	}
}

func (s *Service) PutBugResult(ctx context.Context, bugID string, r bugv1.ResultRequest) (*bugv1.ResultResponse, error) {
	if !s.Available() {
		return nil, ErrNotConfigured
	}
	if err := ValidateBugResult(bugID, r); err != nil {
		return nil, err
	}
	r.Result.NextHandlerUserIDs = bugv1.CanonicalIDs(r.Result.NextHandlerUserIDs)
	requestHash, semanticHash := bugRequestHash(r), bugSemanticHash(r.Result)
	var output bugv1.ResultResponse
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Lock the source even on the first result: locking an absent projection
		// cannot serialize concurrent first writes or exclude a source mutation.
		if err := lockBug(ctx, tx, bugID); err != nil {
			return err
		}
		source, err := readBugSnapshot(ctx, tx, bugID, s.now())
		if err != nil {
			return err
		}
		c := source.Context
		if c.DeletedAt != nil {
			c.AssigneeUserIDs = []string{}
		}
		if c.WorkspaceID != r.WorkspaceID {
			return ErrForbidden
		}
		if c.ProgressRevision != r.SourceRevision || !slices.Equal(c.AssigneeUserIDs, r.Result.NextHandlerUserIDs) {
			return ErrConflict
		}
		removed := c.Status == "closed" || c.DeletedAt != nil
		if removed != (r.Result.CalculationState == bugv1.StateRemoved) {
			return fmt.Errorf("%w: termination state does not match Bug", ErrInvalidResult)
		}
		var current bugCurrentRow
		if err := tx.Raw(`SELECT result_id::text,bug_id::text,source_revision,engine_generation,calculation_id,request_hash,semantic_hash,
			last_published_semantic_hash,abee_comment_id,abee_published_at,abee_projection_status,evaluated_at FROM bug_progress_current WHERE bug_id=?::uuid`, bugID).Scan(&current).Error; err != nil {
			return err
		}
		var saved bugCurrentRow
		if err := tx.Raw(`SELECT id::text AS result_id,bug_id::text,engine_generation,request_hash FROM bug_progress_result_history WHERE calculation_id=?`, r.CalculationID).Scan(&saved).Error; err != nil {
			return err
		}
		if saved.ResultID != "" {
			if saved.BugID != bugID || saved.EngineGeneration != r.EngineGeneration || saved.RequestHash != requestHash {
				return ErrConflict
			}
			output = bugv1.ResultResponse{ResultID: saved.ResultID, EngineGeneration: saved.EngineGeneration, Replayed: true, AbeeCommentID: current.AbeeCommentID, AbeeProjectionStatus: current.AbeeProjectionStatus}
			return nil
		}
		if r.EngineGeneration <= current.EngineGeneration || r.Result.EvaluatedAt.Before(current.EvaluatedAt) {
			return ErrConflict
		}
		resultID := uuid.NewString()
		payload, _ := json.Marshal(r.Result)
		handlers, _ := json.Marshal(r.Result.NextHandlerUserIDs)
		if err := tx.Exec(`INSERT INTO bug_progress_result_history
			(id,bug_id,workspace_id,source_revision,engine_generation,calculation_id,request_hash,context_fetched_at,trigger_cause,result_json,semantic_hash,evaluated_at)
			VALUES (?::uuid,?::uuid,?::uuid,?,?,?,?,?,?,?::jsonb,?,?)`, resultID, bugID, r.WorkspaceID, r.SourceRevision, r.EngineGeneration, r.CalculationID, requestHash, r.ContextFetchedAt, r.TriggerCause, string(payload), semanticHash, r.Result.EvaluatedAt).Error; err != nil {
			return err
		}
		status, err := s.saveBugIntent(tx, r, resultID, semanticHash, current)
		if err != nil {
			return err
		}
		if err := tx.Exec(`INSERT INTO bug_progress_current
			(bug_id,workspace_id,source_revision,engine_generation,result_id,calculation_id,request_hash,result_json,semantic_hash,calculation_state,
			action_required,urgency,next_handler_user_ids,deadline_at,next_evaluation_at,evaluated_at,abee_projection_status)
			VALUES (?::uuid,?::uuid,?,?,?::uuid,?,?,?::jsonb,?,?,?,?,?::jsonb,?,?,?,?)
			ON CONFLICT (bug_id) DO UPDATE SET workspace_id=EXCLUDED.workspace_id,source_revision=EXCLUDED.source_revision,
			engine_generation=EXCLUDED.engine_generation,result_id=EXCLUDED.result_id,calculation_id=EXCLUDED.calculation_id,request_hash=EXCLUDED.request_hash,
			result_json=EXCLUDED.result_json,semantic_hash=EXCLUDED.semantic_hash,calculation_state=EXCLUDED.calculation_state,
			action_required=EXCLUDED.action_required,urgency=EXCLUDED.urgency,next_handler_user_ids=EXCLUDED.next_handler_user_ids,
			deadline_at=EXCLUDED.deadline_at,next_evaluation_at=EXCLUDED.next_evaluation_at,evaluated_at=EXCLUDED.evaluated_at,
			abee_projection_status=EXCLUDED.abee_projection_status,updated_at=NOW()`, bugID, r.WorkspaceID, r.SourceRevision, r.EngineGeneration, resultID, r.CalculationID, requestHash, string(payload), semanticHash, r.Result.CalculationState,
			r.Result.ActionRequired, r.Result.Urgency, string(handlers), r.Result.DeadlineAt, r.Result.NextEvaluationAt, r.Result.EvaluatedAt, status).Error; err != nil {
			return err
		}
		output = bugv1.ResultResponse{ResultID: resultID, EngineGeneration: r.EngineGeneration, AbeeCommentID: current.AbeeCommentID, AbeeProjectionStatus: status}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &output, nil
}

func (s *Service) saveBugIntent(tx *gorm.DB, r bugv1.ResultRequest, resultID, hash string, current bugCurrentRow) (string, error) {
	uncertain := false
	if s.bugAbeeEnabled && r.TriggerCause != bugv1.CauseInitialize && r.Result.CalculationState == bugv1.StateValid && hash == current.LastPublishedSemanticHash {
		// An earlier Mongo write may have succeeded without its PostgreSQL receipt.
		// Preserve A -> B -> A until the worker reconciles the actual publication.
		if err := tx.Raw(`SELECT EXISTS(SELECT 1 FROM bug_progress_abee_outbox WHERE bug_id=?::uuid AND attempts>0 AND state IN ('RUNNING','FAILED_RETRYABLE'))`, r.BugID).Scan(&uncertain).Error; err != nil {
			return "", err
		}
	}
	shouldSend := s.bugAbeeEnabled && r.TriggerCause != bugv1.CauseInitialize && bugAbeeEligible(r.Result) &&
		(hash != current.LastPublishedSemanticHash || uncertain || bugDailyReminderDue(r.Result, current.AbeePublishedAt))
	// Source locking is shared with the delivery worker. Superseded intents
	// cannot race this decision; identical intents keep their stable Mongo key.
	if err := tx.Exec(`UPDATE bug_progress_abee_outbox SET state='CANCELLED',locked_by=NULL,locked_until=NULL,updated_at=NOW()
		WHERE bug_id=?::uuid AND attempts=0 AND state IN ('PENDING','RUNNING','FAILED_RETRYABLE') AND (semantic_hash<>? OR NOT ?)`, r.BugID, hash, shouldSend).Error; err != nil {
		return "", err
	}
	if !shouldSend {
		if r.Result.CalculationState == bugv1.StateRemoved {
			return "CANCELLED", nil
		}
		if !bugAbeeEligible(r.Result) {
			return "NOT_REQUIRED", nil
		}
		if hash == current.LastPublishedSemanticHash && current.AbeeCommentID != "" {
			return "SUCCEEDED", nil
		}
		return "NOT_REQUIRED", nil
	}
	var intentID string
	if err := tx.Raw(`SELECT id::text FROM bug_progress_abee_outbox WHERE bug_id=?::uuid AND semantic_hash=? AND attempts=0 AND state IN ('PENDING','RUNNING','FAILED_RETRYABLE') ORDER BY created_at LIMIT 1`, r.BugID, hash).Scan(&intentID).Error; err != nil {
		return "", err
	}
	payload, _ := json.Marshal(r)
	// Changed conclusions (including suspension) are immediate. Unchanged daily
	// reminders reach this point only on/after 08:00 and before today's receipt.
	notBefore := r.Result.EvaluatedAt
	if intentID != "" {
		if err := tx.Exec(`UPDATE bug_progress_abee_outbox SET source_revision=?,engine_generation=?,result_id=?::uuid,payload=?::jsonb,
			send_not_before=LEAST(send_not_before,?),updated_at=NOW() WHERE id=?::uuid`, r.SourceRevision, r.EngineGeneration, resultID, string(payload), notBefore, intentID).Error; err != nil {
			return "", err
		}
	} else if err := tx.Exec(`INSERT INTO bug_progress_abee_outbox(id,bug_id,workspace_id,result_id,source_revision,engine_generation,semantic_hash,payload,send_not_before)
		VALUES (?::uuid,?::uuid,?::uuid,?::uuid,?,?,?,?::jsonb,?)`, uuid.NewString(), r.BugID, r.WorkspaceID, resultID, r.SourceRevision, r.EngineGeneration, hash, string(payload), notBefore).Error; err != nil {
		return "", err
	}
	return "PENDING", nil
}
