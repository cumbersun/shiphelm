package repo

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/contextsync"

	"gorm.io/gorm"
)

type ContextSyncPublishJob struct {
	ObjectType string    `gorm:"column:object_type"`
	ObjectID   string    `gorm:"column:object_id"`
	EventID    string    `gorm:"column:event_id"`
	OccurredAt time.Time `gorm:"column:occurred_at"`
	Generation int64     `gorm:"column:generation"`
	Attempts   int       `gorm:"column:attempts"`
	UpdatedAt  time.Time `gorm:"column:updated_at"`
}

// LogicalObject restores the real Context object hidden behind a retry-table
// compatibility alias. PostgreSQL keeps using the original task_artifact
// discriminator while Kafka and Data Platform still receive the correct
// activity_attachment type.
func (job ContextSyncPublishJob) LogicalObject() (string, string, error) {
	return contextsync.NormalizeFileObjectAlias(job.ObjectType, job.ObjectID)
}

type ContextSyncPublishRepository interface {
	CheckReady(context.Context) error
	StoreFailed(context.Context, string, string, string, time.Time, time.Time, string) error
	Claim(context.Context, int, int) ([]ContextSyncPublishJob, error)
	Acknowledge(context.Context, ContextSyncPublishJob) (bool, error)
	Retry(context.Context, ContextSyncPublishJob, time.Time, string) (bool, error)
}

// CheckReady verifies the failure-retry table contract before an enabled
// publisher starts. Legacy enqueue triggers must be absent: normal business
// writes now enter an in-memory queue and only asynchronous delivery failures
// belong in this table.
func (r *contextSyncPublishRepository) CheckReady(ctx context.Context) error {
	if r == nil || r.db == nil {
		return fmt.Errorf("Context sync publish repository is not configured")
	}
	var state struct {
		TableExists        bool `gorm:"column:table_exists"`
		ColumnsReady       bool `gorm:"column:columns_ready"`
		PrimaryKeyReady    bool `gorm:"column:primary_key_ready"`
		EventIDIndexReady  bool `gorm:"column:event_id_index_ready"`
		DueIndexReady      bool `gorm:"column:due_index_ready"`
		HasPrivileges      bool `gorm:"column:has_privileges"`
		LegacyTriggerCount int  `gorm:"column:legacy_trigger_count"`
	}
	const query = `
WITH required_columns(column_name, udt_name, is_nullable) AS (
    VALUES
        ('object_type', 'varchar', 'NO'),
        ('object_id', 'text', 'NO'),
        ('event_id', 'uuid', 'NO'),
        ('occurred_at', 'timestamptz', 'NO'),
        ('generation', 'int8', 'NO'),
        ('status', 'varchar', 'NO'),
        ('attempts', 'int4', 'NO'),
        ('available_at', 'timestamptz', 'NO'),
        ('locked_until', 'timestamptz', 'YES'),
        ('last_error_code', 'varchar', 'NO'),
        ('created_at', 'timestamptz', 'NO'),
        ('updated_at', 'timestamptz', 'NO')
)
SELECT
    to_regclass('public.context_sync_publish_jobs') IS NOT NULL AS table_exists,
    NOT EXISTS (
        SELECT 1
        FROM required_columns required
        LEFT JOIN information_schema.columns actual
          ON actual.table_schema = 'public'
         AND actual.table_name = 'context_sync_publish_jobs'
         AND actual.column_name = required.column_name
         AND actual.udt_name = required.udt_name
         AND actual.is_nullable = required.is_nullable
        WHERE actual.column_name IS NULL
    ) AS columns_ready,
    COALESCE((
        SELECT constraint_type = 'PRIMARY KEY'
          AND array_agg(column_name::text ORDER BY ordinal_position) = ARRAY['object_type', 'object_id']::text[]
        FROM information_schema.table_constraints constraints
        JOIN information_schema.key_column_usage columns
          ON columns.constraint_schema = constraints.constraint_schema
         AND columns.constraint_name = constraints.constraint_name
         AND columns.table_schema = constraints.table_schema
         AND columns.table_name = constraints.table_name
        WHERE constraints.table_schema = 'public'
          AND constraints.table_name = 'context_sync_publish_jobs'
          AND constraints.constraint_type = 'PRIMARY KEY'
        GROUP BY constraint_type
    ), false) AS primary_key_ready,
    COALESCE((
        SELECT index.indisvalid
           AND index.indisready
           AND index.indisunique
           AND (
               SELECT array_agg(attribute.attname::text ORDER BY key.ordinality)
               FROM unnest(index.indkey) WITH ORDINALITY AS key(attnum, ordinality)
               JOIN pg_attribute attribute
                 ON attribute.attrelid = index.indrelid
                AND attribute.attnum = key.attnum
               WHERE key.ordinality <= index.indnkeyatts
           ) = ARRAY['event_id']::text[]
        FROM pg_index index
        WHERE index.indexrelid = to_regclass('public.uq_context_sync_publish_jobs_event_id')
    ), false) AS event_id_index_ready,
    COALESCE((
        SELECT index.indisvalid
           AND index.indisready
           AND (
               SELECT array_agg(attribute.attname::text ORDER BY key.ordinality)
               FROM unnest(index.indkey) WITH ORDINALITY AS key(attnum, ordinality)
               JOIN pg_attribute attribute
                 ON attribute.attrelid = index.indrelid
                AND attribute.attnum = key.attnum
               WHERE key.ordinality <= index.indnkeyatts
           ) = ARRAY['status', 'available_at', 'updated_at']::text[]
        FROM pg_index index
        WHERE index.indexrelid = to_regclass('public.idx_context_sync_publish_jobs_due')
    ), false) AS due_index_ready,
    CASE
        WHEN to_regclass('public.context_sync_publish_jobs') IS NULL THEN false
        ELSE has_table_privilege(
            current_user,
            to_regclass('public.context_sync_publish_jobs'),
            'SELECT,INSERT,UPDATE,DELETE'
        )
    END AS has_privileges,
    (
        SELECT count(*)
        FROM pg_trigger trigger
        JOIN pg_class relation ON relation.oid = trigger.tgrelid
        JOIN pg_namespace namespace ON namespace.oid = relation.relnamespace
        JOIN pg_proc function ON function.oid = trigger.tgfoid
        WHERE namespace.nspname = 'public'
          AND NOT trigger.tgisinternal
          AND trigger.tgenabled <> 'D'
          AND (
              (relation.relname = 'task_artifacts'
                  AND trigger.tgname = 'trg_task_artifacts_context_sync'
                  AND function.proname = 'enqueue_context_sync_file_job')
              OR (relation.relname = 'requirement_assets'
                  AND trigger.tgname = 'trg_requirement_assets_context_sync'
                  AND function.proname = 'enqueue_context_sync_file_job')
              OR (relation.relname = 'storage_objects'
                  AND trigger.tgname = 'trg_storage_objects_context_sync'
                  AND function.proname = 'enqueue_context_sync_storage_object_jobs')
              OR (relation.relname = 'documents'
                  AND trigger.tgname = 'trg_documents_context_sync'
                  AND function.proname = 'enqueue_context_sync_document_jobs')
          )
    ) AS legacy_trigger_count`
	if err := r.db.WithContext(ctx).Raw(query).Scan(&state).Error; err != nil {
		return fmt.Errorf("check Context sync failure-retry migration: %w", err)
	}
	switch {
	case !state.TableExists:
		return fmt.Errorf("Context sync failure-retry table is missing; apply add_context_sync_kafka_outbox.sql")
	case !state.ColumnsReady:
		return fmt.Errorf("Context sync failure-retry columns are incomplete or incompatible; the first-release migration requires an empty target table")
	case !state.PrimaryKeyReady:
		return fmt.Errorf("Context sync failure-retry primary key is missing or incompatible")
	case !state.EventIDIndexReady:
		return fmt.Errorf("Context sync failure-retry event_id unique index is missing or invalid")
	case !state.DueIndexReady:
		return fmt.Errorf("Context sync failure-retry due index is missing or invalid")
	case !state.HasPrivileges:
		return fmt.Errorf("Backend runtime lacks Context sync failure-retry SELECT, INSERT, UPDATE, DELETE privileges")
	case state.LegacyTriggerCount != 0:
		return fmt.Errorf("legacy Context sync enqueue triggers are still enabled: found %d; remove them through an approved legacy cleanup before enabling ContextSync", state.LegacyTriggerCount)
	default:
		return nil
	}
}

