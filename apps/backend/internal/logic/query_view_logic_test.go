package logic

import (
	"context"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
)

func TestQueryViewValidateSpaceAccessAllowsDisabledAuthMiddleware(t *testing.T) {
	logic := NewQueryViewLogic(context.Background(), &svc.ServiceContext{
		Config: config.Config{Auth: config.AuthConfig{DisableMiddleware: true}},
	})

	if err := logic.validateSpaceAccess("space-1"); err != nil {
		t.Fatalf("validateSpaceAccess() error = %v, want nil", err)
	}
}

func TestQueryViewValidateSpaceAccessRequiresAuthorizedSpace(t *testing.T) {
	logic := NewQueryViewLogic(context.Background(), &svc.ServiceContext{})

	if err := logic.validateSpaceAccess("space-1"); !errors.Is(err, ErrPermUserGroupSpace) {
		t.Fatalf("validateSpaceAccess() error = %v, want ErrPermUserGroupSpace", err)
	}
}

func TestQueryViewValidateSpaceAccessAllowsAuthorizedSpace(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{
		"authorized_space_ids": []string{"space-1"},
	})
	logic := NewQueryViewLogic(ctx, &svc.ServiceContext{})

	if err := logic.validateSpaceAccess("space-1"); err != nil {
		t.Fatalf("validateSpaceAccess() error = %v, want nil", err)
	}
}
