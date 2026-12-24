package config

import (
	"fmt"
	"strings"
	"testing"
)

func TestLocalAuthAndBootstrapAdminConfigValidationAndRedaction(t *testing.T) {
	const syntheticAdminPass = "ShipHelm-Admin-Pass-2026!"

	cfg := loadShipHelmOSSProfileForTest(t)
	if cfg.LocalAuthEnabled() {
		t.Fatal("expected LocalAuthEnabled() == false by default in OSS profile")
	}
	if cfg.SSOEnabled() {
		t.Fatal("expected SSOEnabled() == false by default in OSS profile")
	}
	if cfg.Auth.SSO.Enabled == nil || *cfg.Auth.SSO.Enabled {
		t.Fatalf("expected OSS profile Auth.SSO.Enabled=false, got %v", cfg.Auth.SSO.Enabled)
	}
	if cfg.Auth.ResolvedBootstrapAdminGitHubID() != "" {
		t.Fatalf("expected empty default BootstrapAdminGitHubID, got %q", cfg.Auth.ResolvedBootstrapAdminGitHubID())
	}

	// Self-registration is locked off.
	badSelfReg := cfg
	badSelfReg.Auth.Local.AllowSelfRegister = true
	if err := badSelfReg.ValidateRedisAndAuth(); err == nil {
		t.Fatal("expected ValidateRedisAndAuth to reject Auth.Local.AllowSelfRegister=true")
	}

	// Enabling local auth without Redis must fail closed.
	t.Run("local_auth_requires_redis", func(t *testing.T) {
		t.Setenv("SHIPHELM_LOCAL_AUTH_ENABLED", "true")
		noRedis := cfg
		noRedis.Redis.Host = ""
		if err := noRedis.ValidateRedisAndAuth(); err == nil {
			t.Fatal("expected ValidateRedisAndAuth to reject enabled local auth without Redis")
		}
	})

	// Partial local admin bootstrap env vars must fail closed.
	t.Run("partial_local_admin_env_rejected", func(t *testing.T) {
		t.Setenv("SHIPHELM_LOCAL_AUTH_ENABLED", "true")
		t.Setenv("SHIPHELM_LOCAL_ADMIN_USERNAME", "admin")
		t.Setenv("SHIPHELM_LOCAL_ADMIN_PASSWORD", "")
		if err := cfg.ValidateRedisAndAuth(); err == nil {
			t.Fatal("expected error when SHIPHELM_LOCAL_ADMIN_USERNAME is set without password")
		}
	})

	// Weak local admin password must fail closed without echoing the password.
	t.Run("weak_local_admin_password_rejected_without_leak", func(t *testing.T) {
		const weakPass = "weakpass1"
		t.Setenv("SHIPHELM_LOCAL_AUTH_ENABLED", "true")
		t.Setenv("SHIPHELM_LOCAL_ADMIN_USERNAME", "admin")
		t.Setenv("SHIPHELM_LOCAL_ADMIN_PASSWORD", weakPass)
		err := cfg.ValidateRedisAndAuth()
		if err == nil {
			t.Fatal("expected weak local admin password to be rejected")
		}
		if strings.Contains(err.Error(), weakPass) {
			t.Fatalf("validation error leaked plaintext password: %v", err)
		}
	})

	// Valid local auth + strong bootstrap admin password passes and redacts formatting.
	t.Run("valid_local_auth_env_and_redaction", func(t *testing.T) {
		t.Setenv("SHIPHELM_LOCAL_AUTH_ENABLED", "true")
		t.Setenv("SHIPHELM_LOCAL_ADMIN_USERNAME", "root-admin")
		t.Setenv("SHIPHELM_LOCAL_ADMIN_PASSWORD", syntheticAdminPass)

		if !cfg.LocalAuthEnabled() {
			t.Fatal("expected LocalAuthEnabled() == true with SHIPHELM_LOCAL_AUTH_ENABLED=true")
		}
		if !cfg.Auth.Local.HasBootstrapAdmin() {
			t.Fatal("expected HasBootstrapAdmin() == true")
		}
		if err := cfg.ValidateRedisAndAuth(); err != nil {
			t.Fatalf("ValidateRedisAndAuth failed: %v", err)
		}

		localCfg := cfg.Auth.Local
		localCfg.BootstrapAdminPassword = syntheticAdminPass
		formatted := fmt.Sprintf("%v %+v %#v", localCfg, localCfg, localCfg)
		if strings.Contains(formatted, syntheticAdminPass) {
			t.Fatalf("AuthLocal formatting leaked BootstrapAdminPassword: %s", formatted)
		}
	})

	// SHIPHELM_BOOTSTRAP_ADMIN_GITHUB_ID validation.
	t.Run("bootstrap_admin_github_id_validation", func(t *testing.T) {
		for _, invalid := range []string{"octocat", "0", "-42", "123abc"} {
			t.Setenv("SHIPHELM_BOOTSTRAP_ADMIN_GITHUB_ID", invalid)
			if err := cfg.ValidateRedisAndAuth(); err == nil {
				t.Fatalf("expected invalid SHIPHELM_BOOTSTRAP_ADMIN_GITHUB_ID %q to be rejected", invalid)
			}
		}
		t.Setenv("SHIPHELM_BOOTSTRAP_ADMIN_GITHUB_ID", "424242")
		if err := cfg.ValidateRedisAndAuth(); err != nil {
			t.Fatalf("expected valid numeric SHIPHELM_BOOTSTRAP_ADMIN_GITHUB_ID to pass: %v", err)
		}
		if got := cfg.Auth.ResolvedBootstrapAdminGitHubID(); got != "424242" {
			t.Fatalf("ResolvedBootstrapAdminGitHubID() = %q want 424242", got)
		}
	})

	// OSS SSO isolation rules.
	t.Run("oss_sso_requires_explicit_enable_and_verify_url", func(t *testing.T) {
		// Even if VerifyBaseURL is set while Enabled is false or nil in OSS profile, SSO stays off.
		disabledCfg := cfg
		disabledCfg.Auth.SSO.VerifyBaseURL = "https://sso.example.com/verify"
		if disabledCfg.SSOEnabled() {
			t.Fatal("OSS profile must keep SSOEnabled() == false when Auth.SSO.Enabled is false")
		}
		nilEnabledCfg := cfg
		nilEnabledCfg.Auth.SSO.Enabled = nil
		nilEnabledCfg.Auth.SSO.VerifyBaseURL = "https://sso.example.com/verify"
		if nilEnabledCfg.SSOEnabled() {
			t.Fatal("OSS profile must keep SSOEnabled() == false when Auth.SSO.Enabled is omitted")
		}

		// Explicitly enabling SSO in OSS profile without VerifyBaseURL must fail closed.
		enabled := true
		missingURLCfg := cfg
		missingURLCfg.Auth.SSO.Enabled = &enabled
		missingURLCfg.Auth.SSO.VerifyBaseURL = ""
		if err := missingURLCfg.ValidateRedisAndAuth(); err == nil {
			t.Fatal("expected ValidateRedisAndAuth to reject OSS Auth.SSO.Enabled=true without VerifyBaseURL")
		}

		// Explicitly enabling SSO with VerifyBaseURL enables it.
		validSSOCfg := cfg
		validSSOCfg.Auth.SSO.Enabled = &enabled
		validSSOCfg.Auth.SSO.VerifyBaseURL = "https://sso.example.com/verify"
		if !validSSOCfg.SSOEnabled() {
			t.Fatal("expected SSOEnabled() == true when explicitly enabled with VerifyBaseURL")
		}
		if err := validSSOCfg.ValidateRedisAndAuth(); err != nil {
			t.Fatalf("expected valid OSS SSO config to pass validation: %v", err)
		}
	})
}
