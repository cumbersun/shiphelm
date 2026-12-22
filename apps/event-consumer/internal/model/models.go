package model

import "time"

// RequestEvent is the production-side event record.
type RequestEvent struct {
	ID           int64     `gorm:"column:id;primaryKey;autoIncrement"`
	RequestID    string    `gorm:"column:request_id"`
	TraceID      string    `gorm:"column:trace_id"`
	Env          string    `gorm:"column:env"`
	Method       string    `gorm:"column:method"`
	Path         string    `gorm:"column:path"`
	UserID       string    `gorm:"column:user_id"`
	Username     string    `gorm:"column:username"`
	OperationID  string    `gorm:"column:operation_id"`
	RequestBody  string    `gorm:"column:request_body"`
	ResponseBody string    `gorm:"column:response_body"`
	StatusCode   int       `gorm:"column:status_code"`
	Status       string    `gorm:"column:status"`
	CreatedAt    time.Time `gorm:"column:created_at"`
	CompletedAt  time.Time `gorm:"column:completed_at"`
}

func (RequestEvent) TableName() string { return "request_events" }

// ConsumerOffset tracks the consumption watermark per (group_name, resource, env).
type ConsumerOffset struct {
	GroupName string    `gorm:"column:group_name"`
	Resource  string    `gorm:"column:resource"`
	Env       string    `gorm:"column:env"`
	OffsetID  int64     `gorm:"column:offset_id"`
	UpdatedAt time.Time `gorm:"column:updated_at"`
}

func (ConsumerOffset) TableName() string { return "consumer_offsets" }

// RetryQueue holds events that failed transformation and need retry.
type RetryQueue struct {
	ID             int64     `gorm:"column:id;primaryKey;autoIncrement"`
	RequestEventID int64     `gorm:"column:request_event_id"`
	Env            string    `gorm:"column:env"`
	ErrorMsg       string    `gorm:"column:error_msg"`
	RetryCount     int       `gorm:"column:retry_count"`
	MaxRetries     int       `gorm:"column:max_retries"`
	NextRetryAt    time.Time `gorm:"column:next_retry_at"`
	CreatedAt      time.Time `gorm:"column:created_at"`
}

func (RetryQueue) TableName() string { return "retry_queue" }

// NexusOutbox is the dispatch queue for Nexus webhooks.
type NexusOutbox struct {
	ID               int64      `gorm:"column:id;primaryKey;autoIncrement"`
	EventID          string     `gorm:"column:event_id"`
	RequestEventID   *int64     `gorm:"column:request_event_id"`
	EventType        string     `gorm:"column:event_type"`
	AggregateType    string     `gorm:"column:aggregate_type"`
	AggregateID      string     `gorm:"column:aggregate_id"`
	ObjectType       string     `gorm:"column:object_type"`
	ObjectID         string     `gorm:"column:object_id"`
	AggregateVersion int64      `gorm:"column:aggregate_version"`
	ScopeType        string     `gorm:"column:scope_type"`
	ScopeID          string     `gorm:"column:scope_id"`
	Payload          string     `gorm:"column:payload;type:jsonb"`
	PayloadHash      string     `gorm:"column:payload_hash"`
	DedupeKey        string     `gorm:"column:dedupe_key"`
	Status           string     `gorm:"column:status"`
	Lane             string     `gorm:"column:lane"`
	TraceID          string     `gorm:"column:trace_id"`
	CorrelationID    string     `gorm:"column:correlation_id"`
	OccurredAt       time.Time  `gorm:"column:occurred_at"`
	AvailableAt      time.Time  `gorm:"column:available_at"`
	CreatedAt        time.Time  `gorm:"column:created_at"`
	DispatchedAt     *time.Time `gorm:"column:dispatched_at"`
	RetryCount       int        `gorm:"column:retry_count"`
	NextRetryAt      *time.Time `gorm:"column:next_retry_at"`
	LastError        string     `gorm:"column:last_error"`
}

func (NexusOutbox) TableName() string { return "nexus_outbox" }

// BackfillProgress tracks backfill scan progress per resource.
type BackfillProgress struct {
	Resource       string    `gorm:"column:resource;primaryKey"`
	LastScanAt     time.Time `gorm:"column:last_scan_at"`
	Status         string    `gorm:"column:status"`
	ProcessedCount int64     `gorm:"column:processed_count"`
	UpdatedAt      time.Time `gorm:"column:updated_at"`
}

func (BackfillProgress) TableName() string { return "backfill_progress" }

// PermissionReconcileJob is the durable lease and cursor for one permission
// reconciliation generation in one environment.
type PermissionReconcileJob struct {
	Env             string     `gorm:"column:env;primaryKey"`
	Generation      string     `gorm:"column:generation;primaryKey"`
	Status          string     `gorm:"column:status"`
	LeaseOwner      string     `gorm:"column:lease_owner"`
	LeaseUntil      *time.Time `gorm:"column:lease_until"`
	GroupCursor     string     `gorm:"column:group_cursor"`
	UserCursor      string     `gorm:"column:user_cursor"`
	GroupsProcessed int64      `gorm:"column:groups_processed"`
	UsersProcessed  int64      `gorm:"column:users_processed"`
	LastError       string     `gorm:"column:last_error"`
	StartedAt       *time.Time `gorm:"column:started_at"`
	CompletedAt     *time.Time `gorm:"column:completed_at"`
	UpdatedAt       time.Time  `gorm:"column:updated_at"`
}

func (PermissionReconcileJob) TableName() string { return "permission_reconcile_jobs" }