type contextSyncPublishRepository struct{ db *gorm.DB }

func NewContextSyncPublishRepository(db *gorm.DB) ContextSyncPublishRepository {
	if db == nil {
		return nil
	}
	return &contextSyncPublishRepository{db: db}
}

// StoreFailed is called only when asynchronous delivery cannot be completed.
// Repeated
// failures for one object collapse to its newest dirty locator; generation and
// event_id prevent an in-flight older retry from deleting the newer failure.
func (r *contextSyncPublishRepository) StoreFailed(
	ctx context.Context,
	objectType, objectID, eventID string,
	occurredAt time.Time,
	availableAt time.Time,
	errorCode string,
) error {
	if r == nil || r.db == nil {
		return fmt.Errorf("Context sync publish repository is not configured")
	}
	objectType, objectID = contextsync.RetryStorageAlias(objectType, objectID)
	eventID = strings.TrimSpace(eventID)
	if (objectType != "task_artifact" && objectType != "requirement_asset") || objectID == "" || eventID == "" || occurredAt.IsZero() || availableAt.IsZero() {
		return fmt.Errorf("valid failed Context sync publish is required")
	}
	errorCode = strings.TrimSpace(errorCode)
	if len(errorCode) > 160 {
		errorCode = errorCode[:160]
	}
	result := r.db.WithContext(ctx).Exec(`
INSERT INTO context_sync_publish_jobs (
    object_type, object_id, event_id, occurred_at, generation, status, attempts,
    available_at, locked_until, last_error_code, created_at, updated_at
) VALUES (?, ?, ?::uuid, ?, 1, 'PENDING', 1, ?, NULL, ?, now(), now())
ON CONFLICT (object_type, object_id) DO UPDATE
SET event_id = EXCLUDED.event_id,
    occurred_at = EXCLUDED.occurred_at,
    generation = context_sync_publish_jobs.generation + 1,
    status = 'PENDING',
    attempts = 1,
    available_at = EXCLUDED.available_at,
    locked_until = NULL,
    last_error_code = EXCLUDED.last_error_code,
    updated_at = now()`, objectType, objectID, eventID, occurredAt.UTC(), availableAt.UTC(), errorCode)
	if result.Error != nil {
		return fmt.Errorf("store failed Context sync publish: %w", result.Error)
	}
	return nil
}

