package logic

import (
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
)

func TestValidateSaveAsQueryViewRequest(t *testing.T) {
	t.Run("ok_defaults_visibility", func(t *testing.T) {
		req := &SaveAsQueryViewRequest{Name: " 副本 ", Scope: "personal"}
		if err := validateSaveAsQueryViewRequest(req); err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if req.Name != "副本" || req.Visibility != "custom" {
			t.Fatalf("normalized name/visibility = %q/%q", req.Name, req.Visibility)
		}
	})
	t.Run("name_required", func(t *testing.T) {
		req := &SaveAsQueryViewRequest{Scope: "personal", Visibility: "all"}
		if err := validateSaveAsQueryViewRequest(req); err == nil {
			t.Fatal("expected name error")
		}
	})
	t.Run("scope_required", func(t *testing.T) {
		req := &SaveAsQueryViewRequest{Name: "x", Scope: "team"}
		if err := validateSaveAsQueryViewRequest(req); err == nil {
			t.Fatal("expected scope error")
		}
	})
	t.Run("visibility_invalid", func(t *testing.T) {
		req := &SaveAsQueryViewRequest{Name: "x", Scope: "space", Visibility: "private"}
		if err := validateSaveAsQueryViewRequest(req); err == nil {
			t.Fatal("expected visibility error")
		}
	})
	t.Run("nil_request", func(t *testing.T) {
		if err := validateSaveAsQueryViewRequest(nil); err == nil {
			t.Fatal("expected nil request error")
		}
	})
}

func TestCloneQuickFiltersForNewView_UsesNewViewID(t *testing.T) {
	now := time.Now().UTC()
	sourceViewID := "source-view-id"
	newViewID := "new-view-id"
	source := []*model.QueryViewQuickFilter{
		{
			Id:           "qf-1",
			ViewId:       sourceViewID,
			Name:         "进行中",
			CombineLogic: "AND",
			Filter:       `{"logic":"AND","children":[{"field":"status","operator":"equals","value":"in_progress"}]}`,
			CreatedBy:    "u-old",
		},
		{
			Id:           "qf-2",
			ViewId:       sourceViewID,
			Name:         "已完成",
			CombineLogic: "OR",
			Filter:       `{"logic":"AND","children":[]}`,
			CreatedBy:    "u-old",
		},
	}

	cloned := cloneQuickFiltersForNewView(source, newViewID, "u-new", now)
	if len(cloned) != 2 {
		t.Fatalf("len=%d, want 2", len(cloned))
	}
	for i, row := range cloned {
		if row.ViewId != newViewID {
			t.Fatalf("[%d] viewId=%q, want %q (must not keep source)", i, row.ViewId, newViewID)
		}
		if row.ViewId == sourceViewID {
			t.Fatalf("[%d] cloned viewId still equals source", i)
		}
		if row.Id == "" || row.Id == source[i].Id {
			t.Fatalf("[%d] id must be new, got %q", i, row.Id)
		}
		if row.Name != source[i].Name {
			t.Fatalf("[%d] name=%q, want %q", i, row.Name, source[i].Name)
		}
		if row.CreatedBy != "u-new" {
			t.Fatalf("[%d] createdBy=%q", i, row.CreatedBy)
		}
		if !strings.Contains(row.Filter, "logic") {
			t.Fatalf("[%d] filter empty", i)
		}
	}
}

func TestCloneQuickFiltersForNewView_EmptySource(t *testing.T) {
	cloned := cloneQuickFiltersForNewView(nil, "new-view", "u1", time.Now().UTC())
	if cloned == nil {
		t.Fatal("want empty slice, got nil")
	}
	if len(cloned) != 0 {
		t.Fatalf("len=%d, want 0", len(cloned))
	}
	cloned = cloneQuickFiltersForNewView([]*model.QueryViewQuickFilter{}, "new-view", "u1", time.Now().UTC())
	if len(cloned) != 0 {
		t.Fatalf("len=%d, want 0", len(cloned))
	}
}

func TestSaveAsQuickFilterNormalizesHistoricalStatus(t *testing.T) {
	source := []*model.QueryViewQuickFilter{{Filter: `{"field":"current_visible_node","operator":"equals","value":"需求设计","dicts":{"需求设计":"需求设计"}}`}}
	cloned := cloneQuickFiltersForNewView(source, "new", "user", time.Now(), "requirement")
	if strings.Contains(cloned[0].Filter, "需求设计") {
		t.Fatal(cloned[0].Filter)
	}
	dto, err := toQueryViewQuickFilterEntity(cloned[0], "requirement")
	if err != nil || strings.Contains(string(dto.Filter), "需求设计") {
		t.Fatal(dto, err)
	}
	if !strings.Contains(source[0].Filter, "需求设计") {
		t.Fatal("source overwritten")
	}
}
