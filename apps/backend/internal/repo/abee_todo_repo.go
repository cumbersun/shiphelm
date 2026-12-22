package repo

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// AbeeTodoItem keeps the frozen creation request and exact source coordinates.
// SourceItemKey identifies one item in a possibly multi-item source message.
type AbeeTodoItem struct {
	ID                   string         `gorm:"column:id"`
	RunID                string         `gorm:"column:run_id"`
	Environment          string         `gorm:"column:environment"`
	AppID                string         `gorm:"column:app_id"`
	ChatID               string         `gorm:"column:chat_id"`
	SourceMessageID      string         `gorm:"column:source_message_id"`
	SourceItemKey        string         `gorm:"column:source_item_key"`
	SourceVersion        string         `gorm:"column:source_version"`
	MembershipGeneration int            `gorm:"column:membership_generation"`
	RunKind              string         `gorm:"column:run_kind"`
	DebugRunID           string         `gorm:"column:debug_run_id"`
	Summary              string         `gorm:"column:summary"`
	Description          string         `gorm:"column:description"`
	AssigneeOpenID       string         `gorm:"column:assignee_open_id"`
	AssigneeOpenIDs      AbeeTodoOwners `gorm:"column:assignee_open_ids;type:jsonb"`
	DueDate              string         `gorm:"column:due_date"`
	DueAt                *time.Time     `gorm:"column:due_at"`
	ObjectType           string         `gorm:"column:object_type"`
	ObjectID             string         `gorm:"column:object_id"`
	ObjectReference      string         `gorm:"column:object_reference"`
	ObjectVerifiedAt     *time.Time     `gorm:"column:object_verified_at"`
	RecognizedAt         time.Time      `gorm:"column:recognized_at"`
	CreateAfter          time.Time      `gorm:"column:create_after"`
	RecoveryTasklistGUID string         `gorm:"column:recovery_tasklist_guid"`
	CreateToken          string         `gorm:"column:create_token"`
	SourceURL            string         `gorm:"column:source_url"`
	TaskGUID             string         `gorm:"column:task_guid"`
	Status               string         `gorm:"column:status"`
	Revision             int64          `gorm:"column:revision"`
	AttemptCount         int            `gorm:"column:attempt_count"`
	LockedUntil          *time.Time     `gorm:"column:locked_until"`
	FulfilledAt          *time.Time     `gorm:"column:fulfilled_at"`
	CompletedAt          *time.Time     `gorm:"column:completed_at"`
	CancelledAt          *time.Time     `gorm:"column:cancelled_at"`
	DeletedAt            *time.Time     `gorm:"column:deleted_at"`
	LastErrorCode        string         `gorm:"column:last_error_code"`
}

type AbeeTodoRepository struct{ db *gorm.DB }

func NewAbeeTodoRepository(db *gorm.DB) *AbeeTodoRepository { return &AbeeTodoRepository{db: db} }

// AbeeTodoTaskStatusEvent is a durable invalidation signal. The event's object
// type is never treated as authoritative status; consumers GET the remote task.
type AbeeTodoTaskStatusEvent struct {
	ID, Environment, AppID, EventID, TaskGUID, TriggerType string
	ObjectType                                             int
	ClaimToken                                             string
	Attempts                                               int
}

// EnqueueTaskStatusEvent accepts only events for a locally-created live task.
// Unknown task IDs and terminal/cancelled items are intentionally discarded.
func (r *AbeeTodoRepository) EnqueueTaskStatusEvent(ctx context.Context, environment, appID, eventID, taskGUID string, objectType int) error {
	if r == nil || r.db == nil || strings.TrimSpace(environment) == "" || strings.TrimSpace(appID) == "" || strings.TrimSpace(eventID) == "" || strings.TrimSpace(taskGUID) == "" || (objectType != 5 && objectType != 6) {
		return fmt.Errorf("Abee TODO task status event requires exact identity")
	}
	return r.db.WithContext(ctx).Exec(`
INSERT INTO lark_abee_group_todo_task_status_events
    (environment, app_id, event_id, task_guid, trigger_type, object_type, status, available_at)
SELECT ?, ?, ?, ?, 'WEBHOOK', ?, 'PENDING', now()
WHERE EXISTS (
    SELECT 1 FROM lark_abee_group_todos todo
    WHERE todo.environment = ? AND todo.app_id = ? AND todo.task_guid = ?
      AND todo.status IN ('CREATED', 'COMPLETED') AND todo.cancelled_at IS NULL
)
ON CONFLICT (environment, app_id, event_id) DO NOTHING`, environment, appID, eventID, taskGUID, objectType, environment, appID, taskGUID).Error
}

