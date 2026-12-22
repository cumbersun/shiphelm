package taskengine

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	taskenginev1 "gateai_aicp/packages/data-platform-contract/taskengine/v1"

	"github.com/lib/pq"
)

const (
	StateReceived           = "RECEIVED"
	StateWaitingAIResult    = "WAITING_AI_RESULT"
	StateWaitingAICooldown  = "WAITING_AI_COOLDOWN"
	StateReady              = "READY"
	StateRunning            = "RUNNING"
	StateRetryWait          = "RETRY_WAIT"
	StateSucceeded          = "SUCCEEDED"
	StateFailed             = "FAILED"
	StateSkippedSuperseded  = "SKIPPED_SUPERSEDED"
	StateSkippedNotAffected = "SKIPPED_NOT_AFFECTED"
	StateDead               = "DEAD"
)

type IngestResult struct {
	Duplicate        bool
	JobID            string
	AIJobID          string
	EngineGeneration int64
}

type CalculationJob struct {
	ID                  string
	WorkspaceID         string
	WorkItemID          string
	RequirementID       string
	JobType             string
	EventID             string
	TriggerType         string
	TriggerOperation    string
	CommentID           string
	CommentRevision     int64
	AIJobID             string
	EngineGeneration    int64
	TriggerLocalDate    string
	ContextCompleteness string
	Traceparent         string
	AttemptCount        int
}

type AIJob struct {
	ID               string
	WorkspaceID      string
	WorkItemID       string
	RequirementID    string
	AnalysisScope    string
	AIJobType        string
	CommentID        string
	CommentRevision  int64
	EngineGeneration int64
	Traceparent      string
	AttemptNo        int
}

type StoredAIResult struct {
	ID              string
	AIJobID         string
	AttemptID       string
	AnalysisScope   string
	WorkItemID      string
	RequirementID   string
	CommentID       string
	CommentRevision int64
	PromptVersion   string
	SchemaVersion   string
	Model           string
	Indicators      json.RawMessage
	EvidenceIDs     []string
	EvaluatedAt     time.Time
}

type Attempt struct {
	ID                   string
	AIJobID              string
	EventID              string
	TraceID              string
	AttemptNo            int
	Endpoint             string
	Model                string
	PromptVersion        string
	ResponseID           string
	Status               string
	StartedAt            time.Time
	FinishedAt           time.Time
	InputTokens          *int64
	CachedInputTokens    *int64
	CacheWriteTokens     *int64
	OutputTokens         *int64
	ReasoningTokens      *int64
	TotalTokens          *int64
	CacheHit             *bool
	CacheHitRatio        *float64
	RawUsage             json.RawMessage
	ErrorCode            string
	ErrorMessageRedacted string
}

type Store struct {
	db         *sql.DB
	aiCooldown time.Duration
	now        func() time.Time
}

func NewStore(db *sql.DB, aiCooldown time.Duration) (*Store, error) {
	if db == nil {
		return nil, errors.New("TaskEngine PostgreSQL database is required")
	}
	if aiCooldown <= 0 {
		return nil, errors.New("TaskEngine AI cooldown must be positive")
	}
	return &Store{db: db, aiCooldown: aiCooldown, now: func() time.Time { return time.Now().UTC() }}, nil
}

func (store *Store) Ready(ctx context.Context) error {
	if store == nil || store.db == nil {
		return errors.New("TaskEngine store is not initialized")
	}
	return store.db.PingContext(ctx)
}

