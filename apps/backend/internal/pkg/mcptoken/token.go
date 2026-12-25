package mcptoken

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

const (
	// TokenPrefix identifies ShipHelm personal MCP tokens and distinguishes them
	// from Web sessions, Gateway device tokens, and legacy amcp_ API credentials.
	TokenPrefix = "shmcp"

	StatusActive  = "active"
	StatusRevoked = "revoked"

	DefaultExpiryDays = 90
	MinExpiryDays     = 1
	MaxExpiryDays     = 365
	MaxNameLength     = 64
	MaxActivePerUser  = 20

	secretRandomBytes = 24
	secretHexLength   = secretRandomBytes * 2
)

var (
	ErrInvalidName       = errors.New("invalid mcp token name")
	ErrInvalidSpaceScope = errors.New("invalid mcp token space scope")
	ErrInvalidExpiryDays = errors.New("invalid mcp token expiry days")

	redactPattern = regexp.MustCompile(`shmcp_[A-Za-z0-9_-]+`)
)

// Generate creates a brand-new opaque personal MCP token bound to tokenID.
// The plaintext token must only be returned once to the caller and never stored or logged.
func Generate(tokenID string) (plaintext, displayPrefix, tokenHash string, err error) {
	canonicalID, err := canonicalUUID(tokenID)
	if err != nil {
		return "", "", "", err
	}
	randomBytes := make([]byte, secretRandomBytes)
	if _, err := rand.Read(randomBytes); err != nil {
		return "", "", "", fmt.Errorf("generate mcp token randomness: %w", err)
	}
	compactID := strings.ReplaceAll(canonicalID, "-", "")
	plaintext = fmt.Sprintf("%s_%s_%s", TokenPrefix, compactID, hex.EncodeToString(randomBytes))
	// Display prefix only reveals token type and the first 8 hex chars of the public UUID,
	// never exposing any random secret bytes.
	displayPrefix = fmt.Sprintf("%s_%s...", TokenPrefix, compactID[:8])
	tokenHash = Hash(plaintext)
	return plaintext, displayPrefix, tokenHash, nil
}

// Hash returns the lowercase hex-encoded SHA-256 digest of a personal MCP token.
func Hash(plaintext string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(plaintext)))
	return hex.EncodeToString(sum[:])
}

// VerifyHash compares storedHash against candidate plaintext in constant time.
func VerifyHash(storedHash, candidate string) bool {
	expected := strings.ToLower(strings.TrimSpace(storedHash))
	if len(expected) != sha256.Size*2 {
		return false
	}
	actual := Hash(candidate)
	return subtle.ConstantTimeCompare([]byte(expected), []byte(actual)) == 1
}

// HasPrefix reports whether raw starts with the personal MCP token prefix.
func HasPrefix(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	return strings.HasPrefix(trimmed, TokenPrefix+"_")
}

// ParseTokenID validates the token envelope and extracts its canonical UUID.
// Returns an empty string if the token is malformed.
func ParseTokenID(raw string) string {
	parts := strings.Split(strings.TrimSpace(raw), "_")
	if len(parts) != 3 || parts[0] != TokenPrefix {
		return ""
	}
	if len(parts[1]) != 32 || len(parts[2]) != secretHexLength {
		return ""
	}
	if _, err := hex.DecodeString(parts[2]); err != nil {
		return ""
	}
	id, err := canonicalUUID(parts[1])
	if err != nil {
		return ""
	}
	return id
}

// Redact replaces any raw shmcp_ token substrings with a safe placeholder.
func Redact(text string) string {
	if text == "" || !strings.Contains(text, TokenPrefix+"_") {
		return text
	}
	return redactPattern.ReplaceAllString(text, "[redacted-mcp-token]")
}

// ValidateName checks that the token display name is non-empty, <= 64 runes,
// and contains no control characters.
func ValidateName(name string) (string, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return "", fmt.Errorf("%w: name is required", ErrInvalidName)
	}
	if utf8.RuneCountInString(trimmed) > MaxNameLength {
		return "", fmt.Errorf("%w: name must not exceed %d characters", ErrInvalidName, MaxNameLength)
	}
	for _, r := range trimmed {
		if unicode.IsControl(r) {
			return "", fmt.Errorf("%w: name must not contain control characters", ErrInvalidName)
		}
	}
	return trimmed, nil
}

// NormalizeSpaceIDs trims, deduplicates, and sorts optional space restrictions.
func NormalizeSpaceIDs(spaceIDs []string) ([]string, error) {
	if len(spaceIDs) == 0 {
		return []string{}, nil
	}
	seen := make(map[string]struct{}, len(spaceIDs))
	out := make([]string, 0, len(spaceIDs))
	for _, raw := range spaceIDs {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return nil, fmt.Errorf("%w: space_ids must not contain empty values", ErrInvalidSpaceScope)
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	sort.Strings(out)
	return out, nil
}

// ResolveExpiresAt computes the expiration timestamp from expiresInDays.
// Zero defaults to DefaultExpiryDays (90 days).
func ResolveExpiresAt(now time.Time, expiresInDays int) (*time.Time, error) {
	days := expiresInDays
	if days == 0 {
		days = DefaultExpiryDays
	}
	if days < MinExpiryDays || days > MaxExpiryDays {
		return nil, fmt.Errorf("%w: expires_in_days must be between %d and %d", ErrInvalidExpiryDays, MinExpiryDays, MaxExpiryDays)
	}
	exp := now.UTC().AddDate(0, 0, days)
	return &exp, nil
}

func canonicalUUID(raw string) (string, error) {
	parsed, err := uuid.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("invalid token id: %w", err)
	}
	return parsed.String(), nil
}
