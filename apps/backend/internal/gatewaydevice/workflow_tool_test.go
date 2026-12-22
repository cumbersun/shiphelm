package gatewaydevice

import (
	"github.com/golang-jwt/jwt/v5"
	"testing"
	"time"
)

func TestWorkflowToolCredentialScope(t *testing.T) {
	s := &Service{secret: []byte("fixture-secret")}
	token, err := s.IssueWorkflowToolToken(Device{ID: "g", UserID: "u"}, "r")
	if err != nil {
		t.Fatal(err)
	}
	claims, err := s.ParseWorkflowToolToken(token)
	if err != nil || claims.Subject != "u" || claims.GatewayID != "g" || claims.RunID != "r" {
		t.Fatal(claims, err)
	}
	claims.Audience = jwt.ClaimStrings{installTokenAudience}
	bad, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.secret)
	if _, err = s.ParseWorkflowToolToken(bad); err == nil {
		t.Fatal("wrong audience")
	}
	claims.Audience = jwt.ClaimStrings{"workflow-artifact-tool"}
	claims.ExpiresAt = jwt.NewNumericDate(time.Now().Add(-time.Hour))
	bad, _ = jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.secret)
	if _, err = s.ParseWorkflowToolToken(bad); err == nil {
		t.Fatal("expired token")
	}
}
