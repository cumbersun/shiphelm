package attachments

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestImageReferencesAreLocalPrivateAndBindingScoped(t *testing.T) {
	root := t.TempDir()
	s, err := New(root, "user-a", "gateway-a")
	if err != nil {
		t.Fatal(err)
	}
	var content bytes.Buffer
	if err := png.Encode(&content, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	ref, err := s.Put(bytes.NewReader(content.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	path, err := s.Resolve(ref, "user-a")
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("unsafe mode %v %v", info, err)
	}
	if !strings.HasPrefix(path, root+string(filepath.Separator)) {
		t.Fatal("outside temp directory")
	}
	restarted, _ := New(root, "user-a", "gateway-a")
	if _, err := restarted.Resolve(ref, "user-a"); err != nil {
		t.Fatal("restart lost reference", err)
	}
	other, _ := New(root, "user-b", "gateway-b")
	if _, err := other.Resolve(ref, "user-b"); err == nil {
		t.Fatal("cross-binding access")
	}
	if _, err := s.Resolve(ref, "user-b"); err == nil {
		t.Fatal("cross-user access")
	}
	ref.ID = "../../secret"
	if _, err := s.Resolve(ref, "user-a"); err == nil {
		t.Fatal("path traversal")
	}
	if _, err := s.Put(strings.NewReader("<svg onload='bad'/ >")); err == nil {
		t.Fatal("non-raster accepted")
	}
	if _, err := s.Put(strings.NewReader(strings.Repeat("x", 10*1024*1024+1))); err == nil {
		t.Fatal("oversized image accepted")
	}
}
