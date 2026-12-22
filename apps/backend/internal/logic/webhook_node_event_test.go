package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

func TestProjectCreatedWebhookIncludesWikiIDFromMappingFallback(t *testing.T) {
	webhookRepo := &fakeWebhookRepo{}
	svcCtx := &svc.ServiceContext{
		WebhookRepo: webhookRepo,
		KnowledgeMappingRepo: &fakeAPIKnowledgeMappingRepo{record: repo.KnowledgeMappingRecord{
			ID:        "mapping-1",
			ProjectID: "project-1",
			WikiID:    "wiki-1",
			Enabled:   true,
		}},
	}
	project := types.LifecycleProject{
		ID:         "project-1",
		ProjectKey: "CODRIVE-PROJ",
		Name:       "支付项目",
		SpaceID:    "space-1",
		Status:     "TODO",
		UpdatedAt:  time.Now().Unix(),
	}

	if err := publishProjectWebhookEvent(context.Background(), svcCtx, project, "project.created"); err != nil {
		t.Fatalf("publishProjectWebhookEvent: %v", err)
	}
	if len(webhookRepo.events) != 1 {
		t.Fatalf("expected one webhook event, got %d", len(webhookRepo.events))
	}
	var envelope struct {
		Payload map[string]any `json:"payload"`
	}
	if err := json.Unmarshal(webhookRepo.events[0].Payload, &envelope); err != nil {
		t.Fatalf("decode webhook payload: %v", err)
	}
	if envelope.Payload["wikiId"] != "wiki-1" || envelope.Payload["nexusWikiId"] != "wiki-1" {
		t.Fatalf("payload missing wiki id: %#v", envelope.Payload)
	}
	metadata, ok := envelope.Payload["metadata"].(map[string]any)
	if !ok || metadata["wikiId"] != "wiki-1" || metadata["nexusWikiId"] != "wiki-1" {
		t.Fatalf("metadata missing wiki id: %#v", envelope.Payload["metadata"])
	}
	snapshot, ok := envelope.Payload["snapshot"].(map[string]any)
	if !ok || snapshot["wikiId"] != "wiki-1" || snapshot["nexusWikiId"] != "wiki-1" {
		t.Fatalf("snapshot missing wiki id: %#v", envelope.Payload["snapshot"])
	}
}

func TestProjectCreatedWebhookRequiresWikiID(t *testing.T) {
	webhookRepo := &fakeWebhookRepo{}
	svcCtx := &svc.ServiceContext{WebhookRepo: webhookRepo}
	project := types.LifecycleProject{
		ID:         "project-1",
		ProjectKey: "CODRIVE-PROJ",
		Name:       "支付项目",
		SpaceID:    "space-1",
		Status:     "TODO",
		UpdatedAt:  time.Now().Unix(),
	}

	err := publishProjectWebhookEvent(context.Background(), svcCtx, project, "project.created")
	if err == nil || !strings.Contains(err.Error(), "requires wikiId") {
		t.Fatalf("expected missing wikiId error, got %v", err)
	}
	if len(webhookRepo.events) != 0 {
		t.Fatalf("expected no webhook event, got %d", len(webhookRepo.events))
	}
}

func TestPublishRequirementNodeStatusChangedCreatesWebhookEvent(t *testing.T) {
	webhookRepo := &fakeWebhookRepo{}
	usersModel, usersMock, cleanupUsers := newWebhookUsersModelSQLMock(t)
	defer cleanupUsers()
	expectWebhookUsersByKeys(usersMock, []string{"user-1"}, &model.Users{Id: "user-1", Username: "节点负责人"})
	svcCtx := &svc.ServiceContext{WebhookRepo: webhookRepo, ModelStores: svc.ModelStores{UsersModel: usersModel}}
	now := time.Date(2026, 6, 15, 10, 30, 0, 0, time.UTC)
	requirement := &model.Requirements{
		Id:        "req-1",
		ProjectId: sql.NullString{String: "project-1", Valid: true},
	}
	node := &model.RequirementNodes{
		Id:                 "node-1",
		RequirementId:      "req-1",
		NodeCode:           "review",
		Title:              "评审节点",
		NodeType:           "review",
		Status:             "running",
		SortOrder:          2,
		CanSkip:            false,
		CreatedAt:          now.Add(-time.Hour),
		UpdatedAt:          now,
		Description:        sql.NullString{String: "节点描述", Valid: true},
		AssigneeUserId:     sql.NullString{String: "user-1", Valid: true},
		SkillId:            sql.NullString{String: "skill-1", Valid: true},
		PromptTemplate:     sql.NullString{String: "prompt", Valid: true},
		RequirementPhaseId: "phase-1",
		RoleId:             "role-1",
		InputContext:       `{"a":1}`,
		OutputSummary:      "summary",
		EstimateDays:       sql.NullString{String: "1", Valid: true},
		StartedAt:          sql.NullTime{Time: now.Add(-30 * time.Minute), Valid: true},
		CompletedAt:        sql.NullTime{},
		CreatedBy:          sql.NullString{String: "user-1", Valid: true},
		UpdatedBy:          sql.NullString{String: "user-2", Valid: true},
		RollbackMarkType:   sql.NullString{},
	}

	if err := publishRequirementNodeWebhookEvent(context.Background(), svcCtx, requirement, node, "node.status_changed"); err != nil {
		t.Fatalf("publishRequirementNodeWebhookEvent: %v", err)
	}
	if len(webhookRepo.events) != 1 {
		t.Fatalf("expected one webhook event, got %d", len(webhookRepo.events))
	}
	event := webhookRepo.events[0]
	if event.EventType != "node.status_changed" || event.AggregateType != "node" || event.AggregateID != "node-1" {
		t.Fatalf("unexpected event identity: %#v", event)
	}
	if event.ScopeType != "project" || event.ScopeID != "project-1" {
		t.Fatalf("unexpected event scope: %#v", event)
	}
	if event.ObjectType != "node" || event.ObjectID != "node-1" {
		t.Fatalf("unexpected object: %#v", event)
	}
	if event.AggregateVersion != now.UnixNano() {
		t.Fatalf("aggregate version = %d, want %d", event.AggregateVersion, now.UnixNano())
	}

	var envelope struct {
		EventType string         `json:"eventType"`
		Scope     map[string]any `json:"scope"`
		Object    map[string]any `json:"object"`
		Payload   map[string]any `json:"payload"`
	}
	if err := json.Unmarshal(event.Payload, &envelope); err != nil {
		t.Fatalf("decode webhook payload: %v", err)
	}
	if envelope.EventType != "node.status_changed" {
		t.Fatalf("envelope eventType = %q", envelope.EventType)
	}
	if envelope.Scope["projectId"] != "project-1" || envelope.Scope["requirementId"] != "req-1" || envelope.Scope["nodeId"] != "node-1" {
		t.Fatalf("unexpected envelope scope: %#v", envelope.Scope)
	}
	if envelope.Object["type"] != "node" || envelope.Object["id"] != "node-1" {
		t.Fatalf("unexpected envelope object: %#v", envelope.Object)
	}
	if envelope.Payload["status"] != "running" || envelope.Payload["nodeCode"] != "review" || envelope.Payload["title"] != "评审节点" || envelope.Payload["assigneeName"] != "节点负责人" {
		t.Fatalf("unexpected payload: %#v", envelope.Payload)
	}
	metadata, ok := envelope.Payload["metadata"].(map[string]any)
	if !ok || metadata["codriveNodeId"] != "node-1" || metadata["assigneeName"] != "节点负责人" {
		t.Fatalf("unexpected metadata: %#v", envelope.Payload["metadata"])
	}
	if _, ok := metadata["codriveProjectId"]; ok {
		t.Fatalf("node metadata must not promote parent projectId: %#v", metadata)
	}
}

