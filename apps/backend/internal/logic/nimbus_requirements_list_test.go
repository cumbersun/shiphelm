package logic

import (
	"context"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
)

func TestNimbusListRequirementsKeepsAllStatusesFuzzySearchAndUpdatedAtOrder(t *testing.T) {
	store := &requirementListRequirementsModel{}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	_, err := NewNimbusIntegrationService(ctx, &svc.ServiceContext{ModelStores: svc.ModelStores{RequirementsModel: store}}).ListRequirements(" 支付 ", 1, 20)
	if err != nil {
		t.Fatal(err)
	}
	filter := store.lastFilter
	if filter.Status != "" {
		t.Fatalf("status filter=%q", filter.Status)
	}
	if filter.ResolveQuery != "支付" {
		t.Fatalf("keyword=%q", filter.ResolveQuery)
	}
	if !filter.SortByUpdatedAt {
		t.Fatal("expected updated_at descending sort")
	}
}

func TestNimbusRequirementVisibleKeepsAllStatuses(t *testing.T) {
	store := &requirementListRequirementsModel{}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	_, err := NewNimbusIntegrationService(ctx, &svc.ServiceContext{ModelStores: svc.ModelStores{RequirementsModel: store}}).requirementVisible("req-1")
	if err != nil {
		t.Fatal(err)
	}
	if store.lastFilter.Status != "" {
		t.Fatalf("status filter=%q", store.lastFilter.Status)
	}
}