// Claim atomically leases pending work. Expired PROCESSING rows are eligible so
// a pod crash cannot strand an object. Kafka delivery is at-least-once: a crash
// after publish and before acknowledge may duplicate one locator, which the Data
// file pipeline intentionally handles idempotently.
func (r *contextSyncPublishRepository) Claim(ctx context.Context, limit, leaseSeconds int) ([]ContextSyncPublishJob, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("Context sync publish repository is not configured")
	}
	if limit <= 0 || limit > 200 || leaseSeconds <= 0 {
		return nil, fmt.Errorf("valid Context sync claim limit and lease are required")
	}
	jobs := make([]ContextSyncPublishJob, 0, limit)
	query := `
WITH candidates AS (
    SELECT object_type, object_id
    FROM context_sync_publish_jobs
    WHERE (status = 'PENDING' AND available_at <= now())
       OR (status = 'PROCESSING' AND locked_until <= now())
    ORDER BY available_at ASC, updated_at ASC, object_type ASC, object_id ASC
    LIMIT ?
    FOR UPDATE SKIP LOCKED
)
UPDATE context_sync_publish_jobs AS jobs
SET status = 'PROCESSING',
    locked_until = now() + make_interval(secs => ?),
    updated_at = now()
FROM candidates
WHERE jobs.object_type = candidates.object_type
  AND jobs.object_id = candidates.object_id
RETURNING jobs.object_type, jobs.object_id, jobs.event_id, jobs.occurred_at, jobs.generation, jobs.attempts, jobs.updated_at`
	if err := r.db.WithContext(ctx).Raw(query, limit, leaseSeconds).Scan(&jobs).Error; err != nil {
		return nil, fmt.Errorf("claim Context sync publish jobs: %w", err)
	}
	return jobs, nil
}

func (r *contextSyncPublishRepository) Acknowledge(ctx context.Context, job ContextSyncPublishJob) (bool, error) {
	if r == nil || r.db == nil {
		return false, fmt.Errorf("Context sync publish repository is not configured")
	}
	if err := validateContextSyncPublishJob(job); err != nil {
		return false, err
	}
	result := r.db.WithContext(ctx).Exec(`
DELETE FROM context_sync_publish_jobs
WHERE object_type = ? AND object_id = ? AND event_id = ?::uuid
  AND generation = ? AND status = 'PROCESSING'`,
		job.ObjectType, job.ObjectID, job.EventID, job.Generation)
	if result.Error != nil {
		return false, fmt.Errorf("acknowledge Context sync publish job: %w", result.Error)
	}
	return result.RowsAffected == 1, nil
}

func (r *contextSyncPublishRepository) Retry(ctx context.Context, job ContextSyncPublishJob, availableAt time.Time, errorCode string) (bool, error) {
	if r == nil || r.db == nil {
		return false, fmt.Errorf("Context sync publish repository is not configured")
	}
	if err := validateContextSyncPublishJob(job); err != nil {
		return false, err
	}
	if availableAt.IsZero() {
		return false, fmt.Errorf("Context sync retry time is required")
	}
	errorCode = strings.TrimSpace(errorCode)
	if len(errorCode) > 160 {
		errorCode = errorCode[:160]
	}
	result := r.db.WithContext(ctx).Exec(`
UPDATE context_sync_publish_jobs
SET status = 'PENDING', attempts = attempts + 1, available_at = ?,
    locked_until = NULL, last_error_code = ?, updated_at = now()
WHERE object_type = ? AND object_id = ? AND event_id = ?::uuid
  AND generation = ? AND status = 'PROCESSING'`,
		availableAt.UTC(), errorCode, job.ObjectType, job.ObjectID, job.EventID, job.Generation)
	if result.Error != nil {
		return false, fmt.Errorf("retry Context sync publish job: %w", result.Error)
	}
	return result.RowsAffected == 1, nil
}

func validateContextSyncPublishJob(job ContextSyncPublishJob) error {
	if strings.TrimSpace(job.ObjectType) == "" || strings.TrimSpace(job.ObjectID) == "" ||
		strings.TrimSpace(job.EventID) == "" || job.OccurredAt.IsZero() || job.Generation <= 0 {
		return fmt.Errorf("valid Context sync publish job is required")
	}
	return nil
}
