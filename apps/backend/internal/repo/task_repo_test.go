package repo

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestMapRequirementTaskToTask_UsesModelFields(t *testing.T) {
	finishedAt := time.Date(2026, 4, 7, 9, 0, 0, 0, time.UTC)
	startedAt := time.Date(2026, 4, 7, 8, 30, 0, 0, time.UTC)
	task, err := mapRequirementTaskToTask(
		&model.RequirementTasks{
			Id:                "task-id",
			RequirementNodeId: sql.NullString{String: "node-id", Valid: true},
			SkillId:           sql.NullString{String: "skill-id", Valid: true},
			Prompt:            "task prompt",
			InputPayload:      `{"expected_output":"md file"}`,
			ResultSummary:     `{"summary":"brief","result_text":"final answer"}`,
			Status:            "success",
			StartedAt:         sql.NullTime{Time: startedAt, Valid: true},
			FinishedAt:        sql.NullTime{Time: finishedAt, Valid: true},
			Extra:             `{"lifecycle":{"cardId":"V3","nexusContext":{"provider":"Codrive","externalId":"task-id","fallbackExternalIds":["node-id","req-id"],"mode":"standard"}},"opened_at":"2026-04-07T08:00:00Z","workspace_hint":"repo-a","metadata":{"token_usage":321}}`,
		},
		&model.Requirements{
			Id:          "req-id",
			Title:       "需求标题",
			Description: "需求描述",
		},
		&model.RequirementNodes{
			Id:             "node-id",
			Extra:          `{"lifecycle":{"skillIds":["skill-id","skill-2"]}}`,
			PromptTemplate: sql.NullString{String: "node template", Valid: true},
		},
		&model.Skills{
			Id:                    "skill-id",
			SkillKey:              "skill-demo",
			Name:                  "demo-skill",
			DisplayName:           sql.NullString{String: "Demo Skill", Valid: true},
			DefaultPromptTemplate: sql.NullString{String: "skill template", Valid: true},
		},
		[]types.TaskSkillSummary{
			{ID: "skill-id", Name: "demo-skill", SkillKey: "skill-demo"},
			{ID: "skill-2", Name: "extra-skill", SkillKey: "extra-demo"},
		},
		[]*model.RequirementAssets{
			{
				Id:         "asset-1",
				Title:      "brief.txt",
				MimeType:   sql.NullString{String: "text/plain", Valid: true},
				StorageUrl: sql.NullString{String: "https://example.com/brief.txt", Valid: true},
			},
		},
	)
	if err != nil {
		t.Fatalf("map requirement task: %v", err)
	}

	if task.ID != "task-id" {
		t.Fatalf("expected id task-id, got %q", task.ID)
	}
	if task.RequirementID != "req-id" {
		t.Fatalf("expected requirement id req-id, got %q", task.RequirementID)
	}
	if task.RequirementNodeID != "node-id" {
		t.Fatalf("expected requirement node id node-id, got %q", task.RequirementNodeID)
	}
	if task.CardID != "V3" {
		t.Fatalf("expected card id V3, got %q", task.CardID)
	}
	if task.Status != "completed" {
		t.Fatalf("expected status completed, got %q", task.Status)
	}
	if task.RequirementTitle != "需求标题" {
		t.Fatalf("expected requirement title 需求标题, got %q", task.RequirementTitle)
	}
	if task.RequirementDescription != "需求描述" {
		t.Fatalf("expected requirement description 需求描述, got %q", task.RequirementDescription)
	}
	if task.SkillKey != "skill-demo" {
		t.Fatalf("expected skill key skill-demo, got %q", task.SkillKey)
	}
	if task.SkillName != "demo-skill" {
		t.Fatalf("expected skill name demo-skill, got %q", task.SkillName)
	}
	if task.SkillDisplayName != "Demo Skill" {
		t.Fatalf("expected skill display name Demo Skill, got %q", task.SkillDisplayName)
	}
	if len(task.SkillIDs) != 2 || task.SkillIDs[0] != "skill-id" || task.SkillIDs[1] != "skill-2" {
		t.Fatalf("unexpected skill ids: %#v", task.SkillIDs)
	}
	if len(task.Skills) != 2 || task.Skills[0].SkillKey != "skill-demo" || task.Skills[1].ID != "skill-2" {
		t.Fatalf("unexpected skills: %#v", task.Skills)
	}
	if task.PromptTemplate != "node template" {
		t.Fatalf("expected node prompt template, got %q", task.PromptTemplate)
	}
	if task.ExpectedOutput != "md file" {
		t.Fatalf("expected expected_output from payload, got %q", task.ExpectedOutput)
	}
	if task.ResultText != "final answer" {
		t.Fatalf("expected result_text from summary, got %q", task.ResultText)
	}
	if task.WorkspaceHint != "repo-a" {
		t.Fatalf("expected workspace hint repo-a, got %q", task.WorkspaceHint)
	}
	if task.Metadata["token_usage"] != float64(321) {
		t.Fatalf("expected metadata token_usage 321, got %#v", task.Metadata["token_usage"])
	}
	if task.NexusContext == nil {
		t.Fatal("expected nexus context")
	}
	if task.NexusContext.Provider != "Codrive" || task.NexusContext.ExternalID != "task-id" {
		t.Fatalf("unexpected nexus context: %#v", task.NexusContext)
	}
	if len(task.NexusContext.FallbackExternalIDs) != 2 || task.NexusContext.FallbackExternalIDs[0] != "node-id" || task.NexusContext.FallbackExternalIDs[1] != "req-id" {
		t.Fatalf("unexpected fallback ids: %#v", task.NexusContext.FallbackExternalIDs)
	}
	if len(task.Attachments) != 1 {
		t.Fatalf("expected 1 attachment, got %d", len(task.Attachments))
	}
	wantOpened := time.Date(2026, 4, 7, 8, 0, 0, 0, time.UTC).Unix()
	if task.OpenedAt != wantOpened {
		t.Fatalf("expected OpenedAt %d, got %d", wantOpened, task.OpenedAt)
	}
	if task.StartedAt != startedAt.UTC().Unix() {
		t.Fatalf("expected StartedAt %d, got %d", startedAt.UTC().Unix(), task.StartedAt)
	}
	if task.CompletedAt != finishedAt.UTC().Unix() {
		t.Fatalf("expected CompletedAt %d, got %d", finishedAt.UTC().Unix(), task.CompletedAt)
	}
}