func TestPublishRequirementNodesWebhookEventsBatchesAssigneeNameLookup(t *testing.T) {
	webhookRepo := &fakeWebhookRepo{}
	usersModel, usersMock, cleanupUsers := newWebhookUsersModelSQLMock(t)
	defer cleanupUsers()
	expectWebhookUsersByKeys(usersMock, []string{"user-1"}, &model.Users{Id: "user-1", Username: "批量负责人"})
	svcCtx := &svc.ServiceContext{WebhookRepo: webhookRepo, ModelStores: svc.ModelStores{UsersModel: usersModel}}
	now := time.Date(2026, 6, 15, 10, 30, 0, 0, time.UTC)
	requirement := &model.Requirements{
		Id:        "req-1",
		ProjectId: sql.NullString{String: "project-1", Valid: true},
	}
	nodes := []*model.RequirementNodes{
		{
			Id:             "node-1",
			RequirementId:  "req-1",
			NodeCode:       "design",
			Title:          "设计节点",
			Status:         "running",
			AssigneeUserId: sql.NullString{String: "user-1", Valid: true},
			CreatedAt:      now,
			UpdatedAt:      now,
		},
		{
			Id:             "node-2",
			RequirementId:  "req-1",
			NodeCode:       "dev",
			Title:          "开发节点",
			Status:         "pending",
			AssigneeUserId: sql.NullString{String: "user-1", Valid: true},
			CreatedAt:      now,
			UpdatedAt:      now,
		},
	}

	if err := publishRequirementNodesWebhookEventsAt(context.Background(), svcCtx, requirement, nodes, "node.status_changed", 0); err != nil {
		t.Fatalf("publishRequirementNodesWebhookEventsAt: %v", err)
	}
	if len(webhookRepo.events) != 2 {
		t.Fatalf("expected two webhook events, got %d", len(webhookRepo.events))
	}
	for _, event := range webhookRepo.events {
		var envelope struct {
			Payload map[string]any `json:"payload"`
		}
		if err := json.Unmarshal(event.Payload, &envelope); err != nil {
			t.Fatalf("decode webhook payload: %v", err)
		}
		if envelope.Payload["assigneeUserId"] != "user-1" || envelope.Payload["assigneeName"] != "批量负责人" {
			t.Fatalf("node payload missing assignee name: %#v", envelope.Payload)
		}
	}
}

func TestPublishRequirementNodeStatusChangedDonePayload(t *testing.T) {
	webhookRepo := &fakeWebhookRepo{}
	svcCtx := &svc.ServiceContext{WebhookRepo: webhookRepo}
	completedAt := time.Date(2026, 6, 26, 11, 7, 29, 0, time.UTC)
	requirement := &model.Requirements{
		Id:        "req-1",
		ProjectId: sql.NullString{String: "project-1", Valid: true},
	}
	node := &model.RequirementNodes{
		Id:            "node-1",
		RequirementId: "req-1",
		NodeCode:      "technical_plan",
		Title:         "技术方案确认",
		NodeType:      "task",
		Status:        string(types.LifecycleCardStatusDone),
		CreatedAt:     completedAt.Add(-time.Hour),
		UpdatedAt:     completedAt,
		CompletedAt:   sql.NullTime{Time: completedAt, Valid: true},
	}

	if err := publishRequirementNodeWebhookEvent(context.Background(), svcCtx, requirement, node, "node.status_changed"); err != nil {
		t.Fatalf("publishRequirementNodeWebhookEvent: %v", err)
	}
	if len(webhookRepo.events) != 1 {
		t.Fatalf("expected one webhook event, got %d", len(webhookRepo.events))
	}
	var envelope struct {
		Payload map[string]any `json:"payload"`
	}
	if err := json.Unmarshal(webhookRepo.events[0].Payload, &envelope); err != nil {
		t.Fatalf("decode webhook payload: %v", err)
	}
	if envelope.Payload["status"] != string(types.LifecycleCardStatusDone) {
		t.Fatalf("status = %#v, want done", envelope.Payload["status"])
	}
	if envelope.Payload["completedAt"] != float64(completedAt.Unix()) {
		t.Fatalf("completedAt = %#v, want %d", envelope.Payload["completedAt"], completedAt.Unix())
	}
	metadata, ok := envelope.Payload["metadata"].(map[string]any)
	if !ok || metadata["codriveNodeId"] != "node-1" || metadata["codriveRequirementId"] != "req-1" {
		t.Fatalf("unexpected metadata: %#v", envelope.Payload["metadata"])
	}
}

func TestPublishBugReplyCommentCreatesWebhookEvent(t *testing.T) {
	webhookRepo := &fakeWebhookRepo{}
	svcCtx := &svc.ServiceContext{
		WebhookRepo: webhookRepo,
		ModelStores: svc.ModelStores{BugsModel: &workItemWebhookBugsModel{bug: &model.Bugs{
			Id:                "bug-1",
			PrimaryBusinessId: "business-1",
		}}},
		SpaceIDQueryRepo: &workItemWebhookSpaceQuery{spaceID: "space-1"},
	}
	now := time.Date(2026, 7, 3, 10, 30, 0, 0, time.UTC)
	comment := repo.CommentRecord{
		ID:               "comment-2",
		EntityType:       string(types.CommentEntityTypeBug),
		EntityID:         "bug-1",
		ParentID:         "comment-1",
		Content:          "复现确认，已补充日志",
		MentionedUserIDs: []string{"user-2"},
		CreatedBy:        "user-1",
		CreatedAt:        now,
		UpdatedAt:        now,
	}

	if err := publishCommentWebhookEvent(context.Background(), svcCtx, comment, "user-1"); err != nil {
		t.Fatalf("publishCommentWebhookEvent: %v", err)
	}
	if len(webhookRepo.events) != 1 {
		t.Fatalf("expected one webhook event, got %d", len(webhookRepo.events))
	}
	event := webhookRepo.events[0]
	if event.EventType != "bug.comment_changed" || event.AggregateType != "comment" || event.AggregateID != "comment-2" {
		t.Fatalf("unexpected event identity: %#v", event)
	}
	if event.ObjectType != "comment" || event.ObjectID != "comment-2" {
		t.Fatalf("unexpected object: %#v", event)
	}

	var envelope struct {
		EventType string         `json:"eventType"`
		Scope     map[string]any `json:"scope"`
		Payload   map[string]any `json:"payload"`
		Links     map[string]any `json:"links"`
	}
	if err := json.Unmarshal(event.Payload, &envelope); err != nil {
		t.Fatalf("decode webhook payload: %v", err)
	}
	if envelope.EventType != "bug.comment_changed" {
		t.Fatalf("envelope eventType = %q", envelope.EventType)
	}
	if envelope.Scope["entityType"] != "bug" || envelope.Scope["bugId"] != "bug-1" || envelope.Scope["parentCommentId"] != "comment-1" {
		t.Fatalf("unexpected scope: %#v", envelope.Scope)
	}
	if envelope.Payload["commentType"] != "reply" || envelope.Payload["entityType"] != "bug" {
		t.Fatalf("unexpected payload: %#v", envelope.Payload)
	}
	if envelope.Payload["entityId"] != "bug-1" || envelope.Payload["parentId"] != "comment-1" || envelope.Payload["body"] != "复现确认，已补充日志" {
		t.Fatalf("unexpected payload details: %#v", envelope.Payload)
	}
	if _, ok := envelope.Links["bug"]; !ok {
		t.Fatalf("missing bug link: %#v", envelope.Links)
	}
	if _, ok := envelope.Links["parentComment"]; !ok {
		t.Fatalf("missing parent comment link: %#v", envelope.Links)
	}
}

