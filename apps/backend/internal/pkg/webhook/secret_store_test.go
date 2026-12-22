package webhook

import "testing"

func TestResolveSecretFallbackEnvRef(t *testing.T) {
	t.Setenv("CODRIVE_WEBHOOK_SECRET_WEBHOOK_SUB_1", "secret-1")
	if got := ResolveSecret("webhook:sub-1"); got != "secret-1" {
		t.Fatalf("ResolveSecret fallback env = %q", got)
	}
}

func TestResolveSecretEnvRef(t *testing.T) {
	t.Setenv("CODRIVE_WEBHOOK_TEST_SECRET", "secret-2")
	if got := ResolveSecret("env:CODRIVE_WEBHOOK_TEST_SECRET"); got != "secret-2" {
		t.Fatalf("ResolveSecret env = %q", got)
	}
}
