/*
 * @file internal/logic/query_view_source_space_test.go
 * @module query-views
 * @description 数据源空间的权限边界与旧配置兼容测试。
 * @owner hankin
 */
package logic

import (
	"context"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/queryviews"
	"gateai_aicp/apps/backend/internal/svc"
)

func TestQueryViewSourceSpaceRejectsUnauthorizedSpace(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{"owner"}})
	l := NewQueryViewLogic(ctx, &svc.ServiceContext{})
	settings := queryviews.Settings{SourceSpaceID: "foreign"}
	if err := l.validateSourceSpace(&settings, "owner"); !errors.Is(err, ErrPermUserGroupSpace) {
		t.Fatalf("unauthorized source error = %v", err)
	}
}

func TestQueryViewSourceSpaceLegacyQueryScope(t *testing.T) {
	if got := queryviews.SourceSpaces(queryviews.Settings{}, []string{"a", "b"}); len(got) != 2 {
		t.Fatalf("legacy multi-space range lost: %v", got)
	}
	if got := queryviews.SourceSpaces(queryviews.Settings{SourceSpaceID: "source"}, []string{"visible"}); len(got) != 1 || got[0] != "source" {
		t.Fatalf("visibility changed data range: %v", got)
	}
}

func TestQueryViewSourceConfigurationValidation(t *testing.T) {
	for _, tc := range []struct {
		name, filter, groups, sort, columns string
		invalid                             bool
	}{
		{"valid", `{}`, `[]`, `[]`, `["title","summary","current_visible_node","priority","project","iteration","lead_business","collaborator_business","tags","info_review_sites","space_id","pd","pmo","qc","ui","dev","actual_proposer","requirement_creator","updated_at","released_at","completed_at","proposed_at","released_date","fe_expected_release_date","app_expected_release_date","server_expected_release_date","node_schedules"]`, false},
		{"filter", `{"field":"missing_field","operator":"equals","value":"x"}`, `[]`, `[]`, `[]`, true},
		{"group", `{}`, `[{"key":"missing_field"}]`, `[]`, `[]`, true},
		{"sort", `{}`, `[]`, `[{"key":"missing_field","direction":"asc"}]`, `[]`, true},
		{"column", `{}`, `[]`, `[]`, `["missing_field"]`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := &model.QueryView{Entity: "requirement", Filter: tc.filter, GroupBy: tc.groups, Sort: tc.sort, Columns: tc.columns}
			err := NewQueryViewLogic(context.Background(), &svc.ServiceContext{}).validateSourceConfiguration(row)
			if (err != nil) != tc.invalid {
				t.Fatalf("validation = %v", err)
			}
		})
	}
}

func TestQueryViewMultipleSourceSpaces(t *testing.T) {
	got := queryviews.SourceSpaces(queryviews.Settings{SourceSpaceID: "a", SourceSpaceIDs: []string{"a", "b"}}, []string{"owner"})
	if len(got) != 2 || got[1] != "b" {
		t.Fatalf("source range = %v", got)
	}
}
func TestQueryViewMultipleSourcesRejectsUnauthorizedSpace(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{"a"}})
	l := NewQueryViewLogic(ctx, &svc.ServiceContext{})
	settings := queryviews.Settings{SourceSpaceID: "a", SourceSpaceIDs: []string{"a", "foreign"}}
	if err := l.validateSourceSpace(&settings, "owner"); !errors.Is(err, ErrPermUserGroupSpace) {
		t.Fatalf("unauthorized source accepted: %v", err)
	}
}

func TestEditingManagedViewPreservesUnauthorizedSourcesUnlessChanged(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{"owner"}})
	l := NewQueryViewLogic(ctx, &svc.ServiceContext{})
	row := &model.QueryView{Entity: "bug"}
	current := queryviews.Settings{SourceSpaceID: "foreign-a", SourceSpaceIDs: []string{"foreign-a", "foreign-b"}}
	if err := l.validateAddedManagementItems(row, current, current); err != nil {
		t.Fatalf("unchanged source must not prevent editing other information: %v", err)
	}
	changed := current
	changed.SourceSpaceID, changed.SourceSpaceIDs = "foreign-b", []string{"foreign-b"}
	if err := l.validateAddedManagementItems(row, current, changed); !errors.Is(err, ErrPermUserGroupSpace) {
		t.Fatalf("changed sources must still require access to all remaining spaces: %v", err)
	}
	legacyClient := queryviews.Settings{SourceSpaceID: "foreign-a"}
	if err := l.validateAddedManagementItems(row, current, legacyClient); err != nil {
		t.Fatalf("omitted source array must preserve existing scope: %v", err)
	}
}
