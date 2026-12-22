package maintenance

import (
	"encoding/json"
	"gateai_aicp/apps/local-gateway/pkg/version"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEnvironmentEndpointAuthorizesOnlyMappedTarget(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	calls := 0
	h := NewEnvironmentHandler("http://gate-aicp.test.halftrust.xyz", func(r Request) (*Job, error) {
		calls++
		if r.Origin != "http://localhost:5173" {
			t.Fatal(r.Origin)
		}
		return &Job{Status: "running"}, nil
	})
	get := httptest.NewRequest("GET", "http://127.0.0.1/api/gateway/environment", nil)
	get.Header.Set("Origin", "http://localhost:5173")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, get)
	var result struct {
		Data struct {
			Version string `json:"gateway_version"`
			Nonce   string `json:"nonce"`
			Backend string `json:"backend_url"`
		} `json:"data"`
	}
	json.Unmarshal(w.Body.Bytes(), &result)
	if result.Data.Version != version.LocalVersion() {
		t.Fatalf("running version missing: %s", w.Body.String())
	}
	if w.Code != 200 || result.Data.Nonce == "" || result.Data.Backend != "http://gate-aicp.test.halftrust.xyz" {
		t.Fatal(w.Body.String())
	}
	for _, tc := range []struct {
		origin, backend, action, nonce string
		code                           int
	}{
		{"http://localhost:5173", "http://127.0.0.1:9580", "switch_environment", result.Data.Nonce, 200},
		{"https://evil.test", "http://127.0.0.1:9580", "switch_environment", result.Data.Nonce, 403},
		{"http://localhost:5173", "http://gate-aicp.test.halftrust.xyz", "switch_environment", result.Data.Nonce, 403},
		{"http://localhost:5173", "http://127.0.0.1:9580", "stop", result.Data.Nonce, 403},
		{"http://localhost:5173", "http://127.0.0.1:9580", "switch_environment", "bad", 403},
	} {
		r := httptest.NewRequest("POST", "http://127.0.0.1/api/gateway/environment", strings.NewReader(`{"action":"`+tc.action+`","backend":"`+tc.backend+`","token":"secret"}`))
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("Authorization", "Bearer "+tc.nonce)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.code {
			t.Fatalf("%+v: %d %s", tc, w.Code, w.Body.String())
		}
	}
	if calls != 1 {
		t.Fatal(calls)
	}
}

func TestEnvironmentUpgradeIsNotSupported(t *testing.T) {
	calls := 0
	h := NewEnvironmentHandler("http://gate-aicp.test.halftrust.xyz", func(req Request) (*Job, error) {
		calls++
		if req.Token != "" || req.Action != "update_environment" || req.Origin != "http://localhost:5173" {
			t.Fatal(req.Action)
		}
		return &Job{Status: "running"}, nil
	})
	r := httptest.NewRequest("GET", "http://127.0.0.1/api/gateway/environment", nil)
	r.Header.Set("Origin", "http://localhost:5173")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var info struct {
		Data struct {
			Nonce        string   `json:"nonce"`
			Capabilities []string `json:"capabilities"`
		} `json:"data"`
	}
	json.Unmarshal(w.Body.Bytes(), &info)
	for _, capability := range info.Data.Capabilities {
		if capability == "update_environment" {
			t.Fatal("removed update capability is still advertised")
		}
	}
	for _, tc := range []struct {
		backend, token string
		code           int
	}{
		{"http://127.0.0.1:9580", "", 403},
		{"http://gate-aicp.test.halftrust.xyz", "", 403},
		{"http://127.0.0.1:9580", "must-not-bind", 403},
	} {
		r := httptest.NewRequest("POST", "http://127.0.0.1/api/gateway/environment", strings.NewReader(`{"action":"update_environment","backend":"`+tc.backend+`","token":"`+tc.token+`"}`))
		r.Header.Set("Origin", "http://localhost:5173")
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+info.Data.Nonce)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.code {
			t.Fatal(tc, w.Code, w.Body.String())
		}
	}
	if calls != 0 {
		t.Fatal(calls)
	}
}

func TestReleaseEnvironmentDiscoveryAndSwitch(t *testing.T) {
	for _, tc := range []struct{ name, origin, backend, other string }{
		{"pre", "https://gate-codriver-pre.gatexsecurity.com", "http://gate-codriver-pre.fulltrust.link", "http://gate-codriver.fulltrust.link"},
		{"prod", "https://gate-codriver.gatexsecurity.com", "http://gate-codriver.fulltrust.link", "http://gate-codriver-pre.fulltrust.link"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			h := NewEnvironmentHandler("http://gate-aicp.test.halftrust.xyz", func(r Request) (*Job, error) {
				calls++
				if r.Backend != tc.backend || r.Origin != tc.origin {
					t.Fatalf("unexpected switch: %+v", r)
				}
				return &Job{Status: "running"}, nil
			})
			get := httptest.NewRequest("GET", "http://127.0.0.1/api/gateway/environment", nil)
			get.Header.Set("Origin", tc.origin)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, get)
			var info struct {
				Data struct {
					Nonce  string `json:"nonce"`
					Target struct {
						Backend string `json:"backend_url"`
					} `json:"target"`
				} `json:"data"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &info); err != nil {
				t.Fatal(err)
			}
			if w.Code != 200 || info.Data.Nonce == "" || info.Data.Target.Backend != tc.backend || w.Header().Get("Access-Control-Allow-Origin") != tc.origin {
				t.Fatal(w.Code, w.Body.String())
			}
			for _, attempt := range []struct {
				origin, backend string
				code            int
			}{
				{tc.origin, tc.backend, 200}, {tc.origin, tc.other, 403}, {tc.origin + ".evil.example", tc.backend, 403},
			} {
				r := httptest.NewRequest("POST", "http://127.0.0.1/api/gateway/environment", strings.NewReader(`{"action":"switch_environment","backend":"`+attempt.backend+`","token":"test-token"}`))
				r.Header.Set("Origin", attempt.origin)
				r.Header.Set("Authorization", "Bearer "+info.Data.Nonce)
				r.Header.Set("Content-Type", "application/json")
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				if w.Code != attempt.code {
					t.Fatal(attempt, w.Code, w.Body.String())
				}
			}
			if calls != 1 {
				t.Fatal(calls)
			}
		})
	}
}
