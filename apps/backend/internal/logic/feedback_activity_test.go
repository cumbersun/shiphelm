package logic

import (
	"context"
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
	"go.mongodb.org/mongo-driver/bson"
	"gorm.io/gorm"
)

type activityFeedbackRepository struct{ repo.FeedbackRepository }

func (*activityFeedbackRepository) FindOne(_ context.Context, id string) (*repo.FeedbackTicketRecord, error) {
	if id != "feedback-a" {
		return nil, gorm.ErrRecordNotFound
	}
	return &repo.FeedbackTicketRecord{ID: id, SpaceID: "space-a", BusinessID: stringPtr("business-a"), Title: "反馈", FeedbackNo: "FB-1"}, nil
}
func feedbackActivityLogic(user string, spaces []string) (*ActivityLogic, *fakeActivityStore) {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, user)
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": spaces, "owner_authorized_business_ids": []string{"business-a"}})
	store := &fakeActivityStore{comments: []activityCommentDocument{{ID: "comment-a", ItemType: "comment", ObjectType: "feedback", ObjectID: "feedback-a", Author: activityEventActor{ID: "reader"}, Content: activityContentDocument{Format: "markdown", Raw: "原评论"}, OccurredAt: time.Now()}}}
	return &ActivityLogic{ctx: ctx, svcCtx: &svc.ServiceContext{FeedbackRepo: &activityFeedbackRepository{}}, store: store, now: time.Now}, store
}

func TestFeedbackActivityTimelineAndCommentUseExistingFlow(t *testing.T) {
	l, store := feedbackActivityLogic("reader", []string{"space-a"})
	result, err := l.ListTimeline(&types.ActivityTimelineQuery{ObjectType: "feedback", ObjectID: "feedback-a"})
	if err != nil || len(result.Items) != 1 || !result.Permissions.CanComment {
		t.Fatalf("timeline=%+v err=%v", result, err)
	}
	created, err := l.CreateComment(&types.CreateActivityCommentRequest{ObjectType: "feedback", ObjectID: "feedback-a", Content: "继续处理", ContentFormat: "markdown"})
	if err != nil || created.ObjectType != "feedback" || len(store.inserted) != 1 {
		t.Fatalf("comment=%+v err=%v", created, err)
	}
	if req, space := l.resolveActivityObjectContext("feedback", "feedback-a"); req != "" || space != "space-a" {
		t.Fatalf("context=%s/%s", req, space)
	}
}

func TestFeedbackActivitySpaceScopeProtectsAllCommentEntrypoints(t *testing.T) {
	for name, call := range map[string]func(*ActivityLogic) error{
		"timeline": func(l *ActivityLogic) error {
			_, err := l.ListTimeline(&types.ActivityTimelineQuery{ObjectType: "feedback", ObjectID: "feedback-a"})
			return err
		},
		"comment": func(l *ActivityLogic) error {
			_, err := l.CreateComment(&types.CreateActivityCommentRequest{ObjectType: "feedback", ObjectID: "feedback-a", Content: "越权写入", ContentFormat: "markdown"})
			return err
		},
		"replies": func(l *ActivityLogic) error { _, err := l.ListReplies("comment", "comment-a", nil); return err },
		"reply": func(l *ActivityLogic) error {
			_, err := l.CreateReply("comment", "comment-a", &types.CreateActivityReplyRequest{Content: "越权回复", ContentFormat: "markdown"})
			return err
		},
		"edit": func(l *ActivityLogic) error {
			_, err := l.PatchComment("comment-a", &types.UpdateActivityCommentRequest{Content: "越权修改", ContentFormat: "markdown"})
			return err
		},
		"delete": func(l *ActivityLogic) error { _, err := l.DeleteComment("comment-a"); return err },
	} {
		t.Run(name, func(t *testing.T) {
			l, store := feedbackActivityLogic("reader", []string{"foreign-space"})
			if err := call(l); !errors.Is(err, ErrActivityForbidden) {
				t.Fatal(err)
			}
			if len(store.inserted) != 0 || store.comments[0].Content.Raw != "原评论" || store.comments[0].DeletedAt != nil {
				t.Fatal("unauthorized Mongo mutation")
			}
		})
	}
}

