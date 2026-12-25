package lifecycle

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSharedSecretFailClosedWhenMissingOrEmpty(t *testing.T) {
	dir := t.TempDir()
	secret, err := SharedSecret(dir, "")
	if !errors.Is(err, ErrMissingSharedSecret) || secret != "" {
		t.Fatalf("expected ErrMissingSharedSecret, got secret=%q err=%v", secret, err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "bridge-token")); !os.IsNotExist(statErr) {
		t.Fatalf("fail-closed must not create bridge-token file")
	}

	// Whitespace-only configured secret and empty persisted file must also fail closed.
	if err := os.WriteFile(filepath.Join(dir, "bridge-token"), []byte("   \n"), 0600); err != nil {
		t.Fatal(err)
	}
	if secret, err := SharedSecret(dir, "   "); !errors.Is(err, ErrMissingSharedSecret) || secret != "" {
		t.Fatalf("expected ErrMissingSharedSecret for blank file/config, got secret=%q err=%v", secret, err)
	}
}

func TestSharedSecretPersistsAndReusesExplicitCredential(t *testing.T) {
	dir := t.TempDir()
	one, err := SharedSecret(dir, "explicit-secret-value-1234567890")
	if err != nil || one != "explicit-secret-value-1234567890" {
		t.Fatalf("unexpected result: %q %v", one, err)
	}
	st, err := os.Stat(filepath.Join(dir, "bridge-token"))
	if err != nil || st.Mode().Perm() != 0600 {
		t.Fatalf("bridge-token must be 0600, err=%v mode=%v", err, st.Mode().Perm())
	}

	// Subsequent call with empty configured secret reuses persisted 0600 credential.
	two, err := SharedSecret(dir, "")
	if err != nil || two != one {
		t.Fatalf("persisted secret not reused: got %q err=%v", two, err)
	}

	// Explicit new secret updates persisted credential.
	three, err := SharedSecret(dir, "rotated-secret-value-0987654321")
	if err != nil || three != "rotated-secret-value-0987654321" {
		t.Fatalf("configured secret not updated: got %q err=%v", three, err)
	}
	four, err := SharedSecret(dir, "")
	if err != nil || four != three {
		t.Fatalf("rotated secret not persisted: got %q err=%v", four, err)
	}
	if strings.Contains(ErrMissingSharedSecret.Error(), three) {
		t.Fatal("error message must never leak secret")
	}
}
