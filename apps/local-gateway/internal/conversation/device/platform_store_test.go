package device

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWindowsCredentialStoreDPAPIRoundTripScopeAndRedaction(t *testing.T) {
	ctx := context.Background()
	storeDir := filepath.Join(t.TempDir(), "win-creds")

	// Deterministic reversible test cipher bound to entropy to test DPAPI contract on any OS.
	xorCipher := func(data, entropy []byte) []byte {
		out := make([]byte, len(data))
		for i := range data {
			out[i] = data[i] ^ entropy[i%len(entropy)] ^ 0x5A
		}
		return out
	}
	protect := func(plaintext, entropy []byte) ([]byte, error) {
		return append([]byte("DPAPIv1:"), xorCipher(plaintext, entropy)...), nil
	}
	unprotect := func(ciphertext, entropy []byte) ([]byte, error) {
		if !bytes.HasPrefix(ciphertext, []byte("DPAPIv1:")) {
			return nil, errors.New("bad dpapi header")
		}
		return xorCipher(bytes.TrimPrefix(ciphertext, []byte("DPAPIv1:")), entropy), nil
	}

	store := &WindowsCredentialStore{
		BackendURL: "https://shiphelm.example",
		StoreDir:   storeDir,
		protect:    protect,
		unprotect:  unprotect,
		checkPath:  func(string) error { return nil },
	}

	creds := Credentials{
		BackendURL:  "https://shiphelm.example",
		UserID:      "user-win",
		GatewayID:   "gw-win-1",
		DeviceToken: "win-secret-token-555",
	}
	if err := store.Save(ctx, creds); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	// Verify ciphertext on disk does not contain plaintext token.
	entries, err := os.ReadDir(storeDir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected 1 dpapi file, got %d err=%v", len(entries), err)
	}
	rawDisk, err := os.ReadFile(filepath.Join(storeDir, entries[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawDisk), creds.DeviceToken) {
		t.Fatal("plaintext device token persisted on disk in Windows DPAPI store")
	}

	got, err := store.Load(ctx)
	if err != nil || got != creds {
		t.Fatalf("Load failed: got=%+v err=%v", got, err)
	}

	// Different backend scope must not read or decrypt this entry.
	other := &WindowsCredentialStore{
		BackendURL: "https://other.example",
		StoreDir:   storeDir,
		protect:    protect,
		unprotect:  unprotect,
		checkPath:  func(string) error { return nil },
	}
	if _, err := other.Load(ctx); !errors.Is(err, ErrCredentialsNotFound) {
		t.Fatalf("expected ErrCredentialsNotFound for other backend, got %v", err)
	}

	// Forget removes the DPAPI blob cleanly.
	if err := store.Forget(ctx); err != nil {
		t.Fatalf("Forget failed: %v", err)
	}
	if _, err := store.Load(ctx); !errors.Is(err, ErrCredentialsNotFound) {
		t.Fatalf("expected ErrCredentialsNotFound after Forget, got %v", err)
	}
}

func TestBindReportsTargetPlatformAndRejectsUnsupported(t *testing.T) {
	for _, platform := range []string{"linux", "windows"} {
		store := &memoryStore{}
		var sentPlatform string
		client := BindClient{
			Platform: platform,
			Store:    store,
			HTTP: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				var body map[string]string
				_ = json.NewDecoder(req.Body).Decode(&body)
				sentPlatform = body["platform"]
				return &http.Response{
					StatusCode: http.StatusCreated,
					Body:       io.NopCloser(strings.NewReader(`{"data":{"gateway_id":"gw-1","device_token":"tok-1"}}`)),
					Header:     http.Header{},
				}, nil
			})},
		}
		if _, err := client.Bind(context.Background(), "https://backend.example", "once", "dev-host", "amd64"); err != nil {
			t.Fatalf("Bind(%s) failed: %v", platform, err)
		}
		if sentPlatform != platform {
			t.Fatalf("sent platform=%q want=%q", sentPlatform, platform)
		}
	}

	// Unsupported platform must fail before issuing any HTTP request.
	called := false
	client := BindClient{
		Platform: "freebsd",
		Store:    &memoryStore{},
		HTTP: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			called = true
			return nil, errors.New("should not be called")
		})},
	}
	if _, err := client.Bind(context.Background(), "https://backend.example", "once", "dev-host", "amd64"); err == nil {
		t.Fatal("expected error for unsupported platform")
	}
	if called {
		t.Fatal("HTTP request was sent for unsupported platform")
	}
}
