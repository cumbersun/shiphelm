package topology

import (
	"path/filepath"
	"testing"
)

func TestWorkItemPayloadUsesPersistedDescription(t *testing.T) {
	loaded, err := LoadFromDir(filepath.Join("..", "..", "etc", "resources"))
	if err != nil {
		t.Fatalf("LoadFromDir(repository configs) error = %v", err)
	}

	workItem := loaded.Resources["workItem"]
	if workItem == nil {
		t.Fatal("workItem resource is missing")
	}

	for _, column := range workItem.Payload.Columns {
		if column.Name != "description" {
			continue
		}
		if column.From != "" && column.From != "description" {
			t.Fatalf("workItem description source = %q, want persisted description column", column.From)
		}
		return
	}

	t.Fatal("workItem payload is missing description")
}