func validAbeeTodoScope(item AbeeTodoItem) bool {
	if strings.TrimSpace(item.Environment) == "" || strings.TrimSpace(item.AppID) == "" ||
		strings.TrimSpace(item.ChatID) == "" || strings.TrimSpace(item.SourceMessageID) == "" ||
		strings.TrimSpace(item.SourceItemKey) == "" || strings.TrimSpace(item.SourceVersion) == "" ||
		strings.TrimSpace(item.Summary) == "" || len(item.OwnerIDs()) == 0 || item.MembershipGeneration < 1 ||
		item.RecognizedAt.IsZero() || item.CreateAfter.IsZero() || !validAbeeTodoObjectScope(item) {
		return false
	}
	if (item.RunKind == "daily" && item.DebugRunID != "") ||
		(item.RunKind == "debug" && (item.Environment != "test" || strings.TrimSpace(item.DebugRunID) == "")) ||
		(item.RunKind != "daily" && item.RunKind != "debug") {
		return false
	}
	date, err := time.Parse(time.DateOnly, item.DueDate)
	return err == nil && date.Format(time.DateOnly) == item.DueDate && (item.DueAt == nil ||
		(!item.DueAt.IsZero() && item.DueAt.In(time.FixedZone("UTC+8", 8*3600)).Format(time.DateOnly) == item.DueDate))
}

// Enqueue does not overwrite an existing item's frozen creation intent. Edits
// must go through a separate source-version reconciliation path.
func (r *AbeeTodoRepository) Enqueue(ctx context.Context, item AbeeTodoItem) (bool, error) {
	if r == nil || r.db == nil || !validAbeeTodoScope(item) {
		return false, fmt.Errorf("Abee TODO enqueue requires database and valid source item")
	}
	var result struct {
		ID string `gorm:"column:id"`
	}
	err := r.db.WithContext(ctx).Raw(`
WITH source_scope AS (
    INSERT INTO lark_abee_group_todo_sources (environment, app_id, chat_id, source_message_id)
    VALUES (?, ?, ?, ?)
    ON CONFLICT (environment, app_id, chat_id, source_message_id)
    DO UPDATE SET recalled_at = lark_abee_group_todo_sources.recalled_at
    RETURNING recalled_at
)
INSERT INTO lark_abee_group_todos (
    environment, app_id, chat_id, source_message_id, source_item_key,
    source_version, membership_generation, run_kind, debug_run_id, summary, description,
    assignee_open_id, assignee_open_ids, due_date, due_at, object_type, object_id, object_reference, object_verified_at, recognized_at, create_after
) SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?::jsonb, ?::date, ?, ?, ?, ?, ?, ?, ?
FROM source_scope WHERE recalled_at IS NULL
ON CONFLICT (environment, app_id, chat_id, source_message_id, source_item_key, run_kind, debug_run_id)
DO NOTHING RETURNING id`, item.Environment, item.AppID, item.ChatID, item.SourceMessageID,
		item.Environment, item.AppID, item.ChatID, item.SourceMessageID,
		item.SourceItemKey, item.SourceVersion, item.MembershipGeneration, item.RunKind, item.DebugRunID, item.Summary,
		item.Description, item.AssigneeOpenID, item.AssigneeOpenIDs, item.DueDate, item.DueAt, item.ObjectType, item.ObjectID, item.ObjectReference, item.ObjectVerifiedAt, item.RecognizedAt.UTC(), item.CreateAfter.UTC()).Scan(&result).Error
	if err != nil {
		return false, fmt.Errorf("enqueue Abee TODO: %w", err)
	}
	return result.ID != "", nil
}

