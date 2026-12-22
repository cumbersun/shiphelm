package nexus

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/zeromicro/go-zero/core/logx"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestFetchPersonalMCPConfig(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusCreated} {
		for _, wrapped := range []bool{false, true} {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.URL.Path != "/api/developer/api-credentials/mcp-config/signed-token" {
					t.Error("wrong endpoint")
				}
				var body map[string]string
				json.NewDecoder(r.Body).Decode(&body)
				if body["token"] != "signed-fixture" {
					t.Error("wrong token")
				}
				data := map[string]any{"mcpServers": map[string]any{"nexus": map[string]any{"url": "https://test.example/mcp", "headers": map[string]string{"x-api-key": "key-fixture"}, "auth": map[string]string{"token": "personal-fixture"}}}}
				if wrapped {
					data = map[string]any{"data": data}
				}
				w.WriteHeader(status)
				json.NewEncoder(w).Encode(data)
			}))
			cfg, err := FetchPersonalMCPConfig(context.Background(), s.Client(), s.URL, "signed-fixture")
			s.Close()
			if err != nil {
				t.Fatal(err)
			}
			if cfg.URL != "https://test.example/mcp" || cfg.Headers["Authorization"] != "Bearer personal-fixture" || cfg.Headers["x-api-key"] != "key-fixture" {
				t.Fatal("credential mapping failed")
			}
		}
	}
}

func TestFetchPersonalMCPConfigRedactsFailure(t *testing.T) {
	for _, status := range []int{200, 201, 401, 500} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(status); w.Write([]byte("secret fixture")) }))
		_, err := FetchPersonalMCPConfig(context.Background(), s.Client(), s.URL, "signed-fixture")
		s.Close()
		if err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatal("unsafe failure")
		}
	}
}

func TestFetchPersonalMCPConfigLogsSafeUpstreamFailure(t *testing.T) {
	var logs bytes.Buffer
	logx.SetWriter(logx.NewWriter(&logs))
	defer logx.SetWriter(logx.NewWriter(os.Stderr))
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"code":"credential_issue_forbidden","message":"secret-response"}`))
	}))
	defer s.Close()
	_, err := FetchPersonalMCPConfig(context.Background(), s.Client(), s.URL, "secret-token")
	if err == nil {
		t.Fatal("expected failure")
	}
	output := logs.String()
	for _, want := range []string{"[nexus-mcp]", "stage=exchange", "upstream_status=401", "duration_ms=", "Nexus MCP request rejected"} {
		if !strings.Contains(output, want) {
			t.Errorf("missing %q in logs: %s", want, output)
		}
	}
	for _, secret := range []string{"secret-token", "secret-response"} {
		if strings.Contains(output, secret) {
			t.Fatal("credentials leaked into logs")
		}
	}
}
