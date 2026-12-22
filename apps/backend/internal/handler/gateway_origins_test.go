package handler

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/gatewaydevice"
	"gateai_aicp/apps/backend/internal/svc"
)

func TestGatewayOnlyInstallationCarriesEnvironmentOrigins(t *testing.T) {
	for _, origin := range []string{"http://localhost:5173", "https://test.example"} {
		t.Run(origin, func(t *testing.T) {
			var cfg config.Config
			b, _ := json.Marshal(map[string]interface{}{"Gateway": map[string]interface{}{
				"ConversationBackendURL": "http://127.0.0.1:9580",
				"AllowedOrigins":         []string{origin}, "ConversationAllowedOrigins": []string{origin},
				"InstallCommand": "./install.sh --backend-url {{.BackendURL}} --allowed-origins {{.AllowedOrigins}} --conversation-allowed-origins {{.ConversationAllowedOrigins}}",
			}})
			if err := json.Unmarshal(b, &cfg); err != nil {
				t.Fatal(err)
			}
			service, err := gatewaydevice.NewService("test-secret", installTokenMemoryStore{}, installDeviceRepository{})
			if err != nil {
				t.Fatal(err)
			}
			ctx := &svc.ServiceContext{Config: cfg, GatewayDevices: service}
			for _, bind := range []bool{false, true} {
				req := httptest.NewRequest("POST", "/", nil)
				req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
				rec := httptest.NewRecorder()
				if bind {
					PostLocalGatewayInstallTokenHandler(ctx)(rec, req)
				} else {
					GetInternalGatewayConfigHandler(ctx)(rec, req)
				}
				var response struct {
					Data map[string]string `json:"data"`
				}
				_ = json.Unmarshal(rec.Body.Bytes(), &response)
				command := response.Data["install_command"]
				wants := []string{"--backend-url 'http://127.0.0.1:9580'"}
				if !bind {
					wants = append(wants, "--allowed-origins '"+origin+"'", "--conversation-allowed-origins '"+origin+"'")
				} else if strings.Contains(command, "origins") {
					t.Fatal("binding overrides installed origins")
				}
				for _, want := range wants {
					if !strings.Contains(command, want) {
						t.Fatalf("bind=%v missing %s", bind, want)
					}
				}
				if bind && !strings.Contains(command, "--bind-token '") {
					t.Fatal("missing binding token")
				}
			}
		})
	}
}

func TestGatewayInstallationValidatesOriginsBindingUsesLocalConfig(t *testing.T) {
	for _, origins := range [][]string{nil, {"*"}, {"http://test.example"}} {
		service, err := gatewaydevice.NewService("test-secret", installTokenMemoryStore{}, installDeviceRepository{})
		if err != nil {
			t.Fatal(err)
		}
		ctx := &svc.ServiceContext{Config: config.Config{Gateway: config.GatewayConf{
			ConversationBackendURL: "https://backend.example", ConversationAllowedOrigins: origins,
			InstallCommand: "./install.sh --conversation-allowed-origins {{.ConversationAllowedOrigins}}",
		}}, GatewayDevices: service}
		for _, bind := range []bool{false, true} {
			req := httptest.NewRequest("POST", "/", nil)
			req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
			rec := httptest.NewRecorder()
			if bind {
				PostLocalGatewayInstallTokenHandler(ctx)(rec, req)
			} else {
				GetInternalGatewayConfigHandler(ctx)(rec, req)
			}
			want := 503
			if bind {
				want = 200
			}
			if rec.Code != want {
				t.Fatalf("bind=%v origins=%v status=%d", bind, origins, rec.Code)
			}
		}
	}
}
