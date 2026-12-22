package cmd

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInstallBinarySameFileDoesNotTruncate(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "gateway")
	if err := os.WriteFile(src, []byte("binary contents"), 0755); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(dir, "gateway-link")
	if err := os.Symlink(src, alias); err != nil {
		t.Fatal(err)
	}
	for _, dst := range []string{src, alias, filepath.Join(dir, "installed")} {
		if err := copyInstallBinary(src, dst); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(dst)
		if err != nil || string(data) != "binary contents" {
			t.Fatalf("dst=%s data=%q err=%v", dst, data, err)
		}
	}
}
