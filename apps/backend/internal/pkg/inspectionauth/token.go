// Package inspectionauth provides credentials for ordinary API callers, independent of MCP.
package inspectionauth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

const Prefix = "insp_"

type Credential struct {
	ID          string    `json:"id" bson:"_id"`
	Key         string    `json:"key" bson:"key"`
	UserID      string    `json:"userId" bson:"userId"`
	DisplayName string    `json:"displayName" bson:"displayName"`
	Token       string    `json:"token" bson:"-"`
	TokenHash   string    `json:"tokenHash" bson:"tokenHash"`
	Enabled     bool      `json:"enabled" bson:"enabled"`
	CreatedAt   time.Time `json:"createdAt" bson:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt" bson:"updatedAt"`
}

// Config only controls availability. Credentials live in MongoDB and Redis.
type Config struct {
	Enabled bool `json:"Enabled,optional"`
}

func GenerateToken() (token, hash string, err error) {
	var secret [32]byte
	if _, err = rand.Read(secret[:]); err != nil {
		return "", "", fmt.Errorf("generate inspection credential: %w", err)
	}
	token = Prefix + base64.RawURLEncoding.EncodeToString(secret[:])
	return token, HashToken(token), nil
}

func HashToken(token string) string {
	digest := sha256.Sum256([]byte(token))
	return hex.EncodeToString(digest[:])
}

func ValidToken(token string) bool {
	if len(token) != len(Prefix)+base64.RawURLEncoding.EncodedLen(32) || !strings.HasPrefix(token, Prefix) {
		return false
	}
	secret, err := base64.RawURLEncoding.Strict().DecodeString(strings.TrimPrefix(token, Prefix))
	return err == nil && len(secret) == 32
}
