package handler

import (
	"net/http/httptest"
	"testing"
)

func TestParseReleaseDashboardFilters(t *testing.T) {
	t.Run("normalizes supported client type", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/api/release-dashboard?clientType=web&spaceIds=6c6c376f-d0c1-49e3-a708-64c7b11f43fc,30452330-a76f-41d6-a2b5-7fb849ed7972&businessIds=4dc192e6-72eb-4e66-82d0-e9475d4020d3&keyword=%20%E6%9D%83%E9%99%90%20", nil)
		filters, err := parseReleaseDashboardFilters(req)
		if err != nil {
			t.Fatal(err)
		}
		if filters.ClientType != "WEB" || len(filters.SpaceIDs) != 2 || len(filters.BusinessIDs) != 1 || filters.Keyword != "权限" {
			t.Fatalf("unexpected filters: %#v", filters)
		}
	})

	t.Run("accepts server client type", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/api/release-dashboard?clientType=be", nil)
		filters, err := parseReleaseDashboardFilters(req)
		if err != nil {
			t.Fatal(err)
		}
		if filters.ClientType != "BE" {
			t.Fatalf("client type=%q want=BE", filters.ClientType)
		}
	})

	t.Run("rejects unsupported client type", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/api/release-dashboard?clientType=MINI_PROGRAM", nil)
		if _, err := parseReleaseDashboardFilters(req); err == nil {
			t.Fatal("expected validation error")
		}
	})

	t.Run("rejects malformed space id", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/api/release-dashboard?spaceIds=not-a-uuid", nil)
		if _, err := parseReleaseDashboardFilters(req); err == nil {
			t.Fatal("expected spaceId validation error")
		}
	})
}

func TestParseReleaseDashboardPage(t *testing.T) {
	if got, err := parseReleaseDashboardPage("", 20, 20); err != nil || got != 20 {
		t.Fatalf("default got=%d err=%v", got, err)
	}
	if _, err := parseReleaseDashboardPage("21", 20, 20); err == nil {
		t.Fatal("expected maximum validation error")
	}
}
