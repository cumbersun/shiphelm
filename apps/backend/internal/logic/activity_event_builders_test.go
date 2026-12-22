package logic

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

func TestBuildWorkItemCreatedScheduleActivityEventsUsesRequestActor(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	workItem := &model.WorkItems{
		Id: "wi-1",
		PlannedStartAt: sql.NullTime{
			Time:  time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC),
			Valid: true,
		},
	}

	commands := buildWorkItemCreatedScheduleActivityEvents(ctx, workItem, "operation-1")
	if len(commands) != 1 {
		t.Fatalf("schedule commands = %#v, want one event", commands)
	}
	if got := commands[0].Actor; got.Type != activityActorUser || got.UserID != "user-1" {
		t.Fatalf("schedule event actor = %#v, want request user user-1", got)
	}
}

func TestBuildWorkItemPatchActivityEventsCoversStartedPriorityAndSchedule(t *testing.T) {
	before := &model.WorkItems{
		Id: "wi-1", Status: "pending", Extra: `{"agent_fields":{"priority":"P2"},"due_date":"2026-08-01"}`,
		PlannedStartAt: sql.NullTime{Time: time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC), Valid: true},
		PlannedEndAt:   sql.NullTime{Time: time.Date(2026, 8, 10, 0, 0, 0, 0, time.UTC), Valid: true},
	}
	after := &model.WorkItems{
		Id: "wi-1", Status: "in_progress", Extra: `{"agent_fields":{"priority":"P1"},"due_date":"2026-08-12"}`,
		PlannedStartAt: sql.NullTime{Time: time.Date(2026, 8, 2, 0, 0, 0, 0, time.UTC), Valid: true},
		PlannedEndAt:   sql.NullTime{Time: time.Date(2026, 8, 20, 0, 0, 0, 0, time.UTC), Valid: true},
		UpdatedAt:      time.Date(2026, 8, 13, 1, 0, 0, 0, time.UTC),
	}
	commands := buildWorkItemPatchActivityEvents(context.Background(), before, after)
	got := map[string]struct{}{}
	for _, command := range commands {
		got[command.EventType] = struct{}{}
	}
	for _, eventType := range []string{"task_started", "task_priority_changed", "task_due_date_changed", "task_schedule_range_changed"} {
		if _, ok := got[eventType]; !ok {
			t.Fatalf("missing %s in %#v", eventType, got)
		}
	}
	if _, ok := got["task_status_changed"]; ok {
		t.Fatal("first transition into in_progress should emit task_started, not task_status_changed")
	}
}

func TestBuildMissionPatchActivityEventsCoversRequestedFields(t *testing.T) {
	before := &model.Mission{
		ID:             "mis-1",
		Status:         "pending",
		Priority:       "P2",
		EstimateDays:   sql.NullString{String: "2.00", Valid: true},
		PlannedStartAt: sql.NullTime{Time: time.Date(2026, 9, 15, 0, 0, 0, 0, time.UTC), Valid: true},
		PlannedEndAt:   sql.NullTime{Time: time.Date(2026, 9, 18, 0, 0, 0, 0, time.UTC), Valid: true},
	}
	after := &model.Mission{
		ID:             "mis-1",
		Status:         "in_progress",
		Priority:       "P1",
		EstimateDays:   sql.NullString{String: "3.50", Valid: true},
		PlannedStartAt: sql.NullTime{Time: time.Date(2026, 9, 16, 0, 0, 0, 0, time.UTC), Valid: true},
		PlannedEndAt:   sql.NullTime{Time: time.Date(2026, 9, 20, 0, 0, 0, 0, time.UTC), Valid: true},
		UpdatedAt:      time.Date(2026, 9, 16, 1, 0, 0, 0, time.UTC),
	}
	commands := buildMissionPatchActivityEvents(
		context.Background(),
		nil,
		before,
		after,
		"biz-old",
		"biz-new",
		"user-old",
		"user-new",
	)
	got := map[string]struct{}{}
	for _, command := range commands {
		got[command.EventType] = struct{}{}
	}
	for _, eventType := range []string{
		"mission_status_changed",
		"mission_priority_changed",
		"mission_assignee_changed",
		"mission_estimate_days_changed",
		"mission_lead_business_changed",
		"mission_schedule_range_changed",
	} {
		if _, ok := got[eventType]; !ok {
			t.Fatalf("missing %s in %#v", eventType, got)
		}
	}
}

func TestBuildWorkItemPatchActivityEventsReenterInProgressUsesStatusChanged(t *testing.T) {
	startedAt := time.Date(2026, 8, 10, 1, 0, 0, 0, time.UTC)
	before := &model.WorkItems{
		Id: "wi-1", Status: "completed",
		StartedAt: sql.NullTime{Time: startedAt, Valid: true},
	}
	after := &model.WorkItems{
		Id: "wi-1", Status: "in_progress",
		StartedAt: sql.NullTime{Time: startedAt, Valid: true},
		UpdatedAt: time.Date(2026, 8, 13, 1, 0, 0, 0, time.UTC),
	}
	commands := buildWorkItemPatchActivityEvents(context.Background(), before, after)
	got := map[string]string{}
	for _, command := range commands {
		got[command.EventType] = command.EventType
	}
	if _, ok := got["task_started"]; ok {
		t.Fatal("re-entering in_progress should emit task_status_changed, not task_started")
	}
	if _, ok := got["task_status_changed"]; !ok {
		t.Fatalf("missing task_status_changed in %#v", got)
	}
}