func TestPublishBugStatusChangedCreatesWebhookEvent(t *testing.T) {
	webhookRepo := &fakeWebhookRepo{}
	usersModel, usersMock, cleanupUsers := newWebhookUsersModelSQLMock(t)
	defer cleanupUsers()
	expectWebhookUsersByKeys(
		usersMock,
		[]string{"discoverer-1", "assignee-1"},
		&model.Users{Id: "discoverer-1", Username: "发现人"},
		&model.Users{Id: "assignee-1", Username: "处理人"},
	)
	svcCtx := &svc.ServiceContext{WebhookRepo: webhookRepo, ModelStores: svc.ModelStores{
		UsersModel:        usersModel,
		RequirementsModel: &workItemWebhookRequirementsModel{spaceID: "space-requirement"},
	}}
	now := time.Date(2026, 7, 3, 11, 0, 0, 0, time.UTC)
	bug := &model.Bugs{
		Id:                "bug-1",
		BugNo:             "BUG-1",
		Title:             "登录失败",
		Description:       "输入正确密码仍失败",
		Severity:          "major",
		BugType:           "functional",
		ClientType:        "web",
		DiscoveryMethod:   "manual",
		DiscoveryPhase:    "test",
		Reproducible:      "consistent",
		Status:            "handling",
		ProjectId:         sql.NullString{String: "project-1", Valid: true},
		RequirementId:     sql.NullString{String: "req-1", Valid: true},
		PrimaryBusinessId: "biz-1",
		DiscovererId:      sql.NullString{String: "discoverer-1", Valid: true},
		AssigneeUserId:    sql.NullString{String: "assignee-1", Valid: true},
		CreatedAt:         now.Add(-time.Hour),
		UpdatedAt:         now,
	}

	if err := publishBugWebhookEvent(context.Background(), svcCtx, bug, "bug.status_changed"); err != nil {
		t.Fatalf("publishBugWebhookEvent: %v", err)
	}
	if len(webhookRepo.events) != 1 {
		t.Fatalf("expected one webhook event, got %d", len(webhookRepo.events))
	}
	event := webhookRepo.events[0]
	if event.EventType != "bug.status_changed" || event.AggregateType != "bug" || event.AggregateID != "bug-1" {
		t.Fatalf("unexpected event identity: %#v", event)
	}
	if event.ScopeType != "space" || event.ScopeID != "space-requirement" {
		t.Fatalf("unexpected event scope: %#v", event)
	}

	var envelope struct {
		EventType string         `json:"eventType"`
		Scope     map[string]any `json:"scope"`
		Object    map[string]any `json:"object"`
		Payload   map[string]any `json:"payload"`
		Links     map[string]any `json:"links"`
	}
	if err := json.Unmarshal(event.Payload, &envelope); err != nil {
		t.Fatalf("decode webhook payload: %v", err)
	}
	if envelope.EventType != "bug.status_changed" {
		t.Fatalf("envelope eventType = %q", envelope.EventType)
	}
	if envelope.Scope["projectId"] != "project-1" || envelope.Scope["requirementId"] != "req-1" || envelope.Scope["bugId"] != "bug-1" {
		t.Fatalf("unexpected scope: %#v", envelope.Scope)
	}
	if envelope.Scope["businessId"] != "biz-1" || envelope.Scope["businessLineId"] != "biz-1" {
		t.Fatalf("bug scope missing business line: %#v", envelope.Scope)
	}
	if envelope.Object["type"] != "bug" || envelope.Object["id"] != "bug-1" {
		t.Fatalf("unexpected object: %#v", envelope.Object)
	}
	if envelope.Payload["status"] != "handling" || envelope.Payload["bugId"] != "bug-1" || envelope.Payload["title"] != "登录失败" || envelope.Payload["discovererName"] != "发现人" || envelope.Payload["assigneeName"] != "处理人" || envelope.Payload["businessId"] != "biz-1" || envelope.Payload["businessLineId"] != "biz-1" {
		t.Fatalf("unexpected payload: %#v", envelope.Payload)
	}
	metadata, ok := envelope.Payload["metadata"].(map[string]any)
	if !ok || metadata["discovererId"] != "discoverer-1" || metadata["discovererName"] != "发现人" || metadata["assigneeUserId"] != "assignee-1" || metadata["assigneeName"] != "处理人" {
		t.Fatalf("unexpected metadata: %#v", envelope.Payload["metadata"])
	}
	if _, ok := envelope.Links["bug"]; !ok {
		t.Fatalf("missing bug link: %#v", envelope.Links)
	}
	if _, ok := envelope.Links["requirement"]; !ok {
		t.Fatalf("missing requirement link: %#v", envelope.Links)
	}
}

