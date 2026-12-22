package logic

import (
	"context"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"
)

func TestFeedbackCreateRetainsAuthenticationAndSpaceBoundary(t *testing.T) {
	const space = "11111111-1111-4111-8111-111111111111"
	request := FeedbackCreateRequest{
		SpaceID: space, FeedbackType: "issue", Title: "权限测试", Description: "<p>说明</p>",
		Attributes: types.FeedbackAttributes{Site: []string{"主站"}, ClientTypes: []string{"Flutter"}, TagIDs: []string{"涉及资损"}, BusinessModuleID: "module"},
	}
	for _, test := range []struct {
		name, actor string
		scope       any
		want        error
	}{
		{"anonymous", "", []string{space}, ErrFeedbackAuthenticationRequired},
		{"foreign space", "33333333-3333-4333-8333-333333333333", []string{"22222222-2222-4222-8222-222222222222"}, ErrFeedbackReadDenied},
		{"no spaces", "33333333-3333-4333-8333-333333333333", []string{}, ErrFeedbackReadDenied},
		{"caller cannot replace scope with string", "33333333-3333-4333-8333-333333333333", space, ErrFeedbackReadDenied},
		// Missing storage is an intentional dependency boundary: an authorized
		// member reaches the write service without any user-group/role grant.
		{"space member reaches write service", "33333333-3333-4333-8333-333333333333", []string{space}, repo.ErrFeedbackTransactionRequired},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, test.actor)
			ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": test.scope})
			_, err := CreateFeedback(ctx, nil, "operation", "fingerprint", request)
			if !errors.Is(err, test.want) {
				t.Fatalf("want %v, got %v", test.want, err)
			}
		})
	}
}
