package topology

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// LoadFromDir reads all *.yaml files from a directory and builds a Topology.
// File names without extension are used as resource names (e.g., "space.yaml" → "space").
func LoadFromDir(dir string) (*Topology, error) {
	t := &Topology{}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".yaml") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		resources, err := ParseResources(data)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", entry.Name(), err)
		}
		for name, cfg := range resources {
			if _, exists := t.Resources[name]; exists {
				return nil, fmt.Errorf("duplicate resource %q", name)
			}
			t.AddResource(name, cfg)
		}
	}

	if len(t.Resources) == 0 {
		return nil, fmt.Errorf("no resource YAML files found in %s", dir)
	}
	for name, resource := range t.Resources {
		for _, child := range resource.Children {
			if _, ok := t.Resources[child.EntityType]; !ok {
				return nil, fmt.Errorf("resource %q references unknown child resource %q", name, child.EntityType)
			}
		}
		for _, route := range resource.Routes {
			for _, emitted := range route.EmitChildren {
				declared := false
				for _, child := range resource.Children {
					if child.EntityType == emitted {
						declared = true
						break
					}
				}
				if !declared {
					return nil, fmt.Errorf(
						"resource %q route %q emits undeclared child %q",
						name,
						route.Pattern,
						emitted,
					)
				}
			}
		}
	}
	if err := t.BuildIndex(); err != nil {
		return nil, err
	}
	return t, nil
}
