package handler

import (
	"context"
	"encoding/json"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/gatewaydevice"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"github.com/zeromicro/go-zero/core/conf"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGatewayEnvironmentConfigContract(t *testing.T) {
	for _, backend := range []string{"http://127.0.0.1:9580", "https://backend.example"} {
		env := gatewayEnvironmentConfig(config.GatewayConf{ConversationBackendURL: backend, Environments: []protocol.GatewayEnvironment{{ID: "test", Name: "Test", BackendURL: backend, Origins: []string{"https://web.example"}}}})
		if env == nil || env.BackendURL != backend {
			t.Fatal(env)
		}
		body, err := json.Marshal(types.GatewayConfigData{Environment: env})
		if err != nil || !strings.Contains(string(body), `"environment":{`) || !strings.Contains(string(body), `"backend_url":"`+backend+`"`) {
			t.Fatal(string(body), err)
		}
	}
	if gatewayEnvironmentConfig(config.GatewayConf{ConversationBackendURL: "https://pre.example"}) != nil {
		t.Fatal("unknown target allowed")
	}
	if gatewayEnvironmentConfig(config.GatewayConf{ConversationBackendURL: "http://127.0.0.1:9580", BindConfigFile: "dev.yaml"}) != nil {
		t.Fatal("developer process allowed")
	}
}

func TestEnvironmentTokenDoesNotIssueForUnsupportedTarget(t *testing.T) {
	service, _ := gatewaydevice.NewService("test-secret", installTokenMemoryStore{}, installDeviceRepository{})
	for _, backend := range []string{"http://127.0.0.1:9580", "https://pre.example"} {
		ctx := &svc.ServiceContext{GatewayDevices: service, Config: config.Config{Gateway: config.GatewayConf{ConversationBackendURL: backend, Environments: []protocol.GatewayEnvironment{{ID: "test", Name: "Test", BackendURL: "http://127.0.0.1:9580", Origins: []string{"https://web.example"}}}}}}
		req := httptest.NewRequest(http.MethodPost, "/api/execution/local-gateway/install-token?switch_environment=1", nil)
		req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
		w := httptest.NewRecorder()
		PostLocalGatewayInstallTokenHandler(ctx)(w, req)
		if backend == "https://pre.example" {
			if w.Code != 409 {
				t.Fatal(w.Code, w.Body.String())
			}
			continue
		}
		var body struct {
			Data map[string]string `json:"data"`
		}
		json.Unmarshal(w.Body.Bytes(), &body)
		if w.Code != 200 || body.Data["backend_url"] != backend || body.Data["install_token"] == "" {
			t.Fatal(w.Code, w.Body.String())
		}
		if _, ok := body.Data["gateway_id"]; !ok {
			t.Fatal("missing binding snapshot")
		}
	}
}

func TestGatewayEnvironmentConfigLoadsYAML(t *testing.T) {
	var cfg config.GatewayConf
	raw := []byte("ConversationBackendURL: https://backend.example.com\nEnvironments:\n  - id: production\n    name: Production\n    backend_url: https://backend.example.com\n    origins:\n      - https://app.example.com\n")
	if err := conf.LoadFromYamlBytes(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	if gatewayEnvironmentConfig(cfg) == nil {
		t.Fatalf("%+v", cfg.Environments)
	}
}