// CancelSource writes a durable tombstone before any later recognition may
// enqueue. The source row serializes recall against concurrent Enqueue calls.
// Returned task GUIDs still need a separate, recoverable remote delete worker.
func (r *AbeeTodoRepository) CancelSource(ctx context.Context, environment, appID, chatID, messageID string) ([]AbeeTodoItem, error) {
	if r == nil || r.db == nil || strings.TrimSpace(environment) == "" || strings.TrimSpace(appID) == "" ||
		strings.TrimSpace(chatID) == "" || strings.TrimSpace(messageID) == "" {
		return nil, fmt.Errorf("Abee TODO source cancellation requires exact scope")
	}
	items := make([]AbeeTodoItem, 0)
	err := r.db.WithContext(ctx).Raw(`
WITH recalled AS (
    INSERT INTO lark_abee_group_todo_sources (environment, app_id, chat_id, source_message_id, recalled_at)
    VALUES (?, ?, ?, ?, now())
    ON CONFLICT (environment, app_id, chat_id, source_message_id)
    DO UPDATE SET recalled_at = coalesce(lark_abee_group_todo_sources.recalled_at, now())
    RETURNING environment, app_id, chat_id, source_message_id
)
UPDATE lark_abee_group_todos AS todo
SET status = CASE WHEN todo.status IN ('PENDING', 'PRECHECKING', 'PRECHECK_BLOCKED', 'FULFILLED') THEN 'CANCELLED' ELSE 'CANCEL_PENDING' END,
    cancelled_at = coalesce(todo.cancelled_at, now()), locked_until = NULL,
    revision = todo.revision + 1, updated_at = now()
FROM recalled
WHERE todo.environment = recalled.environment AND todo.app_id = recalled.app_id
  AND todo.chat_id = recalled.chat_id AND todo.source_message_id = recalled.source_message_id
  AND todo.status NOT IN ('CANCELLED', 'CANCEL_PENDING', 'DELETING', 'DELETE_UNKNOWN')
RETURNING todo.id, todo.environment, todo.app_id, todo.chat_id, todo.source_message_id,
    todo.source_item_key, todo.run_kind, todo.debug_run_id, coalesce(todo.task_guid, '') AS task_guid,
    todo.status, todo.revision, todo.completed_at, todo.cancelled_at`,
		environment, appID, chatID, messageID).Scan(&items).Error
	if err != nil {
		return nil, fmt.Errorf("cancel Abee TODO source: %w", err)
	}
	return items, nil
}

// ReconcileRecalledSources repairs rows that a concurrent recognition
// committed after CancelSource's statement snapshot. ClaimDue already fences
// them, so this recovery is safe to run repeatedly after a process restart.
func (r *AbeeTodoRepository) ReconcileRecalledSources(ctx context.Context, environment, appID string) ([]AbeeTodoItem, error) {
	if r == nil || r.db == nil || strings.TrimSpace(environment) == "" || strings.TrimSpace(appID) == "" {
		return nil, fmt.Errorf("Abee TODO recall recovery requires exact app scope")
	}
	items := make([]AbeeTodoItem, 0)
	err := r.db.WithContext(ctx).Raw(`
UPDATE lark_abee_group_todos AS todo
SET status = CASE WHEN todo.status IN ('PENDING', 'PRECHECKING', 'PRECHECK_BLOCKED', 'FULFILLED') THEN 'CANCELLED' ELSE 'CANCEL_PENDING' END,
    cancelled_at = coalesce(todo.cancelled_at, now()), locked_until = NULL,
    revision = todo.revision + 1, updated_at = now()
FROM lark_abee_group_todo_sources AS source
WHERE todo.environment = ? AND todo.app_id = ?
  AND source.environment = todo.environment AND source.app_id = todo.app_id
  AND source.chat_id = todo.chat_id AND source.source_message_id = todo.source_message_id
  AND source.recalled_at IS NOT NULL
  AND todo.status NOT IN ('CANCELLED', 'CANCEL_PENDING', 'DELETING', 'DELETE_UNKNOWN')
RETURNING todo.id, todo.environment, todo.app_id, todo.chat_id, todo.source_message_id,
    todo.source_item_key, todo.run_kind, todo.debug_run_id, coalesce(todo.task_guid, '') AS task_guid,
    todo.status, todo.revision, todo.completed_at, todo.cancelled_at`, environment, appID).Scan(&items).Error
	if err != nil {
		return nil, fmt.Errorf("reconcile recalled Abee TODO sources: %w", err)
	}
	return items, nil
}

