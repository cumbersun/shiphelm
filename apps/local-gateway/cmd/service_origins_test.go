package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"gateai_aicp/apps/local-gateway/internal/config"
	"github.com/zeromicro/go-zero/core/conf"
)

func TestInstallPreservesOmittedBackendAndPort(t *testing.T) {
	oldBackend, oldPort := serviceBackendURL, servicePort
	t.Cleanup(func() { serviceBackendURL, servicePort = oldBackend, oldPort })
	t.Setenv("CODRIVER_BACKEND_URL", "")
	t.Setenv("CODRIVER_GATEWAY_PORT", "")
	file := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(file, []byte(`{"BackendURL":"https://saved.example","Port":18090,"WorkingDir":"/keep"}`), 0600); err != nil {
		t.Fatal(err)
	}
	previousPort, err := preserveInstallDefaults(file)
	if err != nil {
		t.Fatal(err)
	}
	if previousPort != 18090 || servicePort != 18090 || serviceBackendURL != "https://saved.example" {
		t.Fatal("omitted install settings were not preserved")
	}
}

func TestInstallCheckDoesNotWriteOrBind(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CODRIVER_BACKEND_URL", "")
	t.Setenv("CODRIVER_GATEWAY_PORT", "")
	t.Setenv("CODRIVER_CONVERSATION_ORIGINS", "")
	oldCheck, oldBackend, oldPort, oldToken, oldOrigins := serviceCheck, serviceBackendURL, servicePort, serviceBindToken, serviceConversationOrigins
	t.Cleanup(func() {
		serviceCheck, serviceBackendURL, servicePort, serviceBindToken, serviceConversationOrigins = oldCheck, oldBackend, oldPort, oldToken, oldOrigins
	})
	serviceCheck, serviceBindToken, serviceConversationOrigins = true, "", ""
	dir := filepath.Join(home, ".shiphelm-gateway")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "config.json")
	before := []byte(`{"BackendURL":"https://saved.example","Port":18090,"WorkingDir":"/keep","ConversationAllowedOrigins":["https://frontend.example"]}`)
	if err := os.WriteFile(file, before, 0600); err != nil {
		t.Fatal(err)
	}
	if err := runServiceInstall(); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(file)
	if err != nil || string(after) != string(before) {
		t.Fatal("check modified configuration")
	}
	if _, err := os.Stat(filepath.Join(home, ".local")); !os.IsNotExist(err) {
		t.Fatal("check installed a binary")
	}
}

func TestInstallExplicitConnectionSettingsOverrideSavedAndEnvironment(t *testing.T) {
	oldBackend, oldPort, oldBE, oldPE := serviceBackendURL, servicePort, serviceBackendExplicit, servicePortExplicit
	t.Cleanup(func() {
		serviceBackendURL, servicePort, serviceBackendExplicit, servicePortExplicit = oldBackend, oldPort, oldBE, oldPE
	})
	t.Setenv("CODRIVER_BACKEND_URL", "https://env.example")
	t.Setenv("CODRIVER_GATEWAY_PORT", "18095")
	file := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(file, []byte(`{"BackendURL":"https://saved.example","Port":18090}`), 0600); err != nil {
		t.Fatal(err)
	}
	serviceBackendURL, servicePort = "http://127.0.0.1:9090", 18082
	serviceBackendExplicit, servicePortExplicit = true, true
	previousPort, err := preserveInstallDefaults(file)
	if err != nil {
		t.Fatal(err)
	}
	applyServiceInstallEnvFallback()
	if previousPort != 18090 || serviceBackendURL != "http://127.0.0.1:9090" || servicePort != 18082 {
		t.Fatal("explicit parameters lost precedence")
	}
}

