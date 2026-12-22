package permission

import (
	"net/http"
	"testing"
)

func TestStatisticsBoardsPermission(t *testing.T) {
	for _, v := range []struct{ method, want string }{{http.MethodGet, http.MethodGet}, {http.MethodPut, http.MethodPatch}, {http.MethodPatch, http.MethodPatch}} {
		m, p, ok := equivalentPlatformPermissionRoute(v.method, "/api/projects/123/statistics/boards")
		if !ok || p != "/api/projects/:id" || m != v.want {
			t.Errorf("%s mapped to %s %s %v", v.method, m, p, ok)
		}
	}
	if m, p, ok := equivalentPlatformPermissionRoute(http.MethodDelete, "/api/projects/123/statistics/boards/custom"); !ok || m != http.MethodPatch || p != "/api/projects/:id" {
		t.Fatal("delete must require project edit permission")
	}
	if _, _, ok := equivalentPlatformPermissionRoute(http.MethodDelete, "/api/projects/123/statistics/boards"); ok {
		t.Fatal("undeclared method")
	}
}

func TestStatisticsMetricsReadPermission(t *testing.T) {
	m, p, ok := equivalentPlatformPermissionRoute(http.MethodGet, "/api/projects/123/statistics/metrics")
	if !ok || m != http.MethodGet || p != "/api/projects/:id" {
		t.Fatal("metrics need project read permission")
	}
}
