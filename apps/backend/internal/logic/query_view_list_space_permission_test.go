package logic

import (
	"context"
	"errors"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

type queryViewListModel struct {
	model.QueryViewModel
	listCalls int
}

func (m *queryViewListModel) List(context.Context, model.QueryViewListFilter) ([]*model.QueryView, int64, error) {
	m.listCalls++
	return nil, 0, errors.New("list reached")
}

func TestListQueryViewsRequiresSpaceForScopedEntities(t *testing.T) {
	adminCtx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{
		"is_system_admin": true,
	})
	cases := []struct {
		name string
		ctx  context.Context
	}{
		{name: "member", ctx: context.Background()},
		{name: "admin", ctx: adminCtx},
	}
	for _, tc := range cases {
		l := NewQueryViewLogic(tc.ctx, &svc.ServiceContext{})
		for _, entity := range []string{"requirement", "schedule", "bug"} {
			_, err := l.List(&ListQueryViewsRequest{Entity: entity, SpaceID: "  "})
			if err == nil || !strings.Contains(err.Error(), "spaceId is required") {
				t.Fatalf("%s %s empty space: got %v", tc.name, entity, err)
			}
		}
	}

	l := NewQueryViewLogic(context.Background(), &svc.ServiceContext{})
	_, err := l.List(&ListQueryViewsRequest{Entity: "project"})
	if err == nil || strings.Contains(err.Error(), "spaceId is required") {
		t.Fatalf("project empty space: got %v", err)
	}
	if err := l.validateSpaceAccess(""); err != nil {
		t.Fatalf("empty space on a stored view must stay allowed: %v", err)
	}
}

func TestListQueryViewsKeepsSpaceAuthorization(t *testing.T) {
	modelStub := &queryViewListModel{}
	svcCtx := &svc.ServiceContext{ModelStores: svc.ModelStores{QueryViewModel: modelStub}}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{
		"authorized_space_ids": []string{"space-1"},
	})
	l := NewQueryViewLogic(ctx, svcCtx)

	_, err := l.List(&ListQueryViewsRequest{Entity: "requirement", SpaceID: "space-other"})
	if !errors.Is(err, ErrPermUserGroupSpace) {
		t.Fatalf("foreign space: got %v", err)
	}
	if modelStub.listCalls != 0 {
		t.Fatalf("foreign space reached list, calls=%d", modelStub.listCalls)
	}

	_, err = l.List(&ListQueryViewsRequest{Entity: "bug", SpaceID: "space-1"})
	if err == nil || err.Error() != "list reached" {
		t.Fatalf("authorized space: got %v", err)
	}

	adminCtx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	adminCtx = context.WithValue(adminCtx, ctxkey.PermissionDataKey, map[string]interface{}{
		"is_system_admin":      true,
		"authorized_space_ids": []string{"space-1"},
	})
	admin := NewQueryViewLogic(adminCtx, svcCtx)
	_, err = admin.List(&ListQueryViewsRequest{Entity: "schedule", SpaceID: "space-other"})
	if err == nil || err.Error() != "list reached" {
		t.Fatalf("admin specified space: got %v", err)
	}

	disabled := NewQueryViewLogic(context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1"), &svc.ServiceContext{
		Config:      config.Config{Auth: config.AuthConfig{DisableMiddleware: true}},
		ModelStores: svc.ModelStores{QueryViewModel: modelStub},
	})
	_, err = disabled.List(&ListQueryViewsRequest{Entity: "requirement", SpaceID: "space-any"})
	if err == nil || err.Error() != "list reached" {
		t.Fatalf("disabled middleware: got %v", err)
	}
}

func TestSearchAgentViewsRequiresSpaceForScopedEntities(t *testing.T) {
	l := NewAgentMCPLogic(context.Background(), &svc.ServiceContext{})
	_, err := l.SearchAgentViews(&types.AgentViewSearchRequest{Entity: "requirement"})
	if err == nil || !strings.Contains(err.Error(), "spaceId is required") {
		t.Fatalf("agent requirement views: got %v", err)
	}
}
