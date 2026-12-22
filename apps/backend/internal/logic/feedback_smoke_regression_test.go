package logic

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

func TestFeedbackSmokeIssueConditionalSubmission(t *testing.T) {
	for _, test := range []struct {
		name  string
		value types.FeedbackIssueEvaluation
	}{
		{"non Bug without hidden fields", types.FeedbackIssueEvaluation{EngineeringConclusion: feedbackText("非 Bug"), Comment: feedbackText("评估说明")}},
		{"unknown with QC feedback only", types.FeedbackIssueEvaluation{EngineeringConclusion: feedbackText("无法判断"), Comment: feedbackText("请补充复现步骤")}},
		{"confirmed Bug with required QC feedback", types.FeedbackIssueEvaluation{EngineeringConclusion: feedbackText("确认 Bug"), Comment: feedbackText("评估说明"), IssueType: feedbackText("交互优化问题")}},
	} {
		t.Run(test.name, func(t *testing.T) {
			row := workflowRow("issue", "processing", "issue_evaluation")
			module, data, err := applyFeedbackWorkflow(row, FeedbackActionRequest{Action: "submit_issue_evaluation", Fields: FeedbackActionFields{IssueEvaluation: &test.value}})
			if err != nil || module != "issueEvaluation" || len(data) == 0 || row.Stage != "pending_confirmation" || row.CurrentStep != "ts_confirmation" {
				t.Fatalf("single submission did not reach dependency gate: row=%+v module=%s err=%v", row, module, err)
			}
		})
	}
}

func TestFeedbackSmokeIssueRequiredFieldsAreConditional(t *testing.T) {
	for _, test := range []struct {
		conclusion string
		expected   []string
	}{
		{"非 Bug", []string{"issueEvaluation.engineeringConclusion", "issueEvaluation.comment"}},
		{"无法判断", []string{"issueEvaluation.engineeringConclusion", "issueEvaluation.comment"}},
		{"确认 Bug", []string{"issueEvaluation.engineeringConclusion", "issueEvaluation.comment", "issueEvaluation.issueType", "links"}},
	} {
		row := workflowRow("issue", "processing", "issue_evaluation")
		row.NodeData = repo.JSONBytes(`{"issueEvaluation":{"engineeringConclusion":"` + test.conclusion + `"}}`)
		fields, err := feedbackActionRequiredFields(row, "submit_issue_evaluation")
		if err != nil || !reflect.DeepEqual(fields, test.expected) {
			t.Fatalf("%s fields=%v err=%v", test.conclusion, fields, err)
		}
	}
}

func TestFeedbackSmokeBugProgressionUsesSubmittedEvaluation(t *testing.T) {
	for _, step := range []string{"issue_evaluation", "issue_processing"} {
		row := workflowRow("issue", "processing", step)
		row.ProcessingSubmitted, row.ProcessingGeneration = true, 3
		row.NodeData = repo.JSONBytes(`{"issueEvaluation":{"engineeringConclusion":"确认 Bug","issueType":"交互优化问题"},"issueProcessing":{"rootCause":"历史内容"}}`)
		if !feedbackProgressionEligible(row, 3) {
			t.Fatalf("submitted assessment cannot advance: %s", step)
		}
		request, err := feedbackProgressionRequest(row)
		if err != nil || request.Action != "submit_issue_evaluation" || request.Fields.IssueEvaluation == nil || request.Fields.IssueProcessing != nil {
			t.Fatalf("step=%s request=%+v err=%v", step, request, err)
		}
		if _, _, err := applyFeedbackWorkflow(row, request); err != nil || row.Stage != "pending_confirmation" {
			t.Fatalf("step=%s row=%+v err=%v", step, row, err)
		}
	}
}

func TestFeedbackSmokeBugConclusionCannotBypassLinkGate(t *testing.T) {
	row := workflowRow("issue", "processing", "issue_evaluation")
	value := &types.FeedbackIssueEvaluation{Comment: feedbackText("评估说明"), EngineeringConclusion: feedbackText("确认 bug"), IssueType: feedbackText("代码类问题")}
	_, snapshot, err := applyFeedbackWorkflow(row, FeedbackActionRequest{Action: "submit_issue_evaluation", Fields: FeedbackActionFields{IssueEvaluation: value}})
	var formal types.FeedbackIssueEvaluation
	if err != nil || json.Unmarshal(snapshot, &formal) != nil || !feedbackAssessmentNeedsLinks(row) || *formal.EngineeringConclusion != "确认 Bug" {
		t.Fatalf("confirmed Bug bypassed association gate: %s %v", snapshot, err)
	}
}

