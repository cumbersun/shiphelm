package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/svc"
)

func TestGetInternalGatewayConfigHandlerDoesNotRequireUser(t *testing.T) {
	const installCommand = "nohup /bin/bash -c 'echo install' > /tmp/gateway.log 2>&1 < /dev/null &"
	svcCtx := svc.NewServiceContext(config.Config{
		Gateway: config.GatewayConf{
			CliInfoConf:      config.CliInfoConf{LatestVersion: "0.4.3", FatalVersion: "0.4.2"},
			InstallCommand:   installCommand,
			UninstallCommand: "curl -fsSL https://example.com/uninstall.sh | bash",
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/internal/v1/gateway/config", nil)
	rec := httptest.NewRecorder()

	GetInternalGatewayConfigHandler(svcCtx).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d, body=%s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Code int `json:"code"`
		Data struct {
			LatestVersion    string `json:"latest_version"`
			FatalVersion     string `json:"fatal_version"`
			GatewayURL       string `json:"gateway_url"`
			InstallCommand   string `json:"install_command"`
			UninstallCommand string `json:"uninstall_command"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if resp.Code != http.StatusOK {
		t.Fatalf("expected envelope code 200, got %d", resp.Code)
	}
	if resp.Data.FatalVersion != "0.4.2" {
		t.Fatalf("target fatal_version missing: %s", rec.Body.String())
	}
	if resp.Data.LatestVersion != "0.4.3" {
		t.Fatal("installation target version missing")
	}
	if resp.Data.GatewayURL != "http://127.0.0.1:18082" {
		t.Fatalf("gateway_url = %q, want default local gateway URL", resp.Data.GatewayURL)
	}
	if resp.Data.InstallCommand == "" || resp.Data.UninstallCommand == "" {
		t.Fatalf("expected install/uninstall commands, got %#v", resp.Data)
	}
	if resp.Data.InstallCommand != installCommand {
		t.Fatalf("configured installation command was rewritten: %q", resp.Data.InstallCommand)
	}
}

func TestGatewayInstallationReadsHotUpdatedConfig(t *testing.T) {
	ctx := &svc.ServiceContext{}
	handler := GetInternalGatewayConfigHandler(ctx)
	for _, command := range []string{"nohup first-command &", "nohup updated-command &"} {
		ctx.SetLiveConfig(&config.Config{Gateway: config.GatewayConf{InstallCommand: command, StartCommand: command, CliInfoConf: config.CliInfoConf{LatestVersion: command}}})
		rec := httptest.NewRecorder()
		handler(rec, httptest.NewRequest(http.MethodGet, "/internal/v1/gateway/config", nil))
		var response struct {
			Data struct {
				InstallCommand string `json:"install_command"`
				StartCommand   string `json:"start_command"`
				LatestVersion  string `json:"latest_version"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		if rec.Code != http.StatusOK || response.Data.InstallCommand != command || response.Data.StartCommand != command || response.Data.LatestVersion != command {
			t.Fatalf("live configuration not used: %s", rec.Body.String())
		}
	}
}
