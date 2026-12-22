package repo

import (
	"context"
	"database/sql"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func newWebhookSQLMock(t *testing.T) (*GormWebhookRepository, sqlmock.Sqlmock, func()) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	gdb, err := gorm.Open(postgres.New(postgres.Config{
		Conn:                 sqlDB,
		PreferSimpleProtocol: true,
	}), &gorm.Config{})
	if err != nil {
		t.Fatalf("open gorm: %v", err)
	}
	cleanup := func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet sql expectations: %v", err)
		}
		_ = sqlDB.Close()
	}
	return &GormWebhookRepository{db: gdb}, mock, cleanup
}

func TestCreateEventPersistsTraceIDAndNaturalKeyConflict(t *testing.T) {
	repository, mock, cleanup := newWebhookSQLMock(t)
	defer cleanup()

	// id 现为应用侧生成的 UUID（INSERT 含 id 列、无 RETURNING "id"），gorm 走 Exec 而非 Query。
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO "webhook_events"`)+`.*`+
		regexp.QuoteMeta(`"trace_id"`)+`.*`+
		regexp.QuoteMeta(`ON CONFLICT ("event_type","aggregate_type","aggregate_id","aggregate_version","lane","payload_hash") DO NOTHING`)).
		WithArgs(
			sqlmock.AnyArg(), // id (app-generated uuid)
			"evt-1",          // event_id
			"task.completed",
			"task",
			"task-1",
			"task",
			"task-1",
			int64(7),
			"project",
			"project-1",
			`{"eventId":"evt-1"}`,
			sqlmock.AnyArg(), // payload_hash
			"",
			"pending",
			"default",
			"corr-1",
			"corr-1",
			"",
			sqlmock.AnyArg(), // occurred_at
			sqlmock.AnyArg(), // available_at
			sqlmock.AnyArg(), // created_at
		).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	created, err := repository.CreateEvent(context.Background(), WebhookEventRecord{
		EventID:          "evt-1",
		EventType:        "task.completed",
		AggregateType:    "task",
		AggregateID:      "task-1",
		ObjectType:       "task",
		ObjectID:         "task-1",
		AggregateVersion: 7,
		ScopeType:        "project",
		ScopeID:          "project-1",
		Payload:          []byte(`{"eventId":"evt-1"}`),
		CorrelationID:    "corr-1",
	})
	if err != nil {
		t.Fatalf("CreateEvent() error = %v", err)
	}
	if created.TraceID != "corr-1" {
		t.Fatalf("TraceID = %q, want correlation id", created.TraceID)
	}
	if created.PayloadHash == "" {
		t.Fatalf("PayloadHash should be populated")
	}
}

func TestJSONBytesValueSendsTextForJSONB(t *testing.T) {
	value, err := JSONBytes(`{"ok":true}`).Value()
	if err != nil {
		t.Fatalf("Value() error = %v", err)
	}
	if value != `{"ok":true}` {
		t.Fatalf("Value() = %#v, want JSON text", value)
	}
}

func TestClaimDueDeliveriesUsesLockedSubscriptionsAndArgumentOrder(t *testing.T) {
	repository, mock, cleanup := newWebhookSQLMock(t)
	defer cleanup()

	mock.ExpectBegin()
	mock.ExpectQuery(`(?s)WITH due_subscriptions AS \(`+
		`.*SELECT DISTINCT subscription_id`+
		`.*locked_subscriptions AS \(`+
		`.*JOIN due_subscriptions due ON due\.subscription_id = ws\.id`+
		`.*FOR UPDATE OF ws SKIP LOCKED`+
		`.*WHEN wd\.event_type = 'requirement\.created' THEN 0`+
		`.*COALESCE\(NULLIF\(ws\.max_concurrency, 0\), \$5\)`+
		`.*COALESCE\(NULLIF\(ws\.max_requests_per_minute, 0\), \$6\)`+
		`.*WHERE status = \$7`+
		`.*wda\.started_at >= \$8`+
		`.*ORDER BY ranked\.event_priority ASC, ranked\.next_attempt_at ASC, ranked\.created_at ASC, wd\.id ASC`).
		WithArgs(
			WebhookDeliveryPending,
			WebhookDeliveryRetryWait,
			sqlmock.AnyArg(),
			"test_%",
			3,
			120,
			WebhookDeliverySending,
			sqlmock.AnyArg(),
			WebhookDeliveryPending,
			WebhookDeliveryRetryWait,
			sqlmock.AnyArg(),
			"test_%",
			WebhookDeliveryPending,
			WebhookDeliveryRetryWait,
			10,
			WebhookDeliverySending,
			sqlmock.AnyArg(),
			WebhookDeliveryPending,
			WebhookDeliveryRetryWait,
		).
		WillReturnRows(sqlmock.NewRows([]string{
			"id",
			"subscription_id",
			"event_id",
			"event_type",
			"object_type",
			"object_id",
			"status",
			"attempt_count",
			"next_attempt_at",
			"request_hash",
			"response_status",
			"response_body_hash",
			"error_message",
			"trace_id",
			"created_at",
			"updated_at",
		}).AddRow(
			"delivery-1",
			"subscription-1",
			"event-1",
			"task.completed",
			"task",
			"task-1",
			WebhookDeliverySending,
			0,
			time.Now().UTC(),
			"hash",
			0,
			"",
			"",
			"trace-1",
			time.Now().UTC(),
			time.Now().UTC(),
		))
	mock.ExpectCommit()

	deliveries, err := repository.ClaimDueDeliveries(context.Background(), 10, 3, 120)
	if err != nil {
		t.Fatalf("ClaimDueDeliveries() error = %v", err)
	}
	if len(deliveries) != 1 || deliveries[0].TraceID != "trace-1" || deliveries[0].Status != WebhookDeliverySending {
		t.Fatalf("unexpected deliveries: %#v", deliveries)
	}
}

func TestDispatchPendingEventsKeepsUnmatchedEventRetryable(t *testing.T) {
	repository, mock, cleanup := newWebhookSQLMock(t)
	defer cleanup()

	now := time.Now().UTC()
	mock.ExpectBegin()
	mock.ExpectQuery(`(?s)SELECT .* FROM "webhook_events".*status = \$1.*available_at <= \$2.*earlier\.status = \$3.*LIMIT \$4 FOR UPDATE SKIP LOCKED`).
		WithArgs(WebhookEventPending, sqlmock.AnyArg(), WebhookEventPending, 1).
		WillReturnRows(sqlmock.NewRows([]string{
			"id",
			"event_id",
			"event_type",
			"aggregate_type",
			"aggregate_id",
			"object_type",
			"object_id",
			"aggregate_version",
			"scope_type",
			"scope_id",
			"payload",
			"payload_hash",
			"actor_user_id",
			"status",
			"lane",
			"trace_id",
			"correlation_id",
			"causation_id",
			"occurred_at",
			"available_at",
			"created_at",
		}).AddRow(
			"1",
			"evt-no-match",
			"business.created",
			"business",
			"business-1",
			"business",
			"business-1",
			int64(1),
			"space",
			"space-1",
			[]byte(`{"eventType":"business.created"}`),
			"hash",
			"",
			WebhookEventPending,
			"default",
			"trace-1",
			"corr-1",
			"",
			now,
			now,
			now,
		))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT * FROM "webhook_subscriptions" WHERE enabled = $1 AND paused_by_system = $2`)).
		WithArgs(true, false).
		WillReturnRows(sqlmock.NewRows([]string{
			"id",
			"name",
			"scope_type",
			"scope_id",
			"preset",
			"url",
			"method",
			"timeout_seconds",
			"events",
			"filters",
			"headers",
			"secret_ref",
			"secret_ciphertext",
			"signature_algo",
			"signature_header",
			"payload_mode",
			"payload_template",
			"max_concurrency",
			"max_requests_per_minute",
			"enabled",
			"paused_by_system",
			"paused_reason",
			"consecutive_failures",
			"created_by",
			"updated_by",
			"created_at",
			"updated_at",
		}))
	mock.ExpectExec(`UPDATE "webhook_events" SET .*"available_at".*WHERE id = \$2`).
		WithArgs(sqlmock.AnyArg(), "1").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	dispatched, err := repository.DispatchPendingEvents(context.Background(), 1)
	if err != nil {
		t.Fatalf("DispatchPendingEvents() error = %v", err)
	}
	if dispatched != 0 {
		t.Fatalf("dispatched = %d, want 0 for an unmatched event", dispatched)
	}
}

