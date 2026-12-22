package provider

import "testing"

func TestFailureCategory(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{"insufficient_quota", "provider_quota_exhausted"},
		{"You've hit your usage limit", "provider_quota_exhausted"},
		{"credit balance is too low", "provider_insufficient_balance"},
		{"429 rate_limit_error", "provider_rate_limited"},
		{"model_not_found", "provider_model_unavailable"},
		{"context window exceeded", ""},
	} {
		if got := providerFailureCategory(tc.raw); got != tc.want {
			t.Errorf("%q: %s != %s", tc.raw, got, tc.want)
		}
	}
}