func TestShouldEmitTaskStartedActivityOnlyOnFirstStart(t *testing.T) {
	if !shouldEmitTaskStartedActivity("pending", "in_progress", false) {
		t.Fatal("first start should emit task_started")
	}
	if shouldEmitTaskStartedActivity("completed", "in_progress", true) {
		t.Fatal("re-enter in_progress after StartedAt should not emit task_started")
	}
	if shouldEmitTaskStartedActivity("pending", "in_progress", true) {
		t.Fatal("returning to in_progress after first start should not emit task_started")
	}
}

func TestProjectImplementationStatusReadsExtra(t *testing.T) {
	got := projectImplementationStatus(repo.ProjectRecord{Extra: []byte(`{"implementationStatus":"doing"}`)})
	if got != "doing" {
		t.Fatalf("implementation status = %#v", got)
	}
}

func TestBugRootCauseDisplayUsesNoteText(t *testing.T) {
	got := bugRootCauseDisplay(sql.NullString{String: "  根因说明  ", Valid: true})
	if got != "根因说明" {
		t.Fatalf("root cause = %#v", got)
	}
}

func TestBuildBugStatusActivityEventIncludesFirstRootCause(t *testing.T) {
	before := &model.Bugs{Id: "bug-1", Status: types.BugStatusHandling}
	after := &model.Bugs{
		Id:        "bug-1",
		Status:    types.BugStatusResolved,
		Note:      sql.NullString{String: "代码逻辑错误", Valid: true},
		UpdatedAt: time.Date(2026, 8, 19, 1, 0, 0, 0, time.UTC),
	}
	command := buildBugStatusActivityEvent(context.Background(), before, after, true)
	if command == nil {
		t.Fatal("expected bug status activity command")
	}
	if command.Detail == nil || command.Detail.Sentence == nil || command.Detail.Sentence.Verb != "将BUG从" {
		t.Fatalf("detail sentence = %#v", command.Detail)
	}
	if len(command.Detail.Changes) != 2 {
		t.Fatalf("changes = %#v", command.Detail.Changes)
	}
	rootCause := command.Detail.Changes[1]
	if rootCause.Field != "root_cause" || rootCause.OldValue != nil || rootCause.NewValue != "代码逻辑错误" {
		t.Fatalf("root cause change = %#v", rootCause)
	}
	detail := enrichActivityEventDetail(context.Background(), nil, command.ObjectType, command.EventType, command.Detail)
	if got := renderActivitySummaryFromDetail(command.ObjectType, command.EventType, detail); got != "将BUG状态从「处理中」变更为「已解决」，缺陷根因:「代码逻辑错误」" {
		t.Fatalf("summary = %q", got)
	}
}

func TestBuildBugStatusActivityEventMarksRootCauseAdjustment(t *testing.T) {
	before := &model.Bugs{
		Id:     "bug-1",
		Status: types.BugStatusHandling,
		Note:   sql.NullString{String: "代码逻辑错误", Valid: true},
	}
	after := &model.Bugs{
		Id:        "bug-1",
		Status:    types.BugStatusResolved,
		Note:      sql.NullString{String: "配置遗漏", Valid: true},
		UpdatedAt: time.Date(2026, 8, 19, 1, 0, 0, 0, time.UTC),
	}
	command := buildBugStatusActivityEvent(context.Background(), before, after, true)
	if command == nil || command.Detail == nil || len(command.Detail.Changes) != 2 {
		t.Fatalf("command = %#v", command)
	}
	rootCause := command.Detail.Changes[1]
	if rootCause.OldValue != "代码逻辑错误" || rootCause.NewValue != "配置遗漏" {
		t.Fatalf("root cause change = %#v", rootCause)
	}
	detail := enrichActivityEventDetail(context.Background(), nil, command.ObjectType, command.EventType, command.Detail)
	if got := renderActivitySummaryFromDetail(command.ObjectType, command.EventType, detail); got != "将BUG状态从「处理中」变更为「已解决」，缺陷根因从「代码逻辑错误」调整为「配置遗漏」" {
		t.Fatalf("summary = %q", got)
	}
}