func TestRecoverOrphanedDispatchedEventsPrefiltersUndeliveredNexusEvents(t *testing.T) {
	repository, mock, cleanup := newWebhookSQLMock(t)
	defer cleanup()

	mock.ExpectBegin()
	mock.ExpectQuery(`(?s)SELECT .* FROM "webhook_events".*status = \$1.*available_at <= \$2.*EXISTS \(`+
		`.*FROM webhook_subscriptions ws`+
		`.*ws\.enabled = TRUE`+
		`.*ws\.paused_by_system = FALSE`+
		`.*ws\.preset = \$3`+
		`.*ws\.events \? webhook_events\.event_type`+
		`.*NOT EXISTS \(`+
		`.*FROM webhook_deliveries wd`+
		`.*JOIN webhook_subscriptions delivered_ws ON delivered_ws\.id = wd\.subscription_id`+
		`.*wd\.event_id = webhook_events\.event_id::text`+
		`.*delivered_ws\.preset = \$4`+
		`.*ORDER BY created_at DESC, id DESC LIMIT \$5 FOR UPDATE SKIP LOCKED`).
		WithArgs(WebhookEventDispatched, sqlmock.AnyArg(), WebhookPresetNexusPlatform, WebhookPresetNexusPlatform, 1000).
		WillReturnRows(sqlmock.NewRows([]string{
			"id",
			"event_id",
			"event_type",
			"aggregate_type",
			"aggregate_id",
			"object_type",
			"object_id",
			"aggregate_version",
			"scope_type",
			"scope_id",
			"payload",
			"payload_hash",
			"actor_user_id",
			"status",
			"lane",
			"trace_id",
			"correlation_id",
			"causation_id",
			"occurred_at",
			"available_at",
			"created_at",
		}))
	mock.ExpectCommit()

	recovered, err := repository.RecoverOrphanedDispatchedEvents(context.Background(), 100)
	if err != nil {
		t.Fatalf("RecoverOrphanedDispatchedEvents() error = %v", err)
	}
	if recovered != 0 {
		t.Fatalf("recovered = %d, want 0", recovered)
	}
}

