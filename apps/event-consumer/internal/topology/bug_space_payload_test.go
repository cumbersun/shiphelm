package topology

import (
	"path/filepath"
	"testing"
)

func TestBugPayloadUsesStoredSpaceBeforeProjectFallback(t *testing.T) {
	loaded, err := LoadFromDir(filepath.Join("..", "..", "etc", "resources"))
	if err != nil {
		t.Fatalf("LoadFromDir() error = %v", err)
	}

	match := loaded.MatchRoute("POST", "/api/bugs")
	if match == nil {
		t.Fatal("bug create route is missing")
	}

	var spaceColumn *ColumnConfig
	for i := range match.ResourceCfg.Payload.Columns {
		column := &match.ResourceCfg.Payload.Columns[i]
		if column.Name == "spaceId" {
			spaceColumn = column
			break
		}
	}
	if spaceColumn == nil || spaceColumn.From != "space_id" || spaceColumn.Type != "string" {
		t.Fatalf("bug space column = %#v, want spaceId <- space_id as string", spaceColumn)
	}

	var projectLookup *LookupConfig
	for i := range match.ResourceCfg.Payload.Lookups {
		lookup := &match.ResourceCfg.Payload.Lookups[i]
		if lookup.Table == "projects" {
			projectLookup = lookup
			break
		}
	}
	if projectLookup == nil || projectLookup.When == nil ||
		projectLookup.When.Field != "spaceId" || !projectLookup.When.Empty {
		t.Fatalf("project space fallback = %#v, want lookup only when spaceId is empty", projectLookup)
	}
}