func TestBuildBugStatusActivityEventIncludesResubmittedRootCause(t *testing.T) {
	before := &model.Bugs{
		Id:     "bug-1",
		Status: types.BugStatusReopened,
		Note:   sql.NullString{String: "前端缓存未刷新", Valid: true},
	}
	after := &model.Bugs{
		Id:        "bug-1",
		Status:    types.BugStatusResolved,
		Note:      sql.NullString{String: "前端缓存未刷新", Valid: true},
		UpdatedAt: time.Date(2026, 8, 19, 1, 0, 0, 0, time.UTC),
	}
	command := buildBugStatusActivityEvent(context.Background(), before, after, true)
	if command == nil || command.Detail == nil || len(command.Detail.Changes) != 2 {
		t.Fatalf("command = %#v", command)
	}
	rootCause := command.Detail.Changes[1]
	if rootCause.OldValue != "前端缓存未刷新" || rootCause.NewValue != "前端缓存未刷新" {
		t.Fatalf("root cause change = %#v", rootCause)
	}
	detail := enrichActivityEventDetail(context.Background(), nil, command.ObjectType, command.EventType, command.Detail)
	if got := renderActivitySummaryFromDetail(command.ObjectType, command.EventType, detail); got != "将BUG状态从「重新打开」变更为「已解决」，缺陷根因从「前端缓存未刷新」调整为「前端缓存未刷新」" {
		t.Fatalf("summary = %q", got)
	}
}

func TestBuildBugStatusActivityEventSkipsExistingRootCauseWhenNotSubmitted(t *testing.T) {
	before := &model.Bugs{
		Id:     "bug-1",
		Status: types.BugStatusReopened,
		Note:   sql.NullString{String: "前端缓存未刷新", Valid: true},
	}
	after := &model.Bugs{
		Id:        "bug-1",
		Status:    types.BugStatusResolved,
		Note:      sql.NullString{String: "前端缓存未刷新", Valid: true},
		UpdatedAt: time.Date(2026, 8, 19, 1, 0, 0, 0, time.UTC),
	}
	command := buildBugStatusActivityEvent(context.Background(), before, after, false)
	if command == nil || command.Detail == nil || len(command.Detail.Changes) != 1 {
		t.Fatalf("command = %#v", command)
	}
}

func TestBuildBugStatusActivityEventUsesNoteInsteadOfResolutionReason(t *testing.T) {
	before := &model.Bugs{
		Id:         "bug-1",
		Status:     types.BugStatusReopened,
		Resolution: sql.NullString{String: `{"reason":"fixed"}`, Valid: true},
	}
	after := &model.Bugs{
		Id:         "bug-1",
		Status:     types.BugStatusResolved,
		Resolution: sql.NullString{String: `{"reason":"fixed"}`, Valid: true},
		Note:       sql.NullString{String: "123456", Valid: true},
		UpdatedAt:  time.Date(2026, 8, 19, 1, 0, 0, 0, time.UTC),
	}
	command := buildBugStatusActivityEvent(context.Background(), before, after, true)
	if command == nil || command.Detail == nil || len(command.Detail.Changes) != 2 {
		t.Fatalf("command = %#v", command)
	}
	rootCause := command.Detail.Changes[1]
	if rootCause.NewValue != "123456" {
		t.Fatalf("root cause should use bug note, got %#v", rootCause)
	}
	detail := enrichActivityEventDetail(context.Background(), nil, command.ObjectType, command.EventType, command.Detail)
	if got := renderActivitySummaryFromDetail(command.ObjectType, command.EventType, detail); got != "将BUG状态从「重新打开」变更为「已解决」，缺陷根因:「123456」" {
		t.Fatalf("summary = %q", got)
	}
}

func TestBuildBugRequirementLinkedCommandsWritesBugSideOnly(t *testing.T) {
	commands := buildBugRequirementLinkedCommandsFromValues(context.Background(), "req-1", "需求标题", "bug-1", "登录失败", "op-1")
	if len(commands) != 1 {
		t.Fatalf("commands = %#v", commands)
	}
	command := commands[0]
	if command.ObjectType != "bug" || command.ObjectID != "bug-1" || command.EventType != "bug_requirement_linked" {
		t.Fatalf("bug side = %#v", command)
	}
	if command.DedupeKey != "op-1:bug:bug-1:bug_requirement_linked:req-1" {
		t.Fatalf("bug dedupe = %#v", command.DedupeKey)
	}
}

func TestBuildRequirementTaskLinkedCommand(t *testing.T) {
	command := buildRequirementTaskLinkedCommand(context.Background(), "req-1", "task-1", "补齐埋点", "op-2")
	if command == nil {
		t.Fatal("expected requirement_task_linked command")
	}
	if command.ObjectType != "requirement" || command.ObjectID != "req-1" || command.EventType != "requirement_task_linked" {
		t.Fatalf("command = %#v", command)
	}
	if command.DedupeKey != "op-2:requirement:req-1:requirement_task_linked:task-1" {
		t.Fatalf("dedupe = %#v", command.DedupeKey)
	}
	if command.Detail == nil || len(command.Detail.Changes) != 1 || command.Detail.Changes[0].NewValue != "补齐埋点" {
		t.Fatalf("detail = %#v", command.Detail)
	}
}

func TestBuildRequirementTaskLinkedCommandSkipsEmptyRequirement(t *testing.T) {
	if command := buildRequirementTaskLinkedCommand(context.Background(), "", "task-1", "补齐埋点", "op-2"); command != nil {
		t.Fatalf("unexpected command %#v", command)
	}
}

