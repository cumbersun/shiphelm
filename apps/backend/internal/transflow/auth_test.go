package transflow

import "testing"

func TestTokenSetAcceptsCurrentAndPreviousBearerTokens(t *testing.T) {
	tokens := NewTokenSet([]string{"current-token", "previous-token", "ignored-token"})
	for _, header := range []string{"Bearer current-token", "Bearer previous-token"} {
		if !tokens.Authenticate(header) {
			t.Fatalf("Authenticate(%q) = false", header)
		}
	}
	for _, header := range []string{"", "current-token", "Basic current-token", "Bearer ignored-token", "Bearer wrong"} {
		if tokens.Authenticate(header) {
			t.Fatalf("Authenticate(%q) = true", header)
		}
	}
}

func TestValidateInboundTokensEnforcesRotationPair(t *testing.T) {
	for _, valid := range [][]string{{"current"}, {"current", "previous"}, {" current ", ""}} {
		if err := ValidateInboundTokens(valid); err != nil {
			t.Fatalf("ValidateInboundTokens(%v): %v", valid, err)
		}
	}
	for _, invalid := range [][]string{nil, {""}, {"same", "same"}, {"one", "two", "three"}} {
		if err := ValidateInboundTokens(invalid); err == nil {
			t.Fatalf("ValidateInboundTokens(%v) accepted", invalid)
		}
	}
}
