package browserws

import (
	"context"
	"encoding/json"
	"errors"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"net/http/httptest"
	"testing"
)

func TestCapabilityRefreshHTTP(t *testing.T) {
	h := NewFiles(nil, []string{"http://localhost:5173"}, "")
	calls := 0
	h.RefreshCapabilities = func(context.Context, string) ([]protocol.ProviderCapability, error) {
		calls++
		return []protocol.ProviderCapability{{Provider: "codex", Installed: true, Available: calls == 2}}, nil
	}
	for _, tc := range []struct {
		method, origin string
		status         int
	}{{"GET", "http://localhost:5173", 405}, {"POST", "https://evil.example", 403}, {"POST", "http://localhost:5173", 200}, {"POST", "http://localhost:5173", 200}} {
		r := httptest.NewRequest(tc.method, "/api/execution/v1/capabilities/refresh", nil)
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("Origin", tc.origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("status=%d body=%s", w.Code, w.Body)
		}
		if tc.status == 200 {
			var result struct {
				Data struct {
					Providers []protocol.ProviderCapability `json:"provider_capabilities"`
				}
			}
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if len(result.Data.Providers) != 1 || result.Data.Providers[0].Available != (calls == 2) {
				t.Fatalf("stale response: %s", w.Body)
			}
		}
	}
	if calls != 2 {
		t.Fatalf("calls=%d", calls)
	}
	h.RefreshCapabilities = func(context.Context, string) ([]protocol.ProviderCapability, error) {
		return nil, errors.New("offline")
	}
	r := httptest.NewRequest("POST", "/api/execution/v1/capabilities/refresh", nil)
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("Origin", "http://localhost:5173")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 503 {
		t.Fatalf("status=%d", w.Code)
	}
}

func TestScopedCapabilityRefreshHTTP(t *testing.T) {
	h := NewFiles(nil, []string{"http://localhost:5173"}, "")
	for _, tc := range []struct {
		path   string
		status int
	}{
		{"/capabilities/claude/refresh", 503},
		{"/capabilities/unknown/refresh", 400},
	} {
		r := httptest.NewRequest("POST", "/api/execution/v1"+tc.path, nil)
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("Origin", "http://localhost:5173")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("%s: got %d want %d", tc.path, w.Code, tc.status)
		}
	}
}

func TestScopedCapabilityRefreshPassesProvider(t *testing.T) {
	h := NewFiles(nil, []string{"http://localhost:5173"}, "")
	var targets []string
	h.RefreshCapabilities = func(_ context.Context, target string) ([]protocol.ProviderCapability, error) {
		targets = append(targets, target)
		return []protocol.ProviderCapability{{Provider: target}}, nil
	}
	for _, target := range []string{"claude", "cursor", "codex"} {
		r := httptest.NewRequest("POST", "/api/execution/v1/capabilities/"+target+"/refresh", nil)
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("Origin", "http://localhost:5173")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 || targets[len(targets)-1] != target {
			t.Fatalf("wrong target: %v, %s", targets, w.Body)
		}
	}
}

func TestCLIStatusSkipsCapabilityRefresh(t *testing.T) {
	h := NewFiles(nil, []string{"http://localhost:5173"}, "")
	h.RefreshCapabilities = func(context.Context, string) ([]protocol.ProviderCapability, error) {
		t.Fatal("unexpected full probe")
		return nil, nil
	}
	h.CLIStatus = func(_ context.Context, id string) (protocol.ProviderCapability, error) {
		return protocol.ProviderCapability{Provider: id, Installed: true}, nil
	}
	r := httptest.NewRequest("GET", "/api/execution/v1/cli-status/codex", nil)
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("Origin", "http://localhost:5173")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var response struct{ Data protocol.ProviderCapability }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil || response.Data.Provider != "codex" || !response.Data.Installed {
		t.Fatal(w.Code, w.Body.String())
	}
}
