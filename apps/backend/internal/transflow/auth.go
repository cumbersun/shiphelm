package transflow

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"strings"
)

func ValidateInboundTokens(tokens []string) error {
	seen := map[string]struct{}{}
	for _, token := range tokens {
		token = strings.TrimSpace(token)
		if token == "" {
			continue
		}
		if _, duplicated := seen[token]; duplicated {
			return errors.New("Transflow inbound callback tokens must be distinct")
		}
		seen[token] = struct{}{}
	}
	if len(seen) == 0 || len(seen) > 2 {
		return errors.New("Transflow inbound callback tokens must contain current and optional previous token")
	}
	return nil
}

// TokenSet stores only token digests and intentionally caps rotation at the
// current and previous token.
type TokenSet struct {
	digests [][sha256.Size]byte
}

func NewTokenSet(tokens []string) TokenSet {
	digests := make([][sha256.Size]byte, 0, 2)
	for _, token := range tokens {
		token = strings.TrimSpace(token)
		if token == "" {
			continue
		}
		digests = append(digests, sha256.Sum256([]byte(token)))
		if len(digests) == 2 {
			break
		}
	}
	return TokenSet{digests: digests}
}

func (s TokenSet) Authenticate(authorization string) bool {
	const prefix = "Bearer "
	if !strings.HasPrefix(authorization, prefix) || len(s.digests) == 0 {
		return false
	}
	token := strings.TrimSpace(strings.TrimPrefix(authorization, prefix))
	if token == "" {
		return false
	}
	digest := sha256.Sum256([]byte(token))
	matched := 0
	for _, candidate := range s.digests {
		matched |= subtle.ConstantTimeCompare(digest[:], candidate[:])
	}
	return matched == 1
}
