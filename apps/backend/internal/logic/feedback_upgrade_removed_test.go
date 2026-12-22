package logic

import (
	"context"
	"encoding/json"
	"testing"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
)

func TestFeedbackUpgradeRemovedFromEveryStage(t *testing.T) {
	for _, kind := range []string{"suggestion", "issue"} {
		for _, node := range [][2]string{{"pending_acceptance", "acceptance"}, {"processing", "suggestion_evaluation"}, {"processing", "issue_evaluation"}, {"processing", "issue_processing"}, {"pending_confirmation", "ts_confirmation"}, {"pending_review", "ts_review"}, {"closed", "closed"}} {
			row := workflowRow(kind, node[0], node[1])
			for _, code := range feedbackWorkflowActionCodes(row) {
				if code == "escalate" {
					t.Errorf("%s/%s still advertises upgrade", kind, node[0])
				}
			}
			before, _ := json.Marshal(row)
			if _, _, err := applyFeedbackWorkflow(row, FeedbackActionRequest{Action: "escalate"}); err == nil {
				t.Errorf("%s/%s accepted removed upgrade", kind, node[0])
			}
			after, _ := json.Marshal(row)
			if string(before) != string(after) {
				t.Fatal("removed upgrade changed ticket")
			}
			people := []repo.FeedbackParticipantRecord{{RoleCode: "PD", UserID: "pd"}, {RoleCode: "QC", UserID: "qc"}}
			if notice := feedbackNotificationForAction(row, "escalate", "ts", people); notice != nil {
				t.Fatal("removed upgrade generated notification")
			}
		}
	}
}

func TestFeedbackHistoricalUpgradeDoesNotDeliverNotification(t *testing.T) {
	// A ready client with no repository proves a legacy queued notice exits
	// before any dependency read or external message can be sent.
	service := &svc.ServiceContext{LarkOpenAPIClient: larkopenapi.NewClient(larkopenapi.Config{Enabled: true, BaseURL: "http://127.0.0.1:1", AppID: "test", AppSecret: "test"})}
	command := CreateActivityEventCommand{ObjectType: "feedback", ObjectID: "old", FeedbackNotification: &FeedbackNotification{Action: "escalate", RecipientIDs: []string{"pd"}}}
	if err := deliverFeedbackNotification(context.Background(), service, command); err != nil {
		t.Fatal("legacy upgrade attempted delivery", err)
	}
}