func TestFeedbackActivityStageDisplayUsesFeedbackDictionary(t *testing.T) {
	detail := enrichActivityEventDetail(context.Background(), nil, "feedback", "feedback_return_processing", &ActivityEventDetailInput{Changes: []ActivityFieldChange{{Field: "stage", Label: "状态", OldValue: "pending_confirmation", NewValue: "processing"}}})
	change := detail.Changes[0]
	if change.OldDisplay == nil || change.NewDisplay == nil || change.OldDisplay.Display != "确认中" || change.NewDisplay.Display != "受理中" {
		t.Fatalf("changes=%+v", change)
	}
	if activityObjectName("feedback") != "反馈单" {
		t.Fatal(activityObjectName("feedback"))
	}
}

func TestFeedbackActivityStepDisplayPreservesStoredValues(t *testing.T) {
	input := &ActivityEventDetailInput{Changes: []ActivityFieldChange{{Field: "currentStep", Label: "当前步骤", OldValue: "ts_confirmation", NewValue: "issue_processing"}}}
	detail := enrichActivityEventDetail(context.Background(), nil, "feedback", "feedback_return_processing", input)
	change := detail.Changes[0]
	if change.OldDisplay.Display != "确认" || change.NewDisplay.Display != "问题处理" || change.NewValue != "issue_processing" || change.NewDisplay.Raw != "issue_processing" {
		t.Fatalf("change=%+v", change)
	}
	if input.Changes[0].OldDisplay != nil || input.Changes[0].NewDisplay != nil {
		t.Fatal("stored input was mutated")
	}
}

func TestFeedbackActivityResumeDisplaysSuspensionState(t *testing.T) {
	detail := enrichActivityEventDetail(context.Background(), nil, "feedback", "feedback_resume", &ActivityEventDetailInput{Changes: []ActivityFieldChange{{Field: "isSuspended", Label: "挂起状态", OldValue: true, NewValue: false}}})
	change := detail.Changes[0]
	if change.OldDisplay.Display != "已挂起" || change.NewDisplay.Display != "未挂起" || change.OldDisplay.Raw != true || change.NewDisplay.Raw != false {
		t.Fatalf("old=%+v new=%+v", change.OldDisplay, change.NewDisplay)
	}
}

func TestFeedbackActivityParticipantDisplayResolvesRoleUsers(t *testing.T) {
	const oldID = "11111111-1111-4111-8111-111111111111"
	const newID = "22222222-2222-4222-8222-222222222222"
	users := activityEventTestUsers{users: map[string]*model.Users{
		oldID: {Id: oldID, Username: "Alen-QC"}, newID: {Id: newID, Username: "Cassy-QC"},
	}}
	before := []FeedbackParticipantInput{{RoleCode: "TS", UserID: oldID}}
	after := []FeedbackParticipantInput{{RoleCode: "TS", UserID: oldID}, {RoleCode: "PD", UserID: newID}, {RoleCode: "TSCheck", UserID: newID}}
	for _, legacy := range []bool{false, true} {
		t.Run(map[bool]string{false: "new event", true: "stored event"}[legacy], func(t *testing.T) {
			input := &ActivityEventDetailInput{Changes: []ActivityFieldChange{{Field: "participants", Label: "参与人", OldValue: before, NewValue: after}}}
			if legacy {
				encoded, _ := json.Marshal(input)
				json.Unmarshal(encoded, input)
				input.Changes[0].OldDisplay = &ActivityDisplaySnapshot{Type: "text", Display: "[map[roleCode:TS userId:" + oldID + "]]"}
				input.Changes[0].NewDisplay = &ActivityDisplaySnapshot{Type: "text", Display: "[map[roleCode:TS userId:" + oldID + "] map[roleCode:PD userId:" + newID + "]]"}
				input.Sentence = &ActivityEventSentence{Template: ActivitySentenceFromTo, Verb: "将参与人从", Connector: "调整为"}
			}
			saved, _ := json.Marshal(input)
			detail := enrichActivityEventDetail(context.Background(), users, "feedback", "feedback_save", input)
			change := detail.Changes[0]
			if change.OldDisplay.Display != "未设置" || change.NewDisplay.Display != "PD：Cassy-QC、TSCheck：Cassy-QC" {
				t.Fatalf("unresolved participants: old=%+v new=%+v", change.OldDisplay, change.NewDisplay)
			}
			// Re-enrichment without a user finder (summary generation) preserves frozen names.
			summary := renderActivitySummaryFromDetail("feedback", "feedback_save", detail)
			if strings.Contains(summary, oldID) || strings.Contains(summary, newID) || !strings.Contains(summary, "TSCheck：Cassy-QC") {
				t.Fatalf("summary=%s", summary)
			}
			unchanged, _ := json.Marshal(input)
			if string(saved) != string(unchanged) {
				t.Fatal("display hydration mutated the stored event")
			}
		})
	}
}

