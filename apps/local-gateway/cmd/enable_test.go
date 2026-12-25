package cmd

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"

	"gateai_aicp/apps/local-gateway/internal/config"
)

func configureToggleTest(t *testing.T, serverURL string, secret string) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	u, err := url.Parse(serverURL)
	if err != nil {
		t.Fatal(err)
	}
	host, port, err := net.SplitHostPort(u.Host)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := strconv.Atoi(port)
	cfg := config.Default()
	cfg.Host = host
	cfg.Port = p
	cfg.BackendURL = "http://127.0.0.1:9580"
	root := filepath.Join(homeDir(), ".shiphelm-gateway")
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "config.json")
	data, _ := json.Marshal(cfg)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	previous := cfgPath
	cfgPath = path
	t.Cleanup(func() { cfgPath = previous })
	secretPath := filepath.Join(root, "bridge-token")
	if secret != "" {
		if err := os.WriteFile(secretPath, []byte(secret), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return secretPath
}

func TestToggleAgentUsesExistingLocalCredential(t *testing.T) {
	calls := atomic.Int32{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/api/gateway/enable" || r.Method != "PUT" || r.Header.Get("Authorization") != "Bearer test-bridge" || r.Header.Get("Origin") != "" {
			t.Errorf("toggle request omitted native capability or changed protocol")
			w.WriteHeader(403)
			return
		}
		var body struct {
			Enabled bool `json:"enabled"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": map[string]bool{"enabled": body.Enabled}})
	}))
	defer server.Close()
	secretPath := configureToggleTest(t, server.URL, "test-bridge")
	for _, enabled := range []bool{true, false} {
		if err := runToggleAgent(&bytes.Buffer{}, enabled); err != nil {
			t.Error(err)
		}
	}
	if calls.Load() != 2 {
		t.Fatal("enable/disable did not both execute")
	}
	data, err := os.ReadFile(secretPath)
	if err != nil || string(data) != "test-bridge" {
		t.Fatal("CLI rotated existing secret")
	}
}

func TestToggleAgentMissingCredentialDoesNotSendOrCreate(t *testing.T) {
	calls := atomic.Int32{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.Write([]byte(`{"code":200}`)) }))
	defer server.Close()
	secretPath := configureToggleTest(t, server.URL, "")
	if err := runToggleAgent(&bytes.Buffer{}, true); err == nil {
		t.Error("missing credential accepted")
	}
	if calls.Load() != 0 {
		t.Error("request sent without local credential")
	}
	if _, err := os.Stat(secretPath); !os.IsNotExist(err) {
		t.Error("CLI created or rotated service secret")
	}
}

func TestToggleAgentDoesNotFollowRedirectOrProxy(t *testing.T) {
	for _, useProxy := range []bool{false, true} {
		t.Run(strconv.FormatBool(useProxy), func(t *testing.T) {
			leaks := atomic.Int32{}
			external := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { leaks.Add(1); w.Write([]byte(`{"code":200}`)) }))
			defer external.Close()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !useProxy {
					w.Header().Set("Location", external.URL)
					w.WriteHeader(http.StatusTemporaryRedirect)
					return
				}
				w.Write([]byte(`{"code":200}`))
			}))
			defer server.Close()
			configureToggleTest(t, server.URL, "test-bridge")
			if useProxy {
				proxyURL, _ := url.Parse(external.URL)
				previous := http.DefaultTransport
				http.DefaultTransport = &http.Transport{Proxy: func(*http.Request) (*url.URL, error) { return proxyURL, nil }}
				t.Cleanup(func() {
					http.DefaultTransport.(*http.Transport).CloseIdleConnections()
					http.DefaultTransport = previous
				})
			}
			err := runToggleAgent(&bytes.Buffer{}, true)
			if !useProxy && err == nil {
				t.Error("redirect reported success")
			}
			if useProxy && err != nil {
				t.Error(err)
			}
			if leaks.Load() != 0 {
				t.Fatal("native request followed redirect or proxy")
			}
		})
	}
}