func TestBuildRequirementArtifactFinalizedCommand(t *testing.T) {
	command := buildRequirementArtifactFinalizedCommand(context.Background(), "req-1", "artifact-1", "动态区能力升级.md", "技术方案", "补齐埋点", "", "", "op-3")
	if command == nil {
		t.Fatal("expected requirement_artifact_finalized command")
	}
	if command.ObjectType != "requirement" || command.ObjectID != "req-1" || command.EventType != "requirement_artifact_finalized" {
		t.Fatalf("command = %#v", command)
	}
	if command.DedupeKey != "op-3:requirement:req-1:requirement_artifact_finalized:artifact-1" {
		t.Fatalf("dedupe = %#v", command.DedupeKey)
	}
	if command.Detail == nil || len(command.Detail.Changes) != 1 || command.Detail.Changes[0].NewValue != "动态区能力升级.md" {
		t.Fatalf("detail = %#v", command.Detail)
	}
	if command.Detail.DetailTarget["targetType"] != "artifact" || command.Detail.DetailTarget["objectId"] != "artifact-1" {
		t.Fatalf("target = %#v", command.Detail.DetailTarget)
	}
	if command.Detail.DetailTarget["nodeTitle"] != "技术方案" || command.Detail.DetailTarget["taskTitle"] != "补齐埋点" {
		t.Fatalf("scope = %#v", command.Detail.DetailTarget)
	}
}

func TestBuildRequirementArtifactFinalizedCommandIncludesLinkTarget(t *testing.T) {
	command := buildRequirementArtifactFinalizedCommand(context.Background(), "req-1", "artifact-link", "设计稿", "UI 设计", "上传设计稿", types.ArtifactKindLink, "https://example.com/design", "op-link")
	if command == nil {
		t.Fatal("expected requirement_artifact_finalized command")
	}
	if command.Detail == nil {
		t.Fatal("expected detail")
	}
	if command.Detail.DetailTarget["artifactKind"] != types.ArtifactKindLink {
		t.Fatalf("artifact kind = %#v", command.Detail.DetailTarget)
	}
	if command.Detail.DetailTarget["sourceUrl"] != "https://example.com/design" {
		t.Fatalf("source url = %#v", command.Detail.DetailTarget)
	}
}

func TestEnqueueRequirementArtifactFinalizedIfFinalSkipsNonFinal(t *testing.T) {
	t.Parallel()

	if err := enqueueRequirementArtifactFinalizedIfFinal(context.Background(), nil, "req-1", "artifact-1", "草稿.md", types.ArtifactTypeDraft); err != nil {
		t.Fatalf("draft: %v", err)
	}
	if err := enqueueRequirementArtifactFinalizedIfFinal(context.Background(), nil, "req-1", "artifact-1", "输入.md", types.ArtifactTypeWorkItemInput); err != nil {
		t.Fatalf("work item input: %v", err)
	}
}

func TestBuildBugPatchActivityEventsLinksRequirementWithoutChangedDuplicate(t *testing.T) {
	before := &model.Bugs{Id: "bug-1", Title: "登录失败"}
	after := &model.Bugs{
		Id:            "bug-1",
		Title:         "登录失败",
		RequirementId: sql.NullString{String: "req-1", Valid: true},
		UpdatedAt:     time.Date(2026, 8, 14, 1, 0, 0, 0, time.UTC),
	}
	commands := buildBugPatchActivityEvents(context.Background(), nil, before, after)
	got := map[string]string{}
	for _, command := range commands {
		got[command.EventType] = command.ObjectType
	}
	if _, ok := got["requirement_bug_linked"]; ok {
		t.Fatalf("should not emit requirement_bug_linked in %#v", got)
	}
	if got["bug_requirement_linked"] != "bug" {
		t.Fatalf("missing bug_requirement_linked in %#v", got)
	}
	if _, ok := got["bug_requirement_changed"]; ok {
		t.Fatal("linking a requirement should not also emit bug_requirement_changed")
	}
}

