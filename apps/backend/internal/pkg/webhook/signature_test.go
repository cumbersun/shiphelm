package webhook

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

func TestSignHMACSHA256(t *testing.T) {
	rawBody := []byte(`{"ok":true}`)
	got := SignHMACSHA256("secret", "1781450000", "event-1", rawBody)
	if got == "" || got[:7] != "sha256=" {
		t.Fatalf("signature = %q", got)
	}
	if got != SignHMACSHA256("secret", "1781450000", "event-1", rawBody) {
		t.Fatal("signature should be deterministic")
	}
	if got != SignHMACSHA256("secret", "1781450000", "event-2", rawBody) {
		t.Fatal("event id should not affect Nexus-compatible signatures")
	}
	mac := hmac.New(sha256.New, []byte("secret"))
	mac.Write([]byte("1781450000."))
	mac.Write(rawBody)
	if want := "sha256=" + hex.EncodeToString(mac.Sum(nil)); got != want {
		t.Fatalf("signature = %q, want %q", got, want)
	}
}
