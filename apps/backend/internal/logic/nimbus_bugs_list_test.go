package logic

import (
	"context"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
)

type nimbusBugsModel struct {
	model.BugsModel
	rows       []*model.Bugs
	total      int64
	lastFilter model.BugsFilter
	lastOffset int
	lastLimit  int
}

func (m *nimbusBugsModel) FindList(_ context.Context, filter model.BugsFilter, offset, limit int) ([]*model.Bugs, int64, error) {
	m.lastFilter = filter
	m.lastOffset = offset
	m.lastLimit = limit
	return m.rows, m.total, nil
}

func TestNimbusListBugsRequiresAuthenticatedUser(t *testing.T) {
	_, err := NewNimbusIntegrationService(context.Background(), &svc.ServiceContext{
		ModelStores: svc.ModelStores{BugsModel: &nimbusBugsModel{}},
	}).ListBugs("", 1, 20)
	if !errors.Is(err, ErrNimbusInvalidRequest) {
		t.Fatalf("err=%v", err)
	}
}

func TestNimbusListBugsKeepsAllStatusesFuzzySearchUpdatedAtOrderAndUserScope(t *testing.T) {
	store := &nimbusBugsModel{
		rows: []*model.Bugs{{
			Id: "bug-1", BugNo: "BUG-101", Title: "登录失败",
			UpdatedAt: time.Date(2026, 10, 13, 8, 0, 0, 0, time.UTC),
		}},
		total: 51,
	}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{
		"authorized_business_ids": []string{"biz-1"},
	})
	result, err := NewNimbusIntegrationService(ctx, &svc.ServiceContext{
		ModelStores: svc.ModelStores{BugsModel: store},
	}).ListBugs(" 登录 ", 2, 20)
	if err != nil {
		t.Fatal(err)
	}
	if store.lastFilter.Status != "" {
		t.Fatalf("status filter=%q", store.lastFilter.Status)
	}
	if store.lastFilter.Keyword != "登录" || store.lastFilter.ResolveQuery != "" {
		t.Fatalf("keyword=%q resolve=%q", store.lastFilter.Keyword, store.lastFilter.ResolveQuery)
	}
	if store.lastFilter.CurrentUserID != "user-1" {
		t.Fatalf("current user=%q", store.lastFilter.CurrentUserID)
	}
	if len(store.lastFilter.BusinessIDs) != 1 || store.lastFilter.BusinessIDs[0] != "biz-1" {
		t.Fatalf("business ids=%v", store.lastFilter.BusinessIDs)
	}
	if store.lastFilter.SortBy != "updated_at" || store.lastFilter.SortOrder != "desc" {
		t.Fatalf("sort=%s %s", store.lastFilter.SortBy, store.lastFilter.SortOrder)
	}
	if store.lastOffset != 20 || store.lastLimit != 20 {
		t.Fatalf("page offset=%d limit=%d", store.lastOffset, store.lastLimit)
	}
	if len(result.Items) != 1 || result.Items[0].ID != "bug-1" || result.Items[0].BugNo != "BUG-101" || result.Items[0].Title != "登录失败" || !result.Items[0].UpdatedAt.Equal(store.rows[0].UpdatedAt) {
		t.Fatalf("items=%#v", result.Items)
	}
	if result.Page != 2 || result.PageSize != 20 || !result.HasMore {
		t.Fatalf("page=%#v", result)
	}
}

func TestNimbusListBugsDefaultsEmptyScopeAndPageSize(t *testing.T) {
	store := &nimbusBugsModel{rows: []*model.Bugs{}, total: 0}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	result, err := NewNimbusIntegrationService(ctx, &svc.ServiceContext{
		ModelStores: svc.ModelStores{BugsModel: store},
	}).ListBugs("", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if store.lastFilter.BusinessIDs == nil {
		t.Fatal("expected empty business scope, not unrestricted nil")
	}
	if result.Page != 1 || result.PageSize != 50 {
		t.Fatalf("defaults page=%d size=%d", result.Page, result.PageSize)
	}
}
