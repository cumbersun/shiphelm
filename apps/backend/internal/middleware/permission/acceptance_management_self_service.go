package permission

import (
	"net/http"
	"strings"
)

// Delegates registered operations to their domain authorization. Test-bench
// access requires login and explicit enablement; formal management retains its manager checks.
// This grants no general requirement, Mission or configuration permission.
func isAcceptanceManagementAPI(path, method string) bool {
	switch path {
	case "/api/product-acceptance-review/testbench", "/api/product-acceptance-review/missed-schedules", "/api/product-acceptance-review/reviewers", "/api/product-acceptance-review/capabilities", "/api/product-acceptance-review/diagnostics", "/api/product-acceptance-review/runs/recoverable":
		return method == http.MethodGet
	case "/api/product-acceptance-review/testbench/actions", "/api/product-acceptance-review/manual", "/api/product-acceptance-review/runs/resume":
		return method == http.MethodPost
	}
	parts := strings.Split(path, "/")
	if method == http.MethodPut && len(parts) == 6 && parts[0] == "" && parts[1] == "api" && parts[2] == "product-acceptance-review" && parts[3] == "missed-schedules" && parts[4] != "" && parts[5] == "handling" {
		return true
	}
	return method == http.MethodPut && len(parts) == 6 && parts[0] == "" && parts[1] == "api" && parts[2] == "product-acceptance-review" && parts[3] == "selections" && parts[4] != "" && parts[5] == "assignee"
}
