package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/gatewaydevice"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"github.com/zeromicro/go-zero/core/logx"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestGatewayNexusUsesBoundIdentity(t *testing.T) {
	calls := 0
	h := gatewayNexusHandler(func(_ context.Context, token string) (gatewaydevice.Device, error) {
		if token != "device-fixture" {
			return gatewaydevice.Device{}, errors.New("bad")
		}
		return gatewaydevice.Device{UserID: "bound-user"}, nil
	}, func(_ context.Context, user string) (*protocol.NexusMCPConfig, error) {
		calls++
		if user != "bound-user" {
			t.Fatal("wrong identity")
		}
		return &protocol.NexusMCPConfig{URL: "https://nexus.example/mcp"}, nil
	})
	for _, token := range []string{"", "invalid", "device-fixture"} {
		req := httptest.NewRequest(http.MethodPost, "/internal/v1/local-gateways/nexus-config?user_id=other", nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h(w, req)
		want := 401
		if token == "device-fixture" {
			want = 200
		}
		if w.Code != want {
			t.Fatalf("status %d", w.Code)
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("credential caching allowed")
		}
	}
	if calls != 1 {
		t.Fatalf("calls %d", calls)
	}
}

func TestGatewayNexusFailureRedactsCredentials(t *testing.T) {
	var logs bytes.Buffer
	logx.SetWriter(logx.NewWriter(&logs))
	defer logx.SetWriter(logx.NewWriter(os.Stderr))
	h := gatewayNexusHandler(func(context.Context, string) (gatewaydevice.Device, error) {
		return gatewaydevice.Device{UserID: "bound"}, nil
	}, func(context.Context, string) (*protocol.NexusMCPConfig, error) {
		return nil, errors.New("secret fixture")
	})
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.Header.Set("Authorization", "Bearer fixture")
	w := httptest.NewRecorder()
	h(w, req)
	if !strings.Contains(logs.String(), "[nexus-mcp] stage=fetch status=503") || strings.Contains(logs.String(), "secret") {
		t.Fatal("missing safe failure log")
	}
	if w.Code != 503 || strings.Contains(w.Body.String(), "secret") {
		t.Fatal("unsafe failure")
	}
}

func TestGatewayNexusEnvironmentDoesNotContainCredentials(t *testing.T) {
	disabled := false
	for _, tc := range []struct {
		name     string
		conf     config.NexusConf
		url      string
		disabled bool
	}{
		{name: "current platform", conf: config.NexusConf{BaseURL: "https://test.example/", URL: "https://old.example", APIKey: "private"}, url: "https://test.example/mcp"},
		{name: "custom MCP endpoint", conf: config.NexusConf{BaseURL: "https://test.example", MCPURL: "https://mcp.example/custom"}, url: "https://mcp.example/custom"},
		{name: "legacy base", conf: config.NexusConf{URL: "https://legacy.example"}, url: "https://legacy.example/mcp"},
		{name: "disabled", conf: config.NexusConf{Enabled: &disabled}, disabled: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := gatewayNexusEnvironment(tc.conf)
			if err != nil {
				t.Fatal(err)
			}
			if result.URL != tc.url || len(result.Headers) != 0 {
				t.Fatal("incorrect environment metadata")
			}
			if tc.disabled && (result.Enabled == nil || *result.Enabled) {
				t.Fatal("disabled flag lost")
			}
		})
	}
	if _, err := gatewayNexusEnvironment(config.NexusConf{}); err == nil {
		t.Fatal("missing environment accepted")
	}
}

type nexusMetadataTokens struct {
	gatewaydevice.InstallTokenStore
}

type nexusMetadataDevices struct{ gatewaydevice.DeviceRepository }

func (nexusMetadataDevices) Authenticate(_ context.Context, token string) (gatewaydevice.Device, error) {
	if token != "fixture" {
		return gatewaydevice.Device{}, errors.New("invalid")
	}
	return gatewaydevice.Device{UserID: "bound"}, nil
}

func TestGatewayNexusMetadataHTTPContract(t *testing.T) {
	devices, err := gatewaydevice.NewService("fixture", nexusMetadataTokens{}, nexusMetadataDevices{})
	if err != nil {
		t.Fatal(err)
	}
	// No login signing configuration: GET must work without generating or exchanging a token.
	ctx := &svc.ServiceContext{Config: config.Config{Nexus: config.NexusConf{BaseURL: "https://test.example"}}, GatewayDevices: devices}
	h := GetLocalGatewayNexusConfigHandler(ctx)
	for _, token := range []string{"fixture", "invalid"} {
		r := httptest.NewRequest(http.MethodGet, "/internal/v1/local-gateways/nexus-config", nil)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		h(w, r)
		if token == "invalid" {
			if w.Code != 401 {
				t.Fatal("unauthenticated metadata")
			}
			continue
		}
		var result protocol.NexusMCPConfig
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.URL != "https://test.example/mcp" || len(result.Headers) != 0 {
			t.Fatalf("metadata contract failed: status %d", w.Code)
		}
	}
}
