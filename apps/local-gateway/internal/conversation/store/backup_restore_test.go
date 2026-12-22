package store

import (
	"context"
	"os"
	"strings"
	"testing"
)

// This opt-in drill opens only a disposable copy prepared by restore-sqlite.py.
func TestBackupRestoreDrill(t *testing.T) {
	path := os.Getenv("CODRIVE_RESTORE_DRILL_DB")
	if path == "" {
		t.Skip("isolated backup copy required")
	}
	s, err := Open(context.Background(), path)
	if os.Getenv("CODRIVE_RESTORE_EXPECT_NEWER") == "1" {
		if err == nil {
			s.Close()
			t.Fatal("legacy reader accepted newer SQLite schema")
		}
		if !strings.Contains(err.Error(), "newer than supported") {
			t.Fatal(err)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
}
