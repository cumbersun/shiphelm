package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"gateai_aicp/apps/local-gateway/internal/client"
	"gateai_aicp/apps/local-gateway/internal/config"
	"gateai_aicp/apps/local-gateway/internal/conversation/device"
	"gateai_aicp/apps/local-gateway/internal/maintenance"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"os"
	"testing"
)

func TestSwitchConfigPreservesUnrelatedSettings(t *testing.T) {
	target := protocol.GatewayEnvironment{ID: "local", Name: "Local", BackendURL: "http://127.0.0.1:9580", Origins: []string{"http://localhost:5173"}}
	b, err := environmentConfig([]byte(`{"BackendURL":"old","backend_url":"old","Port":18082,"WorkingDir":"/work","custom":{"keep":true}}`), target)
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	json.Unmarshal(b, &cfg)
	if cfg["BackendURL"] != target.BackendURL || cfg["backend_url"] != target.BackendURL || cfg["WorkingDir"] != "/work" || cfg["custom"] == nil || cfg["Port"] != float64(18082) {
		t.Fatal(string(b))
	}
	if _, err := environmentConfig([]byte(`null`), target); err == nil {
		t.Fatal("accepted null")
	}
}

type environmentMemoryStore struct{ credentials device.Credentials }

func (s *environmentMemoryStore) Load(context.Context) (device.Credentials, error) {
	if s.credentials.GatewayID == "" {
		return device.Credentials{}, device.ErrCredentialsNotFound
	}
	return s.credentials, nil
}
func (s *environmentMemoryStore) Save(_ context.Context, c device.Credentials) error {
	s.credentials = c
	return nil
}
func TestEnvironmentSwitchWritesConfigOnlyAfterBindingAndRestoresOnFailure(t *testing.T) {
	for _, fail := range []string{"", "existing", "busy", "bind", "start", "verify", "missing-credentials", "mismatched-credentials", "mismatched-environment"} {
		t.Run(fail, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			os.MkdirAll(managementDir(), 0700)
			path := installedConfig()
			original := []byte(`{"BackendURL":"https://backend.current.example","Port":18082,"WorkingDir":"/keep"}`)
			os.WriteFile(path, original, 0600)
			work := t.TempDir()
			store := &environmentMemoryStore{}
			req := maintenance.Request{Backend: "http://127.0.0.1:9580", Origin: "http://localhost:5173", Token: "once"}
			if fail == "existing" {
				req.GatewayID = "target-device"
				store.credentials = device.Credentials{GatewayID: "target-device", BackendURL: req.Backend, DeviceToken: "old-target-secret"}
			}
			if fail == "missing-credentials" || fail == "mismatched-credentials" {
				req.GatewayID = "platform-device"
				if fail == "mismatched-credentials" {
					store.credentials = device.Credentials{GatewayID: "old-device", BackendURL: req.Backend, DeviceToken: "old-secret"}
				}
			}
			binds, starts := 0, 0
			runtime := environmentRuntime{store: store,
				environment: func(context.Context) (*client.GatewayConfig, error) {
					origins := []string{req.Origin}
					if fail == "mismatched-environment" {
						origins = []string{"https://other.example"}
					}
					return &client.GatewayConfig{Environment: &protocol.GatewayEnvironment{ID: "local", Name: "Local", BackendURL: req.Backend, Origins: origins}}, nil
				},
				prepare: func() error {
					if fail == "busy" {
						return errors.New("busy")
					}
					return nil
				},
				stop: func() error { return nil },
				start: func() error {
					starts++
					if fail == "start" && starts == 1 {
						return errors.New("start failed")
					}
					return nil
				},
				verify: func() error {
					if fail == "verify" {
						return errors.New("offline")
					}
					return nil
				},
				version: func(context.Context) (*client.VersionInfo, error) { return &client.VersionInfo{}, nil },
				bind: func(_ context.Context, previous, target, token string) error {
					binds++
					b, _ := os.ReadFile(path)
					if string(b) != string(original) {
						t.Fatal("configuration changed before binding")
					}
					if target != req.Backend || previous != "https://backend.current.example" || token != "once" {
						t.Fatal("binding parameters")
					}
					if fail == "bind" {
						return errors.New("binding failed")
					}
					return store.Save(context.Background(), device.Credentials{GatewayID: "target-device", BackendURL: target, DeviceToken: "target-secret"})
				},
			}
			job := &maintenance.Job{}
			err := switchGatewayEnvironmentWithRuntime(req, job, work, path, config.Config{BackendURL: "https://backend.current.example", Port: 18082, Environments: []protocol.GatewayEnvironment{{ID: "local", Name: "Local", BackendURL: req.Backend, Origins: []string{req.Origin}}}}, true, func(string) {}, runtime)
			if (err != nil) != (fail != "" && fail != "existing" && fail != "missing-credentials" && fail != "mismatched-credentials") {
				t.Fatal(err)
			}
			b, _ := os.ReadFile(path)
			if fail != "" && fail != "existing" && fail != "missing-credentials" && fail != "mismatched-credentials" && string(b) != string(original) {
				t.Fatal("original config not preserved", string(b))
			}
			if fail == "" || fail == "existing" || fail == "missing-credentials" || fail == "mismatched-credentials" {
				var cfg map[string]any
				json.Unmarshal(b, &cfg)
				if cfg["BackendURL"] != req.Backend || cfg["WorkingDir"] != "/keep" || job.GatewayID != "target-device" {
					t.Fatal(string(b), job)
				}
			}
			if (fail == "busy" || fail == "mismatched-environment") && binds != 0 {
				t.Fatal("consumed binding before preflight")
			}
			if (fail == "start" || fail == "verify") && (store.credentials.GatewayID != "target-device" || starts != 2) {
				t.Fatal("lost saved binding or did not restore runtime")
			}
		})
	}
}