// Load reads one item within its exact environment and bot application scope.
func (r *AbeeTodoRepository) Load(ctx context.Context, id, environment, appID string) (AbeeTodoItem, bool, error) {
	if r == nil || r.db == nil || strings.TrimSpace(id) == "" || strings.TrimSpace(environment) == "" || strings.TrimSpace(appID) == "" {
		return AbeeTodoItem{}, false, fmt.Errorf("Abee TODO load requires database and exact scope")
	}
	var item AbeeTodoItem
	result := r.db.WithContext(ctx).Raw(`
SELECT id, environment, app_id, chat_id, source_message_id, source_item_key,
    run_id, source_version, membership_generation, run_kind, debug_run_id, summary, description,
    assignee_open_id, assignee_open_ids, to_char(due_date, 'YYYY-MM-DD') AS due_date, due_at, object_type, object_id, object_reference, object_verified_at,
    recognized_at, create_after, create_token, coalesce(source_url, '') AS source_url, coalesce(recovery_tasklist_guid, '') AS recovery_tasklist_guid,
    coalesce(task_guid, '') AS task_guid, status, revision, attempt_count,
    locked_until, fulfilled_at, completed_at, cancelled_at, deleted_at, last_error_code
FROM lark_abee_group_todos
WHERE id = ?::uuid AND environment = ? AND app_id = ?`, id, environment, appID).Scan(&item)
	if result.Error != nil {
		return AbeeTodoItem{}, false, fmt.Errorf("load Abee TODO: %w", result.Error)
	}
	return item, result.RowsAffected == 1, nil
}

func (r *AbeeTodoRepository) LoadByTaskGUID(ctx context.Context, taskGUID, environment, appID string) (AbeeTodoItem, bool, error) {
	if r == nil || r.db == nil || strings.TrimSpace(taskGUID) == "" || strings.TrimSpace(environment) == "" || strings.TrimSpace(appID) == "" {
		return AbeeTodoItem{}, false, fmt.Errorf("Abee TODO task lookup requires exact scope")
	}
	var item AbeeTodoItem
	result := r.db.WithContext(ctx).Raw(`SELECT id, environment, app_id, chat_id, source_message_id, source_item_key,
    run_id, source_version, membership_generation, run_kind, debug_run_id, summary, description,
    assignee_open_id, assignee_open_ids, to_char(due_date, 'YYYY-MM-DD') AS due_date, due_at, object_type, object_id, object_reference, object_verified_at,
    recognized_at, create_after, create_token, coalesce(source_url, '') AS source_url, coalesce(recovery_tasklist_guid, '') AS recovery_tasklist_guid,
    coalesce(task_guid, '') AS task_guid, status, revision, attempt_count, locked_until, fulfilled_at,
    completed_at, cancelled_at, deleted_at, last_error_code
FROM lark_abee_group_todos WHERE task_guid = ? AND environment = ? AND app_id = ?`, taskGUID, environment, appID).Scan(&item)
	if result.Error != nil {
		return AbeeTodoItem{}, false, fmt.Errorf("load Abee TODO by Task GUID: %w", result.Error)
	}
	return item, result.RowsAffected == 1, nil
}

