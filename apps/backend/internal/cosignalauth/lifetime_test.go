package cosignalauth

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestGrantLifetime(t *testing.T) {
	for _, ttl := range []int64{0, 60} {
		t.Run(time.Duration(ttl).String(), func(t *testing.T) {
			s := testService(t)
			if ttl > 0 {
				s.SessionTTLSeconds = ttl
			}
			if s.SessionTTLSeconds != ttl {
				t.Fatalf("default lifetime=%d, want %d", s.SessionTTLSeconds, ttl)
			}
			now := time.Now()
			s.Now = func() time.Time { return now }
			ctx := context.Background()
			v := strings.Repeat("v", 43)
			pending, err := s.Begin(ctx, "u", AuthorizeRequest{ClientID: s.Client.ID, RedirectURI: s.Client.RedirectURI, State: strings.Repeat("s", 32), Challenge: hash(v), ChallengeMethod: "S256", Scope: "openid"})
			if err != nil {
				t.Fatal(err)
			}
			redirect, err := s.Consent(ctx, "u", pending.RequestID, true)
			if err != nil {
				t.Fatal(err)
			}
			token, err := s.Exchange(ctx, s.Client.ID, codeFromRedirect(t, redirect), v, s.Client.RedirectURI)
			if err != nil {
				t.Fatal(err)
			}
			if ttl > 0 && token.ExpiresIn != 60 {
				t.Fatal(token.ExpiresIn)
			}
			deadline := token.RefreshExpiresAt
			now = now.Add(30 * time.Second)
			token, err = s.Refresh(ctx, s.Client.ID, token.RefreshToken)
			if err != nil {
				t.Fatal(err)
			}
			if !deadline.Equal(token.RefreshExpiresAt) {
				t.Fatal("deadline extended")
			}
			now = now.Add(365 * 24 * time.Hour)
			token, err = s.Refresh(ctx, s.Client.ID, token.RefreshToken)
			if ttl == 0 && err != nil {
				t.Fatal(err)
			}
			if ttl > 0 && err == nil {
				t.Fatal("expired refresh accepted")
			}
			if ttl == 0 {
				_ = s.Revoke(ctx, token.RefreshToken)
				if _, err = s.Refresh(ctx, s.Client.ID, token.RefreshToken); err == nil {
					t.Fatal("revoked unlimited grant")
				}
			}
		})
	}
}