func TestBuildBugPatchActivityEventsUsesCanonicalAssigneeList(t *testing.T) {
	primaryID := "11111111-1111-4111-8111-111111111111"
	removedID := "22222222-2222-4222-8222-222222222222"
	before := &model.Bugs{Id: "bug-1", AssigneeUserId: sql.NullString{String: primaryID, Valid: true}}
	after := &model.Bugs{
		Id:             "bug-1",
		AssigneeUserId: sql.NullString{String: primaryID, Valid: true},
		UpdatedAt:      time.Date(2026, 8, 19, 4, 0, 0, 0, time.UTC),
	}
	svcCtx := &svc.ServiceContext{ModelStores: svc.ModelStores{UsersModel: &activityBuilderUsersModel{rows: map[string]*model.Users{
		primaryID: {Id: primaryID, Username: "Steve-Tools-FE-RDJ"},
		removedID: {Id: removedID, Username: "Cassy-QC"},
	}}}}

	commands := buildBugPatchActivityEvents(context.Background(), svcCtx, before, after, &bugAssigneeActivityChange{
		OldUserIDs: []string{primaryID, removedID},
		NewUserIDs: []string{primaryID},
	})

	var assigneeCommand *CreateActivityEventCommand
	for i := range commands {
		if commands[i].EventType == "bug_assignee_changed" {
			assigneeCommand = &commands[i]
			break
		}
	}
	if assigneeCommand == nil {
		t.Fatalf("missing bug_assignee_changed in %#v", commands)
	}
	change := assigneeCommand.Detail.Changes[0]
	if change.OldDisplay == nil || change.OldDisplay.Type != ActivityDisplayTypeUser || len(change.OldDisplay.Users) != 2 {
		t.Fatalf("old display = %#v", change.OldDisplay)
	}
	if change.OldDisplay.Users[0].Name != "Steve-Tools-FE-RDJ" || change.OldDisplay.Users[1].Name != "Cassy-QC" {
		t.Fatalf("old users = %#v", change.OldDisplay.Users)
	}
	if change.NewDisplay == nil || change.NewDisplay.User == nil || change.NewDisplay.User.Name != "Steve-Tools-FE-RDJ" || len(change.NewDisplay.Users) != 1 {
		t.Fatalf("new display = %#v", change.NewDisplay)
	}
}

func TestBuildBugPatchActivityEventsSkipsSameCanonicalAssigneeSet(t *testing.T) {
	firstID := "11111111-1111-4111-8111-111111111111"
	secondID := "22222222-2222-4222-8222-222222222222"
	before := &model.Bugs{Id: "bug-1", AssigneeUserId: sql.NullString{String: firstID, Valid: true}}
	after := &model.Bugs{Id: "bug-1", AssigneeUserId: sql.NullString{String: firstID, Valid: true}}

	commands := buildBugPatchActivityEvents(context.Background(), nil, before, after, &bugAssigneeActivityChange{
		OldUserIDs: []string{firstID, secondID},
		NewUserIDs: []string{secondID, firstID},
	})

	for _, command := range commands {
		if command.EventType == "bug_assignee_changed" {
			t.Fatalf("unexpected assignee command for same set: %#v", command)
		}
	}
}

type activityBuilderUsersModel struct {
	model.UsersModel
	rows map[string]*model.Users
}

func (m *activityBuilderUsersModel) FindOne(_ context.Context, id string) (*model.Users, error) {
	return m.rows[id], nil
}

func TestActivityRoleLabelUsesRequirementRoleEnum(t *testing.T) {
	if got := activityRoleLabel("dev"); got != "DEV" {
		t.Fatalf("DEV = %#v", got)
	}
	if got := activityRoleLabel("pm"); got != "PMO" {
		t.Fatalf("PM alias = %#v", got)
	}
	if got := activityRoleLabel(""); got != "成员" {
		t.Fatalf("empty = %#v", got)
	}
}

func TestBuildRequirementMembersActivityEventsDiffsByRole(t *testing.T) {
	before := []types.CreateLifecycleProjectMemberRoleGroup{
		{RoleKey: "DEV", Users: []string{"u1"}},
		{RoleKey: "PMO", Users: []string{"u2"}},
	}
	after := []types.CreateLifecycleProjectMemberRoleGroup{
		{RoleKey: "DEV", Users: []string{"u1", "u3"}},
		{RoleKey: "PMO", Users: []string{"u2"}},
		{RoleKey: "QC", Users: []string{"u4"}},
		{RoleKey: "TS", Users: []string{}},
	}
	commands := buildRequirementMembersActivityEvents(context.Background(), nil, "req-1", before, after, time.Date(2026, 8, 14, 2, 0, 0, 0, time.UTC))
	got := map[string]string{}
	for _, command := range commands {
		role, _ := command.Detail.DetailTarget["roleKey"].(string)
		got[command.EventType+":"+role] = activityDisplayValue(command.Detail.Changes[0].NewValue)
	}
	if got["requirement_member_added:DEV"] != "u3" {
		t.Fatalf("dev added = %#v", got)
	}
	if got["requirement_member_added:QC"] != "u4" {
		t.Fatalf("qc added = %#v", got)
	}
	if _, ok := got["requirement_member_removed:PMO"]; ok {
		t.Fatalf("unexpected pmo removal in %#v", got)
	}
}

func TestBuildRequirementMembersActivityEventsPairsReplacement(t *testing.T) {
	before := []types.CreateLifecycleProjectMemberRoleGroup{
		{RoleKey: "DEV", Users: []string{"u1"}},
	}
	after := []types.CreateLifecycleProjectMemberRoleGroup{
		{RoleKey: "DEV", Users: []string{"u2"}},
	}
	commands := buildRequirementMembersActivityEvents(context.Background(), nil, "req-1", before, after, time.Date(2026, 8, 14, 2, 0, 0, 0, time.UTC))
	if len(commands) != 1 || commands[0].EventType != "requirement_member_changed" {
		t.Fatalf("commands = %#v", commands)
	}
	change := commands[0].Detail.Changes[0]
	if change.OldValue != "u1" || change.NewValue != "u2" {
		t.Fatalf("change = %#v", change)
	}
}