func TestPublishBugWebhookWithoutDirectProjectUsesParentRequirementSpace(t *testing.T) {
	webhookRepo := &fakeWebhookRepo{}
	svcCtx := &svc.ServiceContext{
		WebhookRepo: webhookRepo,
		ModelStores: svc.ModelStores{
			RequirementsModel: &workItemWebhookRequirementsModel{spaceID: "space-parent"},
		},
		SpaceIDQueryRepo: &workItemWebhookSpaceQuery{spaceID: "space-business"},
	}
	now := time.Unix(1800000400, 0).UTC()
	bug := &model.Bugs{
		Id:                "bug-parented",
		BugNo:             "BUG-100",
		Title:             "parented bug",
		Status:            "new",
		RequirementId:     sql.NullString{String: "requirement-parent", Valid: true},
		PrimaryBusinessId: "business-1",
		CreatedAt:         now,
		UpdatedAt:         now,
	}

	if err := publishBugWebhookEvent(context.Background(), svcCtx, bug, "bug.created"); err != nil {
		t.Fatalf("publish parented Bug webhook: %v", err)
	}
	if len(webhookRepo.events) != 1 {
		t.Fatalf("events = %d, want 1", len(webhookRepo.events))
	}
	event := webhookRepo.events[0]
	if event.ScopeType != "space" || event.ScopeID != "space-parent" {
		t.Fatalf("event scope = %s/%s, want space/space-parent", event.ScopeType, event.ScopeID)
	}
	var envelope struct {
		Scope   map[string]any `json:"scope"`
		Payload map[string]any `json:"payload"`
	}
	if err := json.Unmarshal(event.Payload, &envelope); err != nil {
		t.Fatalf("decode parented Bug webhook: %v", err)
	}
	if envelope.Scope["spaceId"] != "space-parent" || envelope.Payload["spaceId"] != "space-parent" {
		t.Fatalf("parent Requirement space missing: scope=%#v payload=%#v", envelope.Scope, envelope.Payload)
	}
	if envelope.Scope["projectId"] != "" || envelope.Payload["projectId"] != "" {
		t.Fatalf("routing must not invent a direct Bug project: scope=%#v payload=%#v", envelope.Scope, envelope.Payload)
	}
}

func TestPublishBugCommentWithoutDirectProjectUsesBugSpace(t *testing.T) {
	webhookRepo := &fakeWebhookRepo{}
	svcCtx := &svc.ServiceContext{
		WebhookRepo: webhookRepo,
		ModelStores: svc.ModelStores{
			BugsModel: &workItemWebhookBugsModel{bug: &model.Bugs{
				Id:                "bug-standalone",
				PrimaryBusinessId: "business-standalone",
			}},
		},
		SpaceIDQueryRepo: &workItemWebhookSpaceQuery{spaceID: "space-standalone"},
	}
	now := time.Unix(1800000401, 0).UTC()
	comment := repo.CommentRecord{
		ID:         "comment-standalone",
		EntityType: string(types.CommentEntityTypeBug),
		EntityID:   "bug-standalone",
		Content:    "root cause",
		CreatedAt:  now,
		UpdatedAt:  now,
	}

	if err := publishCommentWebhookEvent(context.Background(), svcCtx, comment, "user-1"); err != nil {
		t.Fatalf("publish standalone Bug comment webhook: %v", err)
	}
	if len(webhookRepo.events) != 1 {
		t.Fatalf("events = %d, want 1", len(webhookRepo.events))
	}
	if event := webhookRepo.events[0]; event.ScopeType != "space" || event.ScopeID != "space-standalone" {
		t.Fatalf("event scope = %#v, want space/space-standalone", event)
	}
}

func TestPublishProjectWebhookIncludesLeadAndCollaborationBusinessIDs(t *testing.T) {
	webhookRepo := &fakeWebhookRepo{}
	svcCtx := &svc.ServiceContext{WebhookRepo: webhookRepo}
	project := types.LifecycleProject{
		ID:             "project-1",
		Name:           "项目一",
		SpaceID:        "space-1",
		BusinessID:     "launch-biz",
		LeadBusinessID: "lead-biz",
		BusinessIDs:    []string{"collab-a", "collab-b"},
		Status:         "in_progress",
		UpdatedAt:      time.Date(2026, 7, 3, 12, 0, 0, 0, time.UTC).Unix(),
	}

	if err := publishProjectWebhookEvent(context.Background(), svcCtx, project, "project.updated"); err != nil {
		t.Fatalf("publishProjectWebhookEvent: %v", err)
	}
	if len(webhookRepo.events) != 1 {
		t.Fatalf("expected one webhook event, got %d", len(webhookRepo.events))
	}
	var envelope struct {
		Payload map[string]any `json:"payload"`
	}
	if err := json.Unmarshal(webhookRepo.events[0].Payload, &envelope); err != nil {
		t.Fatalf("decode webhook payload: %v", err)
	}
	if envelope.Payload["businessId"] != "launch-biz" || envelope.Payload["leadBusinessId"] != "lead-biz" {
		t.Fatalf("unexpected business fields: %#v", envelope.Payload)
	}
	gotCollab, ok := envelope.Payload["collaborationBusinessIds"].([]any)
	if !ok || len(gotCollab) != 2 || gotCollab[0] != "collab-a" || gotCollab[1] != "collab-b" {
		t.Fatalf("unexpected collaborationBusinessIds: %#v", envelope.Payload["collaborationBusinessIds"])
	}
	gotBusinessIDs, ok := envelope.Payload["businessIds"].([]any)
	if !ok || len(gotBusinessIDs) != 2 || gotBusinessIDs[0] != "collab-a" || gotBusinessIDs[1] != "collab-b" {
		t.Fatalf("unexpected businessIds: %#v", envelope.Payload["businessIds"])
	}
}

func TestPublishRequirementNodeStatusChangedIgnoresMissingWebhookOutbox(t *testing.T) {
	webhookRepo := &fakeWebhookRepo{createEventErr: errors.New(`ERROR: relation "webhook_events" does not exist (SQLSTATE 42P01)`)}
	svcCtx := &svc.ServiceContext{WebhookRepo: webhookRepo}
	now := time.Date(2026, 6, 15, 10, 30, 0, 0, time.UTC)
	requirement := &model.Requirements{
		Id:        "req-1",
		ProjectId: sql.NullString{String: "project-1", Valid: true},
	}
	node := &model.RequirementNodes{
		Id:        "node-1",
		Status:    "running",
		CreatedAt: now,
		UpdatedAt: now,
	}

	if err := publishRequirementNodeWebhookEvent(context.Background(), svcCtx, requirement, node, "node.status_changed"); err != nil {
		t.Fatalf("missing webhook outbox should not block node status change, got: %v", err)
	}
}

