package workitem

import (
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/queryengine"
)

func TestProjectFieldDoesNotFallbackToRequirementProject(t *testing.T) {
	var projectField *queryengine.Field
	for _, field := range WorkItemFields {
		if field.Key == "project" {
			projectField = field
			break
		}
	}
	if projectField == nil {
		t.Fatal("work item project field not found")
	}

	resolver, ok := projectField.Resolver.(queryengine.DirectColumnResolver)
	if !ok {
		t.Fatalf("project resolver type = %T, want DirectColumnResolver", projectField.Resolver)
	}
	if strings.Contains(resolver.Expression, "r.project_id") {
		t.Fatalf("project field still falls back to requirement project: %s", resolver.Expression)
	}
	if !strings.Contains(resolver.Expression, "b.project_id") {
		t.Fatalf("project field lost bug-owned project: %s", resolver.Expression)
	}
}

func TestWorkItemSpaceContextDoesNotFallbackToRequirementProject(t *testing.T) {
	var defaultSpaceField *queryengine.Field
	for _, field := range DefaultFields {
		if field.Key == "space_id" {
			defaultSpaceField = field
			break
		}
	}
	if defaultSpaceField == nil {
		t.Fatal("work item space isolation field not found")
	}
	defaultResolver, ok := defaultSpaceField.Resolver.(queryengine.DirectColumnResolver)
	if !ok {
		t.Fatalf("space isolation resolver type = %T, want DirectColumnResolver", defaultSpaceField.Resolver)
	}
	if strings.Contains(defaultResolver.Expression, "wi.requirement_id") || strings.Contains(defaultResolver.Expression, "requirements") {
		t.Fatalf("space isolation still uses requirement project: %s", defaultResolver.Expression)
	}

	var spaceField *queryengine.Field
	for _, field := range WorkItemFields {
		if field.Key == "space" {
			spaceField = field
			break
		}
	}
	if spaceField == nil {
		t.Fatal("work item space field not found")
	}
	spaceResolver, ok := spaceField.Resolver.(queryengine.DirectColumnResolver)
	if !ok {
		t.Fatalf("space resolver type = %T, want DirectColumnResolver", spaceField.Resolver)
	}
	if strings.Contains(spaceResolver.Expression, "r.business_id") || !strings.Contains(spaceResolver.Expression, "p.space_id") {
		t.Fatalf("space field does not use bug-owned project space: %s", spaceResolver.Expression)
	}
}

func TestPrimaryBusinessFieldDoesNotFallbackToRequirementBusiness(t *testing.T) {
	var field *queryengine.Field
	for _, candidate := range WorkItemFields {
		if candidate.Key == "primary_business" {
			field = candidate
			break
		}
	}
	if field == nil {
		t.Fatal("work item primary business field not found")
	}
	resolver, ok := field.Resolver.(queryengine.BusinessHierarchyResolver)
	if !ok {
		t.Fatalf("primary business resolver type = %T, want BusinessHierarchyResolver", field.Resolver)
	}
	base, ok := resolver.BaseResolver.(queryengine.DirectColumnResolver)
	if !ok {
		t.Fatalf("primary business base resolver type = %T, want DirectColumnResolver", resolver.BaseResolver)
	}
	if strings.Contains(base.Expression, "r.business_id") {
		t.Fatalf("primary business field still falls back to requirement business_id: %s", base.Expression)
	}
	if !strings.Contains(base.Expression, "b.primary_business_id") {
		t.Fatalf("primary business field lost Bug-owned primary_business_id: %s", base.Expression)
	}
}
