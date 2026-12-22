package platform

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateCleanupPathRejectsTraversal(t *testing.T) {
	err := validateCleanupPath("/tmp/../../etc/passwd")
	if err == nil {
		t.Fatal("expected error for path with ..")
	}
}

func TestValidateCleanupPathRejectsRelative(t *testing.T) {
	err := validateCleanupPath("relative/path")
	if err == nil {
		t.Fatal("expected error for relative path")
	}
}

func TestValidateCleanupPathRejectsOutsideHome(t *testing.T) {
	err := validateCleanupPath("/tmp/some-path")
	if err == nil {
		t.Fatal("expected error for path outside home")
	}
}

func TestValidateCleanupPathAcceptsHomePath(t *testing.T) {
	home, _ := os.UserHomeDir()
	path := filepath.Join(home, ".test", "dir")
	if err := os.MkdirAll(path, 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	defer os.RemoveAll(filepath.Join(home, ".test"))

	err := validateCleanupPath(path)
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
}

func TestExpandTildeSafe(t *testing.T) {
	home, _ := os.UserHomeDir()

	tests := []struct {
		input string
		want  string
	}{
		{"~/foo/bar", filepath.Join(home, "foo/bar")},
		{"~", home},
		{"/absolute/path", "/absolute/path"},
		{"relative/path", "relative/path"},
	}

	for _, tt := range tests {
		got := expandTildeSafe(tt.input)
		if got != tt.want {
			t.Errorf("expandTildeSafe(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestDeprecatedPathMoverMoveNotExist(t *testing.T) {
	home, _ := os.UserHomeDir()
	mover := &DeprecatedPathMover{TrashBase: filepath.Join(home, ".test-trash-cleanup")}
	defer os.RemoveAll(mover.TrashBase)

	path := filepath.Join(home, "nonexistent-dir-xyz123")
	ctx := context.Background()
	msg, err := mover.Move(ctx, path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(msg, "not found, skip") {
		t.Fatalf("expected skip message, got: %s", msg)
	}
}

func TestDeprecatedPathMoverMoveExisting(t *testing.T) {
	home, _ := os.UserHomeDir()
	trashDir := filepath.Join(home, ".test-trash-move")
	defer os.RemoveAll(trashDir)
	ctx := context.Background()

	// Create source directory
	srcDir := filepath.Join(home, "test-source-dir-xyz")
	if err := os.MkdirAll(srcDir, 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	// Create a file inside to verify it moves correctly
	testFile := filepath.Join(srcDir, "test.txt")
	if err := os.WriteFile(testFile, []byte("hello"), 0644); err != nil {
		t.Fatalf("write file: %v", err)
	}

	mover := &DeprecatedPathMover{TrashBase: trashDir}
	msg, err := mover.Move(ctx, srcDir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(msg, "->") {
		t.Fatalf("expected move message with '->', got: %s", msg)
	}
	if !strings.Contains(msg, trashDir) {
		t.Fatalf("expected trash dir in message, got: %s", msg)
	}

	// Verify source is gone
	if _, err := os.Stat(srcDir); !os.IsNotExist(err) {
		t.Fatal("source directory should have been moved")
	}

	// Verify trash directory has the moved content
	entries, _ := os.ReadDir(trashDir)
	if len(entries) == 0 {
		t.Fatal("trash directory should contain the moved directory")
	}

	// Find the moved directory
	movedDir := filepath.Join(trashDir, entries[0].Name())
	movedFile := filepath.Join(movedDir, "test.txt")
	if _, err := os.Stat(movedFile); err != nil {
		t.Fatalf("moved file should exist: %v", err)
	}
}

func TestDeprecatedPathMoverRejectsOutsideHome(t *testing.T) {
	ctx := context.Background()
	mover := &DeprecatedPathMover{TrashBase: "/tmp/.test-trash"}
	_, err := mover.Move(ctx, "/etc/some-path")
	if err == nil {
		t.Fatal("expected error for path outside home")
	}
}
