package config

import "testing"

func TestAuthenticationConfigurationKeepsOptionalRedisAndCookieSecure(t *testing.T) {
	for _, mode := range []string{"test", "pre", "pro", "", "dev"} {
		for _, secure := range []bool{false, true} {
			c := Config{}
			c.Mode = mode
			c.Auth.CookieSecure = secure
			if err := c.ValidateRedisAndAuth(); err != nil {
				t.Fatalf("optional Redis/CookieSecure rejected: mode=%q secure=%v: %v", mode, secure, err)
			}
		}
	}
}

func TestAuthenticationConfigurationStillRejectsNonDevelopmentBypass(t *testing.T) {
	for _, mode := range []string{"test", "pre", "pro", ""} {
		for _, setting := range []string{"disable", "sso_debug", "demo"} {
			c := Config{}
			c.Mode = mode
			switch setting {
			case "disable":
				c.Auth.DisableMiddleware = true
			case "sso_debug":
				c.Auth.SSO.Debug = true
			case "demo":
				c.Auth.AllowDemoUserIDFallback = true
			}
			if c.ValidateRedisAndAuth() == nil {
				t.Fatalf("bypass accepted: mode=%q setting=%s", mode, setting)
			}
		}
	}
	var missing *Config
	if missing.ValidateRedisAndAuth() == nil {
		t.Fatal("nil config accepted")
	}
	c := Config{}
	c.Mode = "dev"
	c.Auth.DisableMiddleware = true
	c.Auth.HookUserId = "test-user"
	if err := c.ValidateRedisAndAuth(); err != nil {
		t.Fatal(err)
	}
}
