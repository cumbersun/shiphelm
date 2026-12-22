package permission

import (
	"net/http"
	"testing"
)

func TestProjectCollaborationPermissionMatchesProjectMembers(t *testing.T) {
	for _, tc := range []struct{ method, path, wantMethod string }{
		{http.MethodGet, "/api/projects/p/collaboration-businesses", http.MethodGet},
		{http.MethodGet, "/api/projects/p/collaboration-businesses/b/candidates", http.MethodGet},
		{http.MethodPost, "/api/projects/p/collaboration-businesses/b", http.MethodPatch},
		{http.MethodDelete, "/api/projects/p/collaboration-businesses/b", http.MethodPatch},
		{http.MethodPut, "/api/projects/p/collaboration-businesses/b/roles/PD", http.MethodPatch},
		{http.MethodDelete, "/api/projects/p/collaboration-businesses/b/roles/PD", http.MethodPatch},
	} {
		method, path, ok := equivalentPlatformPermissionRoute(tc.method, tc.path)
		if !ok || method != tc.wantMethod || path != "/api/projects/:id/members" {
			t.Fatalf("%s %s: %s %s %v", tc.method, tc.path, method, path, ok)
		}
	}
}