func TestBuildRequirementMembersActivityEventsCollapsesRoleReplacementToOneEvent(t *testing.T) {
	before := []types.CreateLifecycleProjectMemberRoleGroup{
		{RoleKey: "PMO", Users: []string{"u1"}},
	}
	after := []types.CreateLifecycleProjectMemberRoleGroup{
		{RoleKey: "PMO", Users: []string{"u2", "u3"}},
	}
	commands := buildRequirementMembersActivityEvents(context.Background(), nil, "req-1", before, after, time.Date(2026, 8, 14, 2, 0, 0, 0, time.UTC))
	if len(commands) != 1 || commands[0].EventType != "requirement_member_changed" {
		t.Fatalf("commands = %#v", commands)
	}
	role, _ := commands[0].Detail.DetailTarget["roleKey"].(string)
	if role != "PMO" {
		t.Fatalf("detail target = %#v", commands[0].Detail.DetailTarget)
	}
	change := commands[0].Detail.Changes[0]
	if change.OldValue != "u1" {
		t.Fatalf("old value = %#v", change.OldValue)
	}
	newIDs, ok := change.NewValue.([]string)
	if !ok || len(newIDs) != 2 || newIDs[0] != "u2" || newIDs[1] != "u3" {
		t.Fatalf("new value = %#v", change.NewValue)
	}
	if change.OldDisplay == nil || change.NewDisplay == nil || len(change.NewDisplay.Users) != 2 {
		t.Fatalf("display = old:%#v new:%#v", change.OldDisplay, change.NewDisplay)
	}
}

func TestBuildRequirementMembersActivityEventsKeepsPureAdditionAsAddedEvent(t *testing.T) {
	before := []types.CreateLifecycleProjectMemberRoleGroup{
		{RoleKey: "PMO", Users: []string{"u1"}},
	}
	after := []types.CreateLifecycleProjectMemberRoleGroup{
		{RoleKey: "PMO", Users: []string{"u1", "u2"}},
	}
	commands := buildRequirementMembersActivityEvents(context.Background(), nil, "req-1", before, after, time.Date(2026, 8, 14, 2, 0, 0, 0, time.UTC))
	if len(commands) != 1 || commands[0].EventType != "requirement_member_added" {
		t.Fatalf("commands = %#v", commands)
	}
	change := commands[0].Detail.Changes[0]
	if change.NewValue != "u2" {
		t.Fatalf("change = %#v", change)
	}
}

func TestBuildRequirementMembersActivityEventsIncludesRoleAddedWhenUsersEmpty(t *testing.T) {
	before := []types.CreateLifecycleProjectMemberRoleGroup{
		{RoleKey: "DEV", Users: []string{"u1"}},
	}
	after := []types.CreateLifecycleProjectMemberRoleGroup{
		{RoleKey: "DEV", Users: []string{"u1"}},
		{RoleKey: "UI", Users: []string{}},
	}
	commands := buildRequirementMembersActivityEvents(context.Background(), nil, "req-1", before, after, time.Date(2026, 8, 14, 2, 0, 0, 0, time.UTC))
	found := false
	for _, command := range commands {
		if command.EventType != "requirement_role_added" {
			continue
		}
		found = true
		if command.Detail == nil || len(command.Detail.Changes) != 1 {
			t.Fatalf("detail = %#v", command.Detail)
		}
		change := command.Detail.Changes[0]
		if change.Field != "role" || change.NewValue != "UI" {
			t.Fatalf("change = %#v", change)
		}
		if change.NewDisplay == nil || change.NewDisplay.Display != "UI角色" {
			t.Fatalf("new display = %#v", change.NewDisplay)
		}
	}
	if !found {
		t.Fatalf("commands = %#v", commands)
	}
}

func TestBuildRequirementMembersActivityEventsIncludesRoleRemovedWhenUsersEmpty(t *testing.T) {
	before := []types.CreateLifecycleProjectMemberRoleGroup{
		{RoleKey: "DEV", Users: []string{"u1"}},
		{RoleKey: "UI", Users: []string{}},
	}
	after := []types.CreateLifecycleProjectMemberRoleGroup{
		{RoleKey: "DEV", Users: []string{"u1"}},
	}
	commands := buildRequirementMembersActivityEvents(context.Background(), nil, "req-1", before, after, time.Date(2026, 8, 14, 2, 0, 0, 0, time.UTC))
	found := false
	for _, command := range commands {
		if command.EventType != "requirement_role_removed" {
			continue
		}
		found = true
		if command.Detail == nil || len(command.Detail.Changes) != 1 {
			t.Fatalf("detail = %#v", command.Detail)
		}
		change := command.Detail.Changes[0]
		if change.Field != "role" || change.NewValue != "UI" {
			t.Fatalf("change = %#v", change)
		}
		if change.NewDisplay == nil || change.NewDisplay.Display != "UI角色" {
			t.Fatalf("new display = %#v", change.NewDisplay)
		}
	}
	if !found {
		t.Fatalf("commands = %#v", commands)
	}
}

