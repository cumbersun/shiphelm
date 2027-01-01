package schedule

import (
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/queryengine"
)

func TestScheduleDefaultSpaceFilterAlignsUUIDTypes(t *testing.T) {
	var spaceField *queryengine.Field
	for _, field := range DefaultFields {
		if field.Key == "space_id" {
			spaceField = field
			break
		}
	}
	if spaceField == nil {
		t.Fatal("schedule space_id default field not found")
	}

	resolver, ok := spaceField.Resolver.(queryengine.DirectColumnResolver)
	if !ok {
		t.Fatalf("space_id resolver type = %T, want DirectColumnResolver", spaceField.Resolver)
	}
	expr := strings.ToLower(resolver.Expression)
	if strings.Contains(expr, "id::text") {
		t.Fatalf("space_id default filter must not cast requirements.id to text: %s", resolver.Expression)
	}
	for _, want := range []string{
		"wi.requirement_id in (select id from requirements",
		"deleted_at is null",
		"project_id in (select id from projects",
		"space_id = ?",
	} {
		if !strings.Contains(expr, want) {
			t.Fatalf("space_id default filter missing %q: %s", want, resolver.Expression)
		}
	}
}

func TestScheduleKeywordResolverAlignsUUIDTypes(t *testing.T) {
	resolved, err := (KeywordResolver{}).Resolve(queryengine.ResolveContext{ResourceAlias: "wi"})
	if err != nil {
		t.Fatalf("KeywordResolver.Resolve: %v", err)
	}
	if strings.Contains(resolved.Expression, "u_kw.id::text = wi.assignee_user_id") {
		t.Fatalf("keyword resolver compares text to uuid assignee_user_id: %s", resolved.Expression)
	}
	if !strings.Contains(resolved.Expression, "u_kw.id = wi.assignee_user_id") {
		t.Fatalf("keyword resolver missing uuid comparison for assignee_user_id: %s", resolved.Expression)
	}
}
