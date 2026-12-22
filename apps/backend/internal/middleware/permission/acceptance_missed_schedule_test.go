package permission

import (
	"net/http"
	"testing"
)

func TestAcceptanceMissedSchedulePermissionDelegatesOnlyRegisteredRoutes(t *testing.T) {
	for _, tc := range []struct {
		path, method string
		allowed      bool
	}{
		{"/api/product-acceptance-review/missed-schedules", http.MethodGet, true},
		{"/api/product-acceptance-review/missed-schedules/id/handling", http.MethodPut, true},
		{"/api/product-acceptance-review/missed-schedules", http.MethodPost, false},
		{"/api/product-acceptance-review/missed-schedules/id/handling", http.MethodPost, false},
		{"/api/product-acceptance-review/missed-schedules/id/handling/extra", http.MethodPut, false},
		{"/api/product-acceptance-review/missed-schedules//handling", http.MethodPut, false},
	} {
		if got := isAcceptanceManagementAPI(tc.path, tc.method); got != tc.allowed {
			t.Errorf("%s %s = %v", tc.method, tc.path, got)
		}
	}
}
