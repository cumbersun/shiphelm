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

func TestFeedbackActionDemoRequiresExplicitSpaceAndAuthentication(t *testing.T) {
	row := &repo.FeedbackTicketRecord{ID: "feedback-a", SpaceID: "space-a", FeedbackType: "issue", Stage: "pending_confirmation", CurrentStep: "ts_confirmation"}
	service := &svc.ServiceContext{}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "reader")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{"space-a"}})
	if err := authorizeFeedbackDemoAction(ctx, service, row); !errors.Is(err, ErrFeedbackActionDenied) {
		t.Fatal(err)
	}
	service.Config.FeedbackDemo = config.FeedbackDemoConf{Enabled: true, SpaceIDs: []string{"space-a"}}
	if err := authorizeFeedbackDemoAction(ctx, service, row); err != nil {
		t.Fatal(err)
	}
	service.Config.FeedbackDemo.SpaceIDs = []string{"space-b"}
	if err := authorizeFeedbackDemoAction(ctx, service, row); !errors.Is(err, ErrFeedbackActionDenied) {
		t.Fatal(err)
	}
	service.Config.FeedbackDemo.SpaceIDs = nil
	if err := authorizeFeedbackDemoAction(ctx, service, row); !errors.Is(err, ErrFeedbackActionDenied) {
		t.Fatal(err)
	}
	service.Config.FeedbackDemo.SpaceIDs = []string{"space-a"}
	if err := authorizeFeedbackDemoAction(context.Background(), service, row); !errors.Is(err, ErrFeedbackAuthenticationRequired) {
		t.Fatal(err)
	}
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{"space-b"}, "is_admin": true})
	if err := authorizeFeedbackDemoAction(ctx, service, row); !errors.Is(err, ErrFeedbackReadDenied) {
		t.Fatal(err)
	}
}
