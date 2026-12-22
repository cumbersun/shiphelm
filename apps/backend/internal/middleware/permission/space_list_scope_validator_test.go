package permission

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSpaceListScopeValidatorDeniesSpaceOutsideAuthorizedSet(t *testing.T) {
	validator := NewSpaceListScopeValidator()
	for _, target := range []string{
		"/api/projects?spaceId=space-2",
		"/api/businesses?spaceID=space-2",
		"/api/businesses-tree?space_id=space-2",
	} {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		passed, err := validator.Validate(context.Background(), req, "user-1", authorizedSpaceScope("space-1"))
		if err != nil || passed {
			t.Fatalf("%s passed=%v err=%v, want deny", target, passed, err)
		}
	}
}

func TestSpaceListScopeValidatorAllowsAuthorizedSpaceAndEmptyProjectSpace(t *testing.T) {
	validator := NewSpaceListScopeValidator()
	for _, target := range []string{
		"/api/projects",
		"/api/projects?spaceId=space-1",
		"/api/businesses?spaceId=space-1",
		"/api/businesses-tree?space_id=space-1",
		"/api/businesses",
		"/api/businesses-tree",
	} {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		passed, err := validator.Validate(context.Background(), req, "user-1", authorizedSpaceScope("space-1"))
		if err != nil || !passed {
			t.Fatalf("%s passed=%v err=%v, want allow", target, passed, err)
		}
	}
}

func TestSpaceListScopeValidatorIgnoresUnrelatedRoutes(t *testing.T) {
	validator := NewSpaceListScopeValidator()
	vc := authorizedSpaceScope("space-1")
	for _, target := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/projects/project-1?spaceId=space-2"},
		{http.MethodGet, "/api/businesses/configurable?spaceId=space-2"},
		{http.MethodGet, "/api/projects/summary?spaceId=space-2"},
		{http.MethodPost, "/api/projects?spaceId=space-2"},
	} {
		req := httptest.NewRequest(target.method, target.path, nil)
		if !validator.ShouldSkip(context.Background(), req, vc) {
			t.Fatalf("%s %s should skip", target.method, target.path)
		}
	}
}

func TestSpaceListScopeValidatorSkipsSystemAdmin(t *testing.T) {
	validator := NewSpaceListScopeValidator()
	req := httptest.NewRequest(http.MethodGet, "/api/projects?spaceId=space-2", nil)
	vc := &ValidatorContext{Data: map[string]interface{}{"is_system_admin": true}}
	if !validator.ShouldSkip(context.Background(), req, vc) {
		t.Fatal("system admin must skip space list scope check")
	}
}

func TestSpaceListScopeValidatorRejectsEveryProvidedAlias(t *testing.T) {
	validator := NewSpaceListScopeValidator()
	req := httptest.NewRequest(http.MethodGet, "/api/projects?spaceId=space-1&space_id=space-2", nil)
	passed, err := validator.Validate(context.Background(), req, "user-1", authorizedSpaceScope("space-1"))
	if err != nil || passed {
		t.Fatalf("mixed aliases passed=%v err=%v, want deny", passed, err)
	}
}

func authorizedSpaceScope(spaceIDs ...string) *ValidatorContext {
	return &ValidatorContext{Data: map[string]interface{}{
		"authorized_space_ids": spaceIDs,
	}}
}