// IngestEvent 在同一事务中按 event_id 去重、分配工作项代次并创建计算任务。
// 新代次会使旧的未完成计算失效，Kafka 重投同一事件则不递增代次。
func (store *Store) IngestEvent(ctx context.Context, event taskenginev1.Event, traceparent string) (IngestResult, error) {
	if err := event.Validate(); err != nil {
		return IngestResult{}, err
	}
	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return IngestResult{}, err
	}
	defer func() { _ = tx.Rollback() }()

	eventResult, err := tx.ExecContext(ctx, `INSERT INTO task_progress_job_events
		(event_id, workspace_id, work_item_id, requirement_id, comment_id, comment_revision, traceparent, state, received_at)
		VALUES ($1::uuid, $2::uuid, $3::uuid, NULLIF($4, '')::uuid, NULLIF($5, ''), NULLIF($6, 0), $7, 'RECEIVED', NOW())
		ON CONFLICT (event_id) DO NOTHING`, event.EventID, event.WorkspaceID, event.WorkItemID, event.RequirementID,
		commentID(event), commentRevision(event), strings.TrimSpace(traceparent))
	if err != nil {
		return IngestResult{}, err
	}
	inserted, err := eventResult.RowsAffected()
	if err != nil {
		return IngestResult{}, err
	}
	if inserted == 0 {
		var result IngestResult
		result.Duplicate = true
		err = tx.QueryRowContext(ctx, `SELECT COALESCE(job_id::text, ''), COALESCE(j.engine_generation, 0),
			COALESCE(j.ai_job_id::text, '') FROM task_progress_job_events e
			LEFT JOIN task_progress_jobs j ON j.id=e.job_id WHERE e.event_id=$1::uuid`, event.EventID).
			Scan(&result.JobID, &result.EngineGeneration, &result.AIJobID)
		if err != nil {
			return IngestResult{}, err
		}
		if err := tx.Commit(); err != nil {
			return IngestResult{}, err
		}
		return result, nil
	}

	var generation int64
	err = tx.QueryRowContext(ctx, `INSERT INTO task_progress_subjects
		(workspace_id, work_item_id, latest_generation, updated_at) VALUES ($1::uuid, $2::uuid, 1, NOW())
		ON CONFLICT (workspace_id, work_item_id) DO UPDATE SET
		latest_generation=task_progress_subjects.latest_generation+1, updated_at=NOW()
		RETURNING latest_generation`, event.WorkspaceID, event.WorkItemID).Scan(&generation)
	if err != nil {
		return IngestResult{}, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE task_progress_jobs SET state='SKIPPED_SUPERSEDED', finished_at=NOW(),
		locked_by=NULL, locked_until=NULL, updated_at=NOW()
		WHERE workspace_id=$1::uuid AND work_item_id=$2::uuid AND engine_generation < $3
		AND state IN ('RECEIVED','WAITING_AI_RESULT','READY','RUNNING','RETRY_WAIT')`, event.WorkspaceID, event.WorkItemID, generation); err != nil {
		return IngestResult{}, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE task_progress_ai_job_targets SET target_state='SKIPPED_SUPERSEDED'
		WHERE work_item_id=$1::uuid AND engine_generation < $2 AND target_state IN ('WAITING','ACTIVE')`, event.WorkItemID, generation); err != nil {
		return IngestResult{}, err
	}

	jobID := NewID()
	jobType, jobState := calculationKind(event)
	contextCompleteness := "COMPLETE"
	aiJobID := ""
	calculationAIJobID := ""
	if needsAI(event) {
		analysisScope, subjectID, aiJobType := aiIdentity(event)
		dueAt := store.now()
		var lastCalledAt sql.NullTime
		err = tx.QueryRowContext(ctx, `SELECT last_called_at FROM task_progress_ai_cooldowns
			WHERE workspace_id=$1::uuid AND analysis_scope=$2 AND subject_id=$3::uuid`, event.WorkspaceID, analysisScope, subjectID).Scan(&lastCalledAt)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return IngestResult{}, err
		}
		if lastCalledAt.Valid && lastCalledAt.Time.Add(store.aiCooldown).After(dueAt) {
			dueAt = lastCalledAt.Time.Add(store.aiCooldown)
		}
		aiState := StateReady
		if dueAt.After(store.now()) {
			aiState = StateWaitingAICooldown
		}
		candidateAIJobID := NewID()
		err = tx.QueryRowContext(ctx, `INSERT INTO task_progress_ai_jobs
			(id, workspace_id, work_item_id, requirement_id, analysis_scope, subject_id, ai_job_type,
			 comment_id, comment_revision, engine_generation, state, due_at, traceparent, created_at, updated_at)
			VALUES ($1::uuid, $2::uuid, NULLIF($3, '')::uuid, NULLIF($4, '')::uuid, $5, $6::uuid, $7,
			 $8, $9, $10, $11, $12, $13, NOW(), NOW())
				ON CONFLICT (workspace_id, analysis_scope, subject_id, comment_id, comment_revision)
				DO UPDATE SET state=CASE WHEN task_progress_ai_jobs.state='SKIPPED_SUPERSEDED' THEN EXCLUDED.state ELSE task_progress_ai_jobs.state END,
					due_at=CASE WHEN task_progress_ai_jobs.state='SKIPPED_SUPERSEDED' THEN EXCLUDED.due_at ELSE task_progress_ai_jobs.due_at END,
					finished_at=CASE WHEN task_progress_ai_jobs.state='SKIPPED_SUPERSEDED' THEN NULL ELSE task_progress_ai_jobs.finished_at END,
					updated_at=NOW()
				RETURNING id::text, state`, candidateAIJobID, event.WorkspaceID, workItemIDForAI(event), event.RequirementID,
			analysisScope, subjectID, aiJobType, event.Comment.CommentID, event.Comment.CommentRevision, generation,
			aiState, dueAt, strings.TrimSpace(traceparent)).Scan(&aiJobID, &aiState)
		if err != nil {
			return IngestResult{}, err
		}
		jobState, contextCompleteness = calculationReadiness(jobState, aiState)
		targetState := "WAITING"
		if aiState == StateSucceeded {
			targetState = "ACTIVE"
			calculationAIJobID = aiJobID
			if analysisScope == "REQUIREMENT" {
				affected, err := storedAIResultAffectsWorkItem(ctx, tx, aiJobID, event.WorkItemID)
				if err != nil {
					return IngestResult{}, err
				}
				if !affected {
					targetState = StateSkippedNotAffected
					calculationAIJobID = ""
				}
			}
		} else if aiState == StateFailed {
			targetState = "ACTIVE"
			calculationAIJobID = aiJobID
		} else {
			calculationAIJobID = aiJobID
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO task_progress_ai_job_targets
				(ai_job_id, work_item_id, requirement_id, target_state, engine_generation)
				VALUES ($1::uuid, $2::uuid, NULLIF($3, '')::uuid, $4, $5)
				ON CONFLICT (ai_job_id, work_item_id) DO UPDATE SET requirement_id=EXCLUDED.requirement_id,
				target_state=EXCLUDED.target_state, engine_generation=EXCLUDED.engine_generation`, aiJobID, event.WorkItemID, event.RequirementID, targetState, generation); err != nil {
			return IngestResult{}, err
		}
	}

	_, err = tx.ExecContext(ctx, `INSERT INTO task_progress_jobs
		(id, workspace_id, work_item_id, requirement_id, job_type, event_id, trigger_type, trigger_operation,
			 comment_id, comment_revision, ai_job_id, engine_generation, state, context_completeness, traceparent, created_at, updated_at, finished_at)
			VALUES ($1::uuid, $2::uuid, $3::uuid, NULLIF($4, '')::uuid, $5, $6::uuid, $7, $8,
			 NULLIF($9, ''), NULLIF($10, 0), NULLIF($11, '')::uuid, $12, $13, $14, $15, NOW(), NOW(),
			 CASE WHEN $13='SKIPPED_NOT_AFFECTED' THEN NOW() ELSE NULL END)`,
		jobID, event.WorkspaceID, event.WorkItemID, event.RequirementID, jobType, event.EventID, string(event.TriggerType),
		string(event.Operation), commentID(event), commentRevision(event), calculationAIJobID, generation, jobState, contextCompleteness, strings.TrimSpace(traceparent))
	if err != nil {
		return IngestResult{}, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE task_progress_subjects SET active_job_id=$1::uuid, updated_at=NOW()
		WHERE workspace_id=$2::uuid AND work_item_id=$3::uuid`, jobID, event.WorkspaceID, event.WorkItemID); err != nil {
		return IngestResult{}, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE task_progress_job_events SET job_id=$1::uuid WHERE event_id=$2::uuid`, jobID, event.EventID); err != nil {
		return IngestResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return IngestResult{}, err
	}
	return IngestResult{JobID: jobID, AIJobID: aiJobID, EngineGeneration: generation}, nil
}

func (store *Store) CreateDailyJob(ctx context.Context, workspaceID, workItemID, requirementID, localDate string) (IngestResult, error) {
	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return IngestResult{}, err
	}
	defer func() { _ = tx.Rollback() }()
	var generation int64
	if err := tx.QueryRowContext(ctx, `INSERT INTO task_progress_subjects
		(workspace_id, work_item_id, latest_generation, updated_at) VALUES ($1::uuid, $2::uuid, 1, NOW())
		ON CONFLICT (workspace_id, work_item_id) DO UPDATE SET latest_generation=task_progress_subjects.latest_generation+1, updated_at=NOW()
		RETURNING latest_generation`, workspaceID, workItemID).Scan(&generation); err != nil {
		return IngestResult{}, err
	}
	jobID := NewID()
	result, err := tx.ExecContext(ctx, `INSERT INTO task_progress_jobs
		(id, workspace_id, work_item_id, requirement_id, job_type, trigger_type, trigger_operation,
		 engine_generation, trigger_local_date, state, created_at, updated_at)
		VALUES ($1::uuid, $2::uuid, $3::uuid, NULLIF($4, '')::uuid, 'DAILY_CALCULATION', 'DAILY_SCAN', 'NONE',
		 $5, $6::date, 'READY', NOW(), NOW())
		ON CONFLICT DO NOTHING`, jobID, workspaceID, workItemID, requirementID, generation, localDate)
	if err != nil {
		return IngestResult{}, err
	}
	inserted, _ := result.RowsAffected()
	if inserted == 0 {
		if err := tx.Rollback(); err != nil {
			return IngestResult{}, err
		}
		return IngestResult{Duplicate: true}, nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE task_progress_subjects SET active_job_id=$1::uuid, updated_at=NOW()
		WHERE workspace_id=$2::uuid AND work_item_id=$3::uuid`, jobID, workspaceID, workItemID); err != nil {
		return IngestResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return IngestResult{}, err
	}
	return IngestResult{JobID: jobID, EngineGeneration: generation}, nil
}

func calculationKind(event taskenginev1.Event) (string, string) {
	if event.TriggerType == taskenginev1.TriggerManualReplay {
		return "MANUAL_REPLAY_CALCULATION", StateReady
	}
	if event.Comment != nil {
		if event.Operation == taskenginev1.OperationDeleted {
			return "DELETE_CLEANUP_CALCULATION", StateReady
		}
		return "COMMENT_CALCULATION", StateWaitingAIResult
	}
	return "FIELD_CALCULATION", StateReady
}

