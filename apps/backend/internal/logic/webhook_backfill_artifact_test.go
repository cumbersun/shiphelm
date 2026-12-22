package logic

import (
	"context"
	"encoding/json"
	"regexp"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestBackfillArtifactsIncludesStandaloneBugWithBusinessSpace(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer sqlDB.Close()

	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("open gorm: %v", err)
	}

	updatedAt := time.Date(2026, 8, 4, 12, 0, 0, 0, time.UTC)
	columns := []string{
		"id", "task_id", "requirement_node_id", "work_item_id", "storage_object_id",
		"requirement_id", "project_id", "space_id", "space_name", "bug_id", "primary_business_id",
		"file_name", "title", "artifact_type", "format", "mime_type", "size_bytes", "checksum_sha256",
		"status", "updated_at", "object_key", "bucket",
	}
	mock.ExpectQuery(`(?s)` + regexp.QuoteMeta(`FROM task_artifacts a`) + `.*LEFT JOIN work_items wi.*LEFT JOIN bug_work_items bwi.*WHEN b.requirement_id IS NOT NULL THEN bug_requirement_project.space_id.*WHEN b.project_id IS NOT NULL THEN bug_project.space_id.*ELSE COALESCE\(business_scope.space_id::text, parent_business_scope.space_id::text\).*ORDER BY a.updated_at ASC, a.id ASC LIMIT \$1`).
		WithArgs(100).
		WillReturnRows(sqlmock.NewRows(columns).AddRow(
			"artifact-1", "task-1", "", "work-item-1", "storage-1",
			"", nil, "space-business-1", "Business Space", "bug-1", "business-1",
			"root-cause.md", "Root Cause", "FINAL", "markdown", "text/markdown", int64(42), "checksum-1",
			"active", updatedAt, "artifacts/space-business-1/root-cause.md", "bucket-1",
		))

	webhookRepo := &fakeWebhookRepo{}
	logic := NewWebhookLogic(context.Background(), &svc.ServiceContext{
		DefaultDB:   gormDB,
		WebhookRepo: webhookRepo,
	})
	count, err := logic.backfillArtifacts(types.WebhookScope{Type: "global"}, types.WebhookScope{Type: "global"}, 100)
	if err != nil {
		t.Fatalf("backfill standalone Bug artifact: %v", err)
	}
	if count != 1 || len(webhookRepo.events) != 1 {
		t.Fatalf("backfill count=%d events=%d, want 1/1", count, len(webhookRepo.events))
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}

	event := webhookRepo.events[0]
	if event.ScopeType != "space" || event.ScopeID != "space-business-1" || event.Lane != webhookBackfillLane {
		t.Fatalf("unexpected event route: scope=%s/%s lane=%s", event.ScopeType, event.ScopeID, event.Lane)
	}
	var envelope struct {
		Scope   map[string]any `json:"scope"`
		Payload map[string]any `json:"payload"`
	}
	if err := json.Unmarshal(event.Payload, &envelope); err != nil {
		t.Fatalf("decode artifact backfill event: %v", err)
	}
	if envelope.Scope["bugId"] != "bug-1" || envelope.Scope["spaceId"] != "space-business-1" {
		t.Fatalf("unexpected event scope: %#v", envelope.Scope)
	}
	if envelope.Payload["bugId"] != "bug-1" || envelope.Payload["targetId"] != "bug-1" {
		t.Fatalf("unexpected Bug target: %#v", envelope.Payload)
	}
	if envelope.Payload["artifactType"] != "FINAL" || envelope.Payload["contextIntent"] != "adopt" || envelope.Payload["replaceExisting"] != true {
		t.Fatalf("unexpected final artifact context: %#v", envelope.Payload)
	}
	metadata, _ := envelope.Payload["metadata"].(map[string]any)
	if metadata["codriveBusinessId"] != "business-1" || metadata["codriveArtifactId"] != "artifact-1" {
		t.Fatalf("unexpected artifact metadata: %#v", metadata)
	}
}

