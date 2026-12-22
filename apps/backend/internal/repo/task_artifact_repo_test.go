package repo

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"gateai_aicp/apps/backend/internal/storage"

	"github.com/DATA-DOG/go-sqlmock"
)

type contextSyncDispatcherCall struct {
	ObjectType string
	ObjectID   string
}

type contextSyncDispatcherFake struct {
	calls []contextSyncDispatcherCall
}

func (d *contextSyncDispatcherFake) Dispatch(_ context.Context, objectType, objectID string) (bool, error) {
	d.calls = append(d.calls, contextSyncDispatcherCall{ObjectType: objectType, ObjectID: objectID})
	return true, nil
}

func TestWritableArtifactTypeNeverDefaultsToDraft(t *testing.T) {
	t.Parallel()

	for input, want := range map[string]string{
		"":                "FINAL",
		"DRAFT":           "FINAL",
		"unknown":         "FINAL",
		"FINAL":           "FINAL",
		"WORK_ITEM_INPUT": "WORK_ITEM_INPUT",
	} {
		if got := firstNonEmptyArtifactType(input); got != want {
			t.Fatalf("firstNonEmptyArtifactType(%q) = %q, want %q", input, got, want)
		}
	}
}

func expectNextArtifactWebhookEventSequence(mock sqlmock.Sqlmock, sequence int64) {
	mock.ExpectQuery(`(?s)select 1.*pg_advisory_xact_lock`).
		WithArgs(sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"locked"}).AddRow(1))
	mock.ExpectQuery(`(?s)select greatest\(.*from webhook_events.*aggregate_type = 'artifact' and aggregate_id = \$1`).
		WithArgs(sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"next_sequence"}).AddRow(sequence))
}

func TestQualityArtifactOperationExtraPreservesMetadata(t *testing.T) {
	extra := qualityArtifactOperationExtra(`{"origin":"task"}`, `{"qualityReviewVersion":2}`, "operation-1")
	if qualityArtifactOperationID(extra) != "operation-1" {
		t.Fatalf("operation id was not stored: %s", extra)
	}
	var values map[string]any
	if err := json.Unmarshal([]byte(extra), &values); err != nil {
		t.Fatalf("unmarshal operation extra: %v", err)
	}
	if values["origin"] != "task" {
		t.Fatalf("existing artifact metadata was lost: %#v", values)
	}
	if values["qualityReviewVersion"] != float64(2) {
		t.Fatalf("incoming artifact metadata was not merged: %#v", values)
	}
}

type qualityArtifactTypeUpdate struct {
	artifactID   string
	artifactType string
	updatedBy    string
}

type recordingQualityArtifactTypeUpdater struct {
	updates []qualityArtifactTypeUpdate
}

func (u *recordingQualityArtifactTypeUpdater) UpdateArtifactType(_ context.Context, artifactID, artifactType, updatedBy string) error {
	u.updates = append(u.updates, qualityArtifactTypeUpdate{
		artifactID:   artifactID,
		artifactType: artifactType,
		updatedBy:    updatedBy,
	})
	return nil
}

func TestDemoteReviewedQualityArtifactOnlyTargetsReviewedMarkdown(t *testing.T) {
	t.Parallel()

	updater := &recordingQualityArtifactTypeUpdater{}
	if err := demoteReviewedQualityArtifact(context.Background(), updater, " reviewed-prd ", " owner "); err != nil {
		t.Fatalf("demote reviewed quality artifact: %v", err)
	}
	if len(updater.updates) != 1 {
		t.Fatalf("updates = %#v, want exactly one", updater.updates)
	}
	if got := updater.updates[0]; got.artifactID != "reviewed-prd" || got.artifactType != "DRAFT" || got.updatedBy != "owner" {
		t.Fatalf("unexpected update: %#v", got)
	}
}

func expectNoExistingArtifactWebhookEvent(mock sqlmock.Sqlmock) {
	mock.ExpectQuery(`(?s)select payload #>> .*from webhook_events.*aggregate_type = 'artifact'.*contentVersionHash`).
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"download_url", "space_id"}))
}

func expectWebhookWorkItemIdentity(mock sqlmock.Sqlmock, workItemID, workItemType, requirementID, nodeID string) {
	mock.ExpectQuery(`(?s)select coalesce\(work_item_type, ''\).*coalesce\(requirement_id::text, ''\).*coalesce\(requirement_node_id::text, ''\).*from work_items.*where id = \$1`).
		WithArgs(workItemID).
		WillReturnRows(sqlmock.NewRows([]string{"work_item_type", "requirement_id", "node_id"}).
			AddRow(workItemType, requirementID, nodeID))
}