func calculationReadiness(jobState, aiState string) (string, string) {
	switch aiState {
	case StateSucceeded:
		return StateReady, "COMPLETE"
	case StateFailed:
		return StateReady, "PARTIAL_AI_FAILED"
	default:
		return jobState, "COMPLETE"
	}
}

func storedAIResultAffectsWorkItem(ctx context.Context, tx *sql.Tx, aiJobID, workItemID string) (bool, error) {
	var affected bool
	err := tx.QueryRowContext(ctx, `SELECT COALESCE((indicators_json->'affectedWorkItemIds') ? $2, FALSE)
		FROM task_progress_ai_results WHERE ai_job_id=$1::uuid LIMIT 1`, aiJobID, workItemID).Scan(&affected)
	if errors.Is(err, sql.ErrNoRows) {
		return false, errors.New("succeeded requirement AI job has no reusable result")
	}
	return affected, err
}

func needsAI(event taskenginev1.Event) bool {
	return event.Comment != nil && event.Operation != taskenginev1.OperationDeleted
}

func aiIdentity(event taskenginev1.Event) (scope, subjectID, jobType string) {
	if event.TriggerType == taskenginev1.TriggerRequirementCommentChanged {
		return "REQUIREMENT", event.RequirementID, "REQUIREMENT_COMMENT_AI"
	}
	return "WORK_ITEM", event.WorkItemID, "WORK_ITEM_COMMENT_AI"
}

func workItemIDForAI(event taskenginev1.Event) string {
	if event.TriggerType == taskenginev1.TriggerRequirementCommentChanged {
		return ""
	}
	return event.WorkItemID
}

func commentID(event taskenginev1.Event) string {
	if event.Comment == nil {
		return ""
	}
	return event.Comment.CommentID
}

func commentRevision(event taskenginev1.Event) int64 {
	if event.Comment == nil {
		return 0
	}
	return event.Comment.CommentRevision
}

func (store *Store) IsCurrentGeneration(ctx context.Context, workspaceID, workItemID string, generation int64) (bool, error) {
	var current int64
	err := store.db.QueryRowContext(ctx, `SELECT latest_generation FROM task_progress_subjects
		WHERE workspace_id=$1::uuid AND work_item_id=$2::uuid`, workspaceID, workItemID).Scan(&current)
	return current == generation, err
}