func TestBackfillArtifactsRoutesRequirementWorkItemWithoutTaskRequirement(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer sqlDB.Close()

	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("open gorm: %v", err)
	}

	updatedAt := time.Date(2026, 8, 5, 7, 0, 0, 0, time.UTC)
	columns := []string{
		"id", "task_id", "requirement_node_id", "work_item_id", "storage_object_id",
		"requirement_id", "project_id", "space_id", "space_name", "bug_id", "primary_business_id",
		"file_name", "title", "artifact_type", "format", "mime_type", "size_bytes", "checksum_sha256",
		"status", "updated_at", "object_key", "bucket",
	}
	typedRequirementJoin := regexp.QuoteMeta(`LEFT JOIN requirements task_requirement ON task_requirement.id::text = COALESCE(t.requirement_id::text, CASE WHEN LOWER(BTRIM(COALESCE(wi.work_item_type, ''))) <> 'bug' THEN wi.requirement_id::text END)`)
	typedRequirementSelect := regexp.QuoteMeta(`ELSE COALESCE(t.requirement_id::text, wi.requirement_id::text, '') END AS requirement_id`)
	mock.ExpectQuery(`(?s)` + typedRequirementSelect + `.*` + regexp.QuoteMeta(`FROM task_artifacts a`) + `.*` + typedRequirementJoin + `.*ORDER BY a.updated_at ASC, a.id ASC LIMIT \$1`).
		WithArgs(100).
		WillReturnRows(sqlmock.NewRows(columns).AddRow(
			"artifact-requirement", "task-requirement", "node-1", "work-item-requirement", "storage-requirement",
			"requirement-1", "project-1", "space-requirement", "Requirement Space", "", nil,
			"requirement.md", "Requirement Result", "FINAL", "markdown", "text/markdown", int64(48), "checksum-requirement",
			"active", updatedAt, "artifacts/space-requirement/requirement.md", "bucket-1",
		))

	webhookRepo := &fakeWebhookRepo{}
	logic := NewWebhookLogic(context.Background(), &svc.ServiceContext{
		DefaultDB:   gormDB,
		WebhookRepo: webhookRepo,
	})
	count, err := logic.backfillArtifacts(types.WebhookScope{Type: "global"}, types.WebhookScope{Type: "global"}, 100)
	if err != nil {
		t.Fatalf("backfill requirement WorkItem artifact: %v", err)
	}
	if count != 1 || len(webhookRepo.events) != 1 {
		t.Fatalf("backfill count=%d events=%d, want 1/1", count, len(webhookRepo.events))
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}

	event := webhookRepo.events[0]
	if event.ScopeType != "space" || event.ScopeID != "space-requirement" {
		t.Fatalf("requirement artifact route=%s/%s, want space/space-requirement", event.ScopeType, event.ScopeID)
	}
	var envelope struct {
		Scope   map[string]any `json:"scope"`
		Payload map[string]any `json:"payload"`
	}
	if err := json.Unmarshal(event.Payload, &envelope); err != nil {
		t.Fatalf("decode requirement artifact event: %v", err)
	}
	if envelope.Scope["bugId"] != "" || envelope.Scope["requirementId"] != "requirement-1" {
		t.Fatalf("unexpected requirement artifact scope: %#v", envelope.Scope)
	}
	if envelope.Payload["bugId"] != "" || envelope.Payload["targetId"] != "work-item-requirement" {
		t.Fatalf("unexpected requirement WorkItem target: %#v", envelope.Payload)
	}
}

func TestBackfillTasksRoutesBugAndRequirementWorkItemsByTheirOwnType(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer sqlDB.Close()

	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("open gorm: %v", err)
	}

	updatedAt := time.Date(2026, 8, 5, 6, 0, 0, 0, time.UTC)
	columns := []string{
		"id", "task_no", "requirement_id", "requirement_node_id", "work_item_id",
		"project_id", "space_id", "space_name", "bug_id", "result_summary", "status", "updated_at",
	}
	mock.ExpectQuery(`(?s)` + regexp.QuoteMeta(`FROM requirement_tasks t`) + `.*LEFT JOIN work_items wi.*LOWER\(BTRIM\(COALESCE\(wi\.work_item_type, ''\)\)\) = 'bug'.*WHEN b\.requirement_id IS NOT NULL THEN bug_requirement_project\.space_id.*ELSE task_project\.space_id.*ORDER BY t\.updated_at ASC, t\.id ASC LIMIT \$1`).
		WithArgs(100).
		WillReturnRows(sqlmock.NewRows(columns).
			AddRow("task-bug", "TASK-BUG", "", "", "work-item-bug", nil, "space-bug", "Bug Space", "bug-1", `{"summary":"fixed"}`, "success", updatedAt).
			AddRow("task-requirement", "TASK-REQ", "requirement-1", "node-1", "work-item-requirement", "project-1", "space-requirement", "Requirement Space", "", `{"summary":"done"}`, "success", updatedAt))

	webhookRepo := &fakeWebhookRepo{}
	logic := NewWebhookLogic(context.Background(), &svc.ServiceContext{
		DefaultDB:   gormDB,
		WebhookRepo: webhookRepo,
	})
	count, err := logic.backfillTasks(types.WebhookScope{Type: "global"}, types.WebhookScope{Type: "global"}, 100)
	if err != nil {
		t.Fatalf("backfill typed WorkItem tasks: %v", err)
	}
	if count != 2 || len(webhookRepo.events) != 2 {
		t.Fatalf("backfill count=%d events=%d, want 2/2", count, len(webhookRepo.events))
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}

	if webhookRepo.events[0].ScopeType != "space" || webhookRepo.events[0].ScopeID != "space-bug" {
		t.Fatalf("Bug task route=%s/%s, want space/space-bug", webhookRepo.events[0].ScopeType, webhookRepo.events[0].ScopeID)
	}
	if webhookRepo.events[1].ScopeType != "space" || webhookRepo.events[1].ScopeID != "space-requirement" {
		t.Fatalf("requirement task route=%s/%s, want space/space-requirement", webhookRepo.events[1].ScopeType, webhookRepo.events[1].ScopeID)
	}
	var bugEnvelope struct {
		Scope map[string]any `json:"scope"`
	}
	if err := json.Unmarshal(webhookRepo.events[0].Payload, &bugEnvelope); err != nil {
		t.Fatalf("decode Bug task event: %v", err)
	}
	if bugEnvelope.Scope["bugId"] != "bug-1" || bugEnvelope.Scope["requirementId"] != "" {
		t.Fatalf("unexpected Bug task scope: %#v", bugEnvelope.Scope)
	}
	var requirementEnvelope struct {
		Scope map[string]any `json:"scope"`
	}
	if err := json.Unmarshal(webhookRepo.events[1].Payload, &requirementEnvelope); err != nil {
		t.Fatalf("decode requirement task event: %v", err)
	}
	if requirementEnvelope.Scope["bugId"] != "" || requirementEnvelope.Scope["requirementId"] != "requirement-1" {
		t.Fatalf("unexpected requirement task scope: %#v", requirementEnvelope.Scope)
	}
}
