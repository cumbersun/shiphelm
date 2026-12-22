package topology

import (
	"path/filepath"
	"testing"
)

func TestRoleManagementBatchEmitsUserRolePermissionEvent(t *testing.T) {
	loaded, err := LoadFromDir(filepath.Join("..", "..", "etc", "resources"))
	if err != nil {
		t.Fatalf("LoadFromDir() error = %v", err)
	}
	match := loaded.MatchRouteForResource(
		"userRolePermission",
		"PUT",
		"/api/user-role-scopes:batch",
	)
	if match == nil {
		t.Fatal("role management batch route is missing")
	}
	if match.ResourceCfg.Events["changed"] != "user_role.permissions_changed" {
		t.Fatalf("role event type = %q", match.ResourceCfg.Events["changed"])
	}
	if match.RouteCfg.Event != "changed" || match.RouteCfg.VersionSource != "occurredAt" {
		t.Fatalf("role route = %#v", match.RouteCfg)
	}
}
