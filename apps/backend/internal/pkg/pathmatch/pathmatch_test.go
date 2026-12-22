package pathmatch

import "testing"

func TestMatchPathWithParams(t *testing.T) {
	tests := []struct {
		pattern string
		actual  string
		want    bool
	}{
		{"/ping", "/ping", true},
		{"/ping", "/pong", false},
		{"/api/requirements/{id}", "/api/requirements/abc", true},
		{"/api/requirements/:id", "/api/requirements/abc", true},
		{"/api/requirements/:id/cards/:cardId", "/api/requirements/x/cards/y", true},
		{"/api/requirements/:id", "/api/requirements/x/extra", false},
	}
	for _, tt := range tests {
		if got := MatchPathWithParams(tt.pattern, tt.actual); got != tt.want {
			t.Fatalf("MatchPathWithParams(%q,%q) = %v, want %v", tt.pattern, tt.actual, got, tt.want)
		}
	}
}
