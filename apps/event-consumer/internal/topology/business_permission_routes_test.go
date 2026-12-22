package topology

import (
	"path/filepath"
	"testing"
)

func TestBusinessPermissionRoutesUseSingleBusinessFanout(t *testing.T) {
	loaded, err := LoadFromDir(filepath.Join("..", "..", "etc", "resources"))
	if err != nil {
		t.Fatalf("LoadFromDir(resource configs) error = %v", err)
	}
	permission := loaded.Resources["businessPermission"]
	if permission == nil || !permission.ChildOnly || permission.Events["changed"] != "business.permissions_changed" {
		t.Fatalf("businessPermission resource = %#v", permission)
	}
	business := loaded.Resources["business"]
	if len(business.Children) != 1 || business.Children[0].EntityType != "businessPermission" {
		t.Fatalf("business permission children = %#v", business.Children)
	}
	space := loaded.Resources["space"]
	if len(space.Children) != 1 || space.Children[0].EntityType != "spaceAdminGroupPermission" || space.Children[0].WhenRequestField != "spaceAdmins" {
		t.Fatalf("space admin permission children = %#v", space.Children)
	}

	groupPermission := loaded.Resources["userGroupPermission"]
	if groupPermission == nil || groupPermission.Events["changed"] != "user_group.permissions_changed" {
		t.Fatalf("userGroupPermission resource = %#v", groupPermission)
	}
	requests := []struct{ method, path string }{
		{"POST", "/api/user-groups"},
		{"PATCH", "/api/user-groups/group-1"},
		{"DELETE", "/api/user-groups/group-1"},
		{"POST", "/api/user-groups/group-1/members"},
		{"DELETE", "/api/user-groups/group-1/members/user-1"},
	}
	for _, request := range requests {
		match := loaded.MatchRouteForResource("userGroupPermission", request.method, request.path)
		if match == nil || match.RouteCfg.Event != "changed" || match.RouteCfg.VersionSource != "occurredAt" {
			t.Fatalf("group trigger %s %s = %#v", request.method, request.path, match)
		}
	}
}

func TestMatchRouteForResourceDoesNotLoseMemberPostToOverlappingRoute(t *testing.T) {
	groupPermission := &ResourceConfig{
		Table: "user_groups",
		Group: "nexus",
		Routes: []RouteConfig{{
			Pattern: "POST /api/user-groups/{id}/members",
			Event:   "changed",
		}},
		Backfill: &BackfillConfig{UpdatedAt: "updated_at"},
	}
	overlapping := &ResourceConfig{
		Table: "request_events",
		Group: "nexus",
		Routes: []RouteConfig{{
			Pattern: "POST /api/user-groups/group-1/members",
			Event:   "created",
		}},
		Backfill: &BackfillConfig{UpdatedAt: "updated_at"},
	}
	topology := &Topology{Resources: map[string]*ResourceConfig{
		"userGroupPermission": groupPermission,
		"overlapping":         overlapping,
	}}
	if err := topology.BuildIndex(); err != nil {
		t.Fatalf("BuildIndex() error = %v", err)
	}

	match := topology.MatchRouteForResource(
		"userGroupPermission",
		"POST",
		"/api/user-groups/group-1/members",
	)
	if match == nil || match.Resource != "userGroupPermission" || match.RouteCfg.Event != "changed" {
		t.Fatalf("member POST route = %#v, want userGroupPermission.changed", match)
	}
}
