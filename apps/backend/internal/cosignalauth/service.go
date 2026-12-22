// Package cosignalauth implements persisted, PKCE-bound authorization for Cosignal.
// @owner Codrive
package cosignalauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"

	"gorm.io/gorm"
)

var ErrInvalidGrant = errors.New("invalid or expired authorization")
var proofPattern = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)

type Client struct{ ID, Name, RedirectURI, Issuer string }
type AuthorizeRequest struct {
	ClientID        string `json:"client_id"`
	RedirectURI     string `json:"redirect_uri"`
	State           string `json:"state"`
	Challenge       string `json:"code_challenge"`
	ChallengeMethod string `json:"code_challenge_method"`
	Scope           string `json:"scope"`
}
type Pending struct {
	RequestID  string `json:"request_id"`
	ClientName string `json:"client_name"`
	Scope      string `json:"scope"`
}
type Tokens struct {
	RefreshExpiresAt time.Time `json:"refresh_expires_at"`
	RefreshUnlimited bool      `json:"refresh_unlimited"`
	AccessToken      string    `json:"access_token"`
	RefreshToken     string    `json:"refresh_token"`
	TokenType        string    `json:"token_type"`
	ExpiresIn        int       `json:"expires_in"`
	Scope            string    `json:"scope"`
}
type Identity struct {
	Issuer string `json:"iss"`
	UserID string `json:"sub"`
	Scope  string `json:"scope"`
}

// Only hashes of bearer credentials are stored. Neither table stores enterprise SSO tokens.
type Authorization struct {
	ID                                                     string `gorm:"primaryKey;size:64"`
	UserID, ClientID, RedirectURI, State, Challenge, Scope string
	CodeHash                                               *string `gorm:"uniqueIndex;size:64"`
	ExpiresAt                                              time.Time
	Consented, Consumed                                    bool
}

func (Authorization) TableName() string { return "cosignal_authorizations" }

type Grant struct {
	RefreshUnlimited                  bool
	ID                                string `gorm:"primaryKey;size:64"`
	UserID, ClientID, Scope           string
	AccessHash                        string `gorm:"uniqueIndex;size:64"`
	RefreshHash                       string `gorm:"uniqueIndex;size:64"`
	AccessExpiresAt, RefreshExpiresAt time.Time
	Revoked                           bool
}

func (Grant) TableName() string { return "cosignal_grants" }

type Service struct {
	SessionTTLSeconds int64
	DB                *gorm.DB
	Client            Client
	Now               func() time.Time
}

func New(db *gorm.DB, client Client) *Service {
	return &Service{DB: db, Client: client, Now: time.Now, SessionTTLSeconds: 0}
}
func hash(v string) string {
	h := sha256.Sum256([]byte(v))
	return base64.RawURLEncoding.EncodeToString(h[:])
}
func secret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func (s *Service) Begin(ctx context.Context, userID string, req AuthorizeRequest) (Pending, error) {
	challenge, err := base64.RawURLEncoding.DecodeString(req.Challenge)
	if userID == "" || s.Client.ID == "" || req.ClientID != s.Client.ID || req.RedirectURI != s.Client.RedirectURI || req.ChallengeMethod != "S256" || err != nil || len(challenge) != 32 || len(req.State) < 16 || len(req.State) > 512 {
		return Pending{}, ErrInvalidGrant
	}
	scopes := strings.Fields(req.Scope)
	if len(scopes) == 0 {
		return Pending{}, ErrInvalidGrant
	}
	for _, scope := range scopes {
		if scope != "openid" && scope != "requirements:read" && scope != "workflow:write" {
			return Pending{}, ErrInvalidGrant
		}
	}
	token, err := secret()
	if err != nil {
		return Pending{}, err
	}
	a := Authorization{ID: hash(token), UserID: userID, ClientID: req.ClientID, RedirectURI: req.RedirectURI, State: req.State, Challenge: req.Challenge, Scope: strings.Join(scopes, " "), ExpiresAt: s.Now().Add(5 * time.Minute)}
	if err = s.DB.WithContext(ctx).Create(&a).Error; err != nil {
		return Pending{}, err
	}
	return Pending{token, s.Client.Name, a.Scope}, nil
}

