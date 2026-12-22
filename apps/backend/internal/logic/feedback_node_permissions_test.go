package logic

import (
	"context"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
)

type feedbackNodePermissionStore struct {
	repo.FeedbackRepository
	people []repo.FeedbackParticipantRecord
}

func (f *feedbackNodePermissionStore) Participants(context.Context, string) ([]repo.FeedbackParticipantRecord, error) {
	return f.people, nil
}

func TestFeedbackNodePermissionsUseCreatorForAcceptanceAndAssignedRolesAfterwards(t *testing.T) {
	nodes := []struct{ kind, stage, step, action, role string }{
		{"suggestion", "pending_acceptance", "acceptance", "accept", "PD"},
		{"issue", "pending_acceptance", "acceptance", "accept", "QC"},
		{"suggestion", "processing", "suggestion_evaluation", "submit_processing", "PD"},
		{"issue", "processing", "issue_evaluation", "submit_issue_evaluation", "QC"},
		{"issue", "processing", "issue_processing", "submit_issue_evaluation", "QC"},
		{"suggestion", "pending_confirmation", "ts_confirmation", "confirm_pass", "TS"},
		{"issue", "pending_review", "ts_review", "close", "TSCHECK"},
	}
	for _, node := range nodes {
		for _, demo := range []bool{false, true} {
			for _, actor := range []struct {
				name, role string
				admin      any
				scope      string
				want       bool
			}{
				{"assigned", node.role, false, "space", true},
				{"creator", "", false, "space", false},
				{"TS only", "TS", false, "space", node.role == "TS"},
				{"unassigned", "", false, "space", false},
				{"watcher", "WATCHER", false, "space", false},
				{"opposite", "OTHER", false, "space", false},
				{"superadmin", "", true, "space", true},
				{"string admin flag", "", "true", "space", false},
				{"foreign admin", "", true, "foreign", false},
			} {
				t.Run(node.kind+"/"+node.step+"/"+actor.name+"/"+map[bool]string{true: "demo", false: "normal"}[demo], func(t *testing.T) {
					row := &repo.FeedbackTicketRecord{CreatedBy: "creator", ID: "ticket", SpaceID: "space", FeedbackType: node.kind, Stage: node.stage, CurrentStep: node.step}
					if actor.name == "creator" {
						row.CreatedBy = "actor"
					}
					want := actor.want
					if node.action == "accept" {
						want = actor.name == "creator" || actor.name == "superadmin"
					}
					store := &feedbackNodePermissionStore{}
					if actor.role != "" {
						store.people = []repo.FeedbackParticipantRecord{{UserID: "actor", RoleCode: actor.role}}
					}
					service := &svc.ServiceContext{FeedbackRepo: store, Config: config.Config{FeedbackDemo: config.FeedbackDemoConf{Enabled: demo, SpaceIDs: []string{"space"}}}}
					ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "actor")
					ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{actor.scope}, "is_system_admin": actor.admin, "is_space_admin": true})
					err := authorizeFeedbackNodeAction(ctx, service, row, node.action)
					if (err == nil) != want {
						t.Fatalf("allowed=%v want=%v err=%v", err == nil, want, err)
					}
					if !want && !errors.Is(err, ErrFeedbackActionDenied) && !errors.Is(err, ErrFeedbackReadDenied) {
						t.Fatal(err)
					}
				})
			}
		}
	}
}
