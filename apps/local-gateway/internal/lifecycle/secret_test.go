package lifecycle

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSharedSecretSurvivesEntryAndProcessChanges(t *testing.T) {
	dir := t.TempDir()
	one, e := SharedSecret(dir, "")
	if e != nil || len(one) < 32 {
		t.Fatal(e)
	}
	two, e := SharedSecret(dir, "")
	if e != nil || two != one {
		t.Fatal("secret changed")
	}
	three, e := SharedSecret(dir, "configured")
	if e != nil || three != "configured" {
		t.Fatal(e)
	}
	four, _ := SharedSecret(dir, "")
	if four != three {
		t.Fatal("configured secret not shared")
	}
	st, _ := os.Stat(filepath.Join(dir, "bridge-token"))
	if st.Mode().Perm() != 0600 {
		t.Fatal("not private")
	}
}