func TestPublishRequirementWebhookEventIncludesFullContextSnapshot(t *testing.T) {
	webhookRepo := &fakeWebhookRepo{}
	usersModel, usersMock, cleanupUsers := newWebhookUsersModelSQLMock(t)
	defer cleanupUsers()
	expectWebhookUsersByKeys(usersMock, []string{"creator-1", "owner-1"}, &model.Users{Id: "owner-1", Username: "负责人"})
	svcCtx := &svc.ServiceContext{WebhookRepo: webhookRepo, ModelStores: svc.ModelStores{UsersModel: usersModel}}
	requirement := types.LifecycleRequirement{
		ID:              "req-1",
		RequirementNo:   "REQ-1",
		Title:           "完整需求",
		Description:     "需求描述",
		ProjectID:       "project-1",
		SpaceID:         "space-1",
		BusinessIDs:     []string{"biz-1", "biz-2"},
		Priority:        "P1",
		Status:          types.LifecycleRequirementStatusInProgress,
		OwnerUserID:     "owner-1",
		CreatorID:       "creator-1",
		CreatorName:     "创建者",
		TemplateID:      "tpl-1",
		TemplateName:    "默认模板",
		TemplateVersion: 2,
		Members: []types.LifecycleProjectRoleGroup{{
			RoleID: "role-1",
			Users:  []types.LifecycleProjectRoleUser{{UserID: "user-1", Username: "成员"}},
		}},
		Cards: map[string]types.LifecycleCardState{
			"P1": {
				CardID:            "P1",
				NodeCode:          "P1",
				NodeID:            "node-p1",
				RequirementNodeID: "node-p1",
				Status:            types.LifecycleCardStatusDone,
				StatusText:        "已完成",
			},
		},
		Phases: []types.LifecyclePhase{{
			PhaseCode: "phase-1",
			PhaseName: "阶段一",
			Cards: []types.LifecyclePhaseCard{{
				CardID:            "P1",
				NodeCode:          "P1",
				NodeID:            "node-p1",
				RequirementNodeID: "node-p1",
				Status:            types.LifecycleCardStatusDone,
			}},
		}},
		CreatedAt: 100,
		UpdatedAt: 200,
	}

	if err := publishRequirementWebhookEvent(context.Background(), svcCtx, requirement, "requirement.updated"); err != nil {
		t.Fatalf("publishRequirementWebhookEvent: %v", err)
	}
	if len(webhookRepo.events) != 1 {
		t.Fatalf("expected one webhook event, got %d", len(webhookRepo.events))
	}
	var envelope struct {
		Payload map[string]any `json:"payload"`
	}
	if err := json.Unmarshal(webhookRepo.events[0].Payload, &envelope); err != nil {
		t.Fatalf("decode webhook payload: %v", err)
	}
	if envelope.Payload["creatorId"] != "creator-1" || envelope.Payload["createdById"] != "creator-1" || envelope.Payload["createdByName"] != "创建者" || envelope.Payload["ownerUserId"] != "owner-1" || envelope.Payload["ownerName"] != "负责人" || envelope.Payload["templateVersion"].(float64) != 2 {
		t.Fatalf("payload missing full requirement fields: %#v", envelope.Payload)
	}
	if envelope.Payload["businessId"] != "biz-1" || envelope.Payload["businessLineId"] != "biz-1" {
		t.Fatalf("payload missing requirement business line: %#v", envelope.Payload)
	}
	metadata, ok := envelope.Payload["metadata"].(map[string]any)
	if !ok || metadata["ownerUserId"] != "owner-1" || metadata["ownerName"] != "负责人" {
		t.Fatalf("payload metadata missing owner name: %#v", envelope.Payload["metadata"])
	}
	if _, ok := envelope.Payload["members"].([]any); !ok {
		t.Fatalf("payload missing members: %#v", envelope.Payload["members"])
	}
	cards, ok := envelope.Payload["cards"].(map[string]any)
	if !ok {
		t.Fatalf("payload missing cards: %#v", envelope.Payload["cards"])
	}
	card, ok := cards["P1"].(map[string]any)
	if !ok || card["nodeId"] != "node-p1" || card["requirementNodeId"] != "node-p1" || card["cardId"] != "P1" || card["nodeCode"] != "P1" {
		t.Fatalf("payload card missing stable node identity: %#v", cards["P1"])
	}
	phases, ok := envelope.Payload["phases"].([]any)
	if !ok || len(phases) != 1 {
		t.Fatalf("payload missing phases: %#v", envelope.Payload["phases"])
	}
	phaseCards, ok := phases[0].(map[string]any)["cards"].([]any)
	if !ok || len(phaseCards) != 1 {
		t.Fatalf("payload missing phase cards: %#v", phases[0])
	}
	phaseCard, ok := phaseCards[0].(map[string]any)
	if !ok || phaseCard["nodeId"] != "node-p1" || phaseCard["requirementNodeId"] != "node-p1" {
		t.Fatalf("payload phase card missing stable node identity: %#v", phaseCards[0])
	}
	snapshot, ok := envelope.Payload["snapshot"].(map[string]any)
	if !ok || snapshot["id"] != "req-1" || snapshot["creatorId"] != "creator-1" {
		t.Fatalf("payload missing snapshot: %#v", envelope.Payload["snapshot"])
	}
}

func TestPublishRequirementCommentWebhookEventUsesStableCommentIDAndDeletePayload(t *testing.T) {
	webhookRepo := &fakeWebhookRepo{}
	svcCtx := &svc.ServiceContext{WebhookRepo: webhookRepo}
	occurredAt := time.Date(2026, 7, 1, 9, 30, 0, 123, time.UTC)
	requirement := &model.Requirements{
		Id:        "req-1",
		ProjectId: sql.NullString{String: "project-1", Valid: true},
		UpdatedAt: occurredAt.Add(-time.Hour),
	}

	if err := publishRequirementCommentWebhookEvent(context.Background(), svcCtx, requirement, nil, "comment-1", "user-1", "同步评论", "deleted", occurredAt); err != nil {
		t.Fatalf("publishRequirementCommentWebhookEvent: %v", err)
	}
	if len(webhookRepo.events) != 1 {
		t.Fatalf("expected one webhook event, got %d", len(webhookRepo.events))
	}
	event := webhookRepo.events[0]
	if event.EventType != "requirement.comment_changed" || event.AggregateType != "requirement_comment" || event.AggregateID != "comment-1" {
		t.Fatalf("unexpected event identity: %#v", event)
	}
	if event.ObjectType != "comment" || event.ObjectID != "comment-1" {
		t.Fatalf("unexpected comment object: %#v", event)
	}
	if event.AggregateVersion != occurredAt.UnixNano() {
		t.Fatalf("aggregate version = %d, want %d", event.AggregateVersion, occurredAt.UnixNano())
	}

	var envelope struct {
		Object  map[string]any `json:"object"`
		Payload map[string]any `json:"payload"`
	}
	if err := json.Unmarshal(event.Payload, &envelope); err != nil {
		t.Fatalf("decode webhook payload: %v", err)
	}
	if envelope.Object["id"] != "comment-1" || envelope.Payload["commentId"] != "comment-1" {
		t.Fatalf("payload should use stable comment id: object=%#v payload=%#v", envelope.Object, envelope.Payload)
	}
	if envelope.Payload["status"] != "deleted" || envelope.Payload["deleted"] != true || envelope.Payload["archived"] != true || envelope.Payload["action"] != "deleted" {
		t.Fatalf("deleted comment event should carry deleted markers: %#v", envelope.Payload)
	}
	if envelope.Payload["actorUserId"] != "user-1" || envelope.Payload["authorUserId"] != "user-1" || envelope.Payload["createdById"] != "user-1" {
		t.Fatalf("comment event should carry structured author ids: %#v", envelope.Payload)
	}
}

