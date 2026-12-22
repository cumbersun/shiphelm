package multica

import "testing"

func TestCredentialEncryptionRoundTripAndFingerprint(t *testing.T) {
	ciphertext, err := Encrypt("codrive-user-token", "deployment-key")
	if err != nil {
		t.Fatal(err)
	}
	if ciphertext == "codrive-user-token" || ciphertext == "" {
		t.Fatalf("ciphertext leaked or empty: %q", ciphertext)
	}
	plain, err := Decrypt(ciphertext, "deployment-key")
	if err != nil || plain != "codrive-user-token" {
		t.Fatalf("decrypt=(%q,%v)", plain, err)
	}
	if Fingerprint("codrive-user-token") != Fingerprint("codrive-user-token") {
		t.Fatal("fingerprint is not stable")
	}
	if Fingerprint("codrive-user-token") == Fingerprint("other-token") {
		t.Fatal("fingerprint collision in test")
	}
}

func TestCredentialEncryptionFailsClosedWithoutKey(t *testing.T) {
	if _, err := Encrypt("token", ""); err != ErrKeyMissing {
		t.Fatalf("encrypt err=%v", err)
	}
	if _, err := Decrypt("bad", ""); err != ErrKeyMissing {
		t.Fatalf("decrypt err=%v", err)
	}
}
