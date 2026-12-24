package auth

import (
	"errors"
	"strings"
	"sync"
	"unicode"

	"golang.org/x/crypto/bcrypt"
)

const (
	// MinLocalPasswordLength enforces a minimum length for local admin/account passwords.
	MinLocalPasswordLength = 12
	// MaxLocalPasswordBytes matches bcrypt's 72-byte input limit to avoid silent truncation.
	MaxLocalPasswordBytes = 72
	// MinLocalUsernameLength / MaxLocalUsernameLength bound normalized local usernames.
	MinLocalUsernameLength = 3
	MaxLocalUsernameLength = 64
	// DefaultBcryptCost uses bcrypt's standard secure work factor.
	DefaultBcryptCost = bcrypt.DefaultCost
)

var (
	ErrInvalidLocalUsername = errors.New("local username must be 3-64 characters using letters, digits, '.', '_', '@', or '-'")
	ErrWeakLocalPassword    = errors.New("local password must be 12-72 bytes, include at least two character classes (lowercase, uppercase, digit, symbol), and must not match the username")

	dummyHashOnce sync.Once
	dummyHash     []byte
)

// NormalizeLocalUsername trims spaces and lowercases a local login username.
func NormalizeLocalUsername(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

// ValidateLocalUsername validates and returns the normalized local username.
func ValidateLocalUsername(raw string) (string, error) {
	norm := NormalizeLocalUsername(raw)
	if len(norm) < MinLocalUsernameLength || len(norm) > MaxLocalUsernameLength {
		return "", ErrInvalidLocalUsername
	}
	for i := 0; i < len(norm); i++ {
		ch := norm[i]
		if (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '.' || ch == '_' || ch == '@' || ch == '-' {
			continue
		}
		return "", ErrInvalidLocalUsername
	}
	return norm, nil
}

// ValidateLocalPasswordStrength enforces minimum password strength without echoing the password.
func ValidateLocalPasswordStrength(password, username string) error {
	if strings.TrimSpace(password) == "" {
		return ErrWeakLocalPassword
	}
	if len(password) < MinLocalPasswordLength || len(password) > MaxLocalPasswordBytes {
		return ErrWeakLocalPassword
	}
	if normUser := NormalizeLocalUsername(username); normUser != "" && strings.EqualFold(strings.TrimSpace(password), normUser) {
		return ErrWeakLocalPassword
	}
	var hasLower, hasUpper, hasDigit, hasSymbol bool
	for _, r := range password {
		switch {
		case unicode.IsLower(r):
			hasLower = true
		case unicode.IsUpper(r):
			hasUpper = true
		case unicode.IsDigit(r):
			hasDigit = true
		case unicode.IsPunct(r) || unicode.IsSymbol(r):
			hasSymbol = true
		}
	}
	classes := 0
	for _, present := range []bool{hasLower, hasUpper, hasDigit, hasSymbol} {
		if present {
			classes++
		}
	}
	if classes < 2 {
		return ErrWeakLocalPassword
	}
	return nil
}

// HashPassword hashes a plaintext password with bcrypt using DefaultBcryptCost.
func HashPassword(password string) (string, error) {
	if password == "" || len(password) > MaxLocalPasswordBytes {
		return "", ErrWeakLocalPassword
	}
	hashed, err := bcrypt.GenerateFromPassword([]byte(password), DefaultBcryptCost)
	if err != nil {
		return "", errors.New("failed to hash password")
	}
	return string(hashed), nil
}

// VerifyPassword compares a bcrypt password hash against a plaintext candidate.
func VerifyPassword(hash, password string) bool {
	if hash == "" || password == "" || len(password) > MaxLocalPasswordBytes {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// VerifyDummyPassword performs a constant-work bcrypt comparison to reduce timing
// differences between unknown usernames and wrong passwords.
func VerifyDummyPassword(password string) {
	dummyHashOnce.Do(func() {
		h, err := bcrypt.GenerateFromPassword([]byte("shiphelm-dummy-timing-guard-v1"), DefaultBcryptCost)
		if err == nil {
			dummyHash = h
		}
	})
	if len(dummyHash) == 0 {
		return
	}
	candidate := password
	if len(candidate) > MaxLocalPasswordBytes {
		candidate = candidate[:MaxLocalPasswordBytes]
	}
	_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(candidate))
}