func TestRunRequirementCardSkillPublishesLifecycleWebhookEvents(t *testing.T) {
	webhookRepo := &fakeWebhookRepo{}
	now := time.Date(2026, 7, 2, 9, 30, 0, 0, time.UTC)
	cardID := "design"
	reqExtra, err := writeExtraBucket(nil, lifecycleRequirementExtra{
		ProjectID: "project-1",
		CreatorID: "user-1",
		Members: []types.CreateLifecycleProjectMemberRoleGroup{{
			RoleKey: "DEV",
			Users:   []string{"user-1"},
		}},
		Cards: map[string]types.LifecycleCardState{
			cardID: {Status: types.LifecycleCardStatusPending},
		},
	})
	if err != nil {
		t.Fatalf("write requirement extra: %v", err)
	}
	nodeExtra, err := writeExtraBucket(nil, lifecycleNodeExtra{
		CardID: cardID,
		Schedules: []lifecycleNodeSchedule{{
			AssigneeUserID: "user-1",
		}},
	})
	if err != nil {
		t.Fatalf("write node extra: %v", err)
	}
	requirement := &model.Requirements{
		Id:               "req-run-skill",
		RequirementNo:    "REQ-RUN",
		ProjectId:        sql.NullString{String: "project-1", Valid: true},
		Title:            "运行技能需求",
		Description:      "验证卡片技能运行事件",
		Priority:         "P1",
		Status:           "TODO",
		CurrentPhaseCode: cardID,
		CreatedAt:        now.Add(-time.Hour),
		UpdatedAt:        now.Add(-time.Minute),
		CreatedBy:        sql.NullString{String: "user-1", Valid: true},
		Extra:            reqExtra,
	}
	phase := &model.RequirementPhases{
		Id:            "phase-run-skill",
		RequirementId: requirement.Id,
		PhaseCode:     "phase-1",
		PhaseName:     "阶段一",
		PhaseOrder:    1,
		Status:        "active",
		CreatedAt:     now.Add(-time.Hour),
		UpdatedAt:     now.Add(-time.Minute),
	}
	node := &model.RequirementNodes{
		Id:                 "node-run-skill",
		RequirementId:      requirement.Id,
		RequirementPhaseId: phase.Id,
		RoleId:             "role-dev",
		AssigneeUserId:     sql.NullString{String: "user-1", Valid: true},
		NodeCode:           cardID,
		Title:              "设计卡片",
		NodeType:           "task",
		Status:             string(types.LifecycleCardStatusPending),
		SortOrder:          1,
		CreatedAt:          now.Add(-time.Hour),
		UpdatedAt:          now.Add(-time.Minute),
		Extra:              nodeExtra,
	}
	reqModel := &runSkillRequirementsModel{row: requirement}
	nodeModel := &runSkillRequirementNodesModel{node: node}
	taskModel := &runSkillRequirementTasksModel{}
	logic := NewLifecycleAPILogic(context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1"), &svc.ServiceContext{
		ModelStores: svc.ModelStores{
			RequirementsModel:      reqModel,
			RequirementPhasesModel: &runSkillRequirementPhasesModel{phase: phase},
			RequirementNodesModel:  nodeModel,
			RequirementTasksModel:  taskModel,
		},
		ProjectRepo: newProjectWebhookProjectRepo(),
		WebhookRepo: webhookRepo,
	})

	resp, err := logic.RunRequirementCardSkill(requirement.Id, cardID, &types.LifecycleRunRequirementSkillRequest{SkillID: "skill-one"})
	if err != nil {
		t.Fatalf("RunRequirementCardSkill: %v", err)
	}
	if resp.Task == nil || resp.Task.RequirementID != requirement.Id || resp.Task.RequirementNodeID != node.Id {
		t.Fatalf("unexpected task response: %#v", resp.Task)
	}
	if reqModel.updateCalls != 1 {
		t.Fatalf("expected requirement update once, got %d", reqModel.updateCalls)
	}
	if nodeModel.updateRuntimeCalls != 1 || node.Status != string(types.LifecycleCardStatusActive) {
		t.Fatalf("node runtime not updated, calls=%d status=%q", nodeModel.updateRuntimeCalls, node.Status)
	}
	waitForWebhookEventCount(t, webhookRepo, 3)
	events := snapshotFakeWebhookEvents(webhookRepo)
	if len(events) != 3 {
		t.Fatalf("expected task/node/requirement webhook events, got %d: %#v", len(events), events)
	}
	eventsByType := make(map[string]repo.WebhookEventRecord, len(events))
	gotTypes := make([]string, 0, len(events))
	for _, event := range events {
		eventsByType[event.EventType] = event
		gotTypes = append(gotTypes, event.EventType)
	}
	wantTypes := []string{"task.created", "node.status_changed", "requirement.updated"}
	for _, eventType := range wantTypes {
		if _, ok := eventsByType[eventType]; !ok {
			t.Fatalf("missing %q webhook event (all=%#v)", eventType, gotTypes)
		}
	}
	for _, event := range events {
		if event.ScopeType != "project" || event.ScopeID != "project-1" {
			t.Fatalf("event lost project scope: %#v", event)
		}
	}
	var taskEnvelope struct {
		Payload map[string]any `json:"payload"`
	}
	if err := json.Unmarshal(eventsByType["task.created"].Payload, &taskEnvelope); err != nil {
		t.Fatalf("decode task webhook payload: %v", err)
	}
	if taskEnvelope.Payload["requirementId"] != requirement.Id || taskEnvelope.Payload["nodeId"] != node.Id || taskEnvelope.Payload["cardId"] != cardID {
		t.Fatalf("task webhook missing target ids: %#v", taskEnvelope.Payload)
	}
	metadata, ok := taskEnvelope.Payload["metadata"].(map[string]any)
	if !ok || metadata["codriveTaskId"] != resp.Task.ID || metadata["codriveRequirementId"] != requirement.Id || metadata["codriveNodeId"] != node.Id {
		t.Fatalf("task webhook metadata incomplete: %#v", taskEnvelope.Payload["metadata"])
	}
}

func TestProjectMemberMutationsPublishWebhookEvents(t *testing.T) {
	webhookRepo := &fakeWebhookRepo{}
	projectRepo := newProjectWebhookProjectRepo()
	logic := NewLifecycleAPILogic(adminWebhookTestContext(), &svc.ServiceContext{ProjectRepo: projectRepo, WebhookRepo: webhookRepo})

	if _, err := logic.AddProjectMember("project-1", &types.AddLifecycleProjectMemberRequest{Users: []string{"44444444-4444-4444-8444-444444444442"}, RoleKey: "DEV", MemberType: "PARTICIPANT"}); err != nil {
		t.Fatalf("AddProjectMember: %v", err)
	}
	waitForWebhookEventCount(t, webhookRepo, 1)
	assertLastProjectMembersChangedEvent(t, webhookRepo, 2)

	resetFakeWebhookEvents(webhookRepo)
	if _, err := logic.PatchProjectMembers("project-1", &types.PatchLifecycleProjectMembersRequest{Users: []string{"44444444-4444-4444-8444-444444444442"}, RoleKey: "PM", MemberType: "OWNER"}); err != nil {
		t.Fatalf("PatchProjectMembers: %v", err)
	}
	waitForWebhookEventCount(t, webhookRepo, 1)
	assertLastProjectMembersChangedEvent(t, webhookRepo, 2)

	resetFakeWebhookEvents(webhookRepo)
	if err := logic.DeleteProjectMember("project-1", "44444444-4444-4444-8444-444444444442", "OWNER", "PM"); err != nil {
		t.Fatalf("DeleteProjectMember: %v", err)
	}
	waitForWebhookEventCount(t, webhookRepo, 1)
	assertLastProjectMembersChangedEvent(t, webhookRepo, 1)
}