func TestMapRequirementTaskToTask_ExposesNexusContext(t *testing.T) {
	t.Parallel()

	task, err := mapRequirementTaskToTask(
		&model.RequirementTasks{
			Id:                "task-id",
			RequirementNodeId: sql.NullString{String: "node-id", Valid: true},
			InputPayload:      `{"nexus_context":{"provider":"codrive","external_id":"task-id","fallback_external_ids":["node-id","req-id"],"mode":"standard","query_hints":{"requirementTitle":"需求标题","skillKey":"prd-lite"}}}`,
			ResultSummary:     `{}`,
			GeneratedMaterial: `[]`,
			Status:            "pending",
			Extra:             `{"lifecycle":{"cardId":"P1"}}`,
		},
		&model.Requirements{
			Id:    "req-id",
			Title: "需求标题",
		},
		&model.RequirementNodes{},
		nil,
		nil,
		nil,
	)
	if err != nil {
		t.Fatalf("map requirement task: %v", err)
	}
	if task.NexusContext == nil {
		t.Fatal("expected nexus context")
	}
	if task.NexusContext.ExternalID != "task-id" {
		t.Fatalf("unexpected nexus context: %#v", task.NexusContext)
	}
	if task.NexusContext.QueryHints["skillKey"] != "prd-lite" {
		t.Fatalf("unexpected query hints: %#v", task.NexusContext.QueryHints)
	}
}

