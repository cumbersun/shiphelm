package logic

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/types"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestFeedbackTimelineHidesRoutineEditsAndPreservesAudit(t *testing.T) {
	for _, field := range []string{"title", "description", "attributes", "userInfo", "attachments", "nodeData"} {
		t.Run(field, func(t *testing.T) {
			l, store := feedbackActivityLogic("reader", []string{"space-a"})
			store.events = []activityEventDocument{{EventID: "edit", ObjectType: "feedback", ObjectID: "feedback-a", EventType: "feedback_save", OccurredAt: time.Now(), Detail: &ActivityEventDetailInput{Changes: []ActivityFieldChange{{Field: field, OldValue: "before", NewValue: "after"}}}}}
			before, _ := json.Marshal(store.events)
			got, err := l.ListTimeline(&types.ActivityTimelineQuery{ObjectType: "feedback", ObjectID: "feedback-a", ItemTypes: "system_event"})
			if err != nil || len(got.Items) != 0 {
				t.Fatalf("%+v %v", got, err)
			}
			after, _ := json.Marshal(store.events)
			if string(before) != string(after) {
				t.Fatal("audit mutated")
			}
		})
	}
	for _, eventType := range []string{"feedback_attach", "feedback_detach", "feedback_linked_status_changed"} {
		if _, _, visible := applyActivityEventViewerFilter("feedback", eventType, "old", nil); visible {
			t.Fatalf("visible %s", eventType)
		}
	}
}

func TestFeedbackTimelineKeepsDecisionsButNotDraftReplies(t *testing.T) {
	input := &ActivityEventDetailInput{Changes: []ActivityFieldChange{{Field: "nodeData", Label: "评估", OldValue: map[string]any{"suggestionEvaluation": map[string]any{"conclusion": "无效建议", "reply": "旧正文"}}, NewValue: map[string]any{"suggestionEvaluation": map[string]any{"conclusion": "有效建议", "reply": "新正文"}}}}}
	summary, detail, visible := applyActivityEventViewerFilter("feedback", "feedback_save", "raw", input)
	if !visible || len(detail.Changes) != 1 || !strings.Contains(summary, "有效建议") || strings.Contains(summary, "正文") {
		t.Fatalf("%s %+v %v", summary, detail, visible)
	}
	if !strings.Contains(fmt.Sprint(input.Changes[0].NewValue), "新正文") {
		t.Fatal("stored input changed")
	}
	issue := &ActivityEventDetailInput{Changes: []ActivityFieldChange{{Field: "nodeData", Label: "评估", NewValue: map[string]any{"issueEvaluation": map[string]any{"engineeringConclusion": "确认 Bug", "comment": "不展示正文"}}}}}
	issueSummary, _, issueVisible := applyActivityEventViewerFilter("feedback", "feedback_save", "", issue)
	if !issueVisible || !strings.Contains(issueSummary, "产研评估结论：确认 Bug") || strings.Contains(issueSummary, "不展示正文") {
		t.Fatal(issueSummary)
	}
	_, _, replyVisible := applyActivityEventViewerFilter("feedback", "feedback_save", "", &ActivityEventDetailInput{Changes: []ActivityFieldChange{{Field: "nodeData", OldValue: map[string]any{"suggestionEvaluation": map[string]any{"conclusion": "有效建议", "reply": "旧正文"}}, NewValue: map[string]any{"suggestionEvaluation": map[string]any{"conclusion": "有效建议", "reply": "新正文"}}}}})
	if replyVisible {
		t.Fatal("reply-only save should be audit-only")
	}
	for _, kind := range []string{"create", "accept", "suspend", "resume", "return_processing", "return_confirmation", "close", "auto_advance", "progression_blocked", "link", "unlink"} {
		summary, _, visible := applyActivityEventViewerFilter("feedback", "feedback_"+kind, "", &ActivityEventDetailInput{Changes: []ActivityFieldChange{{Field: "stage", OldValue: "processing", NewValue: "pending_confirmation"}}})
		if !visible || summary == "" {
			t.Fatalf("lost %s", kind)
		}
	}
}