func TestDeleteProjectPublishesDeletedWebhookEvent(t *testing.T) {
	webhookRepo := &fakeWebhookRepo{}
	projectRepo := newProjectWebhookProjectRepo()
	logic := NewLifecycleAPILogic(adminWebhookTestContext(), &svc.ServiceContext{ProjectRepo: projectRepo, WebhookRepo: webhookRepo})

	if _, err := logic.DeleteProject("project-1"); err != nil {
		t.Fatalf("DeleteProject: %v", err)
	}
	waitForWebhookEventCount(t, webhookRepo, 1)
	if len(webhookRepo.events) != 1 {
		t.Fatalf("expected one webhook event, got %d", len(webhookRepo.events))
	}
	event := webhookRepo.events[0]
	if event.EventType != "project.deleted" || event.ObjectType != "project" || event.ObjectID != "project-1" {
		t.Fatalf("unexpected deleted project event: %#v", event)
	}
	var envelope struct {
		Payload map[string]any `json:"payload"`
	}
	if err := json.Unmarshal(event.Payload, &envelope); err != nil {
		t.Fatalf("decode webhook payload: %v", err)
	}
	if envelope.Payload["status"] != "deleted" || envelope.Payload["deleted"] != true || envelope.Payload["archived"] != true {
		t.Fatalf("deleted event should mark project deleted: %#v", envelope.Payload)
	}
	if envelope.Payload["priority"] != "P1" || envelope.Payload["businessName"] != "支付业务线" {
		t.Fatalf("deleted event missing project context: %#v", envelope.Payload)
	}
	if _, ok := envelope.Payload["members"].([]any); !ok {
		t.Fatalf("deleted event missing members: %#v", envelope.Payload["members"])
	}
}

func TestProjectLifecycleWebhookErrorsDoNotBlockMainFlow(t *testing.T) {
	webhookRepo := &fakeWebhookRepo{createEventErr: errors.New("webhook outbox write failed")}
	projectRepo := newProjectWebhookProjectRepo()
	logic := NewLifecycleAPILogic(adminWebhookTestContext(), &svc.ServiceContext{ProjectRepo: projectRepo, WebhookRepo: webhookRepo})

	resp, err := logic.DeleteProject("project-1")
	if err != nil {
		t.Fatalf("DeleteProject should not return webhook error: %v", err)
	}
	if resp["id"] != "project-1" {
		t.Fatalf("unexpected delete response: %#v", resp)
	}
	waitForWebhookCreateEventCall(t, webhookRepo)
}

func waitForWebhookEventCount(t *testing.T, webhookRepo *fakeWebhookRepo, want int) {
	t.Helper()
	deadline := time.After(time.Second)
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		webhookRepo.mu.Lock()
		count := len(webhookRepo.events)
		webhookRepo.mu.Unlock()
		if count >= want {
			return
		}
		select {
		case <-deadline:
			t.Fatalf("expected %d webhook events, got %d", want, count)
		case <-ticker.C:
		}
	}
}

func snapshotFakeWebhookEvents(webhookRepo *fakeWebhookRepo) []repo.WebhookEventRecord {
	webhookRepo.mu.Lock()
	defer webhookRepo.mu.Unlock()
	return append([]repo.WebhookEventRecord(nil), webhookRepo.events...)
}

func resetFakeWebhookEvents(webhookRepo *fakeWebhookRepo) {
	webhookRepo.mu.Lock()
	defer webhookRepo.mu.Unlock()
	webhookRepo.events = nil
	webhookRepo.createEventCalls = 0
}

func assertLastProjectMembersChangedEvent(t *testing.T, webhookRepo *fakeWebhookRepo, wantMembers int) {
	t.Helper()
	if len(webhookRepo.events) != 1 {
		t.Fatalf("expected one webhook event, got %d", len(webhookRepo.events))
	}
	event := webhookRepo.events[0]
	if event.EventType != "project.members_changed" || event.ObjectType != "project" || event.ObjectID != "project-1" {
		t.Fatalf("unexpected project members event: %#v", event)
	}
	var envelope struct {
		Scope   map[string]any `json:"scope"`
		Payload map[string]any `json:"payload"`
	}
	if err := json.Unmarshal(event.Payload, &envelope); err != nil {
		t.Fatalf("decode webhook payload: %v", err)
	}
	if envelope.Scope["spaceId"] != "space-1" || envelope.Payload["businessName"] != "支付业务线" || envelope.Payload["priority"] != "P1" {
		t.Fatalf("unexpected project members context: scope=%#v payload=%#v", envelope.Scope, envelope.Payload)
	}
	members, ok := envelope.Payload["members"].([]any)
	if !ok || len(members) != wantMembers {
		t.Fatalf("members = %#v, want %d items", envelope.Payload["members"], wantMembers)
	}
	businessIDs, ok := envelope.Payload["businessIds"].([]any)
	if !ok || len(businessIDs) != 2 {
		t.Fatalf("businessIds = %#v, want two business ids", envelope.Payload["businessIds"])
	}
}

func adminWebhookTestContext() context.Context {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "admin-user")
	return context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
}

type runSkillRequirementsModel struct {
	model.RequirementsModel
	row         *model.Requirements
	updateCalls int
}

func (m *runSkillRequirementsModel) FindOne(_ context.Context, id string) (*model.Requirements, error) {
	if m.row != nil && m.row.Id == id {
		return m.row, nil
	}
	return nil, model.ErrNotFound
}

func (m *runSkillRequirementsModel) Update(_ context.Context, row *model.Requirements) error {
	m.row = row
	m.updateCalls++
	return nil
}

type runSkillRequirementPhasesModel struct {
	model.RequirementPhasesModel
	phase *model.RequirementPhases
}

func (m *runSkillRequirementPhasesModel) FindByRequirement(_ context.Context, requirementID string) ([]*model.RequirementPhases, error) {
	if m.phase != nil && m.phase.RequirementId == requirementID {
		return []*model.RequirementPhases{m.phase}, nil
	}
	return []*model.RequirementPhases{}, nil
}

type runSkillRequirementNodesModel struct {
	model.RequirementNodesModel
	node               *model.RequirementNodes
	updateRuntimeCalls int
}

func (m *runSkillRequirementNodesModel) FindByPhase(_ context.Context, phaseID string) ([]*model.RequirementNodes, error) {
	if m.node != nil && m.node.RequirementPhaseId == phaseID {
		return []*model.RequirementNodes{m.node}, nil
	}
	return []*model.RequirementNodes{}, nil
}

func (m *runSkillRequirementNodesModel) FindOne(_ context.Context, id string) (*model.RequirementNodes, error) {
	if m.node != nil && m.node.Id == id {
		return m.node, nil
	}
	return nil, model.ErrNotFound
}

func (m *runSkillRequirementNodesModel) UpdateRuntimeFields(_ context.Context, node *model.RequirementNodes) error {
	m.node = node
	m.updateRuntimeCalls++
	return nil
}