// ClaimAIJob 领取到期任务并设置租约，协调多个 Worker；租约过期后任务可被重新领取。
func (store *Store) ClaimAIJob(ctx context.Context, workerID string, lease time.Duration) (*AIJob, error) {
	if _, err := store.db.ExecContext(ctx, `UPDATE task_progress_ai_jobs SET state='READY', updated_at=NOW()
		WHERE (state='WAITING_AI_COOLDOWN' AND due_at <= NOW())
			OR (state='RETRY_WAIT' AND next_retry_at <= NOW())
			OR (state='RUNNING' AND locked_until < NOW())`); err != nil {
		return nil, err
	}
	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	row := AIJob{}
	// 日扫补算可能重新启用同一评论的 AI Job；它已有 Attempt 时，下一次编号必须接在历史编号之后。
	err = tx.QueryRowContext(ctx, `SELECT id::text, workspace_id::text, COALESCE(work_item_id::text, ''),
		COALESCE(requirement_id::text, ''), analysis_scope, ai_job_type, comment_id, comment_revision,
		COALESCE(engine_generation, 0), traceparent,
		GREATEST(failure_count+1, COALESCE((SELECT MAX(attempt_no)+1 FROM task_progress_ai_attempts
			WHERE ai_job_id=ai.id), 1))
		FROM task_progress_ai_jobs ai WHERE state='READY' AND due_at <= NOW()
		AND (next_retry_at IS NULL OR next_retry_at <= NOW()) AND (locked_until IS NULL OR locked_until < NOW())
		ORDER BY due_at, created_at LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&row.ID, &row.WorkspaceID, &row.WorkItemID,
		&row.RequirementID, &row.AnalysisScope, &row.AIJobType, &row.CommentID, &row.CommentRevision,
		&row.EngineGeneration, &row.Traceparent, &row.AttemptNo)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, tx.Commit()
	}
	if err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE task_progress_ai_jobs SET state='RUNNING', locked_by=$1,
		locked_until=NOW()+($2 * INTERVAL '1 millisecond'), updated_at=NOW() WHERE id=$3::uuid`, workerID, lease.Milliseconds(), row.ID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &row, nil
}

func (store *Store) FindReusableAIResult(ctx context.Context, job AIJob, promptVersion, schemaVersion, model string) (*StoredAIResult, error) {
	row := StoredAIResult{}
	err := store.db.QueryRowContext(ctx, `SELECT result.id::text, result.ai_job_id::text,
		COALESCE(job.last_attempt_id::text, ''), result.analysis_scope,
		COALESCE(result.work_item_id::text, ''), COALESCE(result.requirement_id::text, ''), result.target_comment_id,
		result.target_comment_revision, result.indicators_json, result.evaluated_at FROM task_progress_ai_results result
		JOIN task_progress_ai_jobs job ON job.id=result.ai_job_id
		WHERE result.workspace_id=$1::uuid AND result.analysis_scope=$2 AND result.target_comment_id=$3 AND result.target_comment_revision=$4
		AND result.prompt_version=$5 AND result.schema_version=$6 AND result.model=$7`, job.WorkspaceID, job.AnalysisScope, job.CommentID,
		job.CommentRevision, promptVersion, schemaVersion, model).Scan(&row.ID, &row.AIJobID, &row.AttemptID, &row.AnalysisScope,
		&row.WorkItemID, &row.RequirementID, &row.CommentID, &row.CommentRevision, &row.Indicators, &row.EvaluatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &row, err
}

func (store *Store) HasCurrentAITarget(ctx context.Context, job AIJob) (bool, error) {
	var exists bool
	err := store.db.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM task_progress_ai_job_targets target
		JOIN task_progress_subjects subject ON subject.workspace_id=$1::uuid
			AND subject.work_item_id=target.work_item_id
		WHERE target.ai_job_id=$2::uuid AND target.target_state='WAITING'
			AND subject.latest_generation=target.engine_generation
	)`, job.WorkspaceID, job.ID).Scan(&exists)
	return exists, err
}

func (store *Store) CompleteAIJob(ctx context.Context, job AIJob, result StoredAIResult, attempt *Attempt, affectedWorkItemIDs []string) error {
	return store.completeAIJob(ctx, job, result, attempt, affectedWorkItemIDs, "")
}

func (store *Store) CompleteReusableAIJob(ctx context.Context, job AIJob, reusable StoredAIResult, affectedWorkItemIDs []string) error {
	if strings.TrimSpace(reusable.AIJobID) == "" {
		return errors.New("reusable AI result source job is required")
	}
	return store.completeAIJob(ctx, job, StoredAIResult{}, nil, affectedWorkItemIDs, reusable.AIJobID)
}

func (store *Store) completeAIJob(ctx context.Context, job AIJob, result StoredAIResult, attempt *Attempt, affectedWorkItemIDs []string, reusableAIJobID string) error {
	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if attempt != nil {
		if err := insertAttempt(ctx, tx, *attempt); err != nil {
			return err
		}
	}
	if result.ID != "" {
		evidenceJSON, err := json.Marshal(result.EvidenceIDs)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO task_progress_ai_results
			(id, ai_job_id, analysis_scope, workspace_id, work_item_id, requirement_id, target_comment_id,
			 target_comment_revision, prompt_version, schema_version, model, indicators_json, evidence_ids, evaluated_at, created_at)
			VALUES ($1::uuid, $2::uuid, $3, $4::uuid, NULLIF($5, '')::uuid, NULLIF($6, '')::uuid, $7, $8,
			 $9, $10, $11, $12::jsonb, $13::jsonb, $14, NOW()) ON CONFLICT DO NOTHING`, result.ID, job.ID,
			job.AnalysisScope, job.WorkspaceID, result.WorkItemID, result.RequirementID, job.CommentID, job.CommentRevision,
			result.PromptVersion, result.SchemaVersion, result.Model, string(result.Indicators), string(evidenceJSON), result.EvaluatedAt); err != nil {
			return err
		}
	}
	if attempt != nil {
		if _, err := tx.ExecContext(ctx, `INSERT INTO task_progress_ai_cooldowns
			(workspace_id, analysis_scope, subject_id, last_called_at, updated_at)
			VALUES ($1::uuid, $2, $3::uuid, NOW(), NOW()) ON CONFLICT (workspace_id, analysis_scope, subject_id)
			DO UPDATE SET last_called_at=EXCLUDED.last_called_at, updated_at=NOW()`, job.WorkspaceID, job.AnalysisScope,
			subjectID(job)); err != nil {
			return err
		}
	}
	// 命中可复用结果时没有新 Attempt，保留原 Attempt ID 供后续计算审计引用。
	if _, err := tx.ExecContext(ctx, `UPDATE task_progress_ai_jobs SET state='SUCCEEDED',
		last_attempt_id=COALESCE(NULLIF($1, '')::uuid, last_attempt_id),
		locked_by=NULL, locked_until=NULL, finished_at=NOW(), updated_at=NOW() WHERE id=$2::uuid`, attemptID(attempt), job.ID); err != nil {
		return err
	}
	calculationAIJobID := job.ID
	if strings.TrimSpace(reusableAIJobID) != "" {
		calculationAIJobID = strings.TrimSpace(reusableAIJobID)
	}
	if job.AnalysisScope == "REQUIREMENT" {
		affected := pq.Array(affectedWorkItemIDs)
		if _, err := tx.ExecContext(ctx, `UPDATE task_progress_ai_job_targets SET target_state=
			CASE WHEN work_item_id::text=ANY($2::text[]) THEN 'ACTIVE' ELSE 'SKIPPED_NOT_AFFECTED' END
			WHERE ai_job_id=$1::uuid AND target_state='WAITING'`, job.ID, affected); err != nil {
			return err
		}
		// Backend marks every candidate projection as waiting before requirement AI
		// runs. Unaffected candidates still need deterministic calculation writeback
		// to clear that state, but must not consume this requirement AI result.
		if _, err := tx.ExecContext(ctx, `UPDATE task_progress_jobs SET
			state='READY',
			ai_job_id=CASE WHEN work_item_id::text=ANY($2::text[]) THEN $3::uuid ELSE NULL END,
			finished_at=NULL, updated_at=NOW()
			WHERE ai_job_id=$1::uuid AND state='WAITING_AI_RESULT'`, job.ID, affected, calculationAIJobID); err != nil {
			return err
		}
	} else {
		if _, err := tx.ExecContext(ctx, `UPDATE task_progress_jobs SET state='READY', ai_job_id=$2::uuid, updated_at=NOW()
			WHERE ai_job_id=$1::uuid AND state='WAITING_AI_RESULT'`, job.ID, calculationAIJobID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE task_progress_ai_job_targets SET target_state='ACTIVE'
			WHERE ai_job_id=$1::uuid AND target_state='WAITING'`, job.ID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (store *Store) FailAIJob(ctx context.Context, job AIJob, attempt Attempt) error {
	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := insertAttempt(ctx, tx, attempt); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO task_progress_ai_cooldowns
		(workspace_id, analysis_scope, subject_id, last_called_at, updated_at)
		VALUES ($1::uuid, $2, $3::uuid, NOW(), NOW()) ON CONFLICT (workspace_id, analysis_scope, subject_id)
		DO UPDATE SET last_called_at=EXCLUDED.last_called_at, updated_at=NOW()`, job.WorkspaceID, job.AnalysisScope,
		subjectID(job)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE task_progress_ai_jobs SET state='FAILED', failure_count=failure_count+1,
		last_attempt_id=$1::uuid, last_error_code=$2, last_error_message_redacted=$3,
		locked_by=NULL, locked_until=NULL, finished_at=NOW(), updated_at=NOW() WHERE id=$4::uuid`,
		attempt.ID, attempt.ErrorCode, attempt.ErrorMessageRedacted, job.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE task_progress_jobs SET state='READY', context_completeness='PARTIAL_AI_FAILED',
		updated_at=NOW() WHERE ai_job_id=$1::uuid AND state='WAITING_AI_RESULT'`, job.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE task_progress_ai_job_targets SET target_state='ACTIVE'
		WHERE ai_job_id=$1::uuid AND target_state='WAITING'`, job.ID); err != nil {
		return err
	}
	return tx.Commit()
}

// RetryAIJob retries failures that happen before an OpenAI request starts. It
// intentionally does not create an Attempt because no provider call occurred.
func (store *Store) RetryAIJob(ctx context.Context, job AIJob, code string, cause error, maxAttempts int) error {
	state := StateRetryWait
	if job.AttemptNo >= maxAttempts {
		state = StateFailed
	}
	delay := time.Second * time.Duration(1<<min(job.AttemptNo-1, 8))
	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `UPDATE task_progress_ai_jobs SET state=$1, failure_count=failure_count+1,
		next_retry_at=CASE WHEN $1='RETRY_WAIT' THEN NOW()+($2 * INTERVAL '1 millisecond') ELSE NULL END,
		last_error_code=$3, last_error_message_redacted=$4, locked_by=NULL, locked_until=NULL,
		finished_at=CASE WHEN $1='FAILED' THEN NOW() ELSE NULL END, updated_at=NOW() WHERE id=$5::uuid`,
		state, delay.Milliseconds(), code, RedactError(cause), job.ID); err != nil {
		return err
	}
	if state == StateFailed {
		if _, err := tx.ExecContext(ctx, `UPDATE task_progress_jobs SET state='READY', context_completeness='PARTIAL_AI_FAILED',
			updated_at=NOW() WHERE ai_job_id=$1::uuid AND state='WAITING_AI_RESULT'`, job.ID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE task_progress_ai_job_targets SET target_state='ACTIVE'
			WHERE ai_job_id=$1::uuid AND target_state='WAITING'`, job.ID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// CompleteSupersededAIJob records the cost of an OpenAI call whose target was
// replaced while it was in flight, without persisting or activating indicators.
func (store *Store) CompleteSupersededAIJob(ctx context.Context, job AIJob, attempt Attempt) error {
	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	current, err := currentAITargetLocked(ctx, tx, job)
	if err != nil {
		return err
	}
	if err := insertAttempt(ctx, tx, attempt); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO task_progress_ai_cooldowns
		(workspace_id, analysis_scope, subject_id, last_called_at, updated_at)
		VALUES ($1::uuid, $2, $3::uuid, NOW(), NOW()) ON CONFLICT (workspace_id, analysis_scope, subject_id)
		DO UPDATE SET last_called_at=EXCLUDED.last_called_at, updated_at=NOW()`, job.WorkspaceID, job.AnalysisScope,
		subjectID(job)); err != nil {
		return err
	}
	if current {
		// A daily scan may have attached this in-flight analysis to a newer
		// generation after the caller's stale check. Keep that calculation
		// waiting and retry after cooldown instead of discarding its AI job.
		if _, err := tx.ExecContext(ctx, `UPDATE task_progress_ai_jobs SET state='WAITING_AI_COOLDOWN',
			due_at=$1, last_attempt_id=$2::uuid, locked_by=NULL, locked_until=NULL,
			finished_at=NULL, updated_at=NOW() WHERE id=$3::uuid`, store.now().Add(store.aiCooldown), attempt.ID, job.ID); err != nil {
			return err
		}
		return tx.Commit()
	}
	if _, err := tx.ExecContext(ctx, `UPDATE task_progress_ai_jobs SET state='SKIPPED_SUPERSEDED',
		last_attempt_id=$1::uuid, locked_by=NULL, locked_until=NULL, finished_at=NOW(), updated_at=NOW()
		WHERE id=$2::uuid`, attempt.ID, job.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE task_progress_jobs SET state='SKIPPED_SUPERSEDED',
		finished_at=NOW(), updated_at=NOW() WHERE ai_job_id=$1::uuid AND state='WAITING_AI_RESULT'`, job.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE task_progress_ai_job_targets SET target_state='SKIPPED_SUPERSEDED'
		WHERE ai_job_id=$1::uuid AND target_state='WAITING'`, job.ID); err != nil {
		return err
	}
	return tx.Commit()
}

func (store *Store) SkipAIJob(ctx context.Context, job AIJob) error {
	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	current, err := currentAITargetLocked(ctx, tx, job)
	if err != nil {
		return err
	}
	// 调用方检查过期之后，日扫仍可能把在途 Job 重新接到最新代次；此处复查以免误跳过。
	if current {
		if _, err := tx.ExecContext(ctx, `UPDATE task_progress_ai_jobs SET state='READY',
			locked_by=NULL, locked_until=NULL, updated_at=NOW() WHERE id=$1::uuid`, job.ID); err != nil {
			return err
		}
		return tx.Commit()
	}
	if _, err := tx.ExecContext(ctx, `UPDATE task_progress_ai_jobs SET state='SKIPPED_SUPERSEDED',
		locked_by=NULL, locked_until=NULL, finished_at=NOW(), updated_at=NOW() WHERE id=$1::uuid`, job.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE task_progress_jobs SET state='SKIPPED_SUPERSEDED',
		finished_at=NOW(), updated_at=NOW() WHERE ai_job_id=$1::uuid AND state='WAITING_AI_RESULT'`, job.ID); err != nil {
		return err
	}
	return tx.Commit()
}

// 锁住 AI Job 后再检查当前 Target，使跳过决策与日扫重新绑定同一 Job 串行化。
func currentAITargetLocked(ctx context.Context, tx *sql.Tx, job AIJob) (bool, error) {
	var state string
	if err := tx.QueryRowContext(ctx, `SELECT state FROM task_progress_ai_jobs WHERE id=$1::uuid FOR UPDATE`, job.ID).Scan(&state); err != nil {
		return false, err
	}
	var current bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM task_progress_ai_job_targets target
		JOIN task_progress_subjects subject ON subject.workspace_id=$1::uuid
			AND subject.work_item_id=target.work_item_id
		WHERE target.ai_job_id=$2::uuid AND target.target_state='WAITING'
			AND subject.latest_generation=target.engine_generation
	)`, job.WorkspaceID, job.ID).Scan(&current)
	return current, err
}

func insertAttempt(ctx context.Context, tx *sql.Tx, attempt Attempt) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO task_progress_ai_attempts
		(id, ai_job_id, event_id, trace_id, attempt_no, provider, endpoint, model, prompt_version, response_id,
		 status, request_started_at, request_finished_at, latency_ms, input_tokens, cached_input_tokens,
		 cache_write_tokens, output_tokens, reasoning_tokens, total_tokens, cache_hit, cache_hit_ratio,
		 raw_usage_json, error_code, error_message_redacted, created_at)
		VALUES ($1::uuid, $2::uuid, NULLIF($3, '')::uuid, $4, $5, 'openai', $6, $7, $8, $9, $10, $11, $12,
		 $13, $14, $15, $16, $17, $18, $19, $20, $21, NULLIF($22, '')::jsonb, $23, $24, NOW())`,
		attempt.ID, attempt.AIJobID, attempt.EventID, attempt.TraceID, attempt.AttemptNo, attempt.Endpoint,
		attempt.Model, attempt.PromptVersion, attempt.ResponseID, attempt.Status, attempt.StartedAt, attempt.FinishedAt,
		attempt.FinishedAt.Sub(attempt.StartedAt).Milliseconds(), attempt.InputTokens, attempt.CachedInputTokens,
		attempt.CacheWriteTokens, attempt.OutputTokens, attempt.ReasoningTokens, attempt.TotalTokens, attempt.CacheHit,
		attempt.CacheHitRatio, string(attempt.RawUsage), attempt.ErrorCode, attempt.ErrorMessageRedacted)
	return err
}