// ClaimDue moves pending work and cooled-down, known-unsent read failures to
// PRECHECKING. Rechecks retain the original review and create token; no remote
// request is permitted until PromotePrecheckedClaim passes fresh evidence.
func (r *AbeeTodoRepository) ClaimDue(ctx context.Context, environment, appID string, limit, leaseSeconds int, debugRunID ...string) ([]AbeeTodoItem, error) {
	if r == nil || r.db == nil || strings.TrimSpace(environment) == "" || strings.TrimSpace(appID) == "" ||
		limit < 1 || limit > 100 || leaseSeconds < 1 || leaseSeconds > 900 || len(debugRunID) > 1 {
		return nil, fmt.Errorf("Abee TODO claim requires valid scope, limit and lease")
	}
	runKind, runID := "daily", ""
	if len(debugRunID) == 1 {
		if environment != "test" || strings.TrimSpace(debugRunID[0]) == "" {
			return nil, fmt.Errorf("Abee TODO debug claim requires test and run ID")
		}
		runKind, runID = "debug", strings.TrimSpace(debugRunID[0])
	}
	items := make([]AbeeTodoItem, 0, limit)
	err := r.db.WithContext(ctx).Raw(`
WITH candidates AS (
    SELECT id FROM lark_abee_group_todos
    WHERE environment = ? AND app_id = ? AND run_kind = ? AND debug_run_id = ?
      AND task_guid IS NULL AND create_after <= now()
      AND (status = 'PENDING' OR (status = 'PRECHECK_BLOCKED'
          AND last_error_code = 'PRECHECK_FAILED'
          AND updated_at <= now() - LEAST(900,GREATEST(60,attempt_count*60))*interval '1 second'))
      AND EXISTS (
          SELECT 1 FROM lark_abee_group_todo_runs AS reviewed
          WHERE reviewed.id = lark_abee_group_todos.run_id
            AND reviewed.environment = lark_abee_group_todos.environment
            AND reviewed.app_id = lark_abee_group_todos.app_id
            AND reviewed.chat_id = lark_abee_group_todos.chat_id
            AND reviewed.membership_generation = lark_abee_group_todos.membership_generation
            AND reviewed.run_kind = lark_abee_group_todos.run_kind
            AND reviewed.debug_run_id = lark_abee_group_todos.debug_run_id
            AND reviewed.review_disposition = 'ready'
            AND reviewed.submitted_at IS NOT NULL
      )
      AND NOT EXISTS (
          SELECT 1 FROM lark_abee_group_todo_sources AS source
          WHERE source.environment = lark_abee_group_todos.environment
            AND source.app_id = lark_abee_group_todos.app_id
            AND source.chat_id = lark_abee_group_todos.chat_id
            AND source.source_message_id = lark_abee_group_todos.source_message_id
            AND source.recalled_at IS NOT NULL
      )
    ORDER BY CASE WHEN status = 'PENDING' THEN 0 ELSE 1 END, create_after, created_at
    LIMIT ? FOR UPDATE SKIP LOCKED
)
UPDATE lark_abee_group_todos AS todo
SET status = 'PRECHECKING', locked_until = now() + (? * interval '1 second'),
    attempt_count = attempt_count + 1, revision = revision + 1, updated_at = now()
FROM candidates
WHERE todo.id = candidates.id
RETURNING todo.id, todo.run_id, todo.environment, todo.app_id, todo.chat_id, todo.source_message_id,
    todo.source_item_key, todo.source_version, todo.membership_generation, todo.run_kind, todo.debug_run_id,
    todo.summary, todo.description, todo.assignee_open_id, todo.assignee_open_ids,
    to_char(todo.due_date, 'YYYY-MM-DD') AS due_date, todo.due_at, todo.object_type, todo.object_id, todo.object_reference, todo.object_verified_at, todo.recognized_at,
    todo.create_after, todo.create_token, coalesce(todo.task_guid, '') AS task_guid, todo.status,
    todo.revision, todo.attempt_count, todo.locked_until, todo.completed_at,
    todo.cancelled_at`, environment, appID, runKind, runID, limit, leaseSeconds).Scan(&items).Error
	if err != nil {
		return nil, fmt.Errorf("claim due Abee TODOs: %w", err)
	}
	return items, nil
}