func TestFeedbackSmokeClosedIsReadOnly(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]any{"is_system_admin": true})
	for _, kind := range []string{"issue", "suggestion"} {
		row := workflowRow(kind, "closed", "closed")
		before, _ := json.Marshal(row)
		if actions := feedbackWorkflowActionCodes(row); len(actions) != 0 {
			t.Fatalf("closed actions=%v", actions)
		}
		if _, _, err := applyFeedbackWorkflow(row, FeedbackActionRequest{Action: "reopen"}); err == nil {
			t.Fatal("closed ticket reopened")
		}
		if err := validateFeedbackActionShape(FeedbackActionRequest{Action: "reopen"}); err == nil {
			t.Fatal("reopen still in contract")
		}
		if err := applyFeedbackDraft(row, FeedbackDraftRequest{Title: feedbackText("修改关闭单")}); err == nil {
			t.Fatal("closed title editable")
		}
		if err := authorizeFeedbackWrite(ctx, &svc.ServiceContext{}, row); !errors.Is(err, ErrFeedbackActionDenied) {
			t.Fatalf("closed write err=%v", err)
		}
		if err := authorizeFeedbackNodeAction(ctx, &svc.ServiceContext{}, row, "save"); !errors.Is(err, ErrFeedbackActionDenied) {
			t.Fatalf("closed node err=%v", err)
		}
		after, _ := json.Marshal(row)
		if string(before) != string(after) {
			t.Fatal("rejected closed mutation changed data")
		}
	}
}

func TestFeedbackSmokeRejectsUnknownAssessmentOptions(t *testing.T) {
	for _, field := range []string{"suggestionType", "priority", "complexity"} {
		row := workflowRow("suggestion", "processing", "suggestion_evaluation")
		value := &types.FeedbackSuggestionEvaluation{Conclusion: feedbackText("有效建议"), SuggestionType: feedbackText("功能优化"), Priority: feedbackText("P1"), Complexity: feedbackText("L1")}
		switch field {
		case "suggestionType":
			value.SuggestionType = feedbackText("未知类型")
		case "priority":
			value.Priority = feedbackText("P9")
		case "complexity":
			value.Complexity = feedbackText("L99")
		}
		if _, _, err := applyFeedbackWorkflow(row, FeedbackActionRequest{Action: "submit_processing", Fields: FeedbackActionFields{SuggestionEvaluation: value}}); err == nil || row.Stage != "processing" {
			t.Fatalf("unknown %s bypassed submission validation", field)
		}
	}
	row := workflowRow("issue", "processing", "issue_evaluation")
	if _, _, err := applyFeedbackWorkflow(row, FeedbackActionRequest{Action: "submit_issue_evaluation", Fields: FeedbackActionFields{IssueEvaluation: &types.FeedbackIssueEvaluation{EngineeringConclusion: feedbackText("确认 Bug"), IssueType: feedbackText("未知类型")}}}); err == nil {
		t.Fatal("unknown issue type accepted")
	}
}

type closedFeedbackActivityRepository struct{ repo.FeedbackRepository }

func (*closedFeedbackActivityRepository) FindOne(_ context.Context, id string) (*repo.FeedbackTicketRecord, error) {
	return &repo.FeedbackTicketRecord{ID: id, SpaceID: "space-a", BusinessID: stringPtr("business-a"), Stage: "closed", CurrentStep: "closed"}, nil
}

func TestFeedbackSmokeClosedActivityReadOnly(t *testing.T) {
	l, store := feedbackActivityLogic("reader", []string{"space-a"})
	l.svcCtx.FeedbackRepo = &closedFeedbackActivityRepository{}
	timeline, err := l.ListTimeline(&types.ActivityTimelineQuery{ObjectType: "feedback", ObjectID: "feedback-a"})
	if err != nil || len(timeline.Items) != 1 {
		t.Fatalf("closed timeline unavailable: %+v %v", timeline, err)
	}
	if timeline.Permissions.CanComment || timeline.Items[0].Permissions.CanEdit || timeline.Items[0].Permissions.CanDelete || timeline.Items[0].Permissions.CanReply {
		t.Fatal("closed activity advertises mutations")
	}
	for name, call := range map[string]func() error{
		"comment": func() error {
			_, e := l.CreateComment(&types.CreateActivityCommentRequest{ObjectType: "feedback", ObjectID: "feedback-a", Content: "关闭后评论", ContentFormat: "markdown"})
			return e
		},
		"reply": func() error {
			_, e := l.CreateReply("comment", "comment-a", &types.CreateActivityReplyRequest{Content: "关闭后回复", ContentFormat: "markdown"})
			return e
		},
		"edit": func() error {
			_, e := l.PatchComment("comment-a", &types.UpdateActivityCommentRequest{Content: "关闭后编辑", ContentFormat: "markdown"})
			return e
		},
		"delete": func() error { _, e := l.DeleteComment("comment-a"); return e },
	} {
		t.Run(name, func(t *testing.T) {
			if e := call(); !errors.Is(e, ErrActivityForbidden) {
				t.Fatalf("closed activity write err=%v", e)
			}
		})
	}
	if len(store.inserted) != 0 || store.comments[0].Content.Raw != "原评论" || store.comments[0].DeletedAt != nil {
		t.Fatal("closed activity mutated")
	}
}
