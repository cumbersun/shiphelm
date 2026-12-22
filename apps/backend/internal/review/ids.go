package review

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"

	"github.com/google/uuid"
)

const nanoAlphabet = "_-0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"

func NewID() string { return uuid.New().String() }

// NewMessageID mirrors nanoid()'s default contract: 21 URL-safe random chars.
func NewMessageID() (string, error) {
	raw := make([]byte, 21)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate message id: %w", err)
	}
	for i := range raw {
		raw[i] = nanoAlphabet[int(raw[i])&63]
	}
	return string(raw), nil
}

func NewTraceID() (string, error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate trace id: %w", err)
	}
	return hex.EncodeToString(raw), nil
}