func TestFeedbackActivityParticipantDisplayHandlesMongoDocuments(t *testing.T) {
	const id = "11111111-1111-4111-8111-111111111111"
	users := activityEventTestUsers{user: &model.Users{Id: id, Username: "Alen-QC"}}
	stored := bson.M{"changes": bson.A{bson.M{"field": "participants", "label": "参与人", "old_value": bson.A{}, "new_value": bson.A{bson.M{"roleCode": "QC", "userId": id}}, "new_display": bson.M{"type": "text", "display": "[map[roleCode:QC userId:" + id + "]]"}}}}
	encoded, err := bson.Marshal(stored)
	if err != nil {
		t.Fatal(err)
	}
	var input ActivityEventDetailInput
	if err := bson.Unmarshal(encoded, &input); err != nil {
		t.Fatal(err)
	}
	detail := enrichActivityEventDetail(context.Background(), users, "feedback", "feedback_save", &input)
	if detail.Changes[0].NewDisplay.Display != "QC：Alen-QC" {
		t.Fatalf("Mongo participants not resolved: raw=%T display=%s", input.Changes[0].NewValue, detail.Changes[0].NewDisplay.Display)
	}
}

func TestFeedbackActivityParticipantDisplayClearsAndPreservesOtherObjects(t *testing.T) {
	const id = "11111111-1111-4111-8111-111111111111"
	users := activityEventTestUsers{user: &model.Users{Id: id, Username: "Alen-QC"}}
	input := &ActivityEventDetailInput{Changes: []ActivityFieldChange{{Field: "participants", Label: "参与人", OldValue: []FeedbackParticipantInput{{RoleCode: "QC", UserID: id}}, NewValue: []FeedbackParticipantInput{}}}}
	detail := enrichActivityEventDetail(context.Background(), users, "feedback", "feedback_save", input)
	if detail.Changes[0].OldDisplay.Display != "QC：Alen-QC" || detail.Changes[0].NewDisplay.Display != "未设置" || detail.Sentence.Template != ActivitySentenceClear {
		t.Fatalf("clear=%+v", detail)
	}
	other := enrichActivityEventDetail(context.Background(), users, "project", "project_update", input)
	if other.Changes[0].OldDisplay.Display == "QC：Alen-QC" {
		t.Fatal("changed non-feedback participant handling")
	}
}