// PromotePrecheckedClaim is the final durable boundary before a Lark create.
// A recalled source or expired/stale precheck cannot cross it. A crash after
// this update is conservatively treated as a possibly sent request.
func (r *AbeeTodoRepository) PromotePrecheckedClaim(ctx context.Context, item AbeeTodoItem, leaseSeconds int, sourceURL string, recoveryTasklistGUID ...string) (AbeeTodoItem, bool, error) {
	listGUID := ""
	if len(recoveryTasklistGUID) > 1 {
		return AbeeTodoItem{}, false, fmt.Errorf("ambiguous recovery tasklist")
	}
	if len(recoveryTasklistGUID) == 1 {
		listGUID = recoveryTasklistGUID[0]
	}
	if listGUID != "" {
		if _, err := uuid.Parse(listGUID); err != nil {
			return AbeeTodoItem{}, false, fmt.Errorf("invalid recovery tasklist")
		}
	}
	parsedURL, parseErr := url.Parse(sourceURL)
	if r == nil || r.db == nil || item.ID == "" || item.Environment == "" || item.AppID == "" ||
		item.Status != "PRECHECKING" || item.TaskGUID != "" || item.Revision < 1 ||
		leaseSeconds < 1 || leaseSeconds > 900 || parseErr != nil || parsedURL.Scheme != "https" ||
		parsedURL.Host == "" || parsedURL.User != nil || len(sourceURL) > 4096 {
		return AbeeTodoItem{}, false, fmt.Errorf("Abee TODO promotion requires a live prechecked claim")
	}
	var row struct {
		Revision    int64      `gorm:"column:revision"`
		LockedUntil *time.Time `gorm:"column:locked_until"`
	}
	result := r.db.WithContext(ctx).Raw(`UPDATE lark_abee_group_todos AS todo
SET status = 'CREATING', source_url = ?, recovery_tasklist_guid = nullif(?, ''), locked_until = now() + (? * interval '1 second'),
    revision = todo.revision + 1, updated_at = now()
WHERE todo.id = ?::uuid AND todo.environment = ? AND todo.app_id = ?
  AND todo.revision = ? AND todo.status = 'PRECHECKING'
  AND todo.locked_until > now() AND todo.task_guid IS NULL
  AND NOT EXISTS (
      SELECT 1 FROM lark_abee_group_todo_sources AS source
      WHERE source.environment = todo.environment AND source.app_id = todo.app_id
        AND source.chat_id = todo.chat_id AND source.source_message_id = todo.source_message_id
        AND source.recalled_at IS NOT NULL
  )
RETURNING todo.revision, todo.locked_until`, sourceURL, listGUID, leaseSeconds, item.ID, item.Environment, item.AppID, item.Revision).Scan(&row)
	if result.Error != nil {
		return AbeeTodoItem{}, false, fmt.Errorf("promote Abee TODO precheck: %w", result.Error)
	}
	if result.RowsAffected != 1 || row.Revision != item.Revision+1 || row.LockedUntil == nil {
		return AbeeTodoItem{}, false, nil
	}
	item.Status = "CREATING"
	item.SourceURL = sourceURL
	item.RecoveryTasklistGUID = listGUID
	item.Revision = row.Revision
	item.LockedUntil = row.LockedUntil
	return item, true, nil
}

// BlockUnsentClaim is legal only before the caller starts any Lark create
// request. Only generic PRECHECK_FAILED read checks may be claimed again after
// cooldown; all other blocks remain non-claimable. A concurrent recall wins via
// the revision fence, and possibly sent requests never use this path.
func (r *AbeeTodoRepository) BlockUnsentClaim(ctx context.Context, item AbeeTodoItem, errorCode string) (bool, error) {
	if r == nil || r.db == nil || item.ID == "" || item.Environment == "" || item.AppID == "" ||
		item.Status != "PRECHECKING" || item.TaskGUID != "" || item.Revision < 1 ||
		len(errorCode) == 0 || len(errorCode) > 64 {
		return false, fmt.Errorf("Abee TODO precheck block requires an unsent claimed item")
	}
	for _, char := range errorCode {
		if (char < 'A' || char > 'Z') && (char < '0' || char > '9') && char != '_' {
			return false, fmt.Errorf("Abee TODO precheck block requires a stable error code")
		}
	}
	var row struct {
		Revision int64 `gorm:"column:revision"`
	}
	result := r.db.WithContext(ctx).Raw(`UPDATE lark_abee_group_todos
SET status = 'PRECHECK_BLOCKED', locked_until = NULL, last_error_code = ?,
    revision = revision + 1, updated_at = now()
WHERE id = ?::uuid AND environment = ? AND app_id = ? AND revision = ?
  AND status = 'PRECHECKING' AND task_guid IS NULL
  AND NOT EXISTS (
      SELECT 1 FROM lark_abee_group_todo_sources AS source
      WHERE source.environment = lark_abee_group_todos.environment
        AND source.app_id = lark_abee_group_todos.app_id
        AND source.chat_id = lark_abee_group_todos.chat_id
        AND source.source_message_id = lark_abee_group_todos.source_message_id
        AND source.recalled_at IS NOT NULL
  )
RETURNING revision`, errorCode, item.ID, item.Environment, item.AppID, item.Revision).Scan(&row)
	if result.Error != nil {
		return false, fmt.Errorf("block unsent Abee TODO claim: %w", result.Error)
	}
	return result.RowsAffected == 1 && row.Revision == item.Revision+1, nil
}

