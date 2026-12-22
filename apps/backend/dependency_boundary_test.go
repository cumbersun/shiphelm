package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBackendDoesNotDependOnDataPlatformContract(t *testing.T) {
	forbidden := "gateai_aicp/packages/" + "data-platform-contract"
	goMod, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(goMod), forbidden) {
		t.Fatalf("API go.mod must not depend on %s", forbidden)
	}

	err = filepath.WalkDir(".", func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || filepath.Ext(path) != ".go" {
			return nil
		}
		content, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		if strings.Contains(string(content), forbidden) {
			t.Errorf("API source %s must not import %s", path, forbidden)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