func TestQueryTaskBusinessContextResolvesWorkItemLineage(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	defer sqlDB.Close()
	conn := sqladapter.ModelConnFromDB(sqlDB)
	repo := &ModelTaskRepository{conn: conn}

	mock.ExpectQuery(`select\s+t\.id::text as task_id,`).
		WithArgs("task-1").
		WillReturnRows(sqlmock.NewRows([]string{
			"task_id",
			"work_item_id",
			"requirement_id",
			"requirement_node_id",
			"owner_type",
			"owner_id",
			"project_id",
			"space_id",
			"space_name",
		}).AddRow("task-1", "wi-1", "req-1", "node-1", "requirement", "req-1", "project-1", "space-1", "Delivery Space"))

	ctx, err := repo.queryTaskBusinessContext(context.Background(), "task-1")
	if err != nil {
		t.Fatalf("query business context: %v", err)
	}
	if ctx == nil {
		t.Fatal("expected business context")
	}
	if ctx.PrimaryObjectType != "work_item" || ctx.PrimaryObjectID != "wi-1" {
		t.Fatalf("unexpected primary object: %#v", ctx)
	}
	if ctx.BugID != "" || ctx.RequirementID != "req-1" || ctx.RequirementNodeID != "node-1" || ctx.ProjectID != "project-1" || ctx.SpaceID != "space-1" {
		t.Fatalf("unexpected resolved ids: %#v", ctx)
	}
	if !taskBusinessRelationExists(ctx, "work_item", "wi-1", "belongs_to", "requirement", "req-1") {
		t.Fatalf("missing work_item -> requirement relation: %#v", ctx.Relations)
	}
	if !taskBusinessRelationExists(ctx, "project", "project-1", "belongs_to", "space", "space-1") {
		t.Fatalf("missing project -> space relation: %#v", ctx.Relations)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestQueryTaskBusinessContextResolvesMissionOwner(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	defer sqlDB.Close()
	conn := sqladapter.ModelConnFromDB(sqlDB)
	repo := &ModelTaskRepository{conn: conn}

	mock.ExpectQuery(`select\s+t\.id::text as task_id,`).
		WithArgs("task-m1").
		WillReturnRows(sqlmock.NewRows([]string{
			"task_id",
			"work_item_id",
			"requirement_id",
			"requirement_node_id",
			"owner_type",
			"owner_id",
			"project_id",
			"space_id",
			"space_name",
		}).AddRow("task-m1", "", "", "", "mission", "mission-1", "", "space-2", "Mission Space"))

	ctx, err := repo.queryTaskBusinessContext(context.Background(), "task-m1")
	if err != nil {
		t.Fatalf("query mission business context: %v", err)
	}
	if ctx == nil {
		t.Fatal("expected mission business context")
	}
	if ctx.PrimaryObjectType != "mission" || ctx.PrimaryObjectID != "mission-1" {
		t.Fatalf("unexpected mission primary object: %#v", ctx)
	}
	if !taskBusinessRelationExists(ctx, "task", "task-m1", "runs_on", "mission", "mission-1") {
		t.Fatalf("missing task -> mission relation: %#v", ctx.Relations)
	}
	if !taskBusinessRelationExists(ctx, "mission", "mission-1", "belongs_to", "space", "space-2") {
		t.Fatalf("missing mission -> space relation: %#v", ctx.Relations)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func taskBusinessRelationExists(ctx *types.TaskBusinessContext, sourceType, sourceID, relationType, targetType, targetID string) bool {
	if ctx == nil {
		return false
	}
	for _, relation := range ctx.Relations {
		if relation.SourceType == sourceType && relation.SourceID == sourceID && relation.Type == relationType && relation.TargetType == targetType && relation.TargetID == targetID {
			return true
		}
	}
	return false
}

func TestBuildTaskWebhookEventRecord_IncludesScopeMetadataAndArtifacts(t *testing.T) {
	record, err := buildTaskWebhookEventRecord(types.Task{
		ID:                "task-1",
		RequirementID:     "req-1",
		RequirementNodeID: "node-1",
		WorkItemID:        "wi-1",
		SkillDisplayName:  "PRD Lite",
		SkillKey:          "prd-lite",
		SkillIDs:          []string{"skill-1"},
		ResultText:        "final answer",
		Summary:           "done",
		Status:            "completed",
		UpdatedAt:         123,
		CompletedAt:       456,
		NexusContext: &types.TaskNexusContext{
			Provider:   "Codrive",
			ExternalID: "task-1",
			Mode:       "snapshot",
		},
		Attachments: []types.TaskAttachment{
			{ID: "artifact-1"},
			{ID: " "},
			{ID: "artifact-2"},
		},
	}, "project-1", "space-1", "Space One", "task.completed")
	if err != nil {
		t.Fatalf("build task event: %v", err)
	}
	if record.EventType != "task.completed" || record.AggregateType != "task" || record.AggregateID != "task-1" {
		t.Fatalf("unexpected record: %#v", record)
	}
	if record.AggregateVersion <= 123 {
		t.Fatalf("AggregateVersion = %d, want normalized version above 123", record.AggregateVersion)
	}
	if record.ScopeType != "space" || record.ScopeID != "space-1" {
		t.Fatalf("unexpected scope %s/%s", record.ScopeType, record.ScopeID)
	}
	var envelope map[string]any
	if err := json.Unmarshal(record.Payload, &envelope); err != nil {
		t.Fatalf("unmarshal payload: %v", err)
	}
	scope := envelope["scope"].(map[string]any)
	if scope["projectId"] != "project-1" || scope["requirementId"] != "req-1" || scope["nodeId"] != "node-1" || scope["taskId"] != "task-1" || scope["workItemId"] != "wi-1" {
		t.Fatalf("unexpected scope: %#v", scope)
	}
	for _, field := range []string{"businessId", "businessLineId", "businessIds"} {
		if _, ok := scope[field]; ok {
			t.Fatalf("task event unexpectedly contains business field %q in scope: %#v", field, scope)
		}
	}
	payload := envelope["payload"].(map[string]any)
	artifactIDs := payload["artifactIds"].([]any)
	if len(artifactIDs) != 2 || artifactIDs[0] != "artifact-1" || artifactIDs[1] != "artifact-2" {
		t.Fatalf("unexpected artifact ids: %#v", artifactIDs)
	}
	if payload["resultText"] != nil || payload["resultTextHash"] == "" || payload["resultSummary"] != "done" || payload["skillKey"] != "prd-lite" {
		t.Fatalf("task completion snapshot missing result/skill fields: %#v", payload)
	}
	if payload["completedAt"] != float64(456) {
		t.Fatalf("completedAt = %#v, want 456", payload["completedAt"])
	}
	if payload["nexusContext"] != nil || payload["generatedMaterial"] != nil {
		t.Fatalf("task completion snapshot should not expose raw context/material: %#v", payload)
	}
	metadata := payload["metadata"].(map[string]any)
	if metadata["codriveProjectId"] != "project-1" || metadata["codriveTaskId"] != "task-1" || metadata["codriveWorkItemId"] != "wi-1" {
		t.Fatalf("unexpected metadata: %#v", metadata)
	}
	for _, field := range []string{"businessId", "businessLineId", "businessIds", "codriveBusinessId", "codriveBusinessIds"} {
		if _, ok := payload[field]; ok {
			t.Fatalf("task event unexpectedly contains business field %q in payload: %#v", field, payload)
		}
		if _, ok := metadata[field]; ok {
			t.Fatalf("task event unexpectedly contains business field %q in metadata: %#v", field, metadata)
		}
	}
}

func TestBuildTaskWebhookEventRecordUsesSpaceScopeWithoutDirectProject(t *testing.T) {
	record, err := buildTaskWebhookEventRecord(types.Task{
		ID:         "task-bug",
		WorkItemID: "work-item-bug",
		Status:     "completed",
		UpdatedAt:  123,
	}, "", "space-bug", "Bug Space", "task.completed")
	if err != nil {
		t.Fatalf("build Bug task event: %v", err)
	}
	if record.ScopeType != "space" || record.ScopeID != "space-bug" {
		t.Fatalf("scope = %s/%s, want space/space-bug", record.ScopeType, record.ScopeID)
	}
}

func TestInsertTaskWebhookEventStandaloneBugUsesBusinessSpace(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	defer sqlDB.Close()
	conn := sqladapter.ModelConnFromDB(sqlDB)

	expectWebhookWorkItemIdentity(mock, "work-item-bug", "bug", "", "")
	mock.ExpectQuery(`(?s)select b\.id::text as bug_id.*case.*when b\.requirement_id is not null.*when b\.project_id is not null.*else coalesce\(business_space\.id::text, parent_business_space\.id::text, ''\).*from bugs b.*where bwi\.work_item_id = \$1`).
		WithArgs("work-item-bug").
		WillReturnRows(sqlmock.NewRows([]string{"bug_id", "project_id", "requirement_id", "space_id", "space_name"}).
			AddRow("bug-1", "", "", "space-bug", "Bug Space"))
	mock.ExpectExec(`insert into webhook_events`).
		WillReturnResult(sqlmock.NewResult(1, 1))

	err = insertTaskWebhookEvent(context.Background(), conn, types.Task{
		ID:         "task-bug",
		WorkItemID: "work-item-bug",
		Status:     "completed",
		UpdatedAt:  123,
	}, "", "task.completed")
	if err != nil {
		t.Fatalf("insert standalone Bug task event: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestInsertTaskWebhookEventRequirementWorkItemPreservesTaskOwnership(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	defer sqlDB.Close()
	conn := sqladapter.ModelConnFromDB(sqlDB)

	mock.ExpectQuery(`select s\.id as space_id, s\.name as space_name from projects p join spaces s on s\.id = p\.space_id where p\.id = \$1 and p\.deleted_at is null`).
		WithArgs("project-task").
		WillReturnRows(sqlmock.NewRows([]string{"space_id", "space_name"}).AddRow("space-task", "Task Space"))
	expectWebhookWorkItemIdentity(mock, "work-item-moved", "requirement", "requirement-current", "node-current")
	expectWebhookRequirementContext(mock, "requirement-current", "project-current", "space-current", "Current Space")
	mock.ExpectExec(`insert into webhook_events`).
		WithArgs(
			sqlmock.AnyArg(), "task.completed", "task", "task-owned", "task", "task-owned", sqlmock.AnyArg(),
			"space", "space-task", taskWebhookOwnershipPayloadMatcher{
				projectID:     "project-task",
				requirementID: "requirement-task",
				nodeID:        "node-task",
				spaceID:       "space-task",
			},
			sqlmock.AnyArg(), "", "pending", "default", sqlmock.AnyArg(), sqlmock.AnyArg(), "", sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
		).
		WillReturnResult(sqlmock.NewResult(1, 1))

	err = insertTaskWebhookEvent(context.Background(), conn, types.Task{
		ID:                "task-owned",
		RequirementID:     "requirement-task",
		RequirementNodeID: "node-task",
		WorkItemID:        "work-item-moved",
		Status:            "completed",
		UpdatedAt:         123,
	}, "project-task", "task.completed")
	if err != nil {
		t.Fatalf("insert requirement task webhook event: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

type taskWebhookOwnershipPayloadMatcher struct {
	projectID     string
	requirementID string
	nodeID        string
	spaceID       string
}

func (m taskWebhookOwnershipPayloadMatcher) Match(value driver.Value) bool {
	var raw []byte
	switch typed := value.(type) {
	case string:
		raw = []byte(typed)
	case []byte:
		raw = typed
	default:
		return false
	}
	var envelope struct {
		Scope   map[string]any `json:"scope"`
		Payload map[string]any `json:"payload"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return false
	}
	return envelope.Scope["projectId"] == m.projectID &&
		envelope.Scope["requirementId"] == m.requirementID &&
		envelope.Scope["nodeId"] == m.nodeID &&
		envelope.Scope["spaceId"] == m.spaceID &&
		envelope.Payload["requirementId"] == m.requirementID &&
		envelope.Payload["nodeId"] == m.nodeID &&
		envelope.Payload["spaceId"] == m.spaceID
}

func TestCompleteStandaloneBugEmitsFinalArtifactAndTaskWebhooks(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	defer sqlDB.Close()
	conn := sqladapter.ModelConnFromDB(sqlDB)
	now := time.Date(2026, 8, 5, 3, 0, 0, 0, time.UTC)
	taskColumns := []string{
		"id", "task_no", "requirement_id", "requirement_node_id", "skill_id", "triggered_by_user_id",
		"task_type", "prompt", "input_payload", "result_summary", "generated_material", "status", "trigger_source",
		"external_run_id", "started_at", "finished_at", "duration_ms", "error_message", "created_at", "updated_at",
		"created_by", "updated_by", "deleted_at", "extra", "assignee_user_id", "work_item_id",
	}
	bugContextRows := func() *sqlmock.Rows {
		return sqlmock.NewRows([]string{"bug_id", "project_id", "requirement_id", "space_id", "space_name"}).
			AddRow("bug-standalone", "", "", "space-standalone", "Standalone Space")
	}

	mock.ExpectBegin()
	mock.ExpectQuery(`(?s)select .* from "public"\."requirement_tasks" where id = \$1 limit 1`).
		WithArgs("task-standalone").
		WillReturnRows(sqlmock.NewRows(taskColumns).AddRow(
			"task-standalone", "TASK-1", nil, nil, nil, nil,
			"bug", "", "{}", "{}", "[]", "running", "agent",
			nil, nil, nil, nil, nil, now, now,
			nil, nil, nil, "{}", nil, "work-item-standalone",
		))
	mock.ExpectQuery(`select id, status, completed_at from work_items where id = \$1 and deleted_at is null for update`).
		WithArgs("work-item-standalone").
		WillReturnRows(sqlmock.NewRows([]string{"id", "status", "completed_at"}).AddRow("work-item-standalone", "in_progress", nil))
	mock.ExpectExec(`(?s)update "public"\."requirement_tasks".*where id = \$1`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`update work_items set status = \$2, completed_at = \$3 where id = \$1 and deleted_at is null`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	// Submitted draft artifact is promoted to FINAL before canonical typed
	// WorkItem routing.
	mock.ExpectQuery(`(?s)select ta\.id.*from "public"\."task_artifacts" ta.*where ta\.id in \(\$1\).*ta\.status = 'ACTIVE'`).
		WithArgs("artifact-final").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "task_id", "requirement_node_id", "storage_object_id", "format", "mime_type",
			"file_name", "title", "size_bytes", "checksum_sha256", "status", "created_at", "updated_at",
			"created_by", "updated_by", "deleted_at", "extra", "work_item_id", "artifact_type", "artifact_kind", "source_url", "object_key", "bucket",
		}).AddRow(
			"artifact-final", "task-standalone", "", "storage-final", "markdown", "text/markdown",
			"root-cause.md", "Root Cause", int64(128), "checksum", "ACTIVE", now, now,
			nil, nil, nil, "{}", "work-item-standalone", "DRAFT", "FILE", nil, "artifacts/root-cause.md", "bucket-1",
		))
	mock.ExpectExec(`(?s)update "public"\."task_artifacts".*set artifact_type = \$2`).
		WithArgs("artifact-final", "FINAL", "").
		WillReturnResult(sqlmock.NewResult(0, 1))
	expectWebhookWorkItemIdentity(mock, "work-item-standalone", "bug", "", "")
	mock.ExpectQuery(`(?s)select b\.id::text as bug_id.*from bugs b.*where bwi\.work_item_id = \$1`).
		WithArgs("work-item-standalone").
		WillReturnRows(bugContextRows())
	expectNextArtifactWebhookEventSequence(mock, 1)
	expectNoExistingArtifactWebhookEvent(mock)
	mock.ExpectExec(`(?s)insert into webhook_events`).
		WillReturnResult(sqlmock.NewResult(1, 1))
	// Task completion event resolves the typed WorkItem independently in the same tx.
	expectWebhookWorkItemIdentity(mock, "work-item-standalone", "bug", "", "")
	mock.ExpectQuery(`(?s)select b\.id::text as bug_id.*from bugs b.*where bwi\.work_item_id = \$1`).
		WithArgs("work-item-standalone").
		WillReturnRows(bugContextRows())
	mock.ExpectExec(`(?s)insert into webhook_events`).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	repository := &ModelTaskRepository{
		conn:              conn,
		requirementTasks:  model.NewRequirementTasksModel(conn),
		requirements:      model.NewRequirementsModel(conn),
		requirementPhases: model.NewRequirementPhasesModel(conn),
		requirementNodes:  model.NewRequirementNodesModel(conn),
		skills:            model.NewSkillsModel(conn),
		documents:         model.NewDocumentsModel(conn),
		documentHistories: model.NewDocumentHistoriesModel(conn),
		requirementAssets: model.NewRequirementAssetsModel(conn),
		contextSync:       &contextSyncDispatcherFake{},
	}
	completed, err := repository.Complete(context.Background(), "task-standalone", "done", "summary", []string{"artifact-final"}, nil)
	if err != nil {
		t.Fatalf("Complete() error = %v", err)
	}
	if completed.ID != "task-standalone" || completed.WorkItemID != "" || completed.Status != "success" || len(completed.Attachments) != 0 {
		t.Fatalf("completed task = %#v", completed)
	}
	dispatcher := repository.contextSync.(*contextSyncDispatcherFake)
	if len(dispatcher.calls) != 1 || dispatcher.calls[0].ObjectType != "task_artifact" || dispatcher.calls[0].ObjectID != "artifact-final" {
		t.Fatalf("Context sync calls = %#v", dispatcher.calls)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestResolveWebhookWorkItemContextBugUsesRequirementBeforeProjectAndBusiness(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	defer sqlDB.Close()
	conn := sqladapter.ModelConnFromDB(sqlDB)

	expectWebhookWorkItemIdentity(mock, "work-item-conflict", "bug", "", "")
	mock.ExpectQuery(`(?s)select b\.id::text as bug_id.*case.*when b\.requirement_id is not null then coalesce\(requirement_space\.id::text, ''\).*when b\.project_id is not null then coalesce\(project_space\.id::text, ''\).*else coalesce\(business_space\.id::text, parent_business_space\.id::text, ''\).*from bugs b.*where bwi\.work_item_id = \$1`).
		WithArgs("work-item-conflict").
		WillReturnRows(sqlmock.NewRows([]string{"bug_id", "project_id", "requirement_id", "space_id", "space_name"}).
			AddRow("bug-1", "project-1", "requirement-1", "space-requirement", "Requirement Space"))

	got, ok, err := resolveWebhookWorkItemContext(context.Background(), conn, "work-item-conflict")
	if err != nil {
		t.Fatalf("resolveWebhookWorkItemContext() error = %v", err)
	}
	if !ok || got.WorkItemType != "bug" || got.BugID != "bug-1" || got.SpaceID != "space-requirement" || got.ProjectID != "project-1" || got.RequirementID != "requirement-1" {
		t.Fatalf("context = %#v, ok=%v", got, ok)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestResolveWebhookWorkItemContextRoutesRequirementWorkItemWithoutBugLookup(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	defer sqlDB.Close()
	conn := sqladapter.ModelConnFromDB(sqlDB)

	expectWebhookWorkItemIdentity(mock, "work-item-requirement", "requirement", "requirement-1", "node-1")
	expectWebhookRequirementContext(mock, "requirement-1", "project-1", "space-1", "Requirement Space")

	got, ok, err := resolveWebhookWorkItemContext(context.Background(), conn, "work-item-requirement")
	if err != nil {
		t.Fatalf("resolveWebhookWorkItemContext() error = %v", err)
	}
	if !ok || got.WorkItemType != "requirement" || got.BugID != "" || got.RequirementID != "requirement-1" || got.NodeID != "node-1" || got.ProjectID != "project-1" || got.SpaceID != "space-1" {
		t.Fatalf("requirement WorkItem context = %#v, ok=%v", got, ok)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestCompleteRequirementWorkItemEmitsTaskWebhookWithoutChangingLegacyReturnShape(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	defer sqlDB.Close()
	conn := sqladapter.ModelConnFromDB(sqlDB)
	now := time.Date(2026, 8, 5, 4, 0, 0, 0, time.UTC)
	taskColumns := []string{
		"id", "task_no", "requirement_id", "requirement_node_id", "skill_id", "triggered_by_user_id",
		"task_type", "prompt", "input_payload", "result_summary", "generated_material", "status", "trigger_source",
		"external_run_id", "started_at", "finished_at", "duration_ms", "error_message", "created_at", "updated_at",
		"created_by", "updated_by", "deleted_at", "extra", "assignee_user_id", "work_item_id",
	}

	mock.ExpectBegin()
	mock.ExpectQuery(`(?s)select .* from "public"\."requirement_tasks" where id = \$1 limit 1`).
		WithArgs("task-requirement-work-item").
		WillReturnRows(sqlmock.NewRows(taskColumns).AddRow(
			"task-requirement-work-item", "TASK-2", nil, nil, nil, nil,
			"requirement", "", "{}", "{}", "[]", "running", "agent",
			nil, nil, nil, nil, nil, now, now,
			nil, nil, nil, "{}", nil, "work-item-requirement",
		))
	mock.ExpectQuery(`(?s)select ta[.]id.*from "public"[.]"task_artifacts" ta.*where ta[.]task_id = [$]1.*ta[.]status = 'ACTIVE'.*ta[.]deleted_at is null`).
		WithArgs("task-requirement-work-item").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "task_id", "requirement_node_id", "storage_object_id", "format", "mime_type",
			"file_name", "title", "size_bytes", "checksum_sha256", "status", "created_at", "updated_at",
			"created_by", "updated_by", "deleted_at", "extra", "work_item_id", "artifact_type", "artifact_kind", "source_url", "object_key", "bucket",
		}))
	mock.ExpectQuery(`select id, status, completed_at from work_items where id = \$1 and deleted_at is null for update`).
		WithArgs("work-item-requirement").
		WillReturnRows(sqlmock.NewRows([]string{"id", "status", "completed_at"}).AddRow("work-item-requirement", "in_progress", nil))
	mock.ExpectExec(`(?s)update "public"\."requirement_tasks".*where id = \$1`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`update work_items set status = \$2, completed_at = \$3 where id = \$1 and deleted_at is null`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	expectWebhookWorkItemIdentity(mock, "work-item-requirement", "requirement", "requirement-1", "node-1")
	expectWebhookRequirementContext(mock, "requirement-1", "project-1", "space-1", "Requirement Space")
	mock.ExpectExec(`(?s)insert into webhook_events`).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	repository := &ModelTaskRepository{
		conn:              conn,
		requirementTasks:  model.NewRequirementTasksModel(conn),
		requirements:      model.NewRequirementsModel(conn),
		requirementPhases: model.NewRequirementPhasesModel(conn),
		requirementNodes:  model.NewRequirementNodesModel(conn),
		skills:            model.NewSkillsModel(conn),
		documents:         model.NewDocumentsModel(conn),
		documentHistories: model.NewDocumentHistoriesModel(conn),
		requirementAssets: model.NewRequirementAssetsModel(conn),
	}
	completed, err := repository.Complete(context.Background(), "task-requirement-work-item", "done", "summary", nil, nil)
	if err != nil {
		t.Fatalf("Complete() error = %v", err)
	}
	if completed.ID != "task-requirement-work-item" || completed.WorkItemID != "" || completed.Status != "success" {
		t.Fatalf("legacy completed task = %#v", completed)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestUpdateStatusBugWorkItemTaskEmitsWebhook(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	defer sqlDB.Close()
	conn := sqladapter.ModelConnFromDB(sqlDB)
	now := time.Date(2026, 8, 5, 5, 0, 0, 0, time.UTC)
	taskColumns := []string{
		"id", "task_no", "requirement_id", "requirement_node_id", "skill_id", "triggered_by_user_id",
		"task_type", "prompt", "input_payload", "result_summary", "generated_material", "status", "trigger_source",
		"external_run_id", "started_at", "finished_at", "duration_ms", "error_message", "created_at", "updated_at",
		"created_by", "updated_by", "deleted_at", "extra", "assignee_user_id", "work_item_id",
	}

	mock.ExpectBegin()
	mock.ExpectQuery(`(?s)select .* from "public"\."requirement_tasks" where id = \$1 limit 1`).
		WithArgs("task-bug-status").
		WillReturnRows(sqlmock.NewRows(taskColumns).AddRow(
			"task-bug-status", "TASK-3", nil, nil, nil, nil,
			"bug", "", "{}", "{}", "[]", "running", "agent",
			nil, now, nil, nil, nil, now, now,
			nil, nil, nil, "{}", nil, "work-item-bug-status",
		))
	mock.ExpectExec(`(?s)update "public"\."requirement_tasks".*where id = \$1`).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`(?s)select .* from "public"\."requirement_assets" where requirement_task_id = \$1`).
		WithArgs("task-bug-status").
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	expectWebhookWorkItemIdentity(mock, "work-item-bug-status", "bug", "", "")
	mock.ExpectQuery(`(?s)select b\.id::text as bug_id.*from bugs b.*where bwi\.work_item_id = \$1`).
		WithArgs("work-item-bug-status").
		WillReturnRows(sqlmock.NewRows([]string{"bug_id", "project_id", "requirement_id", "space_id", "space_name"}).
			AddRow("bug-status", "", "", "space-bug", "Bug Space"))
	mock.ExpectExec(`(?s)insert into webhook_events`).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	repository := &ModelTaskRepository{
		conn:              conn,
		requirementTasks:  model.NewRequirementTasksModel(conn),
		requirements:      model.NewRequirementsModel(conn),
		requirementPhases: model.NewRequirementPhasesModel(conn),
		requirementNodes:  model.NewRequirementNodesModel(conn),
		skills:            model.NewSkillsModel(conn),
		documents:         model.NewDocumentsModel(conn),
		documentHistories: model.NewDocumentHistoriesModel(conn),
		requirementAssets: model.NewRequirementAssetsModel(conn),
	}
	updated, err := repository.UpdateStatus(context.Background(), "task-bug-status", "completed", "done")
	if err != nil {
		t.Fatalf("UpdateStatus() error = %v", err)
	}
	if updated.WorkItemID != "work-item-bug-status" || updated.Status != "completed" {
		t.Fatalf("updated task = %#v", updated)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestInsertWebhookEventSQLXUsesNaturalKeyIdempotency(t *testing.T) {
	statement := strings.ToLower(insertWebhookEventSQLXStatement)
	if !strings.Contains(statement, "on conflict (event_type, aggregate_type, aggregate_id, aggregate_version, lane, payload_hash) do nothing") {
		t.Fatalf("sqlx webhook event insert must use natural key idempotency: %s", insertWebhookEventSQLXStatement)
	}
}

func TestCloneMetadataDropsLegacyContextKeys(t *testing.T) {
	got := cloneMetadata(map[string]any{
		"trace_id":            "trace-1",
		"traceId":             "trace-2",
		"wiki" + "Id":         "wiki-1",
		"nexusKnowledge":      "wiki",
		"documents":           []any{"doc-1"},
		"local" + "." + "raw": "raw",
		"safe":                "value",
	})
	if got["safe"] != "value" {
		t.Fatalf("safe metadata missing: %#v", got)
	}
	if got["trace_id"] != nil || got["traceId"] != nil || got["wiki"+"Id"] != nil || got["nexusKnowledge"] != nil || got["documents"] != nil || got["local"+"."+"raw"] != nil {
		t.Fatalf("legacy metadata should be dropped: %#v", got)
	}
}

func TestTaskSkillRefs_PrefersTaskExtraSkillIDs(t *testing.T) {
	skillIDs, skillKeys, err := taskSkillRefs(
		&model.RequirementTasks{
			Extra:   `{"lifecycle":{"skillIds":["skill-1","skill-2"]}}`,
			SkillId: sql.NullString{String: "skill-1", Valid: true},
		},
		&model.RequirementNodes{
			Extra: `{"lifecycle":{"skillIds":["skill-3"],"skillKeys":["ship"]}}`,
		},
	)
	if err != nil {
		t.Fatalf("taskSkillRefs returned error: %v", err)
	}
	if len(skillIDs) != 2 || skillIDs[0] != "skill-1" || skillIDs[1] != "skill-2" {
		t.Fatalf("unexpected skill ids: %#v", skillIDs)
	}
	if len(skillKeys) != 0 {
		t.Fatalf("unexpected skill keys: %#v", skillKeys)
	}
}

func TestOpenedAtFromExtra_LegacyUnixMsNumeric(t *testing.T) {
	sec := time.Date(2026, 4, 7, 8, 0, 0, 0, time.UTC).Unix()
	ms := sec * 1000
	got, ok := openedAtFromExtra(map[string]any{"opened_at": float64(ms)})
	if !ok || got != sec {
		t.Fatalf("expected legacy ms %d -> sec %d, got %d ok=%v", ms, sec, got, ok)
	}
}

func TestApplyExternalStatusUpdate_MapsIntoRequirementTask(t *testing.T) {
	taskRow := &model.RequirementTasks{
		Id:        "task-id",
		Status:    "pending",
		Extra:     `{"metadata":{"foo":"bar"}}`,
		StartedAt: sql.NullTime{},
	}

	err := applyExternalStatusUpdate(taskRow, "opened", "worker opened", time.Date(2026, 4, 7, 10, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("apply status update: %v", err)
	}

	if taskRow.Status != "pending" {
		t.Fatalf("expected db status pending, got %q", taskRow.Status)
	}

	extra, err := parseJSONMap(taskRow.Extra)
	if err != nil {
		t.Fatalf("parse extra: %v", err)
	}
	wantOpened := time.Date(2026, 4, 7, 10, 0, 0, 0, time.UTC).Unix()
	switch v := extra["opened_at"].(type) {
	case float64:
		if int64(v) != wantOpened {
			t.Fatalf("expected opened_at %d, got %v", wantOpened, v)
		}
	case int64:
		if v != wantOpened {
			t.Fatalf("expected opened_at %d, got %d", wantOpened, v)
		}
	default:
		t.Fatalf("unexpected opened_at type %T value %#v", extra["opened_at"], extra["opened_at"])
	}
	if extra["status_note"] != "worker opened" {
		t.Fatalf("expected status_note set, got %#v", extra["status_note"])
	}
}

func TestApplyExternalStatusUpdate_StoppedMapsToCancelled(t *testing.T) {
	taskRow := &model.RequirementTasks{
		Id:        "task-id",
		Status:    "running",
		Extra:     `{"metadata":{"foo":"bar"}}`,
		StartedAt: sql.NullTime{Time: time.Date(2026, 4, 7, 9, 0, 0, 0, time.UTC), Valid: true},
	}

	now := time.Date(2026, 4, 7, 10, 0, 0, 0, time.UTC)
	err := applyExternalStatusUpdate(taskRow, "stopped", "", now)
	if err != nil {
		t.Fatalf("apply status update: %v", err)
	}

	if taskRow.Status != "cancelled" {
		t.Fatalf("expected db status cancelled, got %q", taskRow.Status)
	}
	if !taskRow.FinishedAt.Valid || !taskRow.FinishedAt.Time.Equal(now) {
		t.Fatalf("expected finished_at=%v, got %#v", now, taskRow.FinishedAt)
	}
	if !taskRow.DurationMs.Valid || taskRow.DurationMs.Int64 <= 0 {
		t.Fatalf("expected duration_ms > 0, got %#v", taskRow.DurationMs)
	}
	if taskRow.ErrorMessage.Valid {
		t.Fatalf("expected empty error_message, got %#v", taskRow.ErrorMessage)
	}

	extra, err := parseJSONMap(taskRow.Extra)
	if err != nil {
		t.Fatalf("parse extra: %v", err)
	}
	if _, ok := extra["status_note"]; ok {
		t.Fatalf("expected status_note cleared, got %#v", extra["status_note"])
	}
}

func TestNormalizeExternalTaskStatus_AcceptsTerminalAliases(t *testing.T) {
	cases := map[string]string{
		"completed": "completed",
		"success":   "completed",
		"done":      "completed",
		"succeeded": "completed",
		"cancelled": "stopped",
		"canceled":  "stopped",
		"failed":    "failed",
		"error":     "failed",
	}
	for input, want := range cases {
		got, ok := NormalizeExternalTaskStatus(input)
		if !ok || got != want {
			t.Fatalf("NormalizeExternalTaskStatus(%q) = %q, %v; want %q, true", input, got, ok, want)
		}
	}
	if !isCompletedTaskStatusForWebhook("success") {
		t.Fatalf("expected db success status to emit task.completed")
	}
}

func TestFinalizeSubmittedTaskArtifactsPromotesDraftAndRoutesRequirementWorkItem(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	defer sqlDB.Close()
	conn := sqladapter.ModelConnFromDB(sqlDB)
	createdAt := time.Date(2026, 7, 4, 4, 4, 46, 0, time.UTC)

	mock.ExpectQuery(`(?s)select ta[.]id.*from "public"[.]"task_artifacts" ta.*where ta[.]id in [(][$]1[)] and ta[.]status = 'ACTIVE' and ta[.]deleted_at is null`).
		WithArgs("artifact-1").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "requirement_id", "task_id", "requirement_node_id", "storage_object_id", "format", "mime_type",
			"file_name", "title", "size_bytes", "checksum_sha256", "status", "created_at", "updated_at",
			"created_by", "updated_by", "deleted_at", "extra", "work_item_id", "artifact_type", "artifact_kind", "source_url", "object_key", "bucket",
		}).AddRow(
			"artifact-1", "", "task-1", "node-1", "storage-1", "markdown", "text/markdown",
			"result.md", "Result", int64(128), "checksum-1", "ACTIVE", createdAt, createdAt,
			sql.NullString{}, sql.NullString{}, sql.NullTime{}, "{}", "work-item-1", "DRAFT", "FILE", nil, "artifacts/space/req/node/task/result.md", "bucket-1",
		))
	mock.ExpectExec(`(?s)update "public"[.]"task_artifacts".*set artifact_type = [$]2.*where id = [$]1`).
		WithArgs("artifact-1", "FINAL", "").
		WillReturnResult(sqlmock.NewResult(0, 1))
	expectWebhookWorkItemIdentity(mock, "work-item-1", "requirement", "req-1", "node-1")
	expectWebhookRequirementContext(mock, "req-1", "project-1", "space-1", "Space One")
	expectNextArtifactWebhookEventSequence(mock, 1)
	expectNoExistingArtifactWebhookEvent(mock)
	mock.ExpectExec(`(?s)insert into webhook_events.*on conflict [(]event_type, aggregate_type, aggregate_id, aggregate_version, lane, payload_hash[)] do nothing`).
		WillReturnResult(sqlmock.NewResult(1, 1))

	updatedIDs, err := finalizeSubmittedTaskArtifacts(context.Background(), conn, model.NewTaskArtifactsModel(conn), []string{"artifact-1"}, &model.RequirementTasks{
		Id:         "task-1",
		WorkItemId: sql.NullString{String: "work-item-1", Valid: true},
	}, nil)
	if err != nil {
		t.Fatalf("finalize submitted task artifacts: %v", err)
	}
	if len(updatedIDs) != 1 || updatedIDs[0] != "artifact-1" {
		t.Fatalf("updated artifact ids = %#v", updatedIDs)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestResolveTaskCompletionArtifactIDsFallsBackToActiveTaskArtifacts(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	defer sqlDB.Close()

	conn := sqladapter.ModelConnFromDB(sqlDB)
	now := time.Now().UTC()
	mock.ExpectQuery(`(?s)select ta[.]id.*from "public"[.]"task_artifacts" ta.*where ta[.]task_id = [$]1.*ta[.]status = 'ACTIVE'.*ta[.]deleted_at is null`).
		WithArgs("task-1").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "requirement_id", "task_id", "requirement_node_id", "storage_object_id", "format", "mime_type",
			"file_name", "title", "size_bytes", "checksum_sha256", "status", "created_at", "updated_at",
			"created_by", "updated_by", "deleted_at", "extra", "work_item_id", "artifact_type", "artifact_kind", "source_url", "object_key", "bucket",
		}).AddRow(
			"artifact-draft", "", "task-1", "node-1", "storage-1", "markdown", "text/markdown",
			"result.md", "Result", int64(128), "checksum-1", "ACTIVE", now, now,
			sql.NullString{}, sql.NullString{}, sql.NullTime{}, "{}", "work-item-1", "DRAFT", "FILE", nil, "artifacts/result.md", "bucket-1",
		))

	artifactIDs, err := resolveTaskCompletionArtifactIDs(context.Background(), model.NewTaskArtifactsModel(conn), "task-1", nil)
	if err != nil {
		t.Fatalf("resolve completion artifact IDs: %v", err)
	}
	if len(artifactIDs) != 1 || artifactIDs[0] != "artifact-draft" {
		t.Fatalf("artifact IDs = %#v, want fallback task artifact", artifactIDs)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestResolveTaskCompletionArtifactIDsKeepsExplicitSelection(t *testing.T) {
	artifactIDs, err := resolveTaskCompletionArtifactIDs(context.Background(), nil, "task-1", []string{"artifact-2", "", "artifact-2", "artifact-1"})
	if err != nil {
		t.Fatalf("resolve explicit completion artifact IDs: %v", err)
	}
	want := []string{"artifact-2", "artifact-1"}
	if !reflect.DeepEqual(artifactIDs, want) {
		t.Fatalf("artifact IDs = %#v, want %#v", artifactIDs, want)
	}
}

func TestCompletedAtAcceptsCanonicalCompletedStatus(t *testing.T) {
	finishedAt := time.Date(2026, 6, 30, 20, 15, 0, 0, time.UTC)
	got := completedAt(&model.RequirementTasks{
		Status:     "completed",
		FinishedAt: sql.NullTime{Time: finishedAt, Valid: true},
	})
	if got != finishedAt.Unix() {
		t.Fatalf("completedAt = %d, want %d", got, finishedAt.Unix())
	}
}

func TestBuildTaskResultOutputDocument_UsesStableDocKeyVersionAndSummaryTitle(t *testing.T) {
	now := time.Date(2026, 4, 8, 12, 30, 0, 0, time.UTC)
	taskRow := &model.RequirementTasks{
		Id:                "task-id",
		TaskNo:            "TASK-20260408-571cfc",
		RequirementId:     sql.NullString{String: "req-id", Valid: true},
		RequirementNodeId: sql.NullString{String: "node-id", Valid: true},
		CreatedBy:         sql.NullString{String: "user-1", Valid: true},
		UpdatedBy:         sql.NullString{String: "user-1", Valid: true},
	}
	requirementRow := &model.Requirements{
		Id:        "req-id",
		ProjectId: sql.NullString{String: "project-id", Valid: true},
	}
	nodeRow := &model.RequirementNodes{
		Id:                 "node-id",
		NodeCode:           "V3",
		RequirementPhaseId: "phase-id",
	}

	doc, history, err := buildTaskResultOutputDocument(taskRow, requirementRow, nodeRow, "task-output:task-id", 2, "## final result", "brief summary", now)
	if err != nil {
		t.Fatalf("buildTaskResultOutputDocument() error = %v", err)
	}
	if doc.DocKey != "task-output:task-id" {
		t.Fatalf("doc_key = %q, want task-output:task-id", doc.DocKey)
	}
	if doc.VersionNo != 2 {
		t.Fatalf("version_no = %d, want 2", doc.VersionNo)
	}
	if doc.DocType != "TASK_OUTPUT" {
		t.Fatalf("doc_type = %q, want TASK_OUTPUT", doc.DocType)
	}
	if doc.BizType != "REQUIREMENT_TASK" {
		t.Fatalf("biz_type = %q, want REQUIREMENT_TASK", doc.BizType)
	}
	if doc.BizId != "task-id" {
		t.Fatalf("biz_id = %q, want task-id", doc.BizId)
	}
	if doc.Title != "brief summary" {
		t.Fatalf("title = %q, want brief summary", doc.Title)
	}
	if doc.Content != "\"## final result\"" {
		t.Fatalf("content = %q, want JSON encoded result text", doc.Content)
	}
	if !doc.Summary.Valid || doc.Summary.String != "brief summary" {
		t.Fatalf("summary = %#v, want brief summary", doc.Summary)
	}
	if history.Action != "UPDATE" {
		t.Fatalf("history action = %q, want UPDATE", history.Action)
	}
	var snapshot map[string]any
	if err := json.Unmarshal([]byte(history.Snapshot), &snapshot); err != nil {
		t.Fatalf("unmarshal snapshot: %v", err)
	}
	if snapshot["id"] != doc.Id {
		t.Fatalf("snapshot id = %#v, want %q", snapshot["id"], doc.Id)
	}
	if snapshot["doc_type"] != "TASK_OUTPUT" {
		t.Fatalf("snapshot doc_type = %#v, want TASK_OUTPUT", snapshot["doc_type"])
	}
	if snapshot["content"] != "\"## final result\"" {
		t.Fatalf("snapshot content = %#v, want JSON encoded result text", snapshot["content"])
	}
}

func TestAttachDocumentStorageObjectUpdatesExtraAndFileURL(t *testing.T) {
	doc := &model.Documents{
		Id:      "doc-1",
		Extra:   `{"taskId":"task-1"}`,
		FileUrl: sql.NullString{},
	}

	err := attachDocumentStorageObject(doc, taskResultStorageObject{
		ID:          "object-1",
		Bucket:      "bucket-a",
		Key:         "space/space-1/requirements/req-1/documents/doc-1/versions/v1-object-1/content.md",
		ContentType: "text/markdown",
		SizeBytes:   12,
		Checksum:    "sha256:abc",
	})
	if err != nil {
		t.Fatalf("attachDocumentStorageObject() error = %v", err)
	}
	if !doc.FileUrl.Valid || doc.FileUrl.String != "storage://object-1" {
		t.Fatalf("file_url = %#v, want storage://object-1", doc.FileUrl)
	}
	extra, err := parseJSONMap(doc.Extra)
	if err != nil {
		t.Fatalf("parse doc extra: %v", err)
	}
	storageObject := anyMap(extra["storageObject"])
	if storageObject["id"] != "object-1" {
		t.Fatalf("storageObject.id = %#v, want object-1", storageObject["id"])
	}
	if storageObject["objectKey"] != "space/space-1/requirements/req-1/documents/doc-1/versions/v1-object-1/content.md" {
		t.Fatalf("storageObject.objectKey = %#v", storageObject["objectKey"])
	}
}

func TestBuildTaskResultOutputAsset_UpdatesExistingAssetToLatestDocument(t *testing.T) {
	now := time.Date(2026, 4, 8, 12, 40, 0, 0, time.UTC)
	taskRow := &model.RequirementTasks{
		Id:                "task-id",
		RequirementId:     sql.NullString{String: "req-id", Valid: true},
		RequirementNodeId: sql.NullString{String: "node-id", Valid: true},
		CreatedBy:         sql.NullString{String: "user-1", Valid: true},
		UpdatedBy:         sql.NullString{String: "user-2", Valid: true},
	}
	requirementRow := &model.Requirements{
		Id:        "req-id",
		ProjectId: sql.NullString{String: "project-id", Valid: true},
	}
	nodeRow := &model.RequirementNodes{
		Id:                 "node-id",
		NodeCode:           "T3",
		RequirementPhaseId: "phase-id",
	}
	documentRow := &model.Documents{
		Id:    "doc-v2",
		Title: "最新摘要标题",
	}
	existingAsset := &model.RequirementAssets{
		Id:                 "asset-1",
		RequirementId:      "req-id",
		ProjectId:          "project-id",
		RequirementPhaseId: sql.NullString{String: "phase-id", Valid: true},
		RequirementNodeId:  sql.NullString{String: "node-id", Valid: true},
		RequirementTaskId:  sql.NullString{String: "task-id", Valid: true},
		DocumentId:         sql.NullString{String: "doc-v1", Valid: true},
		AssetType:          "TASK_OUTPUT",
		Title:              "旧标题",
		Description:        sql.NullString{String: "旧摘要", Valid: true},
		SourceType:         "TASK",
		Tags:               "[]",
		IsLatest:           true,
		CreatedAt:          now.Add(-time.Hour),
		UpdatedAt:          now.Add(-time.Hour),
		CreatedBy:          sql.NullString{String: "user-1", Valid: true},
		UpdatedBy:          sql.NullString{String: "user-1", Valid: true},
		Extra:              `{"cardId":"T2","body":"old body"}`,
	}

	asset, shouldInsert, err := buildTaskResultOutputAsset(existingAsset, taskRow, requirementRow, nodeRow, documentRow, "new body", "最新摘要标题", now)
	if err != nil {
		t.Fatalf("buildTaskResultOutputAsset() error = %v", err)
	}
	if shouldInsert {
		t.Fatal("expected existing asset to be updated instead of inserted")
	}
	if asset.Id != "asset-1" {
		t.Fatalf("asset id = %q, want asset-1", asset.Id)
	}
	if !asset.DocumentId.Valid || asset.DocumentId.String != "doc-v2" {
		t.Fatalf("document_id = %#v, want doc-v2", asset.DocumentId)
	}
	if asset.Title != "最新摘要标题" {
		t.Fatalf("title = %q, want 最新摘要标题", asset.Title)
	}
	if !asset.Description.Valid || asset.Description.String != "最新摘要标题" {
		t.Fatalf("description = %#v, want 最新摘要标题", asset.Description)
	}
	if asset.CreatedAt != now.Add(-time.Hour) {
		t.Fatalf("created_at changed unexpectedly: %v", asset.CreatedAt)
	}
	extra, err := parseJSONMap(asset.Extra)
	if err != nil {
		t.Fatalf("parse asset extra: %v", err)
	}
	if extra["cardId"] != "T3" {
		t.Fatalf("extra.cardId = %#v, want T3", extra["cardId"])
	}
	if extra["body"] != "new body" {
		t.Fatalf("extra.body = %#v, want new body", extra["body"])
	}
}

func TestNextTaskResultDocumentVersionFromLatest(t *testing.T) {
	if got := nextTaskResultDocumentVersionFromLatest(nil); got != 1 {
		t.Fatalf("version from nil latest = %d, want 1", got)
	}
	if got := nextTaskResultDocumentVersionFromLatest(&model.Documents{VersionNo: 3}); got != 4 {
		t.Fatalf("version from latest v3 = %d, want 4", got)
	}
}
