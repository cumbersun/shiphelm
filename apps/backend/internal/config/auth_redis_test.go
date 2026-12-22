package config

import "testing"

func TestAuthConfig_EffectiveSessionTTLSeconds(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		cfg    AuthConfig
		expect int
	}{
		{"both zero defaults", AuthConfig{}, 16 * 60 * 60},
		{"only ttl", AuthConfig{TTLSeconds: 1296000}, 1296000},
		{"only cookie", AuthConfig{CookieMaxAgeSeconds: 1296000}, 1296000},
		{"both set take max", AuthConfig{TTLSeconds: 86400, CookieMaxAgeSeconds: 1296000}, 1296000},
		{"both set take max reverse", AuthConfig{TTLSeconds: 1296000, CookieMaxAgeSeconds: 86400}, 1296000},
		{"ignore nonpositive", AuthConfig{TTLSeconds: -1, CookieMaxAgeSeconds: 3600}, 3600},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := tc.cfg.EffectiveSessionTTLSeconds()
			if got != tc.expect {
				t.Fatalf("EffectiveSessionTTLSeconds() = %d, want %d", got, tc.expect)
			}
		})
	}
}