func TestRecoverOrphanedDispatchedEventsRequeuesMatchAndDelaysUnmatched(t *testing.T) {
	repository, mock, cleanup := newWebhookSQLMock(t)
	defer cleanup()

	now := time.Now().UTC()
	mock.ExpectBegin()
	mock.ExpectQuery(`(?s)SELECT .* FROM "webhook_events".*status = \$1.*available_at <= \$2.*ORDER BY created_at DESC, id DESC LIMIT \$5 FOR UPDATE SKIP LOCKED`).
		WithArgs(WebhookEventDispatched, sqlmock.AnyArg(), WebhookPresetNexusPlatform, WebhookPresetNexusPlatform, 20).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "event_id", "event_type", "scope_type", "scope_id", "payload", "status", "available_at", "created_at",
		}).
			AddRow("row-match", "evt-match", "artifact.created", "global", "", []byte(`{"scope":{"bugId":"bug-1"},"payload":{"bugId":"bug-1"}}`), WebhookEventDispatched, now, now).
			AddRow("row-unmatched", "evt-unmatched", "artifact.created", "space", "space-2", []byte(`{"scope":{"spaceId":"space-2"},"payload":{}}`), WebhookEventDispatched, now, now.Add(-time.Second)))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT * FROM "webhook_subscriptions" WHERE enabled = $1 AND paused_by_system = $2`)).
		WithArgs(true, false).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "scope_type", "scope_id", "preset", "events", "filters", "enabled", "paused_by_system",
		}).AddRow(
			"sub-space-1", "space", "space-1", WebhookPresetNexusPlatform,
			[]byte(`["artifact.created"]`), []byte(`{}`), true, false,
		))
	mock.ExpectQuery(`SELECT event_id, subscription_id FROM "webhook_deliveries" WHERE event_id IN \(\$1,\$2\) AND subscription_id IN \(\$3\)`).
		WithArgs("evt-match", "evt-unmatched", "sub-space-1").
		WillReturnRows(sqlmock.NewRows([]string{"event_id", "subscription_id"}))
	mock.ExpectQuery(`(?s)SELECT b\.id::text AS bug_id,.*when b\.requirement_id is not null.*when b\.project_id is not null.*FROM bugs b.*b\.id::text = \$1.*LIMIT \$2`).
		WithArgs("bug-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"bug_id", "space_id"}).AddRow("bug-1", "space-1"))
	mock.ExpectExec(`UPDATE "webhook_events" SET "available_at"=\$1,"status"=\$2 WHERE id = \$3`).
		WithArgs(sqlmock.AnyArg(), WebhookEventPending, "row-match").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE "webhook_events" SET "available_at"=\$1 WHERE id = \$2`).
		WithArgs(sqlmock.AnyArg(), "row-unmatched").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	recovered, err := repository.RecoverOrphanedDispatchedEvents(context.Background(), 2)
	if err != nil {
		t.Fatalf("RecoverOrphanedDispatchedEvents() error = %v", err)
	}
	if recovered != 1 {
		t.Fatalf("recovered = %d, want 1", recovered)
	}
}

