package permission

import (
	"net/http"
	"testing"
)

func TestWorkbenchOnboardingSelfServiceMethods(t *testing.T) {
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		if !isBuiltInSelfServiceAPI("/api/user/workbench-onboarding", method) {
			t.Fatalf("not self service: %s", method)
		}
	}
	if isBuiltInSelfServiceAPI("/api/user/workbench-onboarding", http.MethodDelete) {
		t.Fatal("completion must not expose deletion")
	}
}
