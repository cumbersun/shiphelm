package gatewaydevice

import (
	"errors"
	"github.com/golang-jwt/jwt/v5"
	"time"
)

type WorkflowToolClaims struct {
	GatewayID string `json:"gatewayId"`
	RunID     string `json:"runId"`
	jwt.RegisteredClaims
}

func (s *Service) IssueWorkflowToolToken(device Device, runID string) (string, error) {
	claims := WorkflowToolClaims{GatewayID: device.ID, RunID: runID, RegisteredClaims: jwt.RegisteredClaims{
		Issuer: "codriver-backend", Subject: device.UserID, Audience: jwt.ClaimStrings{"workflow-artifact-tool"},
		IssuedAt: jwt.NewNumericDate(time.Now()), ExpiresAt: jwt.NewNumericDate(time.Now().Add(24 * time.Hour)),
	}}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.secret)
}
func (s *Service) ParseWorkflowToolToken(token string) (*WorkflowToolClaims, error) {
	claims := &WorkflowToolClaims{}
	_, err := jwt.ParseWithClaims(token, claims, func(t *jwt.Token) (any, error) {
		if t.Method != jwt.SigningMethodHS256 {
			return nil, errors.New("invalid signing method")
		}
		return s.secret, nil
	}, jwt.WithIssuer("codriver-backend"), jwt.WithAudience("workflow-artifact-tool"), jwt.WithExpirationRequired())
	if err != nil || claims.Subject == "" || claims.GatewayID == "" || claims.RunID == "" {
		return nil, errors.New("invalid workflow credential")
	}
	return claims, nil
}
