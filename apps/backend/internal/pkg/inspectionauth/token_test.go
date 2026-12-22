package inspectionauth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

func TestGenerateTokenCanAuthenticateOnlyItsConfiguredIdentity(t *testing.T) {
	token, hash, err := GenerateToken()
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256([]byte(token))
	if hash != hex.EncodeToString(digest[:]) {
		t.Fatal("returned hash does not describe returned token")
	}
	credential := Credential{ID: "probe", UserID: "11111111-1111-4111-8111-111111111111", TokenHash: hash, Enabled: true}
	service := NewService(&memoryRepository{rows: []Credential{credential}}, &memoryCache{})
	got, err := service.Authenticate(context.Background(), token)
	if err != nil || got.UserID != credential.UserID {
		t.Fatal("credential did not resolve its stored user")
	}
	other, _, err := GenerateToken()
	if err != nil {
		t.Fatal(err)
	}
	if other == token {
		t.Fatal("tokens must be independently generated")
	}
	if _, err := service.Authenticate(context.Background(), other); err != ErrUnauthorized {
		t.Fatal("unconfigured token accepted")
	}
	if _, err := service.SetEnabled(context.Background(), "probe", false); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Authenticate(context.Background(), token); err != ErrUnauthorized {
		t.Fatal("disabled credential accepted")
	}
}
