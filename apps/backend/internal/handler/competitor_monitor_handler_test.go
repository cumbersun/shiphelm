package handler

import (
	"net/http/httptest"
	"testing"
)

func TestCompetitorMonitorRoutesArePresentAndFailClosed(t *testing.T) {
	routes := competitorMonitorRoutes(nil)
	seen := map[string]bool{}
	for _, route := range routes {
		seen[route.Path] = true
		w := httptest.NewRecorder()
		route.Handler(w, httptest.NewRequest("POST", route.Path, nil))
		if w.Code != 503 {
			t.Fatalf("%s returned %d without service", route.Path, w.Code)
		}
	}
	if !seen["/competitor-monitor/reports"] || !seen["/lark/competitor-monitor/card-actions"] || len(routes) != 2 {
		t.Fatal(seen)
	}
}