func TestDiffRequirementMembersTreatsEmptyRoleAsRemoval(t *testing.T) {
	added, removed := diffRequirementMembers(
		[]types.CreateLifecycleProjectMemberRoleGroup{{RoleKey: "OPS", Users: []string{"u1", "u2"}}},
		[]types.CreateLifecycleProjectMemberRoleGroup{{RoleKey: "OPS", Users: []string{}}},
	)
	if len(added) != 0 {
		t.Fatalf("added = %#v", added)
	}
	if len(removed["OPS"]) != 2 {
		t.Fatalf("removed = %#v", removed)
	}
}

func TestBuildRequirementMembersActivityEventsIgnoresWatcherChanges(t *testing.T) {
	before := []types.CreateLifecycleProjectMemberRoleGroup{{RoleKey: "QA", MemberType: "WATCHER", Users: []string{"u1"}}}
	after := []types.CreateLifecycleProjectMemberRoleGroup{{RoleKey: "QA", MemberType: "WATCHER", Users: []string{"u2"}}}
	commands := buildRequirementMembersActivityEvents(context.Background(), nil, "req-1", before, after, time.Date(2026, 8, 14, 2, 0, 0, 0, time.UTC))
	if len(commands) != 0 {
		t.Fatalf("commands = %#v", commands)
	}
}

func TestPickNextVisibleRequirementNodeTitleSkipsDisabledRoles(t *testing.T) {
	candidates := []nextRequirementNodeCandidate{
		{Title: "UI设计", NodeCode: "design_1", RoleKey: "UI"},
		{Title: "需求开发", NodeCode: "design_2", RoleKey: "DEV"},
		{Title: "需求测试1", NodeCode: "design_3", RoleKey: "QC"},
	}
	enabled := parseEnabledRequirementRoleKeys(`{"lifecycle":{"enabledRoleKeys":["DEV","QC","OPS","TS","PMO","PD"]}}`)
	if got := pickNextVisibleRequirementNodeTitle(candidates, enabled); got != "需求开发" {
		t.Fatalf("next visible title = %q, want 需求开发", got)
	}
}

func TestPickNextVisibleRequirementNodeTitleKeepsOrderWithoutRoleFilter(t *testing.T) {
	candidates := []nextRequirementNodeCandidate{
		{Title: "UI设计", NodeCode: "design_1", RoleKey: "UI"},
		{Title: "需求开发", NodeCode: "design_2", RoleKey: "DEV"},
	}
	if got := pickNextVisibleRequirementNodeTitle(candidates, parseEnabledRequirementRoleKeys("")); got != "UI设计" {
		t.Fatalf("unfiltered next title = %q, want UI设计", got)
	}
}

func TestPickNextVisibleRequirementNodeTitleEmptyWhenNoVisibleSuccessor(t *testing.T) {
	candidates := []nextRequirementNodeCandidate{
		{Title: "UI设计", NodeCode: "design_1", RoleKey: "UI"},
	}
	enabled := parseEnabledRequirementRoleKeys(`{"lifecycle":{"enabledRoleKeys":["PD","DEV"]}}`)
	if got := pickNextVisibleRequirementNodeTitle(candidates, enabled); got != "" {
		t.Fatalf("next visible title = %q, want empty", got)
	}
}

func TestPickNextVisibleRequirementNodeTitleFallsBackToNodeCode(t *testing.T) {
	candidates := []nextRequirementNodeCandidate{
		{Title: "  ", NodeCode: "design_2", RoleKey: "DEV"},
	}
	enabled := parseEnabledRequirementRoleKeys(`{"lifecycle":{"enabledRoleKeys":["DEV"]}}`)
	if got := pickNextVisibleRequirementNodeTitle(candidates, enabled); got != "design_2" {
		t.Fatalf("fallback title = %q, want design_2", got)
	}
}

func TestFirstRollbackFromNodeTitlePicksLastCompletedDownstream(t *testing.T) {
	target := &model.RequirementNodes{Id: "node-a", RequirementPhaseId: "phase-1", SortOrder: 1, Title: "技术方案"}
	laterSamePhase := &model.RequirementNodes{Id: "node-b", RequirementPhaseId: "phase-1", SortOrder: 2, Title: "开发实现"}
	laterPhase := &model.RequirementNodes{Id: "node-c", RequirementPhaseId: "phase-2", SortOrder: 1, Title: "测试"}
	phaseOrder := map[string]int64{"phase-1": 1, "phase-2": 2}
	got := firstRollbackFromNodeTitle(target, []*model.RequirementNodes{laterSamePhase, laterPhase}, phaseOrder)
	if got != "测试" {
		t.Fatalf("from title = %q, want 测试", got)
	}
}

func TestFirstRollbackFromNodeTitleEmptyWithoutDownstream(t *testing.T) {
	target := &model.RequirementNodes{Id: "node-a", RequirementPhaseId: "phase-1", SortOrder: 1, Title: "技术方案"}
	if got := firstRollbackFromNodeTitle(target, nil, map[string]int64{"phase-1": 1}); got != "" {
		t.Fatalf("from title = %q, want empty", got)
	}
}

