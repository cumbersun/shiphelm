package larkabee

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"gateai_aicp/apps/backend/internal/model"

	lark "github.com/larksuite/oapi-sdk-go/v3"
)

type fakeLarkUserProfileLookup struct {
	profile LarkUserProfile
	err     error
}

func (f *fakeLarkUserProfileLookup) GetUserProfile(context.Context, string) (LarkUserProfile, error) {
	return f.profile, f.err
}

type fakeAICPUserKeyFinder struct {
	keys  []string
	users []*model.Users
	err   error
}

func (f *fakeAICPUserKeyFinder) FindByUserKeys(_ context.Context, keys []string) ([]*model.Users, error) {
	f.keys = append([]string(nil), keys...)
	return f.users, f.err
}

func TestUserIdentityResolverMapsEmailLocalPartToExactUserKey(t *testing.T) {
	profiles := &fakeLarkUserProfileLookup{profile: LarkUserProfile{
		Email: "Rock-Codrive@gate.com",
		Name:  "Rock",
	}}
	users := &fakeAICPUserKeyFinder{users: []*model.Users{
		{Id: "wrong-name", UserKey: "another", Username: "Rock-Codrive"},
		{Id: "user-1", UserKey: "rock-codrive", Username: "Rock"},
	}}
	resolver := NewUserIdentityResolver(profiles, users)

	identity, err := resolver.Resolve(context.Background(), "ou_lark")
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if !reflect.DeepEqual(users.keys, []string{"rock-codrive"}) {
		t.Fatalf("FindByUserKeys() keys = %#v", users.keys)
	}
	if identity.UserID != "user-1" || identity.UserName != "Rock" {
		t.Fatalf("Resolve() identity = %+v", identity)
	}
}

func TestUserIdentityResolverRejectsMissingEmailOrUser(t *testing.T) {
	tests := []struct {
		name    string
		profile LarkUserProfile
		users   []*model.Users
	}{
		{name: "missing email", profile: LarkUserProfile{Name: "Rock"}},
		{name: "missing user", profile: LarkUserProfile{Email: "unknown@gate.com"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resolver := NewUserIdentityResolver(
				&fakeLarkUserProfileLookup{profile: tt.profile},
				&fakeAICPUserKeyFinder{users: tt.users},
			)
			if _, err := resolver.Resolve(context.Background(), "ou_lark"); err == nil {
				t.Fatal("Resolve() error = nil, want identity mapping error")
			}
		})
	}
}

func TestUserIdentityResolverPreservesLookupFailure(t *testing.T) {
	want := errors.New("lark unavailable")
	resolver := NewUserIdentityResolver(
		&fakeLarkUserProfileLookup{err: want},
		&fakeAICPUserKeyFinder{},
	)
	_, err := resolver.Resolve(context.Background(), "ou_lark")
	if !errors.Is(err, want) {
		t.Fatalf("Resolve() error = %v, want %v", err, want)
	}
}

func TestSDKLarkUserProfileLookupReadsEmailByOpenID(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/open-apis/auth/v3/tenant_access_token/internal":
			fmt.Fprint(w, `{"code":0,"msg":"success","tenant_access_token":"tenant-token","expire":7200}`)
		case "/open-apis/contact/v3/users/ou_lark":
			if got := r.URL.Query().Get("user_id_type"); got != "open_id" {
				t.Fatalf("user_id_type = %q", got)
			}
			if got := r.Header.Get("Authorization"); got != "Bearer tenant-token" {
				t.Fatalf("Authorization = %q", got)
			}
			fmt.Fprint(w, `{"code":0,"msg":"success","data":{"user":{"email":"Rock-Codrive@gate.com","name":"Rock"}}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := lark.NewClient("cli_local", "secret-local",
		lark.WithOpenBaseUrl(server.URL),
		lark.WithHttpClient(server.Client()),
	)
	lookup := NewSDKLarkUserProfileLookup(client)
	profile, err := lookup.GetUserProfile(context.Background(), "ou_lark")
	if err != nil {
		t.Fatalf("GetUserProfile() error = %v", err)
	}
	if profile.Email != "Rock-Codrive@gate.com" || profile.Name != "Rock" {
		t.Fatalf("GetUserProfile() = %+v", profile)
	}
}
