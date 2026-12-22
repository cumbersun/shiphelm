package queryengine

import (
	"testing"
)

func TestTimezoneDateResolverResolve(t *testing.T) {
	resolver := TimezoneDateResolver{
		BaseResolver: DirectColumnResolver{Expression: "r.expected_release_at"},
		Timezone:     "Asia/Shanghai",
	}
	resolved, err := resolver.Resolve(ResolveContext{ResourceAlias: "r"})
	if err != nil {
		t.Fatal(err)
	}
	want := "((r.expected_release_at) AT TIME ZONE 'Asia/Shanghai')::date"
	if resolved.Expression != want {
		t.Fatalf("expression=%q want=%q", resolved.Expression, want)
	}
}

func TestTimezoneDateResolverResolveDefaultTimezone(t *testing.T) {
	resolver := TimezoneDateResolver{
		BaseResolver: DirectColumnResolver{Expression: "r.expected_release_at"},
	}
	resolved, err := resolver.Resolve(ResolveContext{ResourceAlias: "r"})
	if err != nil {
		t.Fatal(err)
	}
	want := "((r.expected_release_at) AT TIME ZONE 'Asia/Shanghai')::date"
	if resolved.Expression != want {
		t.Fatalf("expression=%q want=%q", resolved.Expression, want)
	}
}