// AbeeTodoLifecycleUpdate is produced after the logic layer validates a
// transition. Revision fencing prevents a late create response from replacing
// a cancellation written while the remote request was in flight.
type AbeeTodoLifecycleUpdate struct {
	Status        string
	TaskGUID      string
	CompletedAt   *time.Time
	RequestCancel bool
	RemoteDeleted bool
}

// UpdateLifecycle commits one transition before its remote follow-up action.
// false means another worker changed the row; reload and re-evaluate the event.
func (r *AbeeTodoRepository) UpdateLifecycle(ctx context.Context, id, environment, appID string, expectedRevision int64, next AbeeTodoLifecycleUpdate) (bool, error) {
	if r == nil || r.db == nil || strings.TrimSpace(id) == "" || strings.TrimSpace(environment) == "" ||
		strings.TrimSpace(appID) == "" || expectedRevision < 0 || !validAbeeTodoStoredStatus(next.Status) ||
		next.Status == "PENDING" || next.Status == "PRECHECKING" || next.Status == "CREATING" || next.Status == "PRECHECK_BLOCKED" ||
		next.Status == "DELETING" || next.Status == "DELETE_UNKNOWN" || next.Status == "FULFILLED" ||
		((next.Status == "CREATED" || next.Status == "COMPLETED") && strings.TrimSpace(next.TaskGUID) == "") ||
		(next.CompletedAt != nil && (next.CompletedAt.IsZero() || strings.TrimSpace(next.TaskGUID) == "")) ||
		(next.Status == "COMPLETED" && next.CompletedAt == nil) {
		return false, fmt.Errorf("Abee TODO lifecycle update requires valid scope and state")
	}
	if next.RemoteDeleted && (next.Status != "CANCELLED" || strings.TrimSpace(next.TaskGUID) == "") {
		return false, fmt.Errorf("Abee TODO deletion requires a cancelled remote task")
	}
	var row struct {
		Revision int64 `gorm:"column:revision"`
	}
	err := r.db.WithContext(ctx).Raw(`
UPDATE lark_abee_group_todos
SET status = ?, task_guid = coalesce(nullif(?, ''), task_guid),
    completed_at = CASE WHEN ?::timestamptz IS NOT NULL THEN ?::timestamptz ELSE completed_at END,
    cancelled_at = CASE WHEN ? THEN coalesce(cancelled_at, now()) ELSE cancelled_at END,
    deleted_at = CASE WHEN ? THEN coalesce(deleted_at, now()) ELSE deleted_at END,
    locked_until = NULL, revision = revision + 1, updated_at = now()
WHERE id = ?::uuid AND environment = ? AND app_id = ? AND revision = ?
RETURNING revision`, next.Status, strings.TrimSpace(next.TaskGUID), next.CompletedAt, next.CompletedAt,
		next.RequestCancel, next.RemoteDeleted, id, environment, appID, expectedRevision).Scan(&row).Error
	if err != nil {
		return false, fmt.Errorf("update Abee TODO lifecycle: %w", err)
	}
	return row.Revision == expectedRevision+1, nil
}

func validAbeeTodoStoredStatus(status string) bool {
	switch status {
	case "PENDING", "PRECHECKING", "CREATING", "PRECHECK_BLOCKED", "CREATE_UNKNOWN", "CREATED", "COMPLETED", "FULFILLED", "CANCEL_PENDING", "DELETING", "DELETE_UNKNOWN", "CANCELLED":
		return true
	}
	return false
}