func TestRequirementNodeActivityEventType(t *testing.T) {
	cases := []struct {
		old, next, want string
	}{
		{"pending", "active", "requirement_node_started"},
		{"active", "done", "requirement_node_completed"},
		{"done", "active", "requirement_node_reopened"},
		{"done", "pending", "requirement_node_reopened"},
		{"active", "skipped", "requirement_node_skipped"},
		{"active", "terminated", "requirement_node_terminated"},
		{"active", "active", ""},
	}
	for _, tc := range cases {
		if got := requirementNodeActivityEventType(tc.old, tc.next); got != tc.want {
			t.Fatalf("%s -> %s: got %q want %q", tc.old, tc.next, got, tc.want)
		}
	}
}

func TestRequirementCurrentNodeDisplay(t *testing.T) {
	cases := []struct {
		name, title, nodeCode, want string
	}{
		{"prefers node title", "技术方案", "DEV1", "技术方案"},
		{"falls back to node code when title empty", "", "QC1", "QC1"},
		{"trims whitespace", "  开发实现  ", "DEV2", "开发实现"},
		{"returns empty when all empty", "", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := requirementCurrentNodeDisplay(tc.title, tc.nodeCode); got != tc.want {
				t.Fatalf("requirementCurrentNodeDisplay(%q, %q) = %q, want %q", tc.title, tc.nodeCode, got, tc.want)
			}
		})
	}
}

func TestBuildBugPatchActivityEventsClearsRequirement(t *testing.T) {
	before := &model.Bugs{Id: "bug-1", RequirementId: sql.NullString{String: "req-1", Valid: true}}
	after := &model.Bugs{Id: "bug-1", UpdatedAt: time.Date(2026, 8, 14, 1, 0, 0, 0, time.UTC)}
	commands := buildBugPatchActivityEvents(context.Background(), nil, before, after)
	if len(commands) != 1 || commands[0].EventType != "bug_requirement_changed" {
		t.Fatalf("commands = %#v", commands)
	}
}

func TestActivityScheduleDatesUsePlatformTimezone(t *testing.T) {
	cst := time.FixedZone("UTC+8", 8*3600)
	before := &model.WorkItems{
		Id: "wi-1", RequirementId: "req-1",
		PlannedStartAt: sql.NullTime{Time: time.Date(2026, 11, 3, 0, 0, 0, 0, cst).UTC(), Valid: true},
		PlannedEndAt:   sql.NullTime{Time: time.Date(2026, 11, 3, 23, 59, 59, 0, cst).UTC(), Valid: true},
	}
	after := &model.WorkItems{
		Id: "wi-1", RequirementId: "req-1",
		PlannedStartAt: sql.NullTime{Time: time.Date(2026, 11, 9, 0, 0, 0, 0, cst).UTC(), Valid: true},
		PlannedEndAt:   sql.NullTime{Time: time.Date(2026, 11, 11, 23, 59, 59, 0, cst).UTC(), Valid: true},
		UpdatedAt:      time.Date(2026, 11, 4, 2, 0, 0, 0, time.UTC),
	}

	t.Run("task event", func(t *testing.T) {
		for _, command := range buildWorkItemPatchActivityEvents(context.Background(), before, after) {
			if command.EventType != "task_schedule_range_changed" {
				continue
			}
			changes := command.Detail.Changes
			if changes[0].OldValue != "2026-11-03" || changes[0].NewValue != "2026-11-09" {
				t.Fatalf("start change = %#v -> %#v", changes[0].OldValue, changes[0].NewValue)
			}
			if changes[1].OldValue != "2026-11-03" || changes[1].NewValue != "2026-11-11" {
				t.Fatalf("end change = %#v -> %#v", changes[1].OldValue, changes[1].NewValue)
			}
			return
		}
		t.Fatal("missing task_schedule_range_changed")
	})

	t.Run("requirement event", func(t *testing.T) {
		commands := buildRequirementTaskScheduleActivityEvents(context.Background(), before, after)
		if len(commands) != 1 {
			t.Fatalf("commands = %#v", commands)
		}
		change := commands[0].Detail.Changes[0]
		if change.NewValue != "2026-11-09 - 2026-11-11" {
			t.Fatalf("new value = %#v", change.NewValue)
		}
		if change.NewDisplay == nil || change.NewDisplay.Display != "2026/11/09 - 2026/11/11" || change.NewDisplay.StartAt != "2026-11-09" || change.NewDisplay.EndAt != "2026-11-11" {
			t.Fatalf("new display = %#v", change.NewDisplay)
		}
		if change.OldValue != "2026-11-03 - 2026-11-03" {
			t.Fatalf("old value = %#v", change.OldValue)
		}
	})

	t.Run("date-only value keeps its calendar day", func(t *testing.T) {
		value := sql.NullTime{Time: time.Date(2026, 10, 14, 0, 0, 0, 0, time.UTC), Valid: true}
		if got := activityNullTimeDisplay(value); got != "2026-10-14" {
			t.Fatalf("display = %#v", got)
		}
	})
}
