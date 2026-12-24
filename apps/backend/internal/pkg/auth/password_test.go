package auth

import (
	"strings"
	"testing"
)

func TestValidateLocalUsername(t *testing.T) {
	valid := []struct {
		in   string
		want string
	}{
		{"Admin", "admin"},
		{"  ops.admin@example.com  ", "ops.admin@example.com"},
		{"user_01-test", "user_01-test"},
	}
	for _, tc := range valid {
		got, err := ValidateLocalUsername(tc.in)
		if err != nil || got != tc.want {
			t.Fatalf("ValidateLocalUsername(%q) = (%q, %v), want (%q, nil)", tc.in, got, err, tc.want)
		}
	}

	invalid := []string{"", "ab", "admin user", "admin/root", "admin:1", strings.Repeat("a", 65)}
	for _, in := range invalid {
		if _, err := ValidateLocalUsername(in); err == nil {
			t.Fatalf("expected error for invalid username %q", in)
		}
	}
}

func TestValidateLocalPasswordStrengthAndBcryptRoundTrip(t *testing.T) {
	weakPasswords := []string{
		"",
		"            ",
		"short1A!",
		"alllowercasepassword",
		"12345678901234",
		"adminuser123",
		strings.Repeat("Aa1!", 20), // > 72 bytes
	}
	for _, pw := range weakPasswords {
		err := ValidateLocalPasswordStrength(pw, "adminuser123")
		if err == nil {
			t.Fatalf("expected weak password %q to be rejected", pw)
		}
		if pw != "" && strings.TrimSpace(pw) != "" && strings.Contains(err.Error(), pw) {
			t.Fatalf("validation error must not echo password: %v", err)
		}
	}

	strong := "ShipHelm-Admin-2026!"
	if err := ValidateLocalPasswordStrength(strong, "admin"); err != nil {
		t.Fatalf("expected strong password to pass, got %v", err)
	}

	hash, err := HashPassword(strong)
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if hash == strong || strings.Contains(hash, strong) {
		t.Fatal("password hash must not equal or contain plaintext password")
	}
	if !strings.HasPrefix(hash, "$2") {
		t.Fatalf("expected bcrypt hash prefix, got %q", hash)
	}
	if !VerifyPassword(hash, strong) {
		t.Fatal("VerifyPassword rejected matching password")
	}
	if VerifyPassword(hash, "Wrong-Password-2026!") {
		t.Fatal("VerifyPassword accepted wrong password")
	}
	if VerifyPassword(hash, "") {
		t.Fatal("VerifyPassword accepted empty password")
	}

	// Ensure dummy verification executes safely without panic.
	VerifyDummyPassword("Wrong-Password-2026!")
}
