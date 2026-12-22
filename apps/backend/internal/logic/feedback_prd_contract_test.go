package logic

import (
	"context"
	"encoding/json"
	"errors"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"testing"
)

func TestFeedbackPRDAttributeDictionaries(t *testing.T) {
	valid := types.FeedbackAttributes{Site: types.FeedbackSites{"欧洲站", "日本站"}, ClientTypes: []string{"FE", "Flutter", "API"}, TagIDs: []string{"其他"}, BusinessModuleID: "module"}
	if err := validateFeedbackAttributeChoices(valid, nil); err != nil {
		t.Fatal(err)
	}
	for _, patch := range []func(*types.FeedbackAttributes){func(v *types.FeedbackAttributes) { v.Site = nil }, func(v *types.FeedbackAttributes) { v.Site = []string{"未知"} }, func(v *types.FeedbackAttributes) { v.ClientTypes = []string{"web"} }, func(v *types.FeedbackAttributes) { v.TagIDs = []string{"其他", "涉及资损"} }} {
		bad := valid
		patch(&bad)
		if err := validateFeedbackAttributeChoices(bad, nil); err == nil {
			t.Fatal("invalid creation accepted", bad)
		}
	}
	legacy := types.FeedbackAttributes{Site: []string{"历史站点"}, ClientTypes: []string{"web"}, TagIDs: []string{"old-tag"}}
	if err := validateFeedbackAttributeChoices(legacy, &legacy); err != nil {
		t.Fatal("unrelated legacy edit blocked", err)
	}
}

type feedbackPRDStore struct {
	repo.FeedbackRepository
	links   []repo.FeedbackLinkRecord
	people  []repo.FeedbackParticipantRecord
	deleted []string
	fail    bool
}

func (s *feedbackPRDStore) Links(context.Context, string) ([]repo.FeedbackLinkRecord, error) {
	return s.links, nil
}
func (s *feedbackPRDStore) Participants(context.Context, string) ([]repo.FeedbackParticipantRecord, error) {
	return s.people, nil
}
func (s *feedbackPRDStore) Attachments(context.Context, string) ([]repo.FeedbackAttachmentRecord, error) {
	return nil, nil
}
func (s *feedbackPRDStore) DeleteLink(_ context.Context, feedbackID, linkID, actor string) error {
	if feedbackID != "ticket" || actor != "actor" {
		return errors.New("wrong scope")
	}
	if s.fail {
		return errors.New("storage error")
	}
	s.deleted = append(s.deleted, linkID)
	return nil
}
func TestFeedbackPRDAssociationConfirmationAndMinimum(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "actor")
	for _, kind := range []string{"suggestion", "issue"} {
		t.Run(kind, func(t *testing.T) {
			before := workflowRow(kind, "processing", "suggestion_evaluation")
			before.ID = "ticket"
			before.NodeData = repo.JSONBytes(`{"suggestionEvaluation":{"conclusion":"有效建议","suggestionType":"功能优化"}}`)
			after := *before
			after.NodeData = repo.JSONBytes(`{"suggestionEvaluation":{"conclusion":"无效建议"}}`)
			if kind == "issue" {
				before.NodeData = repo.JSONBytes(`{"issueEvaluation":{"engineeringConclusion":"确认 Bug"}}`)
				after.NodeData = repo.JSONBytes(`{"issueEvaluation":{"engineeringConclusion":"非 Bug"}}`)
			}
			store := &feedbackPRDStore{}
			l := NewLifecycleAPILogic(ctx, &svc.ServiceContext{FeedbackRepo: store})
			err := l.validateFeedbackSubmissionLinks(before)
			var validation *FeedbackFieldValidationError
			want := "请至少关联一个需求"
			if kind == "issue" {
				want = "请至少关联一个 Bug"
			}
			if !errors.As(err, &validation) || validation.Fields["links"] != want {
				t.Fatalf("expected %q, got %#v", want, err)
			}
			store.links = []repo.FeedbackLinkRecord{{ID: "link-1"}, {ID: "link-2"}}
			if err := l.reconcileFeedbackAssessmentLinks(before, &after, false); err == nil || len(store.deleted) != 0 {
				t.Fatal("unconfirmed clear")
			}
			if err := l.reconcileFeedbackAssessmentLinks(before, &after, true); err != nil || len(store.deleted) != 2 {
				t.Fatal(store.deleted, err)
			}
			store.fail = true
			if err := l.reconcileFeedbackAssessmentLinks(before, &after, true); err == nil {
				t.Fatal("storage error ignored")
			}
		})
	}
}
func TestFeedbackPRDSnapshotFreezesAllHandlers(t *testing.T) {
	row := workflowRow("suggestion", "processing", "suggestion_evaluation")
	row.ID = "ticket"
	store := &feedbackPRDStore{people: []repo.FeedbackParticipantRecord{{ID: "p1", FeedbackID: "ticket", UserID: "pd1", RoleCode: "PD", Name: feedbackText("产品甲")}, {ID: "p2", FeedbackID: "ticket", UserID: "pd2", RoleCode: "PD", Name: feedbackText("产品乙")}, {ID: "ts", FeedbackID: "ticket", UserID: "ts", RoleCode: "TS"}}}
	l := NewLifecycleAPILogic(context.Background(), &svc.ServiceContext{FeedbackRepo: store})
	raw, err := l.feedbackSubmissionSnapshot(row, map[string]string{"reply": "正式回复"}, []string{"file-1"})
	if err != nil {
		t.Fatal(err)
	}
	var saved types.FeedbackSnapshot[map[string]string]
	if err := decodeFeedbackStored(raw, &saved); err != nil {
		t.Fatal(err)
	}
	if len(saved.Handlers) != 2 || len(saved.Participants) != 3 || saved.Handlers[1].Name != "产品乙" || saved.Data["reply"] != "正式回复" {
		t.Fatal(saved)
	}
	store.people[1].Name = feedbackText("后来改名")
	if saved.Handlers[1].Name != "产品乙" {
		t.Fatal("snapshot changed")
	}
}
func TestFeedbackPRDConfirmationOutcomeIndependentOfAction(t *testing.T) {
	for _, kind := range []string{"suggestion", "issue"} {
		row := workflowRow(kind, "pending_confirmation", "ts_confirmation")
		_, raw, err := applyFeedbackWorkflow(row, FeedbackActionRequest{Action: "confirm_pass", Fields: FeedbackActionFields{Confirmation: &types.FeedbackIssueConfirmation{Completed: feedbackBool(false), Comment: feedbackText("确认反馈")}}})
		var value types.FeedbackIssueConfirmation
		json.Unmarshal(raw, &value)
		if err != nil || value.Completed == nil || *value.Completed || value.Passed == nil || !*value.Passed || row.Stage != "pending_review" {
			t.Fatal(row, value, err)
		}
	}
}