type runSkillRequirementTasksModel struct {
	model.RequirementTasksModel
	row *model.RequirementTasks
}

func (m *runSkillRequirementTasksModel) Insert(_ context.Context, row *model.RequirementTasks) (sql.Result, error) {
	m.row = row
	return nil, nil
}

func (m *runSkillRequirementTasksModel) FindOne(_ context.Context, id string) (*model.RequirementTasks, error) {
	if m.row != nil && m.row.Id == id {
		return m.row, nil
	}
	return nil, model.ErrNotFound
}

func (m *runSkillRequirementTasksModel) Count(context.Context, model.RequirementTasksFilter) (int64, error) {
	return 0, nil
}

func (m *runSkillRequirementTasksModel) FindList(context.Context, model.RequirementTasksFilter, int, int) ([]*model.RequirementTasks, error) {
	return []*model.RequirementTasks{}, nil
}

type projectWebhookProjectRepo struct {
	repo.ProjectRepository
	project repo.ProjectRecord
	members []repo.ProjectMemberRecord
}

func newProjectWebhookProjectRepo() *projectWebhookProjectRepo {
	now := time.Date(2026, 6, 30, 9, 0, 0, 0, time.UTC)
	return &projectWebhookProjectRepo{
		project: repo.ProjectRecord{
			ID:                  "project-1",
			ProjectKey:          "CODRIVE-PROJ",
			Name:                "支付项目",
			Description:         "项目描述",
			SpaceID:             "space-1",
			SpaceName:           "支付空间",
			BusinessID:          "biz-1",
			BusinessName:        "支付业务线",
			ProjectType:         "BUSINESS",
			Priority:            "P1",
			Status:              "TODO",
			OwnerUserID:         "user-1",
			PlannedDeliveryDate: "2026-07-30",
			CreatedAt:           now,
			UpdatedAt:           now,
			Extra:               json.RawMessage(`{"businessIds":["biz-1","biz-2"],"ownerUserIds":["user-1"]}`),
		},
		members: []repo.ProjectMemberRecord{{
			ID:         "pm-1",
			ProjectID:  "project-1",
			UserID:     "user-1",
			RoleID:     "role-pm",
			RoleKey:    "PM",
			RoleName:   "PM",
			MemberType: "OWNER",
			JoinedAt:   now,
			UpdatedAt:  now,
		}},
	}
}

func (r *projectWebhookProjectRepo) List(context.Context, repo.ProjectListFilter) ([]repo.ProjectRecord, error) {
	return []repo.ProjectRecord{r.project}, nil
}

func (r *projectWebhookProjectRepo) Create(context.Context, repo.CreateProjectInput) (repo.ProjectRecord, error) {
	return repo.ProjectRecord{}, nil
}

func (r *projectWebhookProjectRepo) Get(context.Context, string) (repo.ProjectRecord, error) {
	if r.project.ID == "" {
		return repo.ProjectRecord{}, repo.ErrProjectNotFound
	}
	return r.project, nil
}

func (r *projectWebhookProjectRepo) BatchGet(_ context.Context, ids []string) ([]repo.ProjectRecord, error) {
	if r.project.ID == "" {
		return []repo.ProjectRecord{}, nil
	}
	result := make([]repo.ProjectRecord, 0, len(ids))
	for _, id := range ids {
		if id == r.project.ID {
			result = append(result, r.project)
		}
	}
	return result, nil
}

func (r *projectWebhookProjectRepo) Update(context.Context, repo.UpdateProjectInput) (repo.ProjectRecord, error) {
	return r.project, nil
}

func (r *projectWebhookProjectRepo) Delete(context.Context, string, string) error {
	if r.project.ID == "" {
		return repo.ErrProjectNotFound
	}
	r.project.ID = ""
	return nil
}

func (r *projectWebhookProjectRepo) ListMembers(context.Context, string, int, int, string) ([]repo.ProjectMemberRecord, int64, error) {
	items := append([]repo.ProjectMemberRecord(nil), r.members...)
	return items, int64(len(items)), nil
}

func (r *projectWebhookProjectRepo) BatchListMembers(_ context.Context, projectIDs []string) (map[string][]repo.ProjectMemberRecord, error) {
	result := make(map[string][]repo.ProjectMemberRecord, len(projectIDs))
	for _, pid := range projectIDs {
		if pid == r.project.ID {
			result[pid] = append([]repo.ProjectMemberRecord(nil), r.members...)
		}
	}
	return result, nil
}

func (r *projectWebhookProjectRepo) AddMember(_ context.Context, input repo.AddProjectMemberInput) (repo.ProjectMemberRecord, error) {
	now := time.Date(2026, 6, 30, 10, 0, 0, 0, time.UTC)
	row := repo.ProjectMemberRecord{ID: "pm-2", ProjectID: input.ProjectID, UserID: input.UserID, RoleID: "role-" + input.RoleKey, RoleKey: input.RoleKey, RoleName: input.RoleKey, MemberType: input.MemberType, JoinedAt: now, UpdatedAt: now}
	r.members = append(r.members, row)
	return row, nil
}

func (r *projectWebhookProjectRepo) UpdateMember(_ context.Context, input repo.UpdateProjectMemberInput) (repo.ProjectMemberRecord, error) {
	for i := range r.members {
		if r.members[i].UserID == input.UserID {
			r.members[i].RoleID = "role-" + input.RoleKey
			r.members[i].RoleKey = input.RoleKey
			r.members[i].RoleName = input.RoleKey
			return r.members[i], nil
		}
	}
	return repo.ProjectMemberRecord{}, repo.ErrProjectMemberNotFound
}

// 下面这些是 master 后来给 ProjectRepository 加的方法（项目角色实例 / 健康度），
// 与 webhook 事件无关；只为满足接口，空实现。
func (r *projectWebhookProjectRepo) ListRoleInstances(context.Context, string) ([]repo.ProjectRoleInstanceRecord, error) {
	return nil, nil
}

func (r *projectWebhookProjectRepo) DeleteRoleInstance(context.Context, string, string, string, string) error {
	return nil
}

func (r *projectWebhookProjectRepo) UpdateHealthStatus(context.Context, string, string, string) error {
	return nil
}

// AddRoleInstance 是 2026-09-14 master 给 ProjectRepository 加的方法（项目角色实例），
// 与 webhook 事件无关；这里只为满足接口，空实现。
func (r *projectWebhookProjectRepo) AddRoleInstance(context.Context, repo.AddProjectRoleInstanceInput) error {
	return nil
}

func (r *projectWebhookProjectRepo) DeleteMember(_ context.Context, _ string, userID string, memberType string, roleKey string, _ string) error {
	for i := range r.members {
		if r.members[i].UserID == userID && strings.EqualFold(r.members[i].MemberType, memberType) && strings.EqualFold(r.members[i].RoleKey, roleKey) {
			r.members = append(r.members[:i], r.members[i+1:]...)
			return nil
		}
	}
	return repo.ErrProjectMemberNotFound
}
