package handler

import (
	"archive/zip"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/rest"
)

func TestGatewayBootstrap(t *testing.T) {
	cfg := config.GatewayConf{
		InstallCommand:             "legacy",
		S3Root:                     "https://release.example/test",
		ConversationBackendURL:     "http://127.0.0.1:9580",
		ConversationAllowedOrigins: []string{"http://localhost:5173"},
	}
	rec := httptest.NewRecorder()
	ctx := &svc.ServiceContext{Config: config.Config{Gateway: cfg}, ModelStores: svc.ModelStores{AuditRulesModel: emptyAuditRulesModel{}}}
	inner := rest.MustNewServer(rest.RestConf{})
	defer inner.Stop()
	RegisterInnerRoutes(inner, ctx)
	const path = "/internal/v1/gateway/install.sh"
	route := findRoute(inner.Routes(), http.MethodGet, path)
	if route == nil {
		t.Fatal("missing inner bootstrap route")
	}
	outer := rest.MustNewServer(rest.RestConf{})
	defer outer.Stop()
	RegisterOuterRoutes(outer, ctx)
	if hasRoute(outer.Routes(), http.MethodGet, "/api/gateway/install.sh") || hasRoute(outer.Routes(), http.MethodGet, path) {
		t.Fatal("bootstrap must only be served by Inner")
	}
	route.Handler(rec, httptest.NewRequest(http.MethodGet, path, nil))
	for _, part := range []string{"#!/bin/bash", cfg.InstallCommand} {
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), part) {
			t.Fatalf("bootstrap missing %q: %s", part, rec.Body.String())
		}
	}

}

// Run the command copied from the UI. Only the package contents are a fixture;
// curl, architecture detection, unzip, and the invocation of install.sh are real.
func TestGatewayBootstrapCommandDownloadsAndRunsPackage(t *testing.T) {
	ctx := &svc.ServiceContext{}
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()
	cfg := config.GatewayConf{
		InstallZipURL:              server.URL + "/install",
		ConversationBackendURL:     "http://example.test",
		ConversationAllowedOrigins: []string{"https://app.example.test"},
		WebInstallScriptURL:        "(set -o pipefail; curl -fsSL " + server.URL + "/internal/v1/gateway/install.sh | /bin/bash)",
		InstallCommand: `set -e
cd "$(mktemp -d)"
{{.DownloadCommand}}
unzip -oq gateway.zip -d gateway
bash gateway/install.sh --backend-url {{.BackendURL}} --allowed-origins {{.AllowedOrigins}} --conversation-allowed-origins {{.ConversationAllowedOrigins}}`,
	}
	ctx.SetLiveConfig(&config.Config{Gateway: cfg})
	mux.HandleFunc("/internal/v1/gateway/install.sh", GetGatewayBootstrapHandler(ctx))
	mux.HandleFunc("/install/", func(w http.ResponseWriter, r *http.Request) {
		z := zip.NewWriter(w)
		f, err := z.Create("install.sh")
		if err != nil {
			t.Error(err)
			return
		}
		_, err = f.Write([]byte("printf '%s\\n' \"$@\" > \"$CAPTURE\""))
		if err != nil {
			t.Error(err)
		}
		if err := z.Close(); err != nil {
			t.Error(err)
		}
	})
	home := t.TempDir()
	capture := t.TempDir() + "/args"
	bashEnv := t.TempDir() + "/env"
	if err := os.WriteFile(bashEnv, []byte("mktemp() { command mktemp -d "+shellQuote(t.TempDir()+"/package.XXXXXX")+"; }\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run := func() ([]byte, error) {
		command, err := buildGatewayWebInstallCommand(cfg, PlatformInfo{})
		if err != nil {
			t.Fatal(err)
		}
		if command != cfg.WebInstallScriptURL {
			t.Fatalf("configured command was rewritten: %q", command)
		}
		cmd := exec.Command("/bin/bash", "-c", command)
		// Isolate the installer's temporary package directory as well.
		cmd.Env = append(os.Environ(), "HOME="+home, "CAPTURE="+capture, "NO_PROXY=127.0.0.1", "BASH_ENV="+bashEnv)
		return cmd.CombinedOutput()
	}
	if out, err := run(); err != nil {
		t.Fatalf("install: %v: %s", err, out)
	}
	got, err := os.ReadFile(capture)
	if err != nil || string(got) != "--backend-url\nhttp://example.test\n--allowed-origins\nhttps://app.example.test\n--conversation-allowed-origins\nhttps://app.example.test\n" {
		t.Fatalf("args = %q, err = %v", got, err)
	}
	if err := os.Mkdir(home+"/.gate-codriver", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(home+"/.gate-codriver/config.json", []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := run(); err != nil {
		t.Fatalf("update: %v: %s", err, out)
	}
	if got, err := os.ReadFile(capture); err != nil || string(got) != "\n" {
		t.Fatalf("update unexpectedly supplied connection arguments: %q, %v", got, err)
	}
	cfg.ConversationAllowedOrigins = nil
	ctx.SetLiveConfig(&config.Config{Gateway: cfg})
	if out, err := run(); err == nil {
		t.Fatalf("invalid configuration reported success: %s", out)
	}
}

func TestGatewayBootstrapUsesCurrentEnvironmentCommand(t *testing.T) {
	ctx := &svc.ServiceContext{}
	handler := GetGatewayBootstrapHandler(ctx)
	const url = "http://inner/internal/v1/gateway/install.sh"
	cfg := config.GatewayConf{WebInstallScriptURL: "curl -fsSL " + url + " | bash", S3Root: "https://release.example"}
	for _, tc := range []struct {
		template, want string
		status         int
	}{
		{"echo first", "echo first", 200},
		{"echo {{.ZipURL}}", "https://release.example/install/codriver-gateway-linux-arm64.zip", 200},
		{cfg.WebInstallScriptURL, "", 503},
		{"", "", 503},
	} {
		cfg.InstallCommand = tc.template
		ctx.SetLiveConfig(&config.Config{Gateway: cfg})
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", url, nil)
		req.Header.Set("User-Agent", "Linux aarch64")
		handler(w, req)
		if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.want) {
			t.Fatalf("template %q: %d %s", tc.template, w.Code, w.Body.String())
		}
	}
	cfg.WebInstallScriptURL = ""
	cfg.InstallCommand = "echo fallback"
	if cmd, err := buildGatewayWebInstallCommand(cfg, PlatformInfo{}); err != nil || cmd != cfg.InstallCommand {
		t.Fatalf("fallback = %q, %v", cmd, err)
	}
}
