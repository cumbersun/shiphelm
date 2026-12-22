package handler

import (
	"encoding/json"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/svc"
	"net/http/httptest"
	"testing"
)

func TestGatewayUpdateMetadataUsesStructuredDownloadDirectory(t *testing.T) {
	ctx := &svc.ServiceContext{Config: config.Config{Gateway: config.GatewayConf{S3Root: "https://release.test/prod/", CliInfoConf: config.CliInfoConf{LatestVersion: "0.5.0"}}}}
	w := httptest.NewRecorder()
	GetGatewayVersionLatestHandler(ctx)(w, httptest.NewRequest("GET", "/api/gateway/version/latest", nil))
	var body struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Data["download_dir"] != "https://release.test/prod/install" {
		t.Fatal(body.Data)
	}
	if body.Data["latest_version"] != "0.5.0" {
		t.Fatal(body.Data)
	}
}

func TestGatewayConfigUsesCommandsWithoutNativeInstaller(t *testing.T) {
	for _, url := range []string{"", "https://release.test/installer.zip"} {
		var gateway config.GatewayConf
		payload, _ := json.Marshal(map[string]string{"InstallerURL": url, "InstallCommand": "echo fixture"})
		if err := json.Unmarshal(payload, &gateway); err != nil {
			t.Fatal(err)
		}
		ctx := &svc.ServiceContext{Config: config.Config{Gateway: gateway}}
		w := httptest.NewRecorder()
		GetInternalGatewayConfigHandler(ctx)(w, httptest.NewRequest("GET", "/internal/v1/gateway/config", nil))
		var body struct {
			Data map[string]any `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if _, exists := body.Data["installer_url"]; exists {
			t.Fatal(body.Data)
		}
		if body.Data["install_command"] != "echo fixture" {
			t.Fatal("legacy installation lost")
		}
	}
}
