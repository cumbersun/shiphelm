package handler

import (
	"context"
	"encoding/json"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/gatewaydevice"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGatewayEnvironmentConfigContract(t *testing.T) {
	for _, backend := range []string{"http://127.0.0.1:9580", "http://gate-aicp.test.halftrust.xyz", "http://gate-codriver-pre.fulltrust.link", "http://gate-codriver.fulltrust.link"} {
		env := gatewayEnvironmentConfig(config.GatewayConf{ConversationBackendURL: backend})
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
	for _, backend := range []string{"http://127.0.0.1:9580", "http://gate-codriver-pre.fulltrust.link", "http://gate-codriver.fulltrust.link", "https://pre.example"} {
		ctx := &svc.ServiceContext{GatewayDevices: service, Config: config.Config{Gateway: config.GatewayConf{ConversationBackendURL: backend}}}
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