func TestWebhookEventSpaceIDFallsBackToPrimaryBusiness(t *testing.T) {
	repository, mock, cleanup := newWebhookSQLMock(t)
	defer cleanup()

	event := WebhookEventRecord{
		ScopeType: "global",
		Payload: MustJSON(map[string]any{
			"scope": map[string]any{},
			"payload": map[string]any{
				"primaryBusinessId": "biz-1",
			},
		}),
	}
	scope, payload := webhookEventScopeAndPayload(event)

	mock.ExpectQuery(`SELECT space_id FROM "space_business".*business_id = \$1 AND deleted_at IS NULL.*ORDER BY created_at DESC.*LIMIT \$2`).
		WithArgs("biz-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"space_id"}).AddRow(sql.NullString{String: "space-1", Valid: true}))

	got, err := webhookEventSpaceID(context.Background(), repository.db, event, scope, payload)
	if err != nil {
		t.Fatalf("webhookEventSpaceID() error = %v", err)
	}
	if got != "space-1" {
		t.Fatalf("spaceID = %q, want space-1", got)
	}
}

func TestWebhookEventSpaceIDFallsBackToParentRequirement(t *testing.T) {
	repository, mock, cleanup := newWebhookSQLMock(t)
	defer cleanup()

	event := WebhookEventRecord{
		ScopeType: "global",
		Payload: MustJSON(map[string]any{
			"scope": map[string]any{
				"requirementId": "requirement-parent",
			},
			"payload": map[string]any{},
		}),
	}
	scope, payload := webhookEventScopeAndPayload(event)

	mock.ExpectQuery(`(?s)SELECT s\.id AS space_id.*FROM .*requirements r.*LEFT JOIN projects p ON p\.id = r\.project_id.*LEFT JOIN spaces s ON s\.id = p\.space_id.*r\.id::text = \$1.*LIMIT \$2`).
		WithArgs("requirement-parent", 1).
		WillReturnRows(sqlmock.NewRows([]string{"space_id"}).AddRow("space-parent"))

	got, err := webhookEventSpaceID(context.Background(), repository.db, event, scope, payload)
	if err != nil {
		t.Fatalf("webhookEventSpaceID() error = %v", err)
	}
	if got != "space-parent" {
		t.Fatalf("spaceID = %q, want space-parent", got)
	}
}

func TestWebhookEventSpaceIDFallsBackWhenDirectProjectHasNoSpace(t *testing.T) {
	repository, mock, cleanup := newWebhookSQLMock(t)
	defer cleanup()

	event := WebhookEventRecord{
		ScopeType: "global",
		Payload: MustJSON(map[string]any{
			"scope": map[string]any{
				"projectId":     "project-without-space",
				"requirementId": "requirement-parent",
			},
			"payload": map[string]any{},
		}),
	}
	scope, payload := webhookEventScopeAndPayload(event)

	mock.ExpectQuery(`SELECT space_id FROM "projects" WHERE id = \$1`).
		WithArgs("project-without-space").
		WillReturnRows(sqlmock.NewRows([]string{"space_id"}).AddRow(sql.NullString{}))
	mock.ExpectQuery(`(?s)SELECT s\.id AS space_id.*FROM .*requirements r.*r\.id::text = \$1.*LIMIT \$2`).
		WithArgs("requirement-parent", 1).
		WillReturnRows(sqlmock.NewRows([]string{"space_id"}).AddRow("space-parent"))

	got, err := webhookEventSpaceID(context.Background(), repository.db, event, scope, payload)
	if err != nil {
		t.Fatalf("webhookEventSpaceID() error = %v", err)
	}
	if got != "space-parent" {
		t.Fatalf("spaceID = %q, want space-parent", got)
	}
}

func TestSubscriptionScopeMatchesLegacyGlobalBugArtifactByBugContext(t *testing.T) {
	repository, mock, cleanup := newWebhookSQLMock(t)
	defer cleanup()

	event := WebhookEventRecord{
		EventType: "artifact.created",
		ScopeType: "global",
		Payload: MustJSON(map[string]any{
			"scope": map[string]any{
				"bugId":      "bug-legacy",
				"workItemId": "work-item-legacy",
			},
			"payload": map[string]any{
				"bugId":      "bug-legacy",
				"workItemId": "work-item-legacy",
			},
		}),
	}
	subscription := WebhookSubscriptionRecord{ScopeType: "space", ScopeID: "space-recovered"}

	mock.ExpectQuery(`(?s)SELECT b\.id::text AS bug_id,.*when b\.requirement_id is not null.*when b\.project_id is not null.*FROM bugs b.*LEFT JOIN bug_work_items bwi.*LEFT JOIN projects direct_project.*LEFT JOIN requirements parent_requirement.*LEFT JOIN projects requirement_project.*LEFT JOIN space_business sb.*LEFT JOIN parent_business_info pbi.*LEFT JOIN spaces parent_business_space ON parent_business_space\.id::text = pbi\.space_id.*b\.id::text = \$1.*ORDER BY sb\.created_at DESC.*LIMIT \$2`).
		WithArgs("bug-legacy", 1).
		WillReturnRows(sqlmock.NewRows([]string{"bug_id", "space_id"}).AddRow("bug-legacy", "space-recovered"))

	matched, err := subscriptionScopeMatches(context.Background(), repository.db, subscription, event)
	if err != nil {
		t.Fatalf("subscriptionScopeMatches() error = %v", err)
	}
	if !matched {
		t.Fatal("legacy global Bug artifact should match the recovered space subscription")
	}
}

func TestWebhookEventSpaceIDRepairsStaleScopedBugArtifact(t *testing.T) {
	repository, mock, cleanup := newWebhookSQLMock(t)
	defer cleanup()

	event := WebhookEventRecord{
		EventType: "artifact.created",
		ScopeType: "space",
		ScopeID:   "space-stale-task",
		Payload: MustJSON(map[string]any{
			"scope": map[string]any{
				"bugId":   "bug-live",
				"spaceId": "space-stale-task",
			},
			"payload": map[string]any{"bugId": "bug-live"},
		}),
	}
	scope, payload := webhookEventScopeAndPayload(event)

	mock.ExpectQuery(`(?s)SELECT b\.id::text AS bug_id,.*when b\.requirement_id is not null.*when b\.project_id is not null.*FROM bugs b.*b\.id::text = \$1.*LIMIT \$2`).
		WithArgs("bug-live", 1).
		WillReturnRows(sqlmock.NewRows([]string{"bug_id", "space_id"}).AddRow("bug-live", "space-canonical"))

	got, err := webhookEventSpaceID(context.Background(), repository.db, event, scope, payload)
	if err != nil {
		t.Fatalf("webhookEventSpaceID() error = %v", err)
	}
	if got != "space-canonical" {
		t.Fatalf("spaceID = %q, want canonical live Bug space", got)
	}
}

func TestWebhookEventSpaceIDKeepsSnapshotForDeletedBug(t *testing.T) {
	repository, mock, cleanup := newWebhookSQLMock(t)
	defer cleanup()

	event := WebhookEventRecord{
		EventType: "bug.deleted",
		ScopeType: "space",
		ScopeID:   "space-snapshot",
		Payload: MustJSON(map[string]any{
			"scope":   map[string]any{"bugId": "bug-deleted", "spaceId": "space-snapshot"},
			"payload": map[string]any{"bugId": "bug-deleted"},
		}),
	}
	scope, payload := webhookEventScopeAndPayload(event)

	mock.ExpectQuery(`(?s)SELECT b\.id::text AS bug_id,.*FROM bugs b.*b\.id::text = \$1.*LIMIT \$2`).
		WithArgs("bug-deleted", 1).
		WillReturnRows(sqlmock.NewRows([]string{"bug_id", "space_id"}))

	got, err := webhookEventSpaceID(context.Background(), repository.db, event, scope, payload)
	if err != nil {
		t.Fatalf("webhookEventSpaceID() error = %v", err)
	}
	if got != "space-snapshot" {
		t.Fatalf("spaceID = %q, want deleted Bug snapshot space", got)
	}
}

func TestWebhookEventSpaceIDKeepsRequirementWorkItemOutOfBugResolver(t *testing.T) {
	repository, mock, cleanup := newWebhookSQLMock(t)
	defer cleanup()

	event := WebhookEventRecord{
		EventType: "work_item.updated",
		ScopeType: "global",
		Payload: MustJSON(map[string]any{
			"scope": map[string]any{
				"workItemId": "work-item-requirement",
			},
			"payload": map[string]any{},
		}),
	}
	scope, payload := webhookEventScopeAndPayload(event)

	// The only lookup allowed for an unscoped legacy WorkItem is its type.
	// No bugs/bug_work_items query is expected for a requirement WorkItem.
	mock.ExpectQuery(`SELECT work_item_type FROM "work_items" WHERE id::text = \$1 LIMIT \$2`).
		WithArgs("work-item-requirement", 1).
		WillReturnRows(sqlmock.NewRows([]string{"work_item_type"}).AddRow("requirement"))

	got, err := webhookEventSpaceID(context.Background(), repository.db, event, scope, payload)
	if err != nil {
		t.Fatalf("webhookEventSpaceID() error = %v", err)
	}
	if got != "" {
		t.Fatalf("spaceID = %q, want empty without a routing snapshot", got)
	}
}

func TestWebhookEventSpaceIDUsesRequirementWorkItemSpaceWithoutDatabaseLookup(t *testing.T) {
	repository, _, cleanup := newWebhookSQLMock(t)
	defer cleanup()

	event := WebhookEventRecord{
		EventType: "work_item.updated",
		ScopeType: "space",
		ScopeID:   "space-requirement",
		Payload: MustJSON(map[string]any{
			"scope": map[string]any{
				"spaceId":       "space-requirement",
				"requirementId": "requirement-1",
				"workItemId":    "work-item-requirement",
			},
			"payload": map[string]any{
				"workItemType": "requirement",
			},
		}),
	}
	scope, payload := webhookEventScopeAndPayload(event)

	got, err := webhookEventSpaceID(context.Background(), repository.db, event, scope, payload)
	if err != nil {
		t.Fatalf("webhookEventSpaceID() error = %v", err)
	}
	if got != "space-requirement" {
		t.Fatalf("spaceID = %q, want space-requirement", got)
	}
}

func TestProjectSubscriptionMatchesRoutingOnlyProjectID(t *testing.T) {
	event := WebhookEventRecord{
		ScopeType: "space",
		ScopeID:   "space-1",
		Payload: MustJSON(map[string]any{
			"scope":   map[string]any{"routingProjectId": "project-1", "spaceId": "space-1"},
			"payload": map[string]any{"spaceId": "space-1"},
		}),
	}
	matched := subscriptionScopeMatchesEnvelopeOnly(WebhookSubscriptionRecord{ScopeType: "project", ScopeID: "project-1"}, event)
	if !matched {
		t.Fatal("project subscription should match routingProjectId without exposing projectId")
	}
}

func TestWebhookEventSpaceIDFallsBackToParentBusinessInfo(t *testing.T) {
	repository, mock, cleanup := newWebhookSQLMock(t)
	defer cleanup()

	event := WebhookEventRecord{
		ScopeType: "global",
		Payload: MustJSON(map[string]any{
			"scope": map[string]any{},
			"payload": map[string]any{
				"primaryBusinessId": "biz-1",
			},
		}),
	}
	scope, payload := webhookEventScopeAndPayload(event)

	mock.ExpectQuery(`SELECT space_id FROM "space_business".*business_id = \$1 AND deleted_at IS NULL.*ORDER BY created_at DESC.*LIMIT \$2`).
		WithArgs("biz-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"space_id"}).AddRow(sql.NullString{}))
	mock.ExpectQuery(`SELECT space_id FROM "parent_business_info".*business_id::text = \$1 OR id::text = \$2.*LIMIT \$3`).
		WithArgs("biz-1", "biz-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"space_id"}).AddRow(sql.NullString{String: "space-2", Valid: true}))

	got, err := webhookEventSpaceID(context.Background(), repository.db, event, scope, payload)
	if err != nil {
		t.Fatalf("webhookEventSpaceID() error = %v", err)
	}
	if got != "space-2" {
		t.Fatalf("spaceID = %q, want space-2", got)
	}
}

func TestSpaceIDQueryRepoBusinessFallsBackToParentBusinessInfo(t *testing.T) {
	repository, mock, cleanup := newWebhookSQLMock(t)
	defer cleanup()

	mock.ExpectQuery(`SELECT space_id FROM "space_business".*business_id = \$1 AND deleted_at IS NULL.*ORDER BY created_at DESC.*LIMIT \$2`).
		WithArgs("biz-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"space_id"}))
	mock.ExpectQuery(`SELECT space_id FROM "parent_business_info".*business_id::text = \$1 OR id::text = \$2.*LIMIT \$3`).
		WithArgs("biz-1", "biz-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"space_id"}).AddRow("space-3"))

	got, err := NewSpaceIDQueryRepo(repository.db).GetSpaceIDByBusinessID(context.Background(), "biz-1")
	if err != nil {
		t.Fatalf("GetSpaceIDByBusinessID() error = %v", err)
	}
	if got != "space-3" {
		t.Fatalf("spaceID = %q, want space-3", got)
	}
}

func TestCleanupRetentionDeletesAttemptsOnly(t *testing.T) {
	repository, mock, cleanup := newWebhookSQLMock(t)
	defer cleanup()

	mock.ExpectBegin()
	mock.ExpectExec(`(?s)DELETE FROM webhook_delivery_attempts.*FROM webhook_delivery_attempts.*LIMIT \$2`).
		WithArgs(sqlmock.AnyArg(), 25).
		WillReturnResult(sqlmock.NewResult(0, 4))
	mock.ExpectExec(`(?s)DELETE FROM webhook_events.*FROM webhook_events.*status = \$1.*LIMIT \$6`).
		WithArgs(WebhookEventDispatched, sqlmock.AnyArg(), WebhookDeliveryPending, WebhookDeliverySending, WebhookDeliveryRetryWait, 25).
		WillReturnResult(sqlmock.NewResult(0, 2))
	mock.ExpectCommit()

	result, err := repository.CleanupRetention(context.Background(), 90, 30, 25)
	if err != nil {
		t.Fatalf("CleanupRetention() error = %v", err)
	}
	if result.DeletedAttempts != 4 || result.DeletedEvents != 2 {
		t.Fatalf("unexpected cleanup result: %#v", result)
	}
}

func TestReplayDeliveryResetsTerminalDeliveryAndResumesSubscription(t *testing.T) {
	repository, mock, cleanup := newWebhookSQLMock(t)
	defer cleanup()

	now := time.Now().UTC()
	deliveryRows := sqlmock.NewRows([]string{
		"id",
		"subscription_id",
		"event_id",
		"event_type",
		"object_type",
		"object_id",
		"status",
		"attempt_count",
		"next_attempt_at",
		"request_hash",
		"response_status",
		"response_body_hash",
		"error_message",
		"trace_id",
		"created_at",
		"updated_at",
	}).AddRow(
		"delivery-1",
		"subscription-1",
		"event-1",
		"task.completed",
		"task",
		"task-1",
		WebhookDeliveryFailedFinal,
		3,
		now,
		"hash",
		500,
		"response-hash",
		"failed",
		"trace-1",
		now,
		now,
	)

	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT * FROM "webhook_deliveries" WHERE id = $1 ORDER BY "webhook_deliveries"."id" LIMIT $2 FOR UPDATE`)).
		WithArgs("delivery-1", 1).
		WillReturnRows(deliveryRows)
	mock.ExpectExec(`UPDATE "webhook_subscriptions".*SET.*"consecutive_failures"=\$1.*"paused_by_system"=\$2.*"paused_reason"=\$3.*"updated_at"=\$4.*WHERE id = \$5`).
		WithArgs(0, false, "", sqlmock.AnyArg(), "subscription-1").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE "webhook_deliveries" SET .*"status"=\$.*"attempt_count"=\$.*"error_message"=\$.*WHERE "id" = \$.*`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	replayed, err := repository.ReplayDelivery(context.Background(), "delivery-1")
	if err != nil {
		t.Fatalf("ReplayDelivery() error = %v", err)
	}
	if replayed.Status != WebhookDeliveryPending || replayed.AttemptCount != 3 || replayed.ErrorMessage != "" {
		t.Fatalf("unexpected replayed delivery: %#v", replayed)
	}
}

func TestCompleteDeliveryAttemptLocksAndAppendsAttempt(t *testing.T) {
	repository, mock, cleanup := newWebhookSQLMock(t)
	defer cleanup()

	now := time.Now().UTC()
	deliveryRows := sqlmock.NewRows([]string{
		"id",
		"subscription_id",
		"event_id",
		"event_type",
		"object_type",
		"object_id",
		"status",
		"attempt_count",
		"next_attempt_at",
		"request_hash",
		"response_status",
		"response_body_hash",
		"error_message",
		"trace_id",
		"created_at",
		"updated_at",
	}).AddRow(
		"delivery-1",
		"subscription-1",
		"event-1",
		"task.completed",
		"task",
		"task-1",
		WebhookDeliverySending,
		1,
		now,
		"old-hash",
		0,
		"",
		"",
		"trace-from-delivery",
		now,
		now,
	)

	mock.ExpectBegin()
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT * FROM "webhook_deliveries" WHERE id = $1 ORDER BY "webhook_deliveries"."id" LIMIT $2 FOR UPDATE`)).
		WithArgs("delivery-1", 1).
		WillReturnRows(deliveryRows)
	mock.ExpectExec(`UPDATE "webhook_deliveries" SET .*"status"=\$.*"attempt_count"=\$.*"request_hash"=\$.*"response_status"=\$.*"response_body_hash"=\$.*WHERE "id" = \$.*`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE "webhook_subscriptions".*SET.*"consecutive_failures"=\$1.*"paused_by_system"=\$2.*"paused_reason"=\$3.*"updated_at"=\$4.*WHERE id = \$5`).
		WithArgs(0, false, "", sqlmock.AnyArg(), "subscription-1").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT COALESCE(MAX(attempt_no), 0) FROM "webhook_delivery_attempts" WHERE delivery_id = $1`)).
		WithArgs("delivery-1").
		WillReturnRows(sqlmock.NewRows([]string{"coalesce"}).AddRow(1))
	mock.ExpectExec(regexp.QuoteMeta(`INSERT INTO "webhook_delivery_attempts"`)+`.*`).
		WithArgs(
			sqlmock.AnyArg(),
			"delivery-1",
			2,
			"request-hash",
			200,
			"response-hash",
			"",
			"trace-from-delivery",
			sqlmock.AnyArg(),
			sqlmock.AnyArg(),
		).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	completed, err := repository.CompleteDeliveryAttempt(context.Background(), CompleteWebhookDeliveryAttemptInput{
		DeliveryID:       "delivery-1",
		RequestHash:      "request-hash",
		ResponseStatus:   200,
		ResponseBodyHash: "response-hash",
		Status:           WebhookDeliverySucceeded,
		StartedAt:        now,
		FinishedAt:       now.Add(time.Second),
	})
	if err != nil {
		t.Fatalf("CompleteDeliveryAttempt() error = %v", err)
	}
	if completed.Status != WebhookDeliverySucceeded || completed.AttemptCount != 2 || completed.TraceID != "trace-from-delivery" {
		t.Fatalf("unexpected completed delivery: %#v", completed)
	}
}

func readTestFile(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(raw)
}

func TestWebhookMigrationsCarryTraceAndGuards(t *testing.T) {
	for _, path := range []string{
		"../../sql/migrations/add_webhook_outbox_and_governance.sql",
		"../../../../scripts/sql/V018__webhooks.sql",
	} {
		t.Run(path, func(t *testing.T) {
			body := readTestFile(t, path)
			required := []string{
				"ALTER TABLE webhook_events ADD COLUMN IF NOT EXISTS trace_id",
				"idx_webhook_events_natural_key",
				"chk_webhook_events_status",
				"chk_webhook_deliveries_status",
				"chk_webhook_subscriptions_payload_mode",
			}
			for _, marker := range required {
				if !strings.Contains(body, marker) {
					t.Fatalf("%s missing %q", path, marker)
				}
			}
		})
	}
}
