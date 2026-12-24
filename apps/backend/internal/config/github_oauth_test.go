package config

import (
	"fmt"
	"strings"
	"testing"
)

func TestGitHubOAuthConfigEnvOverridesValidationAndRedaction(t *testing.T) {
	const syntheticSecret = "synthetic-gh-secret-do-not-leak"

	cfg := loadShipHelmOSSProfileForTest(t)
	if cfg.GitHubOAuthEnabled() {
		t.Fatal("expected GitHubOAuthEnabled() == false by default in OSS profile")
	}

	// Enabling GitHub OAuth without credentials must fail closed.
	t.Setenv("SHIPHELM_GITHUB_OAUTH_ENABLED", "true")
	if err := cfg.ValidateRedisAndAuth(); err == nil {
		t.Fatal("expected ValidateRedisAndAuth to reject enabled GitHub OAuth without credentials")
	}

	// Provide env overrides and verify resolution & validation pass.
	t.Setenv("SHIPHELM_GITHUB_CLIENT_ID", "gh-client-id")
	t.Setenv("SHIPHELM_GITHUB_CLIENT_SECRET", syntheticSecret)
	t.Setenv("SHIPHELM_GITHUB_REDIRECT_URL", "https://shiphelm.example.com/api/auth/github/callback")
	t.Setenv("SHIPHELM_GITHUB_FRONTEND_REDIRECT_URL", "/workbench")
	t.Setenv("SHIPHELM_GITHUB_API_BASE_URL", "http://127.0.0.1:18888")

	if !cfg.GitHubOAuthEnabled() {
		t.Fatal("expected GitHubOAuthEnabled() == true with env overrides")
	}
	if err := cfg.ValidateRedisAndAuth(); err != nil {
		t.Fatalf("ValidateRedisAndAuth failed with valid GitHub OAuth env: %v", err)
	}
	if got := cfg.Auth.GitHub.ResolvedClientID(); got != "gh-client-id" {
		t.Fatalf("ResolvedClientID() = %q want gh-client-id", got)
	}
	if got := cfg.Auth.GitHub.ResolvedFrontendRedirectURL(); got != "/workbench" {
		t.Fatalf("ResolvedFrontendRedirectURL() = %q want /workbench", got)
	}
	if got := cfg.Auth.GitHub.ResolvedAPIBaseURL(); got != "http://127.0.0.1:18888" {
		t.Fatalf("ResolvedAPIBaseURL() = %q want http://127.0.0.1:18888", got)
	}

	// Formatting AuthGitHub must never reveal ClientSecret.
	cfg.Auth.GitHub.ClientSecret = syntheticSecret
	formatted := fmt.Sprintf("%v %+v %#v", cfg.Auth.GitHub, cfg.Auth.GitHub, cfg.Auth.GitHub)
	if strings.Contains(formatted, syntheticSecret) {
		t.Fatalf("AuthGitHub formatting leaked ClientSecret: %s", formatted)
	}
}
