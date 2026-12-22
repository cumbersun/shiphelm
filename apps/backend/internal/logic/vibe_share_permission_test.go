package logic

import (
	"context"
	"database/sql"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
)

func TestVibeShareSpacePermissionRequiresAuthenticatedAuthorizedUser(t *testing.T) {
	logic := &VibeShareLogic{ctx: context.Background()}
	if logic.spaceAllowed("space-1") {
		t.Fatal("anonymous context must not access a space")
	}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"authorized_space_ids": []string{"space-1"}})
	logic.ctx = ctx
	if !logic.spaceAllowed("space-1") {
		t.Fatal("authorized user should access the space")
	}
	if logic.spaceAllowed("space-2") {
		t.Fatal("user must not access another space")
	}
}
func TestVibeShareWildcardRequiresAuthenticationOnly(t *testing.T) {
	logic := &VibeShareLogic{ctx: context.Background()}
	if logic.spaceAllowedOrWildcard("*") {
		t.Fatal("anonymous context must not access wildcard VibeShare data")
	}
	logic.ctx = context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	if !logic.spaceAllowedOrWildcard("*") {
		t.Fatal("authenticated user should access wildcard VibeShare data")
	}
}

func TestVibeShareWildcardSpaceStorageAndFilter(t *testing.T) {
	if got := vibeShareSpaceIDValue("*"); got != nil {
		t.Fatalf("wildcard space must be stored as NULL, got %v", got)
	}
	filter, args := vibeShareSpaceFilter("space_id", "*")
	if filter != "space_id IS NULL" || len(args) != 0 {
		t.Fatalf("wildcard space filter = %q, %v", filter, args)
	}
	if got := vibeShareSpaceIDFromNull(sql.NullString{}); got != "*" {
		t.Fatalf("NULL space should map to wildcard, got %q", got)
	}
}