func TestFeedbackActivityTimelineHydratesLegacyParticipantNames(t *testing.T) {
	const id = "11111111-1111-4111-8111-111111111111"
	l, store := feedbackActivityLogic("reader", []string{"space-a"})
	l.svcCtx.UsersModel = &activityBuilderUsersModel{rows: map[string]*model.Users{id: {Id: id, Username: "Alen-QC"}}}
	store.events = []activityEventDocument{{EventID: "roles", ObjectType: "feedback", ObjectID: "feedback-a", EventType: "feedback_save", OccurredAt: time.Now(), CreatedAt: time.Now(),
		Actor: activityEventActor{Type: activityActorUser, ID: "actor", Name: "操作人"},
		Detail: &ActivityEventDetailInput{Changes: []ActivityFieldChange{{Field: "participants", Label: "参与人", OldValue: []any{}, NewValue: []any{map[string]any{"roleCode": "QC", "userId": id}},
			OldDisplay: &ActivityDisplaySnapshot{Type: "text", Display: "[]"}, NewDisplay: &ActivityDisplaySnapshot{Type: "text", Display: "[map[roleCode:QC userId:" + id + "]]"}}}},
	}}
	before, _ := json.Marshal(store.events)
	result, err := l.ListTimeline(&types.ActivityTimelineQuery{ObjectType: "feedback", ObjectID: "feedback-a", ItemTypes: "system_event"})
	if err != nil || len(result.Items) != 1 {
		t.Fatalf("timeline=%+v err=%v", result, err)
	}
	item := result.Items[0]
	detail, ok := item.Detail.(*ActivityEventDetailInput)
	if !ok || detail.Changes[0].NewDisplay.Display != "QC：Alen-QC" || detail.Sentence.Template != ActivitySentenceSet {
		t.Fatalf("detail=%+v", item.Detail)
	}
	if item.Summary != "将参与人设置为「QC：Alen-QC」" {
		t.Fatalf("unresolved response summary=%s", item.Summary)
	}
	after, _ := json.Marshal(store.events)
	if string(before) != string(after) {
		t.Fatal("reading changed stored Mongo event")
	}
}

func TestFeedbackActivityAttachmentAccessInheritsObjectScope(t *testing.T) {
	l, _ := feedbackActivityLogic("reader", []string{"foreign-space"})
	l.svcCtx.ActivityAttachmentsModel = &activityAttachmentURLModel{rows: []*model.ActivityAttachment{{ID: "attachment-a", ItemType: "comment", ItemID: "comment-a"}}}
	if _, err := l.findActivityAttachment("attachment-a"); !errors.Is(err, ErrActivityForbidden) {
		t.Fatal(err)
	}
}

func TestFeedbackActivityNotificationUsesAuthorizedBusinessTitle(t *testing.T) {
	l, _ := feedbackActivityLogic("reader", []string{"space-a"})
	display := l.activityNotifyEntityDisplay("feedback", "feedback-a")
	if display.Title != "反馈" || display.No != "FB-1" || activityNotifyTypedTitle("feedback", display.Title) != "反馈单「反馈」" {
		t.Fatalf("display=%+v", display)
	}
	l, _ = feedbackActivityLogic("reader", []string{"foreign-space"})
	display = l.activityNotifyEntityDisplay("feedback", "feedback-a")
	if display.Title == "反馈" || display.No != "" {
		t.Fatalf("unauthorized title=%+v", display)
	}
}

func TestFeedbackActivityNotificationLinkUsesCurrentSpacePermission(t *testing.T) {
	l, _ := feedbackActivityLogic("reader", []string{"space-a"})
	l.svcCtx.Config.LarkNotify.BoardBaseURL = "https://codrive.example.test"
	if got := l.activityNotifyEntityURL("feedback", "feedback-a"); got != "https://codrive.example.test/project-space/feedbacks/feedback-a?spaceId=space-a" {
		t.Fatal(got)
	}
	l, _ = feedbackActivityLogic("reader", []string{"foreign-space"})
	l.svcCtx.Config.LarkNotify.BoardBaseURL = "https://codrive.example.test"
	if got := l.activityNotifyEntityURL("feedback", "feedback-a"); got != "" {
		t.Fatal("unauthorized feedback link", got)
	}
}
