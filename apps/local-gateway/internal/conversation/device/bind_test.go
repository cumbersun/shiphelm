/**
 * @file apps/local-gateway/internal/conversation/device/bind_test.go
 * @module local-gateway/conversation/device
 * @description 验证绑定只向固定内部端点发送一次性 Token，且长期 token 只交给 CredentialStore。
 * @owner Snow-Web3-BE
 */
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

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type memoryStore struct{ saved Credentials }

func (m *memoryStore) Save(_ context.Context, value Credentials) error { m.saved = value; return nil }
func (m *memoryStore) Load(context.Context) (Credentials, error)       { return m.saved, nil }

func TestBindPersistsReturnedDeviceCredentials(t *testing.T) {
	store := &memoryStore{}
	client := BindClient{HTTP: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/internal/v1/local-gateways/bind" {
			t.Fatalf("path=%s", req.URL.Path)
		}
		body, _ := io.ReadAll(req.Body)
		if !strings.Contains(string(body), `"install_token":"once"`) {
			t.Fatalf("body=%s", body)
		}
		return &http.Response{StatusCode: 201, Body: io.NopCloser(strings.NewReader(`{"data":{"gateway_id":"gateway-1","device_token":"secret"}}`)), Header: http.Header{}}, nil
	})}, Store: store}
	credentials, err := client.Bind(context.Background(), "https://backend.example/api?legacy=1", "once", "My Mac", "arm64")
	if err != nil || credentials.DeviceToken != "secret" || store.saved.DeviceToken != "secret" {
		t.Fatalf("credentials=%+v saved=%+v err=%v", credentials, store.saved, err)
	}
}

func TestRebindSendsProofOnlyToOriginalBackend(t *testing.T) {
	for _, destination := range []string{"https://original.example", "https://other.example"} {
		var saved Credentials
		_ = json.Unmarshal([]byte(`{"gateway_id":"old","device_token":"old-secret","backend_url":"https://original.example"}`), &saved)
		store := &memoryStore{saved: saved}
		client := BindClient{Store: store, HTTP: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			var body map[string]string
			_ = json.NewDecoder(req.Body).Decode(&body)
			if (body["previous_device_token"] == "old-secret") != (destination == "https://original.example") {
				t.Error("binding proof missing or leaked across environments")
			}
			return &http.Response{StatusCode: 201, Body: io.NopCloser(strings.NewReader(`{"data":{"gateway_id":"old","device_token":"new-secret"}}`)), Header: http.Header{}}, nil
		})}}
		if _, err := client.Bind(context.Background(), destination, "once", "Mac", "arm64"); err != nil {
			t.Fatal(err)
		}
		data, _ := json.Marshal(store.saved)
		var fields map[string]string
		_ = json.Unmarshal(data, &fields)
		if fields["backend_url"] != destination {
			t.Error("credential backend scope not saved")
		}
	}
}

func TestLegacyRebindScopesProofAndFailurePreservesKeychain(t *testing.T) {
	for _, prior := range []string{"https://original.example", "https://other.example", ""} {
		old := Credentials{GatewayID: "old", DeviceToken: "old-secret"}
		store := &memoryStore{saved: old}
		client := BindClient{PreviousBackendURL: prior, Store: store, HTTP: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			var body map[string]string
			_ = json.NewDecoder(req.Body).Decode(&body)
			if (body["previous_device_token"] == "old-secret") != (prior == "https://original.example") {
				t.Error("legacy proof sent to wrong environment")
			}
			return &http.Response{StatusCode: 409, Body: io.NopCloser(strings.NewReader(`{"data":{"error_code":"gateway_rebind_proof_invalid"}}`)), Header: http.Header{}}, nil
		})}}
		if _, err := client.Bind(context.Background(), "https://original.example", "once", "Mac", "arm64"); err == nil || !strings.Contains(err.Error(), "原绑定凭据") {
			t.Fatal("missing actionable rebind failure")
		}
		if store.saved != old {
			t.Fatal("failed binding replaced credentials")
		}
	}
}

func TestEnvironmentBindingReplacesMissingOrMismatchedCredentials(t *testing.T) {
	for _, existing := range []string{"", "old-device", "platform-device"} {
		t.Run(existing, func(t *testing.T) {
			backend := "http://127.0.0.1:9580"
			store := &memoryStore{saved: Credentials{BackendURL: backend, GatewayID: existing, DeviceToken: "old-token"}}
			expected := "platform-device"
			client := BindClient{ExpectedGatewayID: &expected, Store: store, HTTP: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				var body map[string]string
				if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				if (body["previous_device_token"] != "") != (existing == expected) {
					t.Fatalf("unexpected old proof for device %q", existing)
				}
				if body["install_token"] != "once" {
					t.Fatal("missing current account authorization")
				}
				return &http.Response{StatusCode: 201, Body: io.NopCloser(strings.NewReader(`{"data":{"gateway_id":"new-device","device_token":"new-token","user_id":"owner"}}`))}, nil
			})}}
			if _, err := client.Bind(context.Background(), backend, "once", "Mac", "arm64"); err != nil {
				t.Fatal(err)
			}
			if store.saved.GatewayID != "new-device" || store.saved.DeviceToken != "new-token" || store.saved.BackendURL != backend {
				t.Fatal("target credentials not replaced")
			}
		})
	}
}

type environmentErrorStore struct {
	loadErr, saveErr error
	saves            int
}

func (s *environmentErrorStore) Load(context.Context) (Credentials, error) {
	return Credentials{}, s.loadErr
}
func (s *environmentErrorStore) Save(context.Context, Credentials) error { s.saves++; return s.saveErr }

func TestEnvironmentBindingMissingReadAndWriteFailures(t *testing.T) {
	for _, scenario := range []string{"missing", "denied", "save-failed", "bind-failed"} {
		t.Run(scenario, func(t *testing.T) {
			store := &environmentErrorStore{loadErr: ErrCredentialsNotFound}
			if scenario == "denied" {
				store.loadErr = errors.New("keychain denied")
			}
			if scenario == "save-failed" {
				store.saveErr = errors.New("keychain write failed")
			}
			calls := 0
			expected := "platform-device"
			client := BindClient{ExpectedGatewayID: &expected, Store: store, HTTP: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				calls++
				var body map[string]string
				json.NewDecoder(req.Body).Decode(&body)
				if body["previous_device_token"] != "" {
					t.Fatal("sent missing credentials")
				}
				status := 201
				if scenario == "bind-failed" {
					status = 500
				}
				return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(`{"data":{"gateway_id":"new-device","device_token":"new-token"}}`))}, nil
			})}}
			_, err := client.Bind(context.Background(), "http://127.0.0.1:9580", "once", "Mac", "arm64")
			if (err != nil) != (scenario != "missing") {
				t.Fatalf("unexpected result: %v", err)
			}
			if scenario == "denied" && calls != 0 {
				t.Fatal("read error initiated rebinding")
			}
			if (scenario == "denied" || scenario == "bind-failed") && store.saves != 0 {
				t.Fatal("saved credentials after failure")
			}
		})
	}
}