func TestInstallConversationOriginsPersistAndPreserve(t *testing.T) {
	flag := serviceInstallCmd.Flags().Lookup("conversation-allowed-origins")
	if flag == nil {
		t.Fatal("missing conversation origin install flag")
	}
	old := flag.Value.String()
	oldBackend, oldAllowed := serviceBackendURL, serviceAllowedOrigins
	t.Cleanup(func() { _ = flag.Value.Set(old); serviceBackendURL, serviceAllowedOrigins = oldBackend, oldAllowed })
	serviceBackendURL, serviceAllowedOrigins = "https://test.example", "https://test.example"
	dir := t.TempDir()
	file := filepath.Join(dir, "config.json")
	_ = flag.Value.Set("https://test.example")
	if err := writeConfigFile(file, dir); err != nil {
		t.Fatal(err)
	}
	read := func() map[string]interface{} {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var data map[string]interface{}
		if err := json.Unmarshal(b, &data); err != nil {
			t.Fatal(err)
		}
		return data
	}
	if !reflect.DeepEqual(read()["ConversationAllowedOrigins"], []interface{}{"https://test.example"}) {
		t.Fatal("conversation origins not persisted")
	}
	var runtimeConfig config.Config
	if err := conf.Load(file, &runtimeConfig); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(runtimeConfig.ConversationAllowedOrigins, []string{"https://test.example"}) {
		t.Fatal("runtime config did not load saved conversation origins")
	}
	_ = flag.Value.Set("")
	serviceAllowedOrigins = ""
	saved := read()
	saved["WorkingDir"] = "/example/project"
	encoded, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, encoded, 0600); err != nil {
		t.Fatal(err)
	}
	if err := writeConfigFile(file, dir); err != nil {
		t.Fatal(err)
	}
	if read()["WorkingDir"] != "/example/project" {
		t.Fatal("rebind lost unrelated configuration")
	}
	if !reflect.DeepEqual(read()["ConversationAllowedOrigins"], []interface{}{"https://test.example"}) || !reflect.DeepEqual(read()["AllowedOrigins"], []interface{}{"https://test.example"}) {
		t.Fatal("rebind lost origins")
	}
	before, _ := os.ReadFile(file)
	_ = flag.Value.Set("*")
	if err := writeConfigFile(file, dir); err == nil {
		t.Fatal("wildcard accepted")
	}
	after, _ := os.ReadFile(file)
	if string(before) != string(after) {
		t.Fatal("invalid config overwrote existing file")
	}
	_ = flag.Value.Set("")
	serviceBackendURL = "http://127.0.0.1:9580"
	if err := writeConfigFile(file, dir); err == nil {
		t.Fatal("environment switch retained old conversation origins")
	}
	_ = flag.Value.Set("http://localhost:5173,http://127.0.0.1:5173")
	if err := writeConfigFile(file, dir); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(read()["ConversationAllowedOrigins"], []interface{}{"http://localhost:5173", "http://127.0.0.1:5173"}) {
		t.Fatal("environment switch did not replace origins")
	}
}

func TestGatewayYAMLLoadsExplicitEnvironment(t *testing.T) {
	// Developer YAML is intentionally editable; use isolated environment fixtures.
	for _, tc := range []struct {
		name, backend string
		origins       []string
	}{
		{"local", "http://127.0.0.1:9580", []string{"http://localhost:5173", "http://127.0.0.1:5173"}},
		{"test", "https://backend.test.example", []string{"https://frontend.test.example"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			origins, err := json.Marshal(tc.origins)
			if err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(t.TempDir(), "gateway.yaml")
			content := "BackendURL: " + tc.backend + "\nAllowedOrigins: " + string(origins) + "\nConversationAllowedOrigins: " + string(origins) + "\n"
			if err := os.WriteFile(file, []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
			var cfg config.Config
			if err := conf.Load(file, &cfg); err != nil {
				t.Fatal(err)
			}
			if cfg.BackendURL != tc.backend || !reflect.DeepEqual(cfg.AllowedOrigins, tc.origins) || !reflect.DeepEqual(cfg.ConversationAllowedOrigins, tc.origins) {
				t.Fatalf("unexpected environment config: %+v", cfg)
			}
		})
	}
}

func TestInstallConversationOriginsEnvironmentFallback(t *testing.T) {
	oldBackend, oldPort, oldAllowed, oldConversation := serviceBackendURL, servicePort, serviceAllowedOrigins, serviceConversationOrigins
	t.Cleanup(func() {
		serviceBackendURL, servicePort, serviceAllowedOrigins, serviceConversationOrigins = oldBackend, oldPort, oldAllowed, oldConversation
	})
	t.Setenv("CODRIVER_CONVERSATION_ORIGINS", "http://localhost:5173")
	serviceConversationOrigins = "https://test.example"
	applyServiceInstallEnvFallback()
	if serviceConversationOrigins != "https://test.example" {
		t.Fatal("environment overrode explicit origins")
	}
	serviceConversationOrigins = ""
	applyServiceInstallEnvFallback()
	if serviceConversationOrigins != "http://localhost:5173" {
		t.Fatal("missing environment fallback")
	}
	if _, ok := serviceEnvironment()["CODRIVER_CONVERSATION_ORIGINS"]; ok {
		t.Fatal("service environment must not override saved file")
	}
}
