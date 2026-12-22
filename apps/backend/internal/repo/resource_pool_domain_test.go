package repo

import "testing"

func TestHasLegacyOwnerRole(t *testing.T) {
	if !HasLegacyOwnerRole([]string{"FE", " owner "}) {
		t.Fatal("expected OWNER marker to be recognized case-insensitively")
	}
	if HasLegacyOwnerRole([]string{"FE", "BE", "DEV"}) {
		t.Fatal("ordinary roles must not set the Owner marker")
	}
	if HasLegacyOwnerRole(nil) {
		t.Fatal("empty role list must not set the Owner marker")
	}
}