// ReleaseExpiredPrechecks recovers a worker crash before any remote request.
// The next claim repeats all evidence checks; a changed source is blocked then.
func (r *AbeeTodoRepository) ReleaseExpiredPrechecks(ctx context.Context, environment, appID string) (int64, error) {
	if r == nil || r.db == nil || strings.TrimSpace(environment) == "" || strings.TrimSpace(appID) == "" {
		return 0, fmt.Errorf("Abee TODO precheck recovery requires database and app scope")
	}
	result := r.db.WithContext(ctx).Exec(`UPDATE lark_abee_group_todos
SET status = 'PENDING', locked_until = NULL, revision = revision + 1,
    last_error_code = 'PRECHECK_LEASE_EXPIRED', updated_at = now()
WHERE environment = ? AND app_id = ? AND status = 'PRECHECKING' AND locked_until <= now()`, environment, appID)
	if result.Error != nil {
		return 0, fmt.Errorf("release expired Abee TODO prechecks: %w", result.Error)
	}
	return result.RowsAffected, nil
}

// MarkExpiredCreatesUnknown does not make expired remote calls retryable.
// The original request may have succeeded despite a lost local response.
func (r *AbeeTodoRepository) MarkExpiredCreatesUnknown(ctx context.Context, environment, appID string) (int64, error) {
	if r == nil || r.db == nil || strings.TrimSpace(environment) == "" || strings.TrimSpace(appID) == "" {
		return 0, fmt.Errorf("Abee TODO recovery requires database and app scope")
	}
	result := r.db.WithContext(ctx).Exec(`
UPDATE lark_abee_group_todos
SET status = 'CREATE_UNKNOWN', locked_until = NULL, revision = revision + 1,
    last_error_code = 'CREATE_RESULT_UNKNOWN', updated_at = now()
WHERE environment = ? AND app_id = ? AND status = 'CREATING' AND locked_until <= now()`, environment, appID)
	if result.Error != nil {
		return 0, fmt.Errorf("mark expired Abee TODO create unknown: %w", result.Error)
	}
	return result.RowsAffected, nil
}

func validAbeeTodoObjectScope(i AbeeTodoItem) bool {
	if i.ObjectType == "" && i.ObjectID == "" && i.ObjectReference == "" && i.ObjectVerifiedAt == nil {
		return true
	}
	if i.ObjectType != "requirement" && i.ObjectType != "work_item" && i.ObjectType != "bug" && i.ObjectType != "project" {
		return false
	}
	_, err := uuid.Parse(i.ObjectID)
	return err == nil && strings.TrimSpace(i.ObjectReference) != "" && i.ObjectVerifiedAt != nil && !i.ObjectVerifiedAt.IsZero()
}

// RejectDeniedCreate records a definitive Lark scope rejection. It never makes
// a task automatically claimable again. A concurrent cancellation is final
// because this one attempt was rejected before any remote task was created.
// The persisted attempt identity and revision fence exclude a later attempt.
func (r *AbeeTodoRepository) RejectDeniedCreate(ctx context.Context, item AbeeTodoItem) (bool, error) {
	if r == nil || r.db == nil || item.ID == "" || item.Environment == "" || item.AppID == "" || item.Status != "CREATING" || item.Revision < 1 || item.AttemptCount < 1 || item.CreateToken == "" {
		return false, fmt.Errorf("Abee TODO rejection requires a promoted attempt")
	}
	var row struct{ ID string }
	err := r.db.WithContext(ctx).Raw(`UPDATE lark_abee_group_todos
SET status = CASE WHEN status = 'CANCEL_PENDING' THEN 'CANCELLED' ELSE 'PRECHECK_BLOCKED' END,
    cancelled_at = CASE WHEN status = 'CANCEL_PENDING' THEN coalesce(cancelled_at,now()) ELSE cancelled_at END,
    last_error_code = 'LARK_TASK_PERMISSION_DENIED', locked_until = NULL, revision = revision + 1, updated_at = now()
WHERE id = ?::uuid AND environment = ? AND app_id = ? AND task_guid IS NULL
  AND create_token = ? AND attempt_count = ?
  AND ((status = 'CREATING' AND revision = ?) OR (status = 'CANCEL_PENDING' AND revision = ?))
RETURNING id`, item.ID, item.Environment, item.AppID, item.CreateToken, item.AttemptCount, item.Revision, item.Revision+1).Scan(&row).Error
	if err != nil {
		return false, fmt.Errorf("record Abee TODO denied creation: %w", err)
	}
	return row.ID == item.ID, nil
}