func (s *Service) Consent(ctx context.Context, userID, requestID string, allow bool) (string, error) {
	var a Authorization
	db := s.DB.WithContext(ctx)
	if err := db.Where("id = ? AND user_id = ? AND consented = ? AND expires_at > ?", hash(requestID), userID, false, s.Now()).First(&a).Error; err != nil {
		return "", ErrInvalidGrant
	}
	u, err := url.Parse(a.RedirectURI)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("state", a.State)
	updates := map[string]interface{}{"consented": true, "consumed": !allow}
	if allow {
		code, err := secret()
		if err != nil {
			return "", err
		}
		updates["code_hash"] = hash(code)
		updates["expires_at"] = s.Now().Add(time.Minute)
		q.Set("code", code)
	} else {
		q.Set("error", "access_denied")
	}
	result := db.Model(&Authorization{}).Where("id = ? AND consented = ? AND expires_at > ?", a.ID, false, s.Now()).Updates(updates)
	if result.Error != nil {
		return "", result.Error
	}
	if result.RowsAffected != 1 {
		return "", ErrInvalidGrant
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func newTokens(scope string) (Tokens, error) {
	access, err := secret()
	if err != nil {
		return Tokens{}, err
	}
	refresh, err := secret()
	if err != nil {
		return Tokens{}, err
	}
	return Tokens{AccessToken: "csd_" + access, RefreshToken: "csr_" + refresh, TokenType: "Bearer", ExpiresIn: 900, Scope: scope}, nil
}
func (s *Service) Exchange(ctx context.Context, clientID, code, verifier, redirectURI string) (Tokens, error) {
	if clientID != s.Client.ID || !proofPattern.MatchString(verifier) || redirectURI != s.Client.RedirectURI {
		return Tokens{}, ErrInvalidGrant
	}
	var tokens Tokens
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var a Authorization
		if err := tx.Where("code_hash = ? AND client_id = ? AND redirect_uri = ? AND consented = ? AND consumed = ? AND expires_at > ?", hash(code), clientID, redirectURI, true, false, s.Now()).First(&a).Error; err != nil {
			return ErrInvalidGrant
		}
		if subtle.ConstantTimeCompare([]byte(hash(verifier)), []byte(a.Challenge)) != 1 {
			return ErrInvalidGrant
		}
		res := tx.Model(&Authorization{}).Where("id = ? AND consumed = ?", a.ID, false).Update("consumed", true)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrInvalidGrant
		}
		var err error
		tokens, err = newTokens(a.Scope)
		if err != nil {
			return err
		}
		id, err := secret()
		if err != nil {
			return err
		}
		if s.SessionTTLSeconds < 0 || s.SessionTTLSeconds > 9223372036 {
			return errors.New("invalid session lifetime")
		}
		tokens.RefreshUnlimited = s.SessionTTLSeconds == 0
		if !tokens.RefreshUnlimited {
			tokens.RefreshExpiresAt = s.Now().Add(time.Duration(s.SessionTTLSeconds) * time.Second)
		}
		s.capLifetime(&tokens)
		return tx.Create(&Grant{RefreshUnlimited: tokens.RefreshUnlimited, ID: id, UserID: a.UserID, ClientID: clientID, Scope: a.Scope, AccessHash: hash(tokens.AccessToken), RefreshHash: hash(tokens.RefreshToken), AccessExpiresAt: s.Now().Add(time.Duration(tokens.ExpiresIn) * time.Second), RefreshExpiresAt: tokens.RefreshExpiresAt}).Error
	})
	if err != nil {
		return Tokens{}, err
	}
	return tokens, nil
}
func (s *Service) Authenticate(ctx context.Context, accessToken, scope string) (Identity, error) {
	var g Grant
	if err := s.DB.WithContext(ctx).Where("access_hash = ? AND client_id = ? AND revoked = ? AND access_expires_at > ?", hash(accessToken), s.Client.ID, false, s.Now()).First(&g).Error; err != nil {
		return Identity{}, ErrInvalidGrant
	}
	if scope != "" && !strings.Contains(" "+g.Scope+" ", " "+scope+" ") {
		return Identity{}, ErrInvalidGrant
	}
	return Identity{s.Client.Issuer, g.UserID, g.Scope}, nil
}
func (s *Service) Refresh(ctx context.Context, clientID, refreshToken string) (Tokens, error) {
	if clientID != s.Client.ID {
		return Tokens{}, ErrInvalidGrant
	}
	var g Grant
	db := s.DB.WithContext(ctx)
	if err := db.Where("refresh_hash = ? AND client_id = ? AND revoked = ? AND (refresh_unlimited = true OR refresh_expires_at > ?)", hash(refreshToken), clientID, false, s.Now()).First(&g).Error; err != nil {
		return Tokens{}, ErrInvalidGrant
	}
	tokens, err := newTokens(g.Scope)
	if err != nil {
		return Tokens{}, err
	}
	tokens.RefreshExpiresAt = g.RefreshExpiresAt
	tokens.RefreshUnlimited = g.RefreshUnlimited
	s.capLifetime(&tokens)
	res := db.Model(&Grant{}).Where("id = ? AND refresh_hash = ? AND revoked = ? AND (refresh_unlimited = true OR refresh_expires_at > ?)", g.ID, hash(refreshToken), false, s.Now()).Updates(map[string]interface{}{"access_hash": hash(tokens.AccessToken), "refresh_hash": hash(tokens.RefreshToken), "access_expires_at": s.Now().Add(time.Duration(tokens.ExpiresIn) * time.Second)})
	if res.Error != nil {
		return Tokens{}, res.Error
	}
	if res.RowsAffected != 1 {
		return Tokens{}, ErrInvalidGrant
	}
	return tokens, nil
}
func (s *Service) Revoke(ctx context.Context, token string) error {
	return s.DB.WithContext(ctx).Model(&Grant{}).Where("client_id = ? AND (access_hash = ? OR refresh_hash = ?)", s.Client.ID, hash(token), hash(token)).Update("revoked", true).Error
}

func (s *Service) capLifetime(t *Tokens) {
	if !t.RefreshUnlimited {
		remaining := int(t.RefreshExpiresAt.Sub(s.Now()) / time.Second)
		if remaining < t.ExpiresIn {
			t.ExpiresIn = remaining
		}
	}
}
