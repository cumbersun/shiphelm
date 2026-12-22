package device

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

func TestForgetEnvironmentAndLegacy(t *testing.T) {
	for _, legacyURL := range []string{"https://local.example", "https://other.example", ""} {
		t.Run(legacyURL, func(t *testing.T) {
			entries, read := fakeKeychain()
			run := func(ctx context.Context, args ...string) ([]byte, error) {
				if args[0] != "delete-generic-password" {
					return read(ctx, args...)
				}
				account := args[4]
				if args[1] != "-s" || args[2] != keychainService || args[3] != "-a" || len(args) != 5 {
					t.Fatal("delete must target exact service and account")
				}
				if _, ok := entries[account]; !ok {
					return nil, ErrCredentialsNotFound
				}
				delete(entries, account)
				return nil, nil
			}
			ctx := context.Background()
			local := MacKeychain{BackendURL: "https://local.example/", run: run}
			other := MacKeychain{BackendURL: "https://other.example", run: run}
			for _, k := range []MacKeychain{local, other} {
				if err := k.Save(ctx, Credentials{BackendURL: k.BackendURL, GatewayID: "id", DeviceToken: "secret"}); err != nil {
					t.Fatal(err)
				}
			}
			if legacyURL != "" {
				entries["device"], _ = json.Marshal(Credentials{BackendURL: legacyURL, GatewayID: "old", DeviceToken: "old-secret"})
			}
			if err := local.Forget(ctx); err != nil {
				t.Fatal(err)
			}
			if _, err := local.Load(ctx); !errors.Is(err, ErrCredentialsNotFound) {
				t.Fatalf("credential resurrected: %v", err)
			}
			if _, err := other.Load(ctx); err != nil {
				t.Fatal("other environment changed", err)
			}
			if legacyURL == "https://other.example" && entries["device"] == nil {
				t.Fatal("foreign legacy removed")
			}
			if err := local.Forget(ctx); err != nil {
				t.Fatal("repeat must be idempotent", err)
			}
		})
	}
}

func TestForgetDeletionFailureAndRetry(t *testing.T) {
	entries, read := fakeKeychain()
	ctx := context.Background()
	fail := true
	k := MacKeychain{BackendURL: "https://local.example"}
	account, _ := k.account()
	k.run = func(ctx context.Context, args ...string) ([]byte, error) {
		if args[0] != "delete-generic-password" {
			return read(ctx, args...)
		}
		if args[4] == account && fail {
			return nil, errors.New("denied")
		}
		if entries[args[4]] == nil {
			return nil, ErrCredentialsNotFound
		}
		delete(entries, args[4])
		return nil, nil
	}
	cred := Credentials{BackendURL: k.BackendURL, GatewayID: "id", DeviceToken: "secret"}
	if err := k.Save(ctx, cred); err != nil {
		t.Fatal(err)
	}
	entries["device"], _ = json.Marshal(cred)
	if err := k.Forget(ctx); err == nil {
		t.Fatal("partial deletion reported success")
	}
	if entries[account] == nil || entries["device"] != nil {
		t.Fatal("unexpected partial deletion order")
	}
	fail = false
	if err := k.Forget(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := k.Load(ctx); !errors.Is(err, ErrCredentialsNotFound) {
		t.Fatal("retry did not clear credentials", err)
	}
}

func TestForgetFailsClosedBeforeDeleting(t *testing.T) {
	for _, data := range []string{"not-json", `{}`, `{"backend_url":"bad","gateway_id":"old","device_token":"secret"}`} {
		entries, read := fakeKeychain()
		entries["device"] = []byte(data)
		k := MacKeychain{BackendURL: "https://local.example", run: func(ctx context.Context, args ...string) ([]byte, error) {
			if args[0] == "delete-generic-password" {
				t.Fatal("ambiguous legacy deleted")
			}
			return read(ctx, args...)
		}}
		if err := k.Forget(context.Background()); err == nil {
			t.Fatal("ambiguous legacy accepted")
		}
	}
	k := MacKeychain{BackendURL: "https://local.example", run: func(_ context.Context, args ...string) ([]byte, error) {
		if args[0] == "delete-generic-password" {
			t.Fatal("denied read ignored")
		}
		return nil, errors.New("denied")
	}}
	if err := k.Forget(context.Background()); err == nil {
		t.Fatal("permission failure ignored")
	}
}
