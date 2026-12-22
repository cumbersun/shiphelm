package platform

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFirstExistingDirReturnsFirstDirectory(t *testing.T) {
	tempDir := t.TempDir()
	secondDir := filepath.Join(tempDir, "second")
	if err := os.MkdirAll(secondDir, 0o755); err != nil {
		t.Fatalf("mkdir second dir: %v", err)
	}

	got, err := firstExistingDir(filepath.Join(tempDir, "missing"), secondDir, string(filepath.Separator))
	if err != nil {
		t.Fatalf("firstExistingDir returned error: %v", err)
	}
	if got != secondDir {
		t.Fatalf("firstExistingDir = %q, want %q", got, secondDir)
	}
}

func TestFirstExistingDirRejectsFiles(t *testing.T) {
	tempDir := t.TempDir()
	filePath := filepath.Join(tempDir, "file.txt")
	if err := os.WriteFile(filePath, []byte("x"), 0o644); err != nil {
		t.Fatalf("write file: %v", err)
	}

	_, err := firstExistingDir(filePath)
	if err == nil {
		t.Fatal("expected error for file path")
	}
}
