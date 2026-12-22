/**
 * @file apps/backend/internal/handler/gateway_device_handler_test.go
 * @module backend/gateway-device-http
 * @description TDD 验证安装命令使用真实 CLI 名称和显式配置的 Backend Inner 根地址。
 * @owner Snow-Web3-BE
 */
package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/gatewaydevice"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/core/conf"
)

type installTokenMemoryStore struct{}

func TestBindingCommandReadsHotUpdatedConfig(t *testing.T) {
	service, err := gatewaydevice.NewService("test-secret", installTokenMemoryStore{}, installDeviceRepository{})
	if err != nil {
		t.Fatal(err)
	}
	ctx := &svc.ServiceContext{GatewayDevices: service}
	handler := PostLocalGatewayInstallTokenHandler(ctx)
	for _, host := range []string{"first.example.com", "updated.example.com"} {
		ctx.SetLiveConfig(&config.Config{Gateway: config.GatewayConf{
			ConversationBackendURL:     "https://" + host,
			AllowedOrigins:             []string{"https://web." + host},
			ConversationAllowedOrigins: []string{"https://conversation." + host},
			BindExecutable:             "/tools/" + host + "/gateway",
			BindConfigFile:             "/tools/" + host + "/gateway.yaml",
		}})
		req := httptest.NewRequest(http.MethodPost, "/api/execution/local-gateway/install-token", nil)
		req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
		rec := httptest.NewRecorder()
		handler(rec, req)
		var response struct {
			Data map[string]string `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		if rec.Code != http.StatusOK {
			t.Fatalf("status=%d", rec.Code)
		}
		for _, expected := range []string{
			"'/tools/" + host + "/gateway' service bind",
			"--backend-url 'https://" + host + "'",
			" -f '/tools/" + host + "/gateway.yaml'",
		} {
			if !strings.Contains(response.Data["install_command"], expected) {
				t.Errorf("missing live configuration %s", expected)
			}
		}
		if strings.Contains(response.Data["install_command"], "--allowed-origins") || strings.Contains(response.Data["install_command"], "--conversation-allowed-origins") {
			t.Fatal("binding command must use installed origins")
		}
	}
}

func (installTokenMemoryStore) Put(context.Context, string, string, int) error { return nil }
func (installTokenMemoryStore) Consume(context.Context, string) (string, error) {
	return "", gatewaydevice.ErrInstallTokenUsed
}

type installDeviceRepository struct{}

type rebindTokenStore struct{ installTokenMemoryStore }

func (rebindTokenStore) Consume(context.Context, string) (string, error) { return "owner", nil }

type rebindDeviceRepository struct {
	installDeviceRepository
	proof string
}

func (r *rebindDeviceRepository) Bind(_ context.Context, _ string, input gatewaydevice.BindInput, _ []byte) (gatewaydevice.Device, error) {
	r.proof = input.PreviousDeviceToken
	return gatewaydevice.Device{}, gatewaydevice.ErrRebindProofInvalid
}
func TestBindHTTPForwardsProofAndReportsConflict(t *testing.T) {
	repo := &rebindDeviceRepository{}
	service, _ := gatewaydevice.NewService("test-secret", rebindTokenStore{}, repo)
	token, _ := service.IssueInstallToken(context.Background(), "owner")
	body, _ := json.Marshal(map[string]string{"install_token": token, "platform": "darwin", "arch": "arm64", "previous_device_token": "old-proof"})
	req := httptest.NewRequest(http.MethodPost, "/internal/v1/local-gateways/bind", strings.NewReader(string(body)))
	rec := httptest.NewRecorder()
	PostLocalGatewayBindHandler(&svc.ServiceContext{GatewayDevices: service})(rec, req)
	if repo.proof != "old-proof" || rec.Code != 409 || !strings.Contains(rec.Body.String(), "gateway_rebind_proof_invalid") {
		t.Fatalf("binding contract failed: %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "old-proof") {
		t.Fatal("proof leaked")
	}
}

func (installDeviceRepository) Bind(context.Context, string, gatewaydevice.BindInput, []byte) (gatewaydevice.Device, error) {
	return gatewaydevice.Device{}, nil
}
func (installDeviceRepository) Authenticate(context.Context, string) (gatewaydevice.Device, error) {
	return gatewaydevice.Device{}, nil
}
func (installDeviceRepository) Status(context.Context, string) (gatewaydevice.Status, error) {
	return gatewaydevice.Status{}, nil
}

func TestInstallTokenCommandUsesGatewayBinaryAndConfiguredInnerBackendURL(t *testing.T) {
	service, err := gatewaydevice.NewService("test-secret", installTokenMemoryStore{}, installDeviceRepository{})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "http://backend.internal/api/execution/local-gateway/install-token", nil)
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Header.Set("X-Forwarded-Host", "aicp.example.com")
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
	rec := httptest.NewRecorder()

	PostLocalGatewayInstallTokenHandler(&svc.ServiceContext{
		Config:         config.Config{Gateway: config.GatewayConf{ConversationBackendURL: "http://127.0.0.1:9580/", ConversationAllowedOrigins: []string{"http://localhost:5173"}}},
		GatewayDevices: service,
	})(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var response struct {
		Data map[string]string `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Data["backend_url"] != "http://127.0.0.1:9580" {
		t.Fatal("structured binding environment missing")
	}
	command := response.Data["install_command"]
	if strings.Contains(command, "origins") {
		t.Fatal("binding should use installed origins, not command parameters")
	}
	if strings.Contains(command, " -f ") {
		t.Fatal("installed binding must not include a development config file")
	}
	if !strings.HasPrefix(command, "codriver-gateway service bind ") || !strings.Contains(command, "--backend-url 'http://127.0.0.1:9580'") {
		t.Fatalf("install_command=%q", command)
	}
}

func TestInstallTokenRejectsMissingConversationBackendURL(t *testing.T) {
	service, err := gatewaydevice.NewService("test-secret", installTokenMemoryStore{}, installDeviceRepository{})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "http://outer.example.com/api/execution/local-gateway/install-token", nil)
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
	rec := httptest.NewRecorder()

	PostLocalGatewayInstallTokenHandler(&svc.ServiceContext{GatewayDevices: service})(rec, req)
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "gateway_backend_url_unconfigured") {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestInstallTokenUsesConfiguredBindingExecutable(t *testing.T) {
	service, _ := gatewaydevice.NewService("test-secret", installTokenMemoryStore{}, installDeviceRepository{})
	for _, executable := range []string{"/tmp/codriver-gateway-local", "/tmp/my gateway's binary"} {
		var cfg config.Config
		// Decode the public configuration so this test also catches ignored fields.
		raw, _ := json.Marshal(map[string]any{"Gateway": map[string]any{"BindExecutable": executable, "ConversationBackendURL": "http://127.0.0.1:9580", "ConversationAllowedOrigins": []string{"http://localhost:5173"}}})
		if err := json.Unmarshal(raw, &cfg); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/execution/local-gateway/install-token", nil)
		req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
		rec := httptest.NewRecorder()
		PostLocalGatewayInstallTokenHandler(&svc.ServiceContext{Config: cfg, GatewayDevices: service})(rec, req)
		var response struct {
			Data map[string]string `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(response.Data["install_command"], shellQuote(executable)+" service bind ") {
			t.Fatal("configured binding executable was not used or safely quoted")
		}
	}
}

func TestInstallTokenUsesConfiguredBindingFile(t *testing.T) {
	service, _ := gatewaydevice.NewService("test-secret", installTokenMemoryStore{}, installDeviceRepository{})
	for _, path := range []string{"apps/local-gateway/etc/gateway-local.yaml", "/tmp/dev team's/gateway.yaml"} {
		var cfg config.Config
		raw, _ := json.Marshal(map[string]any{"Gateway": map[string]any{
			"BindExecutable":         "/tmp/codriver-gateway-local",
			"BindConfigFile":         path,
			"ConversationBackendURL": "http://127.0.0.1:9580",
		}})
		if err := json.Unmarshal(raw, &cfg); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/execution/local-gateway/install-token", nil)
		req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
		rec := httptest.NewRecorder()
		PostLocalGatewayInstallTokenHandler(&svc.ServiceContext{Config: cfg, GatewayDevices: service})(rec, req)
		var response struct {
			Data map[string]string `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		command := response.Data["install_command"]
		if rec.Code != http.StatusOK || !strings.HasSuffix(command, " -f "+shellQuote(path)) {
			t.Fatal("binding command must append the safely quoted config file")
		}
		if strings.Contains(command, "origins") {
			t.Fatal("binding must keep origins in file")
		}
	}
}

func TestLocalBindingCommandUsesInstalledGateway(t *testing.T) {
	t.Setenv("INNER_PORT", "9580")
	var cfg struct{ Gateway config.GatewayConf }
	if err := conf.Load("../../etc/aicp-local.yaml", &cfg, conf.UseEnv()); err != nil {
		t.Fatal(err)
	}
	service, _ := gatewaydevice.NewService("test-secret", installTokenMemoryStore{}, installDeviceRepository{})
	req := httptest.NewRequest(http.MethodPost, "/api/execution/local-gateway/install-token", nil)
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
	rec := httptest.NewRecorder()
	PostLocalGatewayInstallTokenHandler(&svc.ServiceContext{Config: config.Config{Gateway: cfg.Gateway}, GatewayDevices: service})(rec, req)
	var response struct {
		Data map[string]string `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	want := "codriver-gateway service bind --backend-url 'http://127.0.0.1:9580' --bind-token " + shellQuote(response.Data["install_token"])
	if rec.Code != http.StatusOK || response.Data["install_token"] == "" || response.Data["install_command"] != want {
		t.Fatal("local onboarding must use the installed Gateway and its existing configuration, not a temporary development binary")
	}
}
