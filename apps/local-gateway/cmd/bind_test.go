package cmd

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStandaloneBindingPreservesConfig(t *testing.T) {
	oldURL, oldToken, oldOrigins, oldAllowed := serviceBackendURL, serviceBindToken, serviceConversationOrigins, serviceAllowedOrigins
	t.Cleanup(func() {
		serviceBackendURL, serviceBindToken, serviceConversationOrigins, serviceAllowedOrigins = oldURL, oldToken, oldOrigins, oldAllowed
	})
	serviceBackendURL, serviceBindToken = "http://127.0.0.1:9580", "test-token"
	serviceConversationOrigins, serviceAllowedOrigins = "http://localhost:5173", "http://localhost:5173"
	file := filepath.Join(t.TempDir(), "config.json")
	before := `{"BackendURL":"http://127.0.0.1:9580","AllowedOrigins":["http://localhost:5173"],"ConversationAllowedOrigins":["http://localhost:5173"],"Port":18099,"port":18099,"WorkingDir":"/project"}`
	if err := os.WriteFile(file, []byte(before), 0600); err != nil {
		t.Fatal(err)
	}
	calls := 0
	if err := bindGatewayConfig(file, func() error { calls++; return errors.New("offline") }); err == nil {
		t.Fatal("expected error")
	}
	unchanged, _ := os.ReadFile(file)
	if string(unchanged) != before {
		t.Fatal("failure changed config")
	}
	if err := bindGatewayConfig(file, func() error { calls++; return nil }); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(file)
	for _, want := range []string{`"Port":18099`, `/project`, `127.0.0.1:9580`} {
		if !strings.Contains(string(data), want) {
			t.Fatal(string(data))
		}
	}
	if strings.Contains(string(data), "test-token") || calls != 2 {
		t.Fatal("token persisted or bind not called")
	}
	if string(data) != before {
		t.Fatal("binding rewrote installed configuration")
	}
	serviceBackendURL = "https://other.example"
	if err := bindGatewayConfig(file, func() error { t.Fatal("invalid config consumed token"); return nil }); err == nil {
		t.Fatal("accepted wildcard")
	}
}

func TestBindingRequiresInstalledConfigBeforeConsumingToken(t *testing.T) {
	oldURL, oldToken := serviceBackendURL, serviceBindToken
	defer func() { serviceBackendURL, serviceBindToken = oldURL, oldToken }()
	serviceBackendURL, serviceBindToken = "https://test.example", "test-token"
	if err := bindGatewayConfig(filepath.Join(t.TempDir(), "absent.json"), func() error { t.Fatal("consumed token"); return nil }); err == nil {
		t.Fatal("missing installation accepted")
	}
}
