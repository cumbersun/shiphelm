package logic

import (
	"context"
	"encoding/json"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"testing"
)

func TestFeedbackPRDConfirmationAndReviewValidation(t *testing.T) {
	for _, tc := range []struct{ kind, stage, step, action, fields string }{
		{"issue", "pending_confirmation", "ts_confirmation", "confirm_pass", `{"confirmation":{}}`},
		{"suggestion", "pending_confirmation", "ts_confirmation", "return_processing", `{"confirmation":{"completed":true}}`},
		{"suggestion", "pending_review", "ts_review", "close", `{"review":{"timeliness":"持续提升","accuracy":"检查通过","resolutionRate":"检查通过"}}`},
		{"issue", "pending_review", "ts_review", "close", `{"review":{"timeliness":{"result":"持续提升"},"analysis":{"result":"检查通过"},"accuracy":{"result":"检查通过"},"reasonableness":{"result":"检查通过"},"productSuggestion":"无"}}`},
		{"suggestion", "processing", "suggestion_evaluation", "suspend", `{"suspendReason":"等待","suggestionEvaluation":{"conclusion":"无法判断","reply":"待补充"}}`},
	} {
		t.Run(tc.kind+tc.action+tc.stage, func(t *testing.T) {
			var fields FeedbackActionFields
			if err := json.Unmarshal([]byte(tc.fields), &fields); err != nil {
				t.Fatal(err)
			}
			row := workflowRow(tc.kind, tc.stage, tc.step)
			before, _ := json.Marshal(row)
			if _, _, err := applyFeedbackWorkflow(row, FeedbackActionRequest{Action: tc.action, Fields: fields}); err == nil {
				t.Fatal("accepted incomplete PRD fields")
			}
			after, _ := json.Marshal(row)
			if string(before) != string(after) {
				t.Fatal("invalid request changed state")
			}
		})
	}
}
func TestFeedbackPRDSuspendedBlocksAllDraftEdits(t *testing.T) {
	row := workflowRow("suggestion", "processing", "suggestion_evaluation")
	row.IsSuspended = true
	if err := applyFeedbackDraft(row, FeedbackDraftRequest{Title: feedbackText("changed")}); err == nil {
		t.Fatal("suspended title editable")
	}
}
func TestFeedbackPRDResumeRequiresOriginalNodeRole(t *testing.T) {
	row := workflowRow("suggestion", "processing", "suggestion_evaluation")
	row.SpaceID = "space"
	row.IsSuspended = true
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "actor")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{"space"}})
	store := &feedbackNodePermissionStore{people: []repo.FeedbackParticipantRecord{{UserID: "actor", RoleCode: "TS"}}}
	if err := authorizeFeedbackNodeAction(ctx, &svc.ServiceContext{FeedbackRepo: store}, row, "resume"); err == nil {
		t.Fatal("TS resumed PD node")
	}
}
