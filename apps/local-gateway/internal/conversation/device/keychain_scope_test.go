package device

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func fakeKeychain() (map[string][]byte, func(context.Context, ...string) ([]byte, error)) {
	entries := map[string][]byte{}
	return entries, func(_ context.Context, args ...string) ([]byte, error) {
		account := ""
		value := ""
		for i := 0; i < len(args)-1; i++ {
			if args[i] == "-a" {
				account = args[i+1]
			}
			if args[i] == "-w" {
				value = args[i+1]
			}
		}
		if args[0] == "add-generic-password" {
			entries[account] = []byte(value)
			return nil, nil
		}
		if data, ok := entries[account]; ok {
			return data, nil
		}
		return nil, ErrCredentialsNotFound
	}
}

func TestEnvironmentRoundTripPreservesRebindProof(t *testing.T) {
	_, run := fakeKeychain()
	ctx := context.Background()
	for _, backend := range []string{"http://localhost:9580", "https://test.example", "http://localhost:9580/"} {
		keychain := MacKeychain{BackendURL: backend, run: run}
		client := BindClient{Store: keychain, HTTP: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			id := "test-id"
			token := "test-secret"
			if strings.HasPrefix(backend, "http://localhost") {
				id = "local-id"
				token = "local-secret"
			}
			if strings.HasSuffix(backend, "/") && body["previous_device_token"] != "local-secret" {
				t.Error("returning to local environment lost original device proof")
			}
			if backend == "https://test.example" && body["previous_device_token"] != "" {
				t.Error("cross-environment credential leak")
			}
			payload, _ := json.Marshal(map[string]any{"data": Credentials{UserID: "owner", GatewayID: id, DeviceToken: token}})
			return &http.Response{StatusCode: 201, Body: io.NopCloser(strings.NewReader(string(payload)))}, nil
		})}}
		if _, err := client.Bind(ctx, backend, "once", "Mac", "arm64"); err != nil {
			t.Fatal(err)
		}
	}
	for backend, id := range map[string]string{"http://localhost:9580": "local-id", "https://test.example": "test-id"} {
		got, err := (MacKeychain{BackendURL: backend, run: run}).Load(ctx)
		if err != nil || got.GatewayID != id {
			t.Fatal("environment identity overwritten", err)
		}
	}
}

func TestLegacyCredentialScopeAndFailClosed(t *testing.T) {
	for _, backend := range []string{"https://local.example", "https://other.example", ""} {
		entries, run := fakeKeychain()
		entries["device"], _ = json.Marshal(Credentials{BackendURL: backend, GatewayID: "legacy", DeviceToken: "secret"})
		store := MacKeychain{BackendURL: "https://local.example", run: run}
		got, err := store.Load(context.Background())
		switch backend {
		case "https://local.example":
			if err != nil || got.GatewayID != "legacy" {
				t.Fatal("matching legacy credential lost")
			}
			if err = store.Save(context.Background(), got); err != nil {
				t.Fatal(err)
			}
			if len(entries) != 2 {
				t.Fatal("must save scoped entry and retain legacy record")
			}
		case "https://other.example":
			if !errors.Is(err, ErrCredentialsNotFound) {
				t.Fatal("foreign legacy credentials used")
			}
		default:
			if err == nil || errors.Is(err, ErrCredentialsNotFound) {
				t.Fatal("unscoped legacy identity must require explicit recovery")
			}
		}
	}
	entries, run := fakeKeychain()
	store := MacKeychain{BackendURL: "https://local.example", run: run}
	if err := store.Save(context.Background(), Credentials{BackendURL: "https://other.example", GatewayID: "other", DeviceToken: "secret"}); err == nil || len(entries) != 0 {
		t.Fatal("saved credentials into wrong environment")
	}
	denied := MacKeychain{BackendURL: "https://local.example", run: func(context.Context, ...string) ([]byte, error) { return nil, errors.New("denied") }}
	if _, err := denied.Load(context.Background()); err == nil || errors.Is(err, ErrCredentialsNotFound) {
		t.Fatal("permission failure became new device binding")
	}
}

func TestScopedCredentialErrorsNeverFallBackOrOverwrite(t *testing.T) {
	entries, run := fakeKeychain()
	store := MacKeychain{BackendURL: "https://local.example", run: run}
	account, _ := store.account()
	entries["device"], _ = json.Marshal(Credentials{BackendURL: "https://local.example", GatewayID: "legacy", DeviceToken: "legacy-secret"})
	for _, data := range []string{`not-json`, `{}`, `{"backend_url":"https://other.example","gateway_id":"other","device_token":"secret"}`} {
		entries[account] = []byte(data)
		if _, err := store.Load(context.Background()); err == nil || errors.Is(err, ErrCredentialsNotFound) {
			t.Fatal("invalid scoped record must not fall back or create a new identity")
		}
	}
	delete(entries, account)
	client := BindClient{Store: store, HTTP: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 409, Body: io.NopCloser(strings.NewReader(`{}`))}, nil
	})}}
	before := string(entries["device"])
	if _, err := client.Bind(context.Background(), "https://local.example", "once", "Mac", "arm64"); err == nil {
		t.Fatal("failed bind accepted")
	}
	if len(entries) != 1 || string(entries["device"]) != before {
		t.Fatal("failed binding modified credential store")
	}
}
