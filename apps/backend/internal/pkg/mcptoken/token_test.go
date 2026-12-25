package mcptoken

import (
	"strings"
	"testing"
	"time"
)

func TestGenerateParseVerifyAndRedact(t *testing.T) {
	const id = "11111111-2222-4333-8444-555555555555"
	plaintext, prefix, hash, err := Generate(id)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	if !HasPrefix(plaintext) {
		t.Fatalf("expected shmcp_ prefix, got %q", plaintext)
	}
	if strings.Contains(prefix, plaintext[len(TokenPrefix)+1+32+1:]) {
		t.Fatalf("display prefix leaked secret suffix: prefix=%q", prefix)
	}
	if prefix != "shmcp_11111111..." {
		t.Fatalf("unexpected display prefix %q", prefix)
	}
	if gotID := ParseTokenID(plaintext); gotID != id {
		t.Fatalf("ParseTokenID() = %q, want %q", gotID, id)
	}
	if !VerifyHash(hash, plaintext) {
		t.Fatal("VerifyHash() = false for matching token")
	}
	if VerifyHash(hash, plaintext+"x") {
		t.Fatal("VerifyHash() = true for mutated token")
	}
	if VerifyHash("short", plaintext) {
		t.Fatal("VerifyHash() = true for malformed stored hash")
	}
	redacted := Redact("authorization failed for token " + plaintext + " in header")
	if strings.Contains(redacted, plaintext) {
		t.Fatalf("Redact() leaked plaintext token: %q", redacted)
	}
	if !strings.Contains(redacted, "[redacted-mcp-token]") {
		t.Fatalf("Redact() missing placeholder: %q", redacted)
	}
}

func TestParseTokenIDRejectsForeignFormats(t *testing.T) {
	cases := []string{
		"",
		"amcp_11111111222243338444555555555555_0123456789abcdef0123456789abcdef0123456789abcdef",
		"shmcp_notauuid_0123456789abcdef0123456789abcdef0123456789abcdef",
		"shmcp_11111111222243338444555555555555_short",
		"shmcp_11111111222243338444555555555555_zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz",
		"eyJhbGciOiJIUzI1NiJ9.payload.sig",
	}
	for _, tc := range cases {
		if got := ParseTokenID(tc); got != "" {
			t.Fatalf("ParseTokenID(%q) = %q, want empty", tc, got)
		}
	}
}

func TestValidationHelpers(t *testing.T) {
	if _, err := ValidateName("   "); err == nil {
		t.Fatal("expected error for blank name")
	}
	if _, err := ValidateName("bad\nname"); err == nil {
		t.Fatal("expected error for control char in name")
	}
	gotName, err := ValidateName("  Cursor Local  ")
	if err != nil || gotName != "Cursor Local" {
		t.Fatalf("ValidateName() = (%q, %v)", gotName, err)
	}

	spaces, err := NormalizeSpaceIDs([]string{"space-b", " space-a ", "space-b"})
	if err != nil || len(spaces) != 2 || spaces[0] != "space-a" || spaces[1] != "space-b" {
		t.Fatalf("NormalizeSpaceIDs() = (%#v, %v)", spaces, err)
	}
	if _, err := NormalizeSpaceIDs([]string{"space-a", "  "}); err == nil {
		t.Fatal("expected error for empty space id")
	}

	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	exp, err := ResolveExpiresAt(now, 0)
	if err != nil || exp == nil || !exp.Equal(now.AddDate(0, 0, DefaultExpiryDays)) {
		t.Fatalf("ResolveExpiresAt(0) = (%v, %v)", exp, err)
	}
	if _, err := ResolveExpiresAt(now, -1); err == nil {
		t.Fatal("expected error for negative expiry days")
	}
	if _, err := ResolveExpiresAt(now, 366); err == nil {
		t.Fatal("expected error for >365 expiry days")
	}
}