func TestFeedbackTimelineOmitsWatcherOnlyAndUnchangedRoles(t *testing.T) {
	for _, role := range []string{"WATCHER", "TS"} {
		before := []FeedbackParticipantInput{{RoleCode: "TS", UserID: "a"}, {RoleCode: "WATCHER", UserID: "a"}}
		after := []FeedbackParticipantInput{{RoleCode: "WATCHER", UserID: "a"}, {RoleCode: "TS", UserID: "a"}}
		if role == "WATCHER" {
			after = append(after, FeedbackParticipantInput{RoleCode: "WATCHER", UserID: "b"})
		}
		_, _, visible := applyActivityEventViewerFilter("feedback", "feedback_save", "", &ActivityEventDetailInput{Changes: []ActivityFieldChange{{Field: "participants", OldValue: before, NewValue: after}}})
		if visible {
			t.Fatalf("noise role %s", role)
		}
	}
}

func TestREQ10237FeedbackLifecycleTimelineShowsEveryRollbackAndTermination(t *testing.T) {
	l, store := feedbackActivityLogic("reader", []string{"space-a"})
	store.comments = nil
	base := time.Now().UTC()
	cases := []struct {
		event, before, after, want string
	}{
		{"feedback_rollback_node", "processing", "pending_acceptance", "从「受理中」回滚到「待受理」"},
		{"feedback_rollback_node", "processing", "pending_acceptance", "从「受理中」回滚到「待受理」"},
		{"feedback_rollback_node", "pending_confirmation", "processing", "从「确认中」回滚到「受理中」"},
		{"feedback_rollback_node", "pending_review", "pending_confirmation", "从「审核中」回滚到「确认中」"},
		{"feedback_return_confirmation", "pending_review", "pending_confirmation", "从「审核中」退回到「确认中」"},
		{"feedback_terminate", "", "", "终止了反馈单"},
	}
	for i, tc := range cases {
		change := ActivityFieldChange{Field: "stage", Label: "状态", OldValue: tc.before, NewValue: tc.after}
		if tc.event == "feedback_terminate" {
			change = ActivityFieldChange{Field: "isTerminated", Label: "终止状态", OldValue: false, NewValue: true}
		}
		store.events = append(store.events, activityEventDocument{
			EventID: fmt.Sprintf("lifecycle-%d", i), ObjectType: "feedback", ObjectID: "feedback-a", EventType: tc.event,
			OccurredAt: base.Add(-time.Duration(i) * time.Minute), Actor: activityEventActor{Type: activityActorUser, ID: "reader", Name: "操作人"},
			Detail: &ActivityEventDetailInput{Changes: []ActivityFieldChange{change}},
		})
	}
	got, err := l.ListTimeline(&types.ActivityTimelineQuery{ObjectType: "feedback", ObjectID: "feedback-a", ItemTypes: "system_event"})
	if err != nil || len(got.Items) != len(cases) {
		t.Fatalf("timeline=%+v err=%v", got, err)
	}
	for i, item := range got.Items {
		if item.ID != fmt.Sprintf("lifecycle-%d", i) || item.Summary != cases[i].want || item.Actor == nil || item.Actor.Name != "操作人" {
			t.Errorf("event %d: id=%s summary=%q actor=%+v; want %q", i, item.ID, item.Summary, item.Actor, cases[i].want)
		}
	}
}

