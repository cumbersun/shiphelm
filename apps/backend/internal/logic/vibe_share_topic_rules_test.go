package logic

import (
	"context"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
)

func TestVibeShareSpaceAccessRequiresIdentity(t *testing.T) {
	l := &VibeShareLogic{ctx: context.Background()}
	if l.spaceAllowed("space-1") {
		t.Fatal("anonymous user must be denied")
	}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"authorized_space_ids": []string{"space-1"}})
	l.ctx = ctx
	if !l.spaceAllowed("space-1") {
		t.Fatal("authorized user must be allowed")
	}
}