func (store *Store) ClaimCalculation(ctx context.Context, workerID string, lease time.Duration) (*CalculationJob, error) {
	// Releases current-generation rows left terminal by the old requirement
	// affectedness flow. Superseded historical rows remain untouched.
	if _, err := store.db.ExecContext(ctx, `UPDATE task_progress_jobs SET state='READY',
		ai_job_id=CASE
			WHEN state='SKIPPED_NOT_AFFECTED' THEN NULL
			ELSE ai_job_id
		END,
		context_completeness=CASE
			WHEN state='DEAD' AND last_error_code='AI_RESULT_READ_FAILED' THEN 'PARTIAL_AI_FAILED'
			ELSE context_completeness
		END,
		next_retry_at=CASE
			WHEN state='SKIPPED_NOT_AFFECTED'
				OR (state='DEAD' AND last_error_code='AI_RESULT_READ_FAILED') THEN NULL
			ELSE next_retry_at
		END,
		locked_by=NULL, locked_until=NULL,
		finished_at=CASE
			WHEN state='SKIPPED_NOT_AFFECTED'
				OR (state='DEAD' AND last_error_code='AI_RESULT_READ_FAILED') THEN NULL
			ELSE finished_at
		END,
		updated_at=NOW()
		WHERE (state='RETRY_WAIT' AND next_retry_at <= NOW())
			OR (state='RUNNING' AND locked_until < NOW())
			OR (state='SKIPPED_NOT_AFFECTED' AND EXISTS (
				SELECT 1 FROM task_progress_subjects
				WHERE task_progress_subjects.workspace_id=task_progress_jobs.workspace_id
					AND task_progress_subjects.work_item_id=task_progress_jobs.work_item_id
					AND task_progress_subjects.latest_generation=task_progress_jobs.engine_generation
					AND task_progress_subjects.active_job_id=task_progress_jobs.id
			))
			OR (state='DEAD' AND last_error_code='AI_RESULT_READ_FAILED'
				AND context_completeness <> 'PARTIAL_AI_FAILED')`); err != nil {
		return nil, err
	}
	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	row := CalculationJob{}
	var localDate sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT id::text, workspace_id::text, work_item_id::text,
		COALESCE(requirement_id::text, ''), job_type, COALESCE(event_id::text, ''), trigger_type, trigger_operation,
		COALESCE(comment_id, ''), COALESCE(comment_revision, 0), COALESCE(ai_job_id::text, ''), engine_generation,
		trigger_local_date::text, context_completeness, traceparent, attempt_count
		FROM task_progress_jobs WHERE state='READY' AND (next_retry_at IS NULL OR next_retry_at <= NOW())
		AND (locked_until IS NULL OR locked_until < NOW()) ORDER BY created_at
		LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&row.ID, &row.WorkspaceID, &row.WorkItemID, &row.RequirementID,
		&row.JobType, &row.EventID, &row.TriggerType, &row.TriggerOperation, &row.CommentID, &row.CommentRevision,
		&row.AIJobID, &row.EngineGeneration, &localDate, &row.ContextCompleteness, &row.Traceparent, &row.AttemptCount)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, tx.Commit()
	}
	if err != nil {
		return nil, err
	}
	if localDate.Valid {
		row.TriggerLocalDate = localDate.String
	}
	if _, err = tx.ExecContext(ctx, `UPDATE task_progress_jobs SET state='RUNNING', attempt_count=attempt_count+1,
		locked_by=$1, locked_until=NOW()+($2 * INTERVAL '1 millisecond'), updated_at=NOW() WHERE id=$3::uuid`,
		workerID, lease.Milliseconds(), row.ID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &row, nil
}

