package agentcredential

import "testing"

func TestNormalizeScopes(t *testing.T) {
	tests := []struct {
		name   string
		input  []string
		wanted []string
	}{
		{name: "empty defaults to read only", input: nil, wanted: []string{ScopeCodriveRead}},
		{name: "read only stays read only", input: []string{ScopeCodriveRead}, wanted: []string{ScopeCodriveRead}},
		{name: "write implies read", input: []string{ScopeCodriveWrite}, wanted: []string{ScopeCodriveRead, ScopeCodriveWrite}},
		{name: "deduplicates known scopes", input: []string{ScopeCodriveWrite, ScopeCodriveRead, ScopeCodriveWrite}, wanted: []string{ScopeCodriveRead, ScopeCodriveWrite}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := NormalizeScopes(tt.input)
			if len(got) != len(tt.wanted) {
				t.Fatalf("NormalizeScopes(%v) = %v, want %v", tt.input, got, tt.wanted)
			}
			for index := range got {
				if got[index] != tt.wanted[index] {
					t.Fatalf("NormalizeScopes(%v) = %v, want %v", tt.input, got, tt.wanted)
				}
			}
		})
	}
}

func TestValidateScopes(t *testing.T) {
	if err := ValidateScopes(nil); err != nil {
		t.Fatalf("ValidateScopes(nil) error = %v", err)
	}
	if err := ValidateScopes([]string{ScopeCodriveRead, ScopeCodriveWrite}); err != nil {
		t.Fatalf("ValidateScopes(valid) error = %v", err)
	}
	if err := ValidateScopes([]string{"other"}); err == nil {
		t.Fatal("expected invalid scope to be rejected")
	}
	if err := ValidateScopes([]string{""}); err == nil {
		t.Fatal("expected empty scope to be rejected")
	}
}

func TestHasSecretPrefix(t *testing.T) {
	if !HasSecretPrefix("amcp_credential_secret") {
		t.Fatal("expected API credential prefix")
	}
	if !HasSecretPrefix("AMCP-malformed") {
		t.Fatal("expected API-like credentials to stay out of platform SSO")
	}
	for _, value := range []string{"", "platform-token"} {
		if HasSecretPrefix(value) {
			t.Fatalf("HasSecretPrefix(%q) = true", value)
		}
	}
}

func TestGenerateSecretRoundTrip(t *testing.T) {
	credentialID := "11111111-1111-4111-8111-111111111111"
	secret, prefix, err := GenerateSecret(credentialID)
	if err != nil {
		t.Fatalf("GenerateSecret() error = %v", err)
	}
	if len(prefix) == 0 || len(prefix) > 20 {
		t.Fatalf("GenerateSecret() prefix = %q", prefix)
	}
	if parsed := ParseCredentialID(secret); parsed != credentialID {
		t.Fatalf("ParseCredentialID(%q) = %q, want %q", secret, parsed, credentialID)
	}
}

func TestIsAllowedClient(t *testing.T) {
	if !IsAllowedClient(nil, "cursor") {
		t.Fatal("expected empty allowlist to allow any client")
	}
	if IsAllowedClient([]string{"cursor"}, "codex") {
		t.Fatal("expected mismatched client to be rejected")
	}
	if !IsAllowedClient([]string{"cursor", "codex"}, "codex") {
		t.Fatal("expected configured client to be allowed")
	}
}

func TestBugReadNormalizationNeverGrantsGeneralRead(t *testing.T) {
	scopes := NormalizeScopes([]string{"codrive:bug:read"})
	if len(scopes) != 1 || scopes[0] != "codrive:bug:read" {
		t.Fatalf("unexpected scope escalation: %v", scopes)
	}
	if err := ValidateScopes([]string{"codrive:bug:read"}); err == nil {
		t.Fatal("personal creation must reject privileged scope")
	}
}
