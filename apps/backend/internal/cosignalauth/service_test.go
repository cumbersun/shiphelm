// Package cosignalauth tests the delegated authorization boundary used by Cosignal.
package cosignalauth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func codeFromRedirect(t *testing.T, redirect string) string {
	t.Helper()
	u, err := url.Parse(redirect)
	if err != nil {
		t.Fatal(err)
	}
	code := u.Query().Get("code")
	if code == "" {
		t.Fatal("missing authorization code")
	}
	return code
}

func testService(t *testing.T) *Service {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { sqlDB.Close() })
	if err = db.AutoMigrate(&Authorization{}, &Grant{}); err != nil {
		t.Fatal(err)
	}
	return New(db, Client{ID: "cosignal", Name: "Cosignal", RedirectURI: "http://127.0.0.1:43189/oauth/callback", Issuer: "https://codrive.example"})
}

func TestBrowserAuthorizationRequiresPKCEAndSingleUseCode(t *testing.T) {
	s := testService(t)
	ctx := context.Background()
	verifier := strings.Repeat("v", 43)
	sum := sha256.Sum256([]byte(verifier))
	req := AuthorizeRequest{ClientID: "cosignal", RedirectURI: s.Client.RedirectURI, State: strings.Repeat("s", 32), Challenge: base64.RawURLEncoding.EncodeToString(sum[:]), ChallengeMethod: "S256", Scope: "openid requirements:read workflow:write"}
	pending, err := s.Begin(ctx, "user-1", req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Consent(ctx, "user-2", pending.RequestID, true); err == nil {
		t.Fatal("another user consented")
	}
	redirect, err := s.Consent(ctx, "user-1", pending.RequestID, true)
	if err != nil {
		t.Fatal(err)
	}
	code := codeFromRedirect(t, redirect)
	if _, err = s.Exchange(ctx, "cosignal", code, "wrong", req.RedirectURI); err == nil {
		t.Fatal("invalid PKCE accepted")
	}
	tokens, err := s.Exchange(ctx, "cosignal", code, verifier, req.RedirectURI)
	if err != nil {
		t.Fatal(err)
	}
	identity, err := s.Authenticate(ctx, tokens.AccessToken, "requirements:read")
	if err != nil || identity.UserID != "user-1" {
		t.Fatalf("identity=%+v err=%v", identity, err)
	}
	if _, err = s.Exchange(ctx, "cosignal", code, verifier, req.RedirectURI); err == nil {
		t.Fatal("code replay accepted")
	}
	if err = s.Revoke(ctx, tokens.RefreshToken); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Authenticate(ctx, tokens.AccessToken, "openid"); err == nil {
		t.Fatal("revoked access accepted")
	}
}

func TestAuthorizationRejectsUnregisteredRedirectAndCancellation(t *testing.T) {
	s := testService(t)
	ctx := context.Background()
	req := AuthorizeRequest{ClientID: "cosignal", RedirectURI: "http://evil.example/callback", State: strings.Repeat("s", 32), Challenge: strings.Repeat("A", 43), ChallengeMethod: "S256", Scope: "openid"}
	if _, err := s.Begin(ctx, "user-1", req); err == nil {
		t.Fatal("unregistered redirect accepted")
	}
	req.RedirectURI = s.Client.RedirectURI
	p, err := s.Begin(ctx, "user-1", req)
	if err != nil {
		t.Fatal(err)
	}
	redirect, err := s.Consent(ctx, "user-1", p.RequestID, false)
	if err != nil || !strings.Contains(redirect, "error=access_denied") {
		t.Fatalf("%s %v", redirect, err)
	}
	if _, err = s.Consent(ctx, "user-1", p.RequestID, true); err == nil {
		t.Fatal("cancelled request revived")
	}
}

func TestRefreshRotatesTokenAndEnforcesExpiryAndScope(t *testing.T) {
	s := testService(t)
	s.SessionTTLSeconds = 30 * 24 * 60 * 60 // Explicit legacy cap; default grants are unlimited.
	ctx := context.Background()
	v := strings.Repeat("x", 43)
	h := sha256.Sum256([]byte(v))
	p, err := s.Begin(ctx, "user-1", AuthorizeRequest{ClientID: "cosignal", RedirectURI: s.Client.RedirectURI, State: strings.Repeat("s", 32), Challenge: base64.RawURLEncoding.EncodeToString(h[:]), ChallengeMethod: "S256", Scope: "openid"})
	if err != nil {
		t.Fatal(err)
	}
	u, _ := s.Consent(ctx, "user-1", p.RequestID, true)
	tok, err := s.Exchange(ctx, "cosignal", codeFromRedirect(t, u), v, s.Client.RedirectURI)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Authenticate(ctx, tok.AccessToken, "workflow:write"); err == nil {
		t.Fatal("scope escalation")
	}
	next, err := s.Refresh(ctx, "cosignal", tok.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Refresh(ctx, "cosignal", tok.RefreshToken); err == nil {
		t.Fatal("refresh replay")
	}
	s.Now = func() time.Time { return time.Now().Add(31 * 24 * time.Hour) }
	if _, err = s.Authenticate(ctx, next.AccessToken, "openid"); err == nil {
		t.Fatal("expired access accepted")
	}
	if _, err = s.Refresh(ctx, "cosignal", next.RefreshToken); err == nil {
		t.Fatal("expired refresh accepted")
	}
}