func expectWebhookRequirementContext(mock sqlmock.Sqlmock, requirementID, projectID, spaceID, spaceName string) {
	mock.ExpectQuery(`(?s)select coalesce\(r\.project_id::text, ''\).*r\.id::text as requirement_id.*from requirements r.*where r\.id = \$1`).
		WithArgs(requirementID).
		WillReturnRows(sqlmock.NewRows([]string{"project_id", "requirement_id", "node_id", "space_id", "space_name"}).
			AddRow(projectID, requirementID, "", spaceID, spaceName))
}

type artifactWebhookSpacePayloadMatcher struct {
	spaceID       string
	spaceName     string
	bugID         string
	workItemID    string
	projectID     string
	requirementID string
	nodeID        string
}

func (m artifactWebhookSpacePayloadMatcher) Match(value driver.Value) bool {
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
	metadata, _ := envelope.Payload["metadata"].(map[string]any)
	matchesOwner := (m.projectID == "" || envelope.Scope["projectId"] == m.projectID) &&
		(m.requirementID == "" || envelope.Scope["requirementId"] == m.requirementID) &&
		(m.nodeID == "" || envelope.Scope["nodeId"] == m.nodeID)
	return matchesOwner &&
		envelope.Scope["spaceId"] == m.spaceID &&
		envelope.Scope["bugId"] == m.bugID &&
		envelope.Scope["workItemId"] == m.workItemID &&
		envelope.Payload["spaceId"] == m.spaceID &&
		envelope.Payload["spaceName"] == m.spaceName &&
		envelope.Payload["bugId"] == m.bugID &&
		metadata["codriveSpaceId"] == m.spaceID &&
		metadata["codriveSpaceName"] == m.spaceName
}

