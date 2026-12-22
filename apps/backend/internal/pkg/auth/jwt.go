package auth

import (
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

type JwtManager struct {
	hmacSecret []byte
	Issuer     string
}

func NewJwtManager(config JWTConfig) *JwtManager {
	if config.HmacSecret == "" {
		panic("jwt hmac secret is empty, must be set")
	}
	if config.Issuer == "" {
		panic("jwt issuer is empty, must be set")
	}
	return &JwtManager{
		Issuer:     config.Issuer,
		hmacSecret: []byte(config.HmacSecret),
	}
}

func (j *JwtManager) GenerateJWT(ssoUserName string, sessionID string, ttl time.Duration) (string, error) {
	now := time.Now()
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{
		Issuer:    j.Issuer,
		Subject:   ssoUserName,
		IssuedAt:  jwt.NewNumericDate(now),
		NotBefore: jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
		Audience:  jwt.ClaimStrings{sessionID},
	})
	return token.SignedString(j.hmacSecret)
}

func (j *JwtManager) ValidateJWT(token string) (string, string, error) {
	jwtToken, err := jwt.Parse(token, func(_ *jwt.Token) (interface{}, error) {
		return j.hmacSecret, nil
	},
		jwt.WithIssuer(j.Issuer),
		jwt.WithIssuedAt(),
	)
	if err != nil {
		return "", "", fmt.Errorf("failed to parse token: %w", err)
	}
	if !jwtToken.Valid {
		return "", "", errors.New("invalid token")
	}
	subject, err := jwtToken.Claims.GetSubject()
	if err != nil {
		return "", "", fmt.Errorf("failed to get subject: %w", err)
	}
	auds, err := jwtToken.Claims.GetAudience()
	if err != nil {
		return "", "", fmt.Errorf("failed to get audience: %w", err)
	}
	if len(auds) != 1 {
		return "", "", fmt.Errorf("invalid audience: %w", err)
	}
	return subject, auds[0], nil
}
