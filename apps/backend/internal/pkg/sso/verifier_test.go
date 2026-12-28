package sso

import (
	"testing"

	"gateai_aicp/apps/backend/internal/config"
)

func TestVerifierRejectsMissingURL(t *testing.T) {
	v := NewVerifier(config.AuthSSO{})
	if _, err := v.VerifySSOToken("user", "token", false); err == nil {
		t.Fatal("missing verification URL must fail closed")
	}
}
