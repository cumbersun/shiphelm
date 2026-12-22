package topology

import (
	"path/filepath"
	"testing"
)

func TestBusinessRepositoryMutationsEmitBusinessUpdated(t *testing.T) {
	loaded, err := LoadFromDir(filepath.Join("..", "..", "etc", "resources"))
	if err != nil {
		t.Fatalf("LoadFromDir(resource configs) error = %v", err)
	}
	if got := loaded.Resources["business"].Events["updated"]; got != "business.updated" {
		t.Fatalf("business updated event = %q, want business.updated", got)
	}

	for _, request := range []struct {
		method string
		path   string
	}{
		{method: "POST", path: "/api/businesses/business-1/repositories"},
		{method: "DELETE", path: "/api/businesses/business-1/repositories/repository-1"},
	} {
		t.Run(request.method, func(t *testing.T) {
			match := loaded.MatchRouteForResource("business", request.method, request.path)
			if match == nil {
				t.Fatalf("event-consumer does not own business repository route %s %s", request.method, request.path)
			}
			if match.RouteCfg.Event != "updated" {
				t.Fatalf("route event = %q, want updated", match.RouteCfg.Event)
			}
			if match.RouteCfg.VersionSource != "occurredAt" {
				t.Fatalf("route versionSource = %q, want occurredAt", match.RouteCfg.VersionSource)
			}
		})
	}
}

func TestBusinessPayloadIncludesActiveRepositorySnapshot(t *testing.T) {
	loaded, err := LoadFromDir(filepath.Join("..", "..", "etc", "resources"))
	if err != nil {
		t.Fatalf("LoadFromDir(resource configs) error = %v", err)
	}
	business := loaded.Resources["business"]
	if business == nil {
		t.Fatal("business resource is missing")
	}

	for _, lookup := range business.Payload.Lookups {
		if lookup.Table != "business_repositories" {
			continue
		}
		if lookup.Output != "repositories" || !lookup.AsObjects {
			t.Fatalf("repository lookup = %#v, want repositories object list", lookup)
		}
		if len(lookup.Filters) != 1 || !lookup.Filters[0].IsNull || lookup.Filters[0].Column != "deleted_at" {
			t.Fatalf("repository filters = %#v, want active rows only", lookup.Filters)
		}
		for _, field := range lookup.Select {
			if field.Name == "devTags" && field.From == "dev_tags" && field.Type == "json" {
				return
			}
		}
		t.Fatal("repository lookup must decode dev_tags JSONB as JSON")
	}
	t.Fatal("business payload is missing business_repositories lookup")
}