func TestFeedbackTimelineRecoversCommittedTransitionsWithoutDuplicatingProjection(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	l, store := feedbackActivityLogic("reader", []string{"space-a"})
	l.svcCtx.DefaultDB = db
	store.comments = nil
	now := time.Now().UTC().Truncate(time.Millisecond)
	stage := func(old, next string) ActivityFieldChange {
		return ActivityFieldChange{Field: "stage", Label: "状态", OldValue: old, NewValue: next}
	}
	addProjected := func(id, operation, event string, at time.Time, change ActivityFieldChange) {
		store.events = append(store.events, activityEventDocument{
			EventID: id, OperationID: operation, EventType: event, ObjectType: "feedback", ObjectID: "feedback-a",
			OccurredAt: at, Actor: activityEventActor{ID: "reader", Name: "操作人", Type: activityActorUser},
			Detail: &ActivityEventDetailInput{Changes: []ActivityFieldChange{change}},
		})
	}
	addProjected("ret-1", "submit-1", "feedback_return_confirmation", now.Add(90*time.Second), stage("pending_review", "pending_confirmation"))
	addProjected("existing", "rollback-1", "feedback_rollback_node", now.Add(-2*time.Minute), stage("processing", "pending_acceptance"))
	addProjected("accept-1", "accept-1", "feedback_accept", now.Add(-3*time.Minute), stage("pending_acceptance", "processing"))
	store.events[len(store.events)-1].Detail.Changes = append([]ActivityFieldChange{{Field: "participants", Label: "参与人员", OldValue: []FeedbackParticipantInput{}, NewValue: []FeedbackParticipantInput{{RoleCode: "QC", UserID: "reader"}}}}, store.events[len(store.events)-1].Detail.Changes...)
	mock.ExpectQuery(`SELECT .*FROM audit_logs`).WithArgs(feedbackRollbackEventIDPrefix, feedbackTransitionEventIDPrefix, "feedback-a", feedbackTransitionEventIDPrefix+"auto_advance:", "feedback-a", 21).
		WillReturnRows(sqlmock.NewRows([]string{"operation_id", "action_type", "event_id", "version", "created_at", "actor_id", "actor_name", "from_stage", "to_stage"}).
			AddRow("close-1", "close", "synthetic:feedback_close:close-1", 15, now.Add(6*time.Minute), "reader", "操作人", "pending_review", "closed").
			AddRow("return-processing-1", "return_processing", "synthetic:feedback_return_processing:return-processing-1", 14, now.Add(5*time.Minute), "reader", "操作人", "pending_confirmation", "processing").
			AddRow("submit-suggestion-1", "submit_processing", "synthetic:feedback_submit_processing:submit-suggestion-1", 13, now.Add(4*time.Minute), "reader", "操作人", "processing", "pending_confirmation").
			AddRow("auto-1", "auto_advance", "synthetic:feedback_auto_advance:auto-1", 12, now.Add(3*time.Minute), "", "", "processing", "pending_confirmation").
			AddRow("confirm-1", "confirm_pass", "synthetic:feedback_confirm_pass:confirm-1", 11, now.Add(2*time.Minute), "reader", "操作人", "pending_confirmation", "pending_review").
			AddRow("submit-1", "return_confirmation", "synthetic:feedback_return_confirmation:submit-1", 10, now.Add(90*time.Second), "reader", "操作人", "pending_review", "pending_confirmation").
			AddRow("submit-1", "submit_issue_evaluation", "synthetic:feedback_submit_issue_evaluation:submit-1", 9, now.Add(time.Minute), "reader", "操作人", "processing", "pending_confirmation").
			AddRow("rollback-3", "rollback_node", "synthetic:feedback_rollback:rollback-3", 8, now, "reader", "操作人", "pending_review", "pending_confirmation").
			AddRow("rollback-2", "rollback_node", "synthetic:feedback_rollback:rollback-2", 5, now.Add(-time.Minute), "reader", "操作人", "processing", "pending_acceptance").
			AddRow("accept-2", "accept", "synthetic:feedback_accept:accept-2", 4, now.Add(-90*time.Second), "reader", "操作人", "pending_acceptance", "processing").
			AddRow("rollback-1", "rollback_node", "synthetic:feedback_rollback:rollback-1", 3, now.Add(-2*time.Minute), "reader", "操作人", "processing", "pending_acceptance").
			AddRow("accept-1", "accept", "synthetic:feedback_accept:accept-1", 2, now.Add(-3*time.Minute), "reader", "操作人", "pending_acceptance", "processing"))
	res, err := l.ListTimeline(&types.ActivityTimelineQuery{ObjectType: "feedback", ObjectID: "feedback-a", ItemTypes: "system_event", PageSize: 20})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 12 || res.NextCursor != "" {
		t.Fatalf("want every stage transition without duplicates, got %+v", res.Items)
	}
	for i, expected := range []struct{ id, summary, operationID string }{
		{"synthetic:feedback_close:close-1", "将状态从「审核中」调整为「已关闭」", "close-1"},
		{"synthetic:feedback_return_processing:return-processing-1", "从「确认中」退回到「受理中」", "return-processing-1"},
		{"synthetic:feedback_submit_processing:submit-suggestion-1", "将状态从「受理中」调整为「确认中」", "submit-suggestion-1"},
		{"synthetic:feedback_auto_advance:auto-1", "关联项全部完成，自动进入确认中", "auto-1"},
		{"synthetic:feedback_confirm_pass:confirm-1", "将状态从「确认中」调整为「审核中」", "confirm-1"},
		{"ret-1", "从「审核中」退回到「确认中」", ""},
		{"synthetic:feedback_submit_issue_evaluation:submit-1", "将状态从「受理中」调整为「确认中」", "submit-1"},
		{"synthetic:feedback_rollback:rollback-3", "从「审核中」回滚到「确认中」", "rollback-3"},
		{"synthetic:feedback_rollback:rollback-2", "从「受理中」回滚到「待受理」", "rollback-2"},
		{"synthetic:feedback_accept:accept-2", "将状态从「待受理」调整为「受理中」", "accept-2"},
		{"existing", "从「受理中」回滚到「待受理」", ""},
		{"accept-1", "将状态从「待受理」调整为「受理中」", ""},
	} {
		item := res.Items[i]
		actorName, actorType := "操作人", activityActorUser
		if expected.operationID == "auto-1" {
			actorName, actorType = "Codrive 系统", activityActorSystem
		}
		if item.ID != expected.id || item.Summary != expected.summary || item.Actor == nil || item.Actor.Name != actorName || item.Actor.Type != actorType {
			t.Fatalf("item %d: got id=%s summary=%s actor=%+v", i, item.ID, item.Summary, item.Actor)
		}
		if expected.operationID != "" {
			target, _ := item.DetailTarget.(map[string]any)
			detail, _ := item.Detail.(*ActivityEventDetailInput)
			if item.Permissions.CanReply || target["sourceEventId"] != expected.operationID ||
				detail == nil || len(detail.Changes) != 1 || detail.Changes[0].Field != "stage" {
				t.Fatalf("invalid reconstructed event: %+v", item)
			}
			if actorType == activityActorSystem && item.Actor.SystemKey != "feedback_progression" {
				t.Fatalf("automatic advance must retain its system actor: %+v", item.Actor)
			}
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestFeedbackTimelinePagesPastHiddenEdits(t *testing.T) {
	l, store := feedbackActivityLogic("reader", []string{"space-a"})
	store.events = nil
	store.comments = nil
	base := time.Now().UTC()
	for i := 0; i < 25; i++ {
		store.events = append(store.events, activityEventDocument{EventID: fmt.Sprintf("hidden-%02d", i), ObjectType: "feedback", ObjectID: "feedback-a", EventType: "feedback_save", OccurredAt: base.Add(time.Duration(30-i) * time.Minute), Detail: &ActivityEventDetailInput{Changes: []ActivityFieldChange{{Field: "description", NewValue: "hidden"}}}})
	}
	for i := 0; i < 3; i++ {
		store.events = append(store.events, activityEventDocument{EventID: fmt.Sprintf("stage-%d", i), ObjectType: "feedback", ObjectID: "feedback-a", EventType: "feedback_accept", OccurredAt: base.Add(-time.Duration(i) * time.Minute), Detail: &ActivityEventDetailInput{Changes: []ActivityFieldChange{{Field: "stage", OldValue: "pending_acceptance", NewValue: "processing"}}}})
	}
	first, err := l.ListTimeline(&types.ActivityTimelineQuery{ObjectType: "feedback", ObjectID: "feedback-a", ItemTypes: "system_event", PageSize: 2})
	if err != nil || len(first.Items) != 2 || first.NextCursor == "" {
		t.Fatalf("%+v %v", first, err)
	}
	second, err := l.ListTimeline(&types.ActivityTimelineQuery{ObjectType: "feedback", ObjectID: "feedback-a", ItemTypes: "system_event", PageSize: 2, Cursor: first.NextCursor})
	if err != nil || len(second.Items) != 1 || second.Items[0].ID == first.Items[0].ID || second.NextCursor != "" {
		t.Fatalf("%+v %v", second, err)
	}
}

func TestFeedbackTimelineContinuesPastReceiptsAlreadyProjectedOnPreviousPage(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	logic, store := feedbackActivityLogic("reader", []string{"space-a"})
	logic.svcCtx.DefaultDB = db
	projectedAt := time.Now().UTC().Truncate(time.Millisecond)
	store.events = []activityEventDocument{{
		EventID: "projected-confirm", OperationID: "confirm", EventType: "feedback_confirm_pass", ObjectType: "feedback", ObjectID: "feedback-a",
		OccurredAt: projectedAt, Sequence: 10,
	}}
	newRows := func() *sqlmock.Rows {
		return sqlmock.NewRows([]string{"operation_id", "action_type", "event_id", "version", "created_at", "actor_id", "actor_name", "from_stage", "to_stage"})
	}
	firstAt := projectedAt.Add(-2 * time.Millisecond)
	firstID := "synthetic:feedback_submit_processing:submit"
	query := `SELECT .*FROM audit_logs`
	mock.ExpectQuery(query).WithArgs(feedbackRollbackEventIDPrefix, feedbackTransitionEventIDPrefix, "feedback-a", feedbackTransitionEventIDPrefix+"auto_advance:", "feedback-a", projectedAt, projectedAt, int64(10), int64(10), "projected-confirm", 2).
		WillReturnRows(newRows().
			AddRow("confirm", "confirm_pass", "synthetic:feedback_confirm_pass:confirm", 4, projectedAt.Add(-time.Millisecond), "reader", "操作人", "pending_confirmation", "pending_review").
			AddRow("submit", "submit_processing", firstID, 3, firstAt, "reader", "操作人", "processing", "pending_confirmation"))
	mock.ExpectQuery(query).WithArgs(feedbackRollbackEventIDPrefix, feedbackTransitionEventIDPrefix, "feedback-a", feedbackTransitionEventIDPrefix+"auto_advance:", "feedback-a", firstAt, firstAt, int64(3), int64(3), firstID, 2).
		WillReturnRows(newRows().AddRow("accept", "accept", "synthetic:feedback_accept:accept", 2, firstAt.Add(-time.Millisecond), "reader", "操作人", "pending_acceptance", "processing"))
	cursor := encodeActivityCursor(activityCursor{OccurredAt: projectedAt.UnixMilli(), Sequence: 10, ID: "projected-confirm"})
	page, err := logic.ListTimeline(&types.ActivityTimelineQuery{ObjectType: "feedback", ObjectID: "feedback-a", ItemTypes: "system_event", PageSize: 1, Cursor: cursor})
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != firstID || page.NextCursor == "" {
		t.Fatalf("an activity already shown must not hide an older missing transition: %+v %v", page, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