func (store *Store) RecentAIResults(ctx context.Context, workspaceID, workItemID, requirementID string) ([]StoredAIResult, error) {
	rows, err := store.db.QueryContext(ctx, `SELECT result.id::text, result.ai_job_id::text,
		COALESCE(job.last_attempt_id::text, ''), result.analysis_scope,
		COALESCE(result.work_item_id::text, ''), COALESCE(result.requirement_id::text, ''), result.target_comment_id,
		result.target_comment_revision, result.indicators_json, result.evaluated_at FROM task_progress_ai_results result
		JOIN task_progress_ai_jobs job ON job.id=result.ai_job_id
		WHERE result.workspace_id=$1::uuid AND (result.work_item_id=NULLIF($2, '')::uuid OR
			(result.requirement_id=NULLIF($3, '')::uuid AND (NULLIF($2, '') IS NULL OR result.indicators_json->'affectedWorkItemIds' ? $2)))
		ORDER BY result.evaluated_at DESC LIMIT 20`, workspaceID, workItemID, requirementID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	results := make([]StoredAIResult, 0)
	for rows.Next() {
		var row StoredAIResult
		if err := rows.Scan(&row.ID, &row.AIJobID, &row.AttemptID, &row.AnalysisScope, &row.WorkItemID, &row.RequirementID,
			&row.CommentID, &row.CommentRevision, &row.Indicators, &row.EvaluatedAt); err != nil {
			return nil, err
		}
		results = append(results, row)
	}
	return results, rows.Err()
}

// CalculationAIResults selects comment analysis as input, never a previous rule
// result. Daily/manual recalculations may reuse it until the next business event.
// Field changes and comment deletions invalidate it even if their jobs failed or
// are still pending. Every calculation evaluates latest fields and current time.
func (store *Store) CalculationAIResults(ctx context.Context, job CalculationJob) ([]StoredAIResult, error) {
	// 字段/删除事件通常只做确定性重算；但若本轮补到了遗漏的工作项评论，必须读取本轮附着的 AI 结果。
	if job.AIJobID == "" && (job.JobType == "FIELD_CALCULATION" || job.JobType == "DELETE_CLEANUP_CALCULATION") {
		return nil, nil
	}
	aiJobID := strings.TrimSpace(job.AIJobID)
	if aiJobID == "" {
		if job.JobType != "DAILY_CALCULATION" && job.JobType != "MANUAL_REPLAY_CALCULATION" {
			return nil, nil
		}
		if job.EngineGeneration <= 1 {
			return nil, nil
		}
		// Select the validity boundary before checking success. A daily/manual job
		// with its own delta-comment AI result is a new reusable source; a daily
		// job that only reused older analysis does not change the boundary.
		err := store.db.QueryRowContext(ctx, `SELECT ai_job_id::text FROM (
			SELECT job_type, state, context_completeness, ai_job_id FROM task_progress_jobs
			WHERE workspace_id=$1::uuid AND work_item_id=$2::uuid AND engine_generation < $3
			AND (job_type NOT IN ('DAILY_CALCULATION', 'MANUAL_REPLAY_CALCULATION') OR ai_job_id IS NOT NULL)
			ORDER BY engine_generation DESC LIMIT 1
		) latest_analysis_boundary
		WHERE job_type IN ('COMMENT_CALCULATION', 'DAILY_CALCULATION', 'MANUAL_REPLAY_CALCULATION') AND state='SUCCEEDED'
		AND context_completeness='COMPLETE' AND ai_job_id IS NOT NULL`,
			job.WorkspaceID, job.WorkItemID, job.EngineGeneration).Scan(&aiJobID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
	}
	rows, err := store.db.QueryContext(ctx, `SELECT result.id::text, result.ai_job_id::text,
		COALESCE(job.last_attempt_id::text, ''), result.analysis_scope,
		COALESCE(result.work_item_id::text, ''), COALESCE(result.requirement_id::text, ''), result.target_comment_id,
		result.target_comment_revision, result.indicators_json, result.evaluated_at FROM task_progress_ai_results result
		JOIN task_progress_ai_jobs job ON job.id=result.ai_job_id
		WHERE result.ai_job_id=$1::uuid AND (result.work_item_id=$2::uuid OR result.indicators_json->'affectedWorkItemIds' ? $3)
		ORDER BY result.evaluated_at DESC`, aiJobID, job.WorkItemID, job.WorkItemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	results := make([]StoredAIResult, 0, 1)
	for rows.Next() {
		var row StoredAIResult
		if err := rows.Scan(&row.ID, &row.AIJobID, &row.AttemptID, &row.AnalysisScope, &row.WorkItemID, &row.RequirementID,
			&row.CommentID, &row.CommentRevision, &row.Indicators, &row.EvaluatedAt); err != nil {
			return nil, err
		}
		results = append(results, row)
	}
	return results, rows.Err()
}

// LatestCompletedCalculationStartedAt uses the previous successful calculation's
// start as the comment-delta boundary. No successful execution means the first
// calculation must treat current comments as delta. Starting time, not finish
// time, may repeat analysis for an overlapping comment but cannot silently lose it.
func (store *Store) LatestCompletedCalculationStartedAt(ctx context.Context, workspaceID, workItemID string) (*time.Time, error) {
	var startedAt time.Time
	err := store.db.QueryRowContext(ctx, `SELECT job.created_at FROM task_progress_executions execution
		JOIN task_progress_jobs job ON job.id=execution.job_id
		WHERE execution.workspace_id=$1::uuid AND execution.work_item_id=$2::uuid
		ORDER BY execution.engine_generation DESC LIMIT 1`, workspaceID, workItemID).Scan(&startedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &startedAt, nil
}

// QueueCommentAnalysis pauses an already-claimed calculation until one AI job
// analyzes the latest complete comment context. Locking the subject ensures only
// its current generation can attach AI work; cooldown and job uniqueness remain
// the same as for a real-time work-item comment event.
func (store *Store) QueueCommentAnalysis(ctx context.Context, job CalculationJob, commentID string, commentRevision int64) (bool, error) {
	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	var generation int64
	err = tx.QueryRowContext(ctx, `SELECT latest_generation FROM task_progress_subjects
		WHERE workspace_id=$1::uuid AND work_item_id=$2::uuid FOR UPDATE`, job.WorkspaceID, job.WorkItemID).Scan(&generation)
	if errors.Is(err, sql.ErrNoRows) {
		return false, tx.Commit()
	}
	if err != nil {
		return false, err
	}
	if generation != job.EngineGeneration {
		return false, tx.Commit()
	}
	var state, aiJobID string
	err = tx.QueryRowContext(ctx, `SELECT state, COALESCE(ai_job_id::text, '') FROM task_progress_jobs
		WHERE id=$1::uuid FOR UPDATE`, job.ID).Scan(&state, &aiJobID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, tx.Commit()
	}
	if err != nil {
		return false, err
	}
	if state != StateRunning || aiJobID != "" {
		return false, tx.Commit()
	}
	dueAt := store.now()
	var lastCalledAt sql.NullTime
	err = tx.QueryRowContext(ctx, `SELECT last_called_at FROM task_progress_ai_cooldowns
		WHERE workspace_id=$1::uuid AND analysis_scope='WORK_ITEM' AND subject_id=$2::uuid`, job.WorkspaceID, job.WorkItemID).Scan(&lastCalledAt)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	if lastCalledAt.Valid && lastCalledAt.Time.Add(store.aiCooldown).After(dueAt) {
		dueAt = lastCalledAt.Time.Add(store.aiCooldown)
	}
	aiState := StateReady
	if dueAt.After(store.now()) {
		aiState = StateWaitingAICooldown
	}
	// 同一工作项评论修订只能有一个 AI Job。若实时链路已创建它，日扫复用并改挂当前代次；
	// 在途状态保持原样，已结束状态重新排队后可命中已有结果或重新尝试。
	err = tx.QueryRowContext(ctx, `INSERT INTO task_progress_ai_jobs
		(id, workspace_id, work_item_id, requirement_id, analysis_scope, subject_id, ai_job_type,
		 comment_id, comment_revision, engine_generation, state, due_at, traceparent, created_at, updated_at)
		VALUES ($1::uuid, $2::uuid, $3::uuid, NULLIF($4, '')::uuid, 'WORK_ITEM', $3::uuid, 'WORK_ITEM_COMMENT_AI',
		 $5, $6, $7, $8, $9, $10, NOW(), NOW())
		ON CONFLICT (workspace_id, analysis_scope, subject_id, comment_id, comment_revision)
		DO UPDATE SET engine_generation=EXCLUDED.engine_generation,
			state=CASE WHEN task_progress_ai_jobs.state IN ('RUNNING','READY','WAITING_AI_COOLDOWN')
				THEN task_progress_ai_jobs.state ELSE EXCLUDED.state END,
			due_at=CASE WHEN task_progress_ai_jobs.state IN ('RUNNING','READY','WAITING_AI_COOLDOWN')
				THEN task_progress_ai_jobs.due_at ELSE EXCLUDED.due_at END,
			finished_at=CASE WHEN task_progress_ai_jobs.state IN ('SUCCEEDED','FAILED','SKIPPED_SUPERSEDED')
				THEN NULL ELSE task_progress_ai_jobs.finished_at END,
			updated_at=NOW()
		RETURNING id::text, state`, NewID(), job.WorkspaceID, job.WorkItemID, job.RequirementID,
		commentID, commentRevision, job.EngineGeneration, aiState, dueAt, job.Traceparent).Scan(&aiJobID, &aiState)
	if err != nil {
		return false, err
	}
	// 旧 Job 复用时 Target 也要推进到当前代次，否则 AI 返回后会被判为过期。
	if _, err = tx.ExecContext(ctx, `INSERT INTO task_progress_ai_job_targets
		(ai_job_id, work_item_id, requirement_id, target_state, engine_generation)
		VALUES ($1::uuid, $2::uuid, NULLIF($3, '')::uuid, $4, $5)
		ON CONFLICT (ai_job_id, work_item_id) DO UPDATE SET
			requirement_id=EXCLUDED.requirement_id, target_state=EXCLUDED.target_state,
			engine_generation=EXCLUDED.engine_generation`, aiJobID, job.WorkItemID, job.RequirementID, "WAITING", job.EngineGeneration); err != nil {
		return false, err
	}
	// 评论分析未终态前不运行固定规则；AI 完成/失败会按现有流程唤醒此计算。
	if _, err = tx.ExecContext(ctx, `UPDATE task_progress_jobs SET state=$1, ai_job_id=$2::uuid,
		locked_by=NULL, locked_until=NULL, updated_at=NOW() WHERE id=$3::uuid AND state='RUNNING'`, StateWaitingAIResult, aiJobID, job.ID); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

func (store *Store) LatestSemanticHash(ctx context.Context, workspaceID, workItemID string) (string, error) {
	var hash string
	err := store.db.QueryRowContext(ctx, `SELECT semantic_hash FROM task_progress_executions
		WHERE workspace_id=$1::uuid AND work_item_id=$2::uuid ORDER BY engine_generation DESC LIMIT 1`, workspaceID, workItemID).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return hash, err
}

func (store *Store) CompleteCalculation(ctx context.Context, job CalculationJob, semanticHash, resultID string) error {
	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, `UPDATE task_progress_jobs SET state='SUCCEEDED', locked_by=NULL, locked_until=NULL,
		finished_at=NOW(), updated_at=NOW() WHERE id=$1::uuid AND state='RUNNING' AND locked_by IS NOT NULL`, job.ID)
	if err != nil {
		return err
	}
	changed, _ := result.RowsAffected()
	if changed != 1 {
		return errors.New("TaskEngine calculation lease was lost")
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO task_progress_executions
		(job_id, workspace_id, work_item_id, engine_generation, semantic_hash, result_id, completed_at)
		VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5, $6, NOW()) ON CONFLICT (job_id) DO NOTHING`,
		job.ID, job.WorkspaceID, job.WorkItemID, job.EngineGeneration, semanticHash, resultID); err != nil {
		return err
	}
	if job.EventID != "" {
		if _, err := tx.ExecContext(ctx, `UPDATE task_progress_job_events SET state='SUCCEEDED', skip_reason='', finished_at=NOW()
			WHERE event_id=$1::uuid`, job.EventID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (store *Store) RetryCalculation(ctx context.Context, job CalculationJob, code string, cause error, maxAttempts int) error {
	state := StateRetryWait
	if job.AttemptCount+1 >= maxAttempts {
		state = StateDead
	}
	delay := time.Second * time.Duration(1<<min(job.AttemptCount, 8))
	_, err := store.db.ExecContext(ctx, `UPDATE task_progress_jobs SET state=$1, next_retry_at=NOW()+($2 * INTERVAL '1 millisecond'),
		locked_by=NULL, locked_until=NULL, last_error_code=$3, finished_at=CASE WHEN $1='DEAD' THEN NOW() ELSE NULL END,
		updated_at=NOW() WHERE id=$4::uuid`, state, delay.Milliseconds(), code, job.ID)
	return err
}

func (store *Store) SkipSuperseded(ctx context.Context, jobID string) error {
	_, err := store.db.ExecContext(ctx, `UPDATE task_progress_jobs SET state='SKIPPED_SUPERSEDED',
		locked_by=NULL, locked_until=NULL, finished_at=NOW(), updated_at=NOW() WHERE id=$1::uuid`, jobID)
	return err
}

// SkipUnavailableCalculation terminates jobs whose target the Backend no
// longer exposes to TaskEngine, including non-requirement work item types.
func (store *Store) SkipUnavailableCalculation(ctx context.Context, jobID string) error {
	_, err := store.db.ExecContext(ctx, `WITH skipped AS (
		UPDATE task_progress_jobs SET state='SKIPPED_TARGET_UNAVAILABLE',
		locked_by=NULL, locked_until=NULL, next_retry_at=NULL, last_error_code='TARGET_UNAVAILABLE',
		finished_at=NOW(), updated_at=NOW() WHERE id=$1::uuid RETURNING id
	) UPDATE task_progress_job_events SET state='SKIPPED_TARGET_UNAVAILABLE',
		skip_reason='TARGET_UNAVAILABLE', finished_at=NOW() WHERE job_id IN (SELECT id FROM skipped)`, jobID)
	return err
}

func (store *Store) SkipUnavailableAIJob(ctx context.Context, aiJobID string) error {
	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `UPDATE task_progress_ai_jobs SET state='SKIPPED_TARGET_UNAVAILABLE',
		locked_by=NULL, locked_until=NULL, next_retry_at=NULL, last_error_code='TARGET_UNAVAILABLE',
		finished_at=NOW(), updated_at=NOW() WHERE id=$1::uuid`, aiJobID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE task_progress_ai_job_targets SET target_state='SKIPPED_TARGET_UNAVAILABLE'
		WHERE ai_job_id=$1::uuid AND target_state IN ('WAITING','ACTIVE')`, aiJobID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `WITH skipped AS (
		UPDATE task_progress_jobs SET state='SKIPPED_TARGET_UNAVAILABLE',
		locked_by=NULL, locked_until=NULL, next_retry_at=NULL, last_error_code='TARGET_UNAVAILABLE',
		finished_at=NOW(), updated_at=NOW() WHERE ai_job_id=$1::uuid
		AND state IN ('RECEIVED','WAITING_AI_RESULT','READY','RUNNING','RETRY_WAIT') RETURNING id
	) UPDATE task_progress_job_events SET state='SKIPPED_TARGET_UNAVAILABLE',
		skip_reason='TARGET_UNAVAILABLE', finished_at=NOW() WHERE job_id IN (SELECT id FROM skipped)`, aiJobID); err != nil {
		return err
	}
	return tx.Commit()
}

func (store *Store) BeginDailyRun(ctx context.Context, localDate string) (bool, string, error) {
	var cursor string
	err := store.db.QueryRowContext(ctx, `INSERT INTO task_progress_daily_runs
		(local_date, state, cursor, started_at, lease_until, updated_at)
		VALUES ($1::date, 'RUNNING', '', NOW(), NOW()+INTERVAL '5 minutes', NOW())
		ON CONFLICT (local_date) DO UPDATE SET state='RUNNING', lease_until=NOW()+INTERVAL '5 minutes', updated_at=NOW()
		WHERE task_progress_daily_runs.state <> 'SUCCEEDED' AND task_progress_daily_runs.lease_until < NOW()
		RETURNING cursor`, localDate).Scan(&cursor)
	if errors.Is(err, sql.ErrNoRows) {
		return false, "", nil
	}
	if err != nil {
		return false, "", err
	}
	return true, cursor, nil
}

// BeginManualDailyRun reopens completed days from the first page, while sharing
// the scheduled scanner's lease and preserving checkpoints of interrupted runs.
func (store *Store) BeginManualDailyRun(ctx context.Context, localDate string) (bool, string, error) {
	var cursor string
	err := store.db.QueryRowContext(ctx, `INSERT INTO task_progress_daily_runs
		(local_date, state, cursor, started_at, lease_until, updated_at)
		VALUES ($1::date, 'RUNNING', '', NOW(), NOW()+INTERVAL '5 minutes', NOW())
		ON CONFLICT (local_date) DO UPDATE SET state='RUNNING',
		cursor=CASE WHEN task_progress_daily_runs.state='SUCCEEDED' THEN '' ELSE task_progress_daily_runs.cursor END,
		started_at=CASE WHEN task_progress_daily_runs.state='SUCCEEDED' THEN NOW() ELSE task_progress_daily_runs.started_at END,
		finished_at=NULL, lease_until=NOW()+INTERVAL '5 minutes', updated_at=NOW()
		WHERE task_progress_daily_runs.state='SUCCEEDED' OR task_progress_daily_runs.lease_until < NOW()
		RETURNING cursor`, localDate).Scan(&cursor)
	if errors.Is(err, sql.ErrNoRows) {
		return false, "", nil
	}
	if err != nil {
		return false, "", err
	}
	return true, cursor, nil
}

func (store *Store) UpdateDailyRun(ctx context.Context, localDate, cursor string, complete bool) error {
	state := "RUNNING"
	if complete {
		state = "SUCCEEDED"
	}
	_, err := store.db.ExecContext(ctx, `UPDATE task_progress_daily_runs SET state=$1, cursor=$2, lease_until=NOW()+INTERVAL '5 minutes',
		finished_at=CASE WHEN $1='SUCCEEDED' THEN NOW() ELSE NULL END, updated_at=NOW() WHERE local_date=$3::date`, state, cursor, localDate)
	return err
}

func subjectID(job AIJob) string {
	if job.AnalysisScope == "REQUIREMENT" {
		return job.RequirementID
	}
	return job.WorkItemID
}

func attemptID(attempt *Attempt) string {
	if attempt == nil {
		return ""
	}
	return attempt.ID
}

func RedactError(cause error) string {
	if cause == nil {
		return ""
	}
	message := strings.ReplaceAll(cause.Error(), "\n", " ")
	if len(message) > 500 {
		message = message[:500]
	}
	return message
}

func TraceID(traceparent string) string {
	parts := strings.Split(strings.TrimSpace(traceparent), "-")
	if len(parts) == 4 && len(parts[1]) == 32 {
		return parts[1]
	}
	return ""
}

func NewID() string {
	buffer := make([]byte, 16)
	if _, err := rand.Read(buffer); err != nil {
		panic(fmt.Sprintf("generate TaskEngine UUID: %v", err))
	}
	buffer[6] = (buffer[6] & 0x0f) | 0x40
	buffer[8] = (buffer[8] & 0x3f) | 0x80
	encoded := make([]byte, 32)
	hex.Encode(encoded, buffer)
	return string(encoded[0:8]) + "-" + string(encoded[8:12]) + "-" + string(encoded[12:16]) + "-" + string(encoded[16:20]) + "-" + string(encoded[20:32])
}

func ValidateMigration(data []byte) error {
	required := []string{"task_progress_subjects", "task_progress_jobs", "task_progress_job_events", "task_progress_ai_jobs", "task_progress_ai_results", "task_progress_ai_attempts", "task_progress_ai_job_targets", "idx_task_progress_jobs_claim"}
	content := string(data)
	for _, token := range required {
		if !strings.Contains(content, token) {
			return fmt.Errorf("TaskEngine migration is missing %s", token)
		}
	}
	return nil
}
