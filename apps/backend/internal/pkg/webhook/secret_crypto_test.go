package webhook

import "testing"

func TestEncryptDecryptSecret(t *testing.T) {
	ciphertext, err := EncryptSecret("secret-value", "test-key")
	if err != nil {
		t.Fatalf("EncryptSecret: %v", err)
	}
	if ciphertext == "" || ciphertext == "secret-value" {
		t.Fatalf("ciphertext should be non-empty and not plaintext: %q", ciphertext)
	}
	plain, err := DecryptSecret(ciphertext, "test-key")
	if err != nil {
		t.Fatalf("DecryptSecret: %v", err)
	}
	if plain != "secret-value" {
		t.Fatalf("plain = %q", plain)
	}
}

func TestEncryptSecretRequiresKey(t *testing.T) {
	if _, err := EncryptSecret("secret-value", ""); err == nil {
		t.Fatal("expected missing key error")
	}
}
