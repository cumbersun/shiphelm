package logic

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

const (
	contextV1BrowseCursorPrefix = "bcur1_"
	contextV1ReadCursorPrefix   = "rcur1_"
	contextV1CursorTTL          = 15 * time.Minute
)

type contextV1BrowseCursor struct {
	Purpose      string `json:"purpose"`
	UserID       string `json:"user_id"`
	QueryHash    string `json:"query_hash"`
	SnapshotHash string `json:"snapshot_hash"`
	LastKey      string `json:"last_key"`
	ExpiresAt    int64  `json:"expires_at"`
}

type contextV1ReadCursor struct {
	Purpose     string `json:"purpose"`
	UserID      string `json:"user_id"`
	ObjectType  string `json:"object_type"`
	ObjectID    string `json:"object_id"`
	Revision    string `json:"revision"`
	ContentHash string `json:"content_hash"`
	NextOffset  int    `json:"next_offset"`
	ExpiresAt   int64  `json:"expires_at"`
}

func contextV1CursorKey(secret string) ([]byte, error) {
	secret = strings.TrimSpace(secret)
	if secret == "" {
		return nil, errors.New("context v1 cursor key is not configured")
	}
	// Derive a fixed AES-256 key from the server-only Context secret. The
	// configuration layer may temporarily fall back to the private Agent channel
	// secret during rollout, without accepting either value from callers.
	seed := sha256.Sum256([]byte("codrive/context-v1/cursor\x00" + secret))
	return seed[:], nil
}

func encodeContextV1Cursor(prefix string, payload any, key []byte) (string, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := aead.Seal(nil, nonce, body, []byte(prefix))
	token := append(nonce, sealed...)
	return prefix + base64.RawURLEncoding.EncodeToString(token), nil
}

func decodeContextV1Cursor(token, prefix string, key []byte, target any, now time.Time) error {
	if !strings.HasPrefix(token, prefix) {
		return ErrContextCursorInvalid
	}
	encoded := strings.TrimPrefix(token, prefix)
	if encoded == "" {
		return ErrContextCursorInvalid
	}
	sealed, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return ErrContextCursorInvalid
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return ErrContextCursorInvalid
	}
	aead, err := cipher.NewGCM(block)
	if err != nil || len(sealed) <= aead.NonceSize() {
		return ErrContextCursorInvalid
	}
	nonce, ciphertext := sealed[:aead.NonceSize()], sealed[aead.NonceSize():]
	body, err := aead.Open(nil, nonce, ciphertext, []byte(prefix))
	if err != nil {
		return ErrContextCursorInvalid
	}
	decoder := json.NewDecoder(strings.NewReader(string(body)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return ErrContextCursorInvalid
	}
	var envelope struct {
		ExpiresAt int64 `json:"expires_at"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil || envelope.ExpiresAt <= 0 {
		return ErrContextCursorInvalid
	}
	if !now.Before(time.Unix(envelope.ExpiresAt, 0)) {
		return ErrContextCursorExpired
	}
	return nil
}

func contextV1QueryHash(value any) (string, error) {
	body, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("marshal context query: %w", err)
	}
	sum := sha256.Sum256(body)
	return base64.RawURLEncoding.EncodeToString(sum[:]), nil
}
