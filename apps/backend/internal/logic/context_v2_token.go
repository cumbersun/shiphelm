package logic

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"
)

const (
	contextV2SearchCursorPrefix = "scur2_"
	contextV2EvidencePrefix     = "evh2_"
)

type contextV2SearchCursor struct {
	Purpose       string  `json:"purpose"`
	Version       int     `json:"version"`
	UserID        string  `json:"user_id"`
	NamespaceID   string  `json:"namespace_id"`
	QueryHash     string  `json:"query_hash"`
	LastMatchTier int     `json:"last_match_tier"`
	LastRankScore float64 `json:"last_rank_score"`
	LastRankKey   string  `json:"last_rank_key"`
	IssuedAt      int64   `json:"issued_at"`
	ExpiresAt     int64   `json:"expires_at"`
}

type contextV2EvidenceLocator struct {
	Purpose           string `json:"purpose"`
	Version           int    `json:"version"`
	UserID            string `json:"user_id"`
	NamespaceID       string `json:"namespace_id"`
	Reader            string `json:"reader"`
	PublicObjectType  string `json:"public_object_type"`
	PublicObjectID    string `json:"public_object_id"`
	SourceType        string `json:"source_type"`
	SourceID          string `json:"source_id"`
	RequirementID     string `json:"requirement_id,omitempty"`
	RoomID            string `json:"room_id,omitempty"`
	TopicID           string `json:"topic_id,omitempty"`
	ScopeObjectType   string `json:"scope_object_type"`
	ScopeObjectID     string `json:"scope_object_id"`
	ParseID           string `json:"parse_id,omitempty"`
	ChunkNo           int    `json:"chunk_no,omitempty"`
	SourceFingerprint string `json:"source_fingerprint,omitempty"`
	Revision          string `json:"revision,omitempty"`
	ContentHash       string `json:"content_hash,omitempty"`
	RendererVersion   int    `json:"renderer_version"`
	AllowedStartLine  int    `json:"allowed_start_line"`
	AllowedEndLine    int    `json:"allowed_end_line"`
	IssuedAt          int64  `json:"issued_at"`
	ExpiresAt         int64  `json:"expires_at"`
}

func contextV2TokenKey(secret, domain string) ([]byte, error) {
	secret = strings.TrimSpace(secret)
	if secret == "" {
		return nil, errors.New("context v2 token key is not configured")
	}
	sum := sha256.Sum256([]byte("codrive/context-v2/" + domain + "\x00" + secret))
	return sum[:], nil
}

func encodeContextV2Token(prefix string, payload any, key []byte) (string, error) {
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
	return prefix + base64.RawURLEncoding.EncodeToString(append(nonce, sealed...)), nil
}

func decodeContextV2Token(token, prefix string, key []byte, target any, now time.Time, invalid, expired error) error {
	if !strings.HasPrefix(token, prefix) {
		return invalid
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(token, prefix))
	if err != nil {
		return invalid
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return invalid
	}
	aead, err := cipher.NewGCM(block)
	if err != nil || len(raw) <= aead.NonceSize() {
		return invalid
	}
	body, err := aead.Open(nil, raw[:aead.NonceSize()], raw[aead.NonceSize():], []byte(prefix))
	if err != nil {
		return invalid
	}
	decoder := json.NewDecoder(strings.NewReader(string(body)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return invalid
	}
	var envelope struct {
		ExpiresAt int64 `json:"expires_at"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil || envelope.ExpiresAt <= 0 {
		return invalid
	}
	if !now.Before(time.Unix(envelope.ExpiresAt, 0)) {
		return expired
	}
	return nil
}

func contextV2SHA256(value string) string {
	sum := sha256.Sum256([]byte(value))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}