func TestNextArtifactWebhookEventSequenceIncludesLegacyAggregateVersionFloor(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	defer sqlDB.Close()
	conn := sqladapter.ModelConnFromDB(sqlDB)

	mock.ExpectQuery(`(?s)select 1.*pg_advisory_xact_lock`).
		WithArgs("artifact-legacy").
		WillReturnRows(sqlmock.NewRows([]string{"locked"}).AddRow(1))
	mock.ExpectQuery(`(?s)select greatest\(.*aggregate_version.*from webhook_events.*aggregate_type = 'artifact' and aggregate_id = \$1`).
		WithArgs("artifact-legacy").
		WillReturnRows(sqlmock.NewRows([]string{"next_sequence"}).AddRow(int64(1_785_477_877_001)))

	sequence, err := nextArtifactWebhookEventSequence(context.Background(), conn, "artifact-legacy")
	if err != nil {
		t.Fatalf("next artifact webhook sequence: %v", err)
	}
	if sequence != 1_785_477_877_001 {
		t.Fatalf("sequence = %d, want legacy aggregate version floor", sequence)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestMapArtifactRowIncludesUpdatedAt(t *testing.T) {
	createdAt := time.Unix(100, 0).UTC()
	updatedAt := time.Unix(200, 0).UTC()

	record := mapArtifactRow(&model.TaskArtifact{
		Id:              "artifact-1",
		TaskId:          sql.NullString{String: "task-1", Valid: true},
		WorkItemId:      sql.NullString{String: "work-item-1", Valid: true},
		ArtifactType:    "FINAL",
		StorageObjectId: "object-1",
		Format:          "markdown",
		MimeType:        "text/markdown",
		FileName:        sql.NullString{String: "result.md", Valid: true},
		Extra:           `{"qualityReviewVersion":3}`,
		CreatedAt:       createdAt,
		UpdatedAt:       updatedAt,
	})

	if record.CreatedAt != createdAt.Unix() {
		t.Fatalf("CreatedAt = %d, want %d", record.CreatedAt, createdAt.Unix())
	}
	if record.UpdatedAt != updatedAt.Unix() {
		t.Fatalf("UpdatedAt = %d, want %d", record.UpdatedAt, updatedAt.Unix())
	}
	if record.WorkItemID != "work-item-1" || record.ArtifactType != "FINAL" {
		t.Fatalf("expected work item and artifact type mapped, got %#v", record)
	}
	if record.Extra != `{"qualityReviewVersion":3}` {
		t.Fatalf("Extra = %q, want quality review metadata", record.Extra)
	}
}

func TestTaskArtifactRepoCreateEmitsArtifactCreatedEvent(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	defer sqlDB.Close()
	conn := sqladapter.ModelConnFromDB(sqlDB)

	mock.ExpectBegin()
	mock.ExpectQuery(`insert into "public"\."storage_objects"`).
		WithArgs(sqlmock.AnyArg(), "s3", "bucket-1", "object-key-1", sql.NullString{}, sql.NullString{String: "text/markdown", Valid: true}, sql.NullInt64{Int64: 128, Valid: true}, sql.NullString{String: "checksum-1", Valid: true}, "ACTIVE", sql.NullString{}, sql.NullString{}, sql.NullTime{}, "{}").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("storage-1"))
	mock.ExpectExec(`insert into "public"\."task_artifacts"`).
		WillReturnResult(sqlmock.NewResult(1, 1))
	expectWebhookWorkItemIdentity(mock, "work-item-1", "requirement", "req-1", "node-1")
	expectWebhookRequirementContext(mock, "req-1", "project-1", "space-1", "Space One")
	expectNextArtifactWebhookEventSequence(mock, 1)
	expectNoExistingArtifactWebhookEvent(mock)
	mock.ExpectExec(`insert into webhook_events`).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	dispatcher := &contextSyncDispatcherFake{}
	repository := WithTaskArtifactContextSyncDispatcher(NewModelTaskArtifactRepository(conn, nil, nil), dispatcher)
	record, err := repository.Create(context.Background(), CreateArtifactInput{
		TaskID:            "task-1",
		RequirementID:     "req-1",
		ProjectID:         "project-1",
		RequirementNodeID: "node-1",
		WorkItemID:        "work-item-1",
		ArtifactType:      "DRAFT",
		Format:            "markdown",
		MimeType:          "text/markdown",
		FileName:          "result.md",
		Title:             "Result",
		Object: storage.ObjectInfo{
			Provider:    "s3",
			Bucket:      "bucket-1",
			Key:         "object-key-1",
			ContentType: "text/markdown",
			SizeBytes:   128,
			Checksum:    "checksum-1",
		},
	})
	if err != nil {
		t.Fatalf("create artifact: %v", err)
	}
	if record.ID == "" || record.StorageObjectID != "storage-1" {
		t.Fatalf("unexpected record: %#v", record)
	}
	if len(dispatcher.calls) != 1 || dispatcher.calls[0].ObjectType != "task_artifact" || dispatcher.calls[0].ObjectID != record.ID {
		t.Fatalf("Context sync calls = %#v", dispatcher.calls)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestTaskArtifactRepoEnsureWebhookEventInsertsWithNaturalKeyConflictGuard(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	defer sqlDB.Close()
	conn := sqladapter.ModelConnFromDB(sqlDB)

	expectWebhookWorkItemIdentity(mock, "work-item-1", "requirement", "req-1", "node-1")
	expectWebhookRequirementContext(mock, "req-1", "project-1", "space-1", "Space One")
	expectNextArtifactWebhookEventSequence(mock, 1)
	expectNoExistingArtifactWebhookEvent(mock)
	mock.ExpectExec(`(?s)insert into webhook_events.*on conflict \(event_type, aggregate_type, aggregate_id, aggregate_version, lane, payload_hash\) do nothing`).
		WillReturnResult(sqlmock.NewResult(1, 1))

	repository := &ModelTaskArtifactRepository{conn: conn}
	err = repository.EnsureWebhookEvent(context.Background(), ArtifactRecord{
		ID:                "artifact-1",
		TaskID:            "task-1",
		RequirementNodeID: "node-1",
		WorkItemID:        "work-item-1",
		FileName:          "result.md",
		Title:             "Result",
		Format:            "markdown",
		MimeType:          "text/markdown",
		ArtifactType:      "DRAFT",
	}, ArtifactWebhookContext{
		ProjectID:         "project-1",
		RequirementID:     "req-1",
		TaskID:            "task-1",
		RequirementNodeID: "node-1",
		WorkItemID:        "work-item-1",
	}, "artifact.created")
	if err != nil {
		t.Fatalf("ensure webhook event: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestTaskArtifactRepoEnsureWebhookEventStandaloneBugUsesBusinessSpace(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	defer sqlDB.Close()
	conn := sqladapter.ModelConnFromDB(sqlDB)

	expectWebhookWorkItemIdentity(mock, "work-item-standalone", "bug", "", "")
	mock.ExpectQuery(`(?s)select b\.id::text as bug_id.*case.*when b\.requirement_id is not null.*when b\.project_id is not null.*else coalesce\(business_space\.id::text, parent_business_space\.id::text, ''\).*from bugs b.*left join requirements parent_requirement.*left join projects requirement_project.*left join spaces requirement_space.*left join lateral \(.*from space_business sb.*sb\.business_id::text = b\.primary_business_id::text.*order by sb\.created_at desc.*left join spaces business_space.*from parent_business_info pbi.*left join spaces parent_business_space on parent_business_space\.id::text = parent_business_scope\.space_id.*where bwi\.work_item_id = \$1`).
		WithArgs("work-item-standalone").
		WillReturnRows(sqlmock.NewRows([]string{"bug_id", "project_id", "requirement_id", "space_id", "space_name"}).
			AddRow("bug-standalone", "", "", "space-standalone", "Standalone Space"))
	expectNextArtifactWebhookEventSequence(mock, 1)
	mock.ExpectQuery(`(?s)select payload #>> .*coalesce\(payload #>> '\{scope,spaceId\}'.*from webhook_events.*aggregate_type = 'artifact'.*contentVersionHash`).
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"download_url", "space_id"}).
			AddRow("https://cdn.example.com/root-cause.md", ""))
	mock.ExpectExec(`(?s)insert into webhook_events.*on conflict \(event_type, aggregate_type, aggregate_id, aggregate_version, lane, payload_hash\) do nothing`).
		WithArgs(
			sqlmock.AnyArg(), "artifact.created", "artifact", "artifact-standalone", "artifact", "artifact-standalone", int64(1),
			"space", "space-standalone", artifactWebhookSpacePayloadMatcher{
				spaceID:    "space-standalone",
				spaceName:  "Standalone Space",
				bugID:      "bug-standalone",
				workItemID: "work-item-standalone",
			},
			sqlmock.AnyArg(), "", "pending", "default", sqlmock.AnyArg(), "artifact-standalone", "",
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
		).
		WillReturnResult(sqlmock.NewResult(1, 1))

	repository := &ModelTaskArtifactRepository{conn: conn}
	err = repository.EnsureWebhookEvent(context.Background(), ArtifactRecord{
		ID:           "artifact-standalone",
		WorkItemID:   "work-item-standalone",
		FileName:     "root-cause.md",
		Title:        "Root Cause",
		Format:       "markdown",
		MimeType:     "text/markdown",
		ArtifactType: "FINAL",
	}, ArtifactWebhookContext{WorkItemID: "work-item-standalone"}, "artifact.created")
	if err != nil {
		t.Fatalf("ensure standalone bug artifact webhook event: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestInsertArtifactWebhookEventRequirementWorkItemPreservesExplicitOwnership(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	defer sqlDB.Close()
	conn := sqladapter.ModelConnFromDB(sqlDB)

	expectWebhookWorkItemIdentity(mock, "work-item-moved", "requirement", "requirement-current", "node-current")
	expectWebhookRequirementContext(mock, "requirement-current", "project-current", "space-current", "Current Space")
	mock.ExpectQuery(`select s\.id as space_id, s\.name as space_name from projects p join spaces s on s\.id = p\.space_id where p\.id = \$1 and p\.deleted_at is null`).
		WithArgs("project-artifact").
		WillReturnRows(sqlmock.NewRows([]string{"space_id", "space_name"}).AddRow("space-artifact", "Artifact Space"))
	expectNextArtifactWebhookEventSequence(mock, 1)
	expectNoExistingArtifactWebhookEvent(mock)
	mock.ExpectExec(`(?s)insert into webhook_events.*on conflict \(event_type, aggregate_type, aggregate_id, aggregate_version, lane, payload_hash\) do nothing`).
		WithArgs(
			sqlmock.AnyArg(), "artifact.created", "artifact", "artifact-owned", "artifact", "artifact-owned", int64(1),
			"space", "space-artifact", artifactWebhookSpacePayloadMatcher{
				spaceID:       "space-artifact",
				spaceName:     "Artifact Space",
				workItemID:    "work-item-moved",
				projectID:     "project-artifact",
				requirementID: "requirement-artifact",
				nodeID:        "node-artifact",
			},
			sqlmock.AnyArg(), "", "pending", "default", sqlmock.AnyArg(), "artifact-owned", "",
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
		).
		WillReturnResult(sqlmock.NewResult(1, 1))

	err = insertArtifactWebhookEvent(context.Background(), conn, ArtifactRecord{
		ID:           "artifact-owned",
		TaskID:       "task-owned",
		WorkItemID:   "work-item-moved",
		FileName:     "result.md",
		Title:        "Result",
		Format:       "markdown",
		MimeType:     "text/markdown",
		ArtifactType: "DRAFT",
	}, ArtifactWebhookContext{
		ProjectID:         "project-artifact",
		RequirementID:     "requirement-artifact",
		TaskID:            "task-owned",
		RequirementNodeID: "node-artifact",
		WorkItemID:        "work-item-moved",
	}, "artifact.created")
	if err != nil {
		t.Fatalf("insert requirement artifact webhook event: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestTaskArtifactRepoEnsureWebhookEventResolvesExplicitBugWithoutWorkItem(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	defer sqlDB.Close()
	conn := sqladapter.ModelConnFromDB(sqlDB)

	mock.ExpectQuery(`(?s)select b\.id::text as bug_id.*case.*when b\.requirement_id is not null.*when b\.project_id is not null.*else coalesce\(business_space\.id::text, parent_business_space\.id::text, ''\).*from bugs b.*where b\.id = \$1`).
		WithArgs("bug-direct").
		WillReturnRows(sqlmock.NewRows([]string{"bug_id", "project_id", "requirement_id", "space_id", "space_name"}).
			AddRow("bug-direct", "", "", "space-direct", "Direct Space"))
	expectNextArtifactWebhookEventSequence(mock, 1)
	expectNoExistingArtifactWebhookEvent(mock)
	mock.ExpectExec(`(?s)insert into webhook_events.*on conflict \(event_type, aggregate_type, aggregate_id, aggregate_version, lane, payload_hash\) do nothing`).
		WithArgs(
			sqlmock.AnyArg(), "artifact.created", "artifact", "artifact-direct", "artifact", "artifact-direct", int64(1),
			"space", "space-direct", artifactWebhookSpacePayloadMatcher{
				spaceID:   "space-direct",
				spaceName: "Direct Space",
				bugID:     "bug-direct",
			},
			sqlmock.AnyArg(), "", "pending", "default", sqlmock.AnyArg(), "artifact-direct", "",
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
		).
		WillReturnResult(sqlmock.NewResult(1, 1))

	repository := &ModelTaskArtifactRepository{conn: conn}
	err = repository.EnsureWebhookEvent(context.Background(), ArtifactRecord{
		ID:           "artifact-direct",
		FileName:     "root-cause.md",
		Title:        "Root Cause",
		Format:       "markdown",
		MimeType:     "text/markdown",
		ArtifactType: "FINAL",
	}, ArtifactWebhookContext{BugID: "bug-direct"}, "artifact.created")
	if err != nil {
		t.Fatalf("ensure explicit Bug artifact webhook event: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestTaskArtifactRepoEnsureWebhookEventBugWithParentRequirementUsesRequirementSpace(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	defer sqlDB.Close()
	conn := sqladapter.ModelConnFromDB(sqlDB)

	expectWebhookWorkItemIdentity(mock, "work-item-parented", "bug", "", "")
	mock.ExpectQuery(`(?s)select b\.id::text as bug_id.*case.*when b\.requirement_id is not null then coalesce\(requirement_space\.id::text, ''\).*when b\.project_id is not null.*from bugs b.*left join requirements parent_requirement on parent_requirement\.id = b\.requirement_id.*left join projects requirement_project on requirement_project\.id = parent_requirement\.project_id.*left join spaces requirement_space on requirement_space\.id = requirement_project\.space_id.*where bwi\.work_item_id = \$1`).
		WithArgs("work-item-parented").
		WillReturnRows(sqlmock.NewRows([]string{"bug_id", "project_id", "requirement_id", "space_id", "space_name"}).
			AddRow("bug-parented", "", "requirement-parent", "space-parent", "Parent Space"))
	expectNextArtifactWebhookEventSequence(mock, 1)
	expectNoExistingArtifactWebhookEvent(mock)
	mock.ExpectExec(`(?s)insert into webhook_events.*on conflict \(event_type, aggregate_type, aggregate_id, aggregate_version, lane, payload_hash\) do nothing`).
		WithArgs(
			sqlmock.AnyArg(), "artifact.created", "artifact", "artifact-parented", "artifact", "artifact-parented", int64(1),
			"space", "space-parent", artifactWebhookSpacePayloadMatcher{
				spaceID:    "space-parent",
				spaceName:  "Parent Space",
				bugID:      "bug-parented",
				workItemID: "work-item-parented",
			},
			sqlmock.AnyArg(), "", "pending", "default", sqlmock.AnyArg(), "artifact-parented", "",
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
		).
		WillReturnResult(sqlmock.NewResult(1, 1))

	repository := &ModelTaskArtifactRepository{conn: conn}
	err = repository.EnsureWebhookEvent(context.Background(), ArtifactRecord{
		ID:           "artifact-parented",
		WorkItemID:   "work-item-parented",
		FileName:     "root-cause.md",
		Title:        "Root Cause",
		Format:       "markdown",
		MimeType:     "text/markdown",
		ArtifactType: "FINAL",
	}, ArtifactWebhookContext{WorkItemID: "work-item-parented"}, "artifact.created")
	if err != nil {
		t.Fatalf("ensure parented bug artifact webhook event: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestTaskArtifactRepoEnsureWebhookEventSurfacesBugSpaceResolutionFailure(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	defer sqlDB.Close()
	conn := sqladapter.ModelConnFromDB(sqlDB)

	expectWebhookWorkItemIdentity(mock, "work-item-broken", "bug", "", "")
	mock.ExpectQuery(`(?s)select b\.id::text as bug_id.*from bugs b.*where bwi\.work_item_id = \$1`).
		WithArgs("work-item-broken").
		WillReturnError(errors.New("space lookup failed"))

	repository := &ModelTaskArtifactRepository{conn: conn}
	err = repository.EnsureWebhookEvent(context.Background(), ArtifactRecord{
		ID:           "artifact-broken",
		WorkItemID:   "work-item-broken",
		ArtifactType: "FINAL",
	}, ArtifactWebhookContext{WorkItemID: "work-item-broken"}, "artifact.created")
	if err == nil || !strings.Contains(err.Error(), "resolve bug webhook context") {
		t.Fatalf("EnsureWebhookEvent error = %v, want visible space resolution error", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestBuildArtifactWebhookEventRecord_DeleteMarkerUsesUpdatedVersionAndContext(t *testing.T) {
	record, err := buildArtifactWebhookEventRecord(
		ArtifactRecord{
			ID:                "artifact-1",
			TaskID:            "task-from-record",
			RequirementNodeID: "node-from-record",
			Title:             "result.md",
			FileName:          "result.md",
			Format:            "markdown",
			MimeType:          "text/markdown",
			WorkItemID:        "work-item-1",
			ArtifactType:      "FINAL",
			CreatedAt:         100,
			UpdatedAt:         200,
		},
		ArtifactWebhookContext{
			ProjectID:         "project-1",
			RequirementID:     "req-1",
			TaskID:            "task-1",
			RequirementNodeID: "node-1",
			BusinessID:        "wrong-business",
			BusinessIDs:       []string{"wrong-business", "another-wrong-business"},
		},
		"space-1", "Space One",
		"artifact.deleted",
	)
	if err != nil {
		t.Fatalf("build artifact event: %v", err)
	}
	if record.AggregateVersion <= 200 {
		t.Fatalf("AggregateVersion = %d, want normalized version above 200", record.AggregateVersion)
	}
	if record.ScopeType != "space" || record.ScopeID != "space-1" {
		t.Fatalf("unexpected scope %s/%s", record.ScopeType, record.ScopeID)
	}
	var envelope map[string]any
	if err := json.Unmarshal(record.Payload, &envelope); err != nil {
		t.Fatalf("unmarshal payload: %v", err)
	}
	payload := envelope["payload"].(map[string]any)
	if payload["status"] != "deleted" {
		t.Fatalf("status = %q, want deleted", payload["status"])
	}
	if payload["taskId"] != "task-1" || payload["nodeId"] != "node-1" {
		t.Fatalf("unexpected task/node payload: %#v", payload)
	}
	if payload["workItemId"] != "work-item-1" || payload["artifactType"] != "FINAL" {
		t.Fatalf("unexpected work item/artifact type payload: %#v", payload)
	}
	if payload["contextIntent"] != "adopt" || payload["contextRole"] != "attachment" || payload["contextSlotKey"] != "final" || payload["replaceExisting"] != true {
		t.Fatalf("unexpected context binding hints: %#v", payload)
	}
	if payload["downloadUrl"] != "/internal/v1/artifacts/artifact-1/content" || payload["artifactUrl"] != "/internal/v1/artifacts/artifact-1/content" {
		t.Fatalf("unexpected artifact download links: %#v", payload)
	}
	metadata := payload["metadata"].(map[string]any)
	if metadata["codriveProjectId"] != "project-1" || metadata["codriveRequirementId"] != "req-1" || metadata["codriveArtifactId"] != "artifact-1" {
		t.Fatalf("unexpected metadata: %#v", metadata)
	}
	if metadata["codriveWorkItemId"] != "work-item-1" || metadata["artifactType"] != "FINAL" || metadata["contextIntent"] != "adopt" {
		t.Fatalf("unexpected metadata context hints: %#v", metadata)
	}
	scope := envelope["scope"].(map[string]any)
	for _, field := range []string{"businessId", "businessLineId", "businessIds"} {
		if _, ok := payload[field]; ok {
			t.Fatalf("artifact event unexpectedly contains business field %q in payload: %#v", field, payload)
		}
		if _, ok := metadata[field]; ok {
			t.Fatalf("artifact event unexpectedly contains business field %q in metadata: %#v", field, metadata)
		}
		if _, ok := scope[field]; ok {
			t.Fatalf("artifact event unexpectedly contains business field %q in scope: %#v", field, scope)
		}
	}
	links := envelope["links"].(map[string]any)
	if links["downloadUrl"] != "/internal/v1/artifacts/artifact-1/content" || links["artifactUrl"] != "/internal/v1/artifacts/artifact-1/content" {
		t.Fatalf("unexpected artifact envelope links: %#v", links)
	}
}

func TestBuildArtifactWebhookEventRecord_UsesExternalDownloadURL(t *testing.T) {
	record, err := buildArtifactWebhookEventRecord(
		ArtifactRecord{
			ID:              "artifact-1",
			TaskID:          "task-1",
			Title:           "result.md",
			FileName:        "result.md",
			Format:          "markdown",
			MimeType:        "text/markdown",
			ArtifactType:    "FINAL",
			StorageObjectID: "object-1",
			ObjectKey:       "gate-codrive/artifacts/result.md",
			Bucket:          "bucket-1",
			CreatedAt:       100,
			UpdatedAt:       200,
		},
		ArtifactWebhookContext{
			ProjectID:   "project-1",
			DownloadURL: "https://bucket-1.s3.ap-northeast-1.amazonaws.com/gate-codrive/artifacts/result.md?X-Amz-Signature=abc",
		},
		"space-1", "Space One",
		"artifact.updated",
	)
	if err != nil {
		t.Fatalf("build artifact event: %v", err)
	}
	var envelope map[string]any
	if err := json.Unmarshal(record.Payload, &envelope); err != nil {
		t.Fatalf("unmarshal payload: %v", err)
	}
	payload := envelope["payload"].(map[string]any)
	if payload["downloadUrl"] != "https://bucket-1.s3.ap-northeast-1.amazonaws.com/gate-codrive/artifacts/result.md?X-Amz-Signature=abc" {
		t.Fatalf("unexpected payload downloadUrl: %#v", payload)
	}
	if payload["artifactUrl"] != payload["downloadUrl"] || payload["sourceUrl"] != payload["downloadUrl"] {
		t.Fatalf("expected artifact/source urls to follow download url: %#v", payload)
	}
	if payload["objectKey"] != "gate-codrive/artifacts/result.md" || payload["bucket"] != "bucket-1" {
		t.Fatalf("expected object storage hints: %#v", payload)
	}
	metadata := payload["metadata"].(map[string]any)
	if metadata["objectKey"] != "gate-codrive/artifacts/result.md" || metadata["bucket"] != "bucket-1" {
		t.Fatalf("expected metadata object storage hints: %#v", metadata)
	}
	links := envelope["links"].(map[string]any)
	if links["downloadUrl"] != payload["downloadUrl"] || links["sourceUrl"] != payload["downloadUrl"] {
		t.Fatalf("unexpected envelope links: %#v", links)
	}
}

func TestBuildArtifactWebhookEventRecord_SeparatesEventSequenceFromSourceVersion(t *testing.T) {
	base := ArtifactRecord{
		ID:                "artifact-1",
		TaskID:            "task-1",
		RequirementNodeID: "node-1",
		WorkItemID:        "work-item-1",
		ArtifactType:      "DRAFT",
		EventSequence:     1,
		StorageObjectID:   "object-1",
		ChecksumSHA256:    "checksum-1",
		CreatedAt:         100,
		UpdatedAt:         100,
	}
	created, err := buildArtifactWebhookEventRecord(base, ArtifactWebhookContext{ProjectID: "project-1"}, "space-1", "Space One", "artifact.created")
	if err != nil {
		t.Fatalf("build created event: %v", err)
	}
	updated := base
	updated.ArtifactType = "FINAL"
	updated.EventSequence = 2
	finalized, err := buildArtifactWebhookEventRecord(updated, ArtifactWebhookContext{ProjectID: "project-1"}, "space-1", "Space One", "artifact.updated")
	if err != nil {
		t.Fatalf("build updated event: %v", err)
	}
	if created.AggregateVersion != 1 || finalized.AggregateVersion != 2 {
		t.Fatalf("aggregate versions = %d/%d, want 1/2", created.AggregateVersion, finalized.AggregateVersion)
	}
	var createdEnvelope, finalizedEnvelope map[string]any
	if err := json.Unmarshal(created.Payload, &createdEnvelope); err != nil {
		t.Fatalf("unmarshal created event: %v", err)
	}
	if err := json.Unmarshal(finalized.Payload, &finalizedEnvelope); err != nil {
		t.Fatalf("unmarshal updated event: %v", err)
	}
	createdObject := createdEnvelope["object"].(map[string]any)
	finalizedObject := finalizedEnvelope["object"].(map[string]any)
	if createdObject["eventSequence"] != float64(1) || finalizedObject["eventSequence"] != float64(2) {
		t.Fatalf("event sequences = %#v/%#v, want 1/2", createdObject["eventSequence"], finalizedObject["eventSequence"])
	}
	if createdObject["version"] == float64(1) || finalizedObject["version"] == float64(2) {
		t.Fatalf("source version must not be the lifecycle sequence: created=%#v finalized=%#v", createdObject["version"], finalizedObject["version"])
	}
	if createdObject["version"] != createdObject["sourceVersion"] || finalizedObject["version"] != finalizedObject["sourceVersion"] {
		t.Fatalf("object version must mirror sourceVersion: created=%#v finalized=%#v", createdObject, finalizedObject)
	}
}

func TestBuildArtifactWebhookEventRecord_ContentSourceVersionChangesWithinSameSecond(t *testing.T) {
	base := ArtifactRecord{
		ID:                "artifact-1",
		TaskID:            "task-1",
		RequirementNodeID: "node-1",
		Title:             "result.md",
		FileName:          "result.md",
		Format:            "markdown",
		MimeType:          "text/markdown",
		WorkItemID:        "work-item-1",
		ArtifactType:      "DRAFT",
		StorageObjectID:   "object-1",
		ChecksumSHA256:    "checksum-1",
		CreatedAt:         100,
		UpdatedAt:         200,
	}
	next := base
	next.StorageObjectID = "object-2"
	next.ChecksumSHA256 = "checksum-2"

	first, err := buildArtifactWebhookEventRecord(base, ArtifactWebhookContext{ProjectID: "project-1", RequirementID: "req-1"}, "space-1", "Space One", "artifact.updated")
	if err != nil {
		t.Fatalf("build first artifact event: %v", err)
	}
	second, err := buildArtifactWebhookEventRecord(next, ArtifactWebhookContext{ProjectID: "project-1", RequirementID: "req-1"}, "space-1", "Space One", "artifact.updated")
	if err != nil {
		t.Fatalf("build second artifact event: %v", err)
	}
	if first.AggregateVersion != second.AggregateVersion {
		t.Fatalf("AggregateVersion should stay timestamp-based for outbox ordering, got %d and %d", first.AggregateVersion, second.AggregateVersion)
	}

	var firstEnvelope map[string]any
	if err := json.Unmarshal(first.Payload, &firstEnvelope); err != nil {
		t.Fatalf("unmarshal first payload: %v", err)
	}
	var secondEnvelope map[string]any
	if err := json.Unmarshal(second.Payload, &secondEnvelope); err != nil {
		t.Fatalf("unmarshal second payload: %v", err)
	}
	firstPayload := firstEnvelope["payload"].(map[string]any)
	secondPayload := secondEnvelope["payload"].(map[string]any)
	if firstPayload["sourceVersion"] == nil || secondPayload["sourceVersion"] == nil {
		t.Fatalf("expected payload sourceVersion for nexus import, got %#v and %#v", firstPayload, secondPayload)
	}
	if firstPayload["sourceVersion"] == secondPayload["sourceVersion"] {
		t.Fatalf("sourceVersion should change when content changes in the same second, got %#v", firstPayload["sourceVersion"])
	}
	if firstPayload["contentVersionHash"] == "" || secondPayload["contentVersionHash"] == "" {
		t.Fatalf("expected contentVersionHash in payloads, got %#v and %#v", firstPayload, secondPayload)
	}
	if firstPayload["checksumSha256"] != "checksum-1" || secondPayload["checksumSha256"] != "checksum-2" {
		t.Fatalf("expected checksum in payloads, got %#v and %#v", firstPayload, secondPayload)
	}
	firstObject := firstEnvelope["object"].(map[string]any)
	if firstObject["sourceVersion"] != firstPayload["sourceVersion"] {
		t.Fatalf("object sourceVersion should mirror payload sourceVersion, object=%#v payload=%#v", firstObject, firstPayload)
	}
	firstMetadata := firstPayload["metadata"].(map[string]any)
	if firstMetadata["codriveStorageObjectId"] != "object-1" || firstMetadata["contentVersionHash"] != firstPayload["contentVersionHash"] {
		t.Fatalf("expected metadata trace fields, got %#v", firstMetadata)
	}
}
