package handler

import (
	"encoding/json"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/svc"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGatewayUpdateCommandPreservesEnvironment(t *testing.T) {
	ctx := &svc.ServiceContext{Config: config.Config{Gateway: config.GatewayConf{S3Root: "https://release.test/pre", InstallCommand: "echo install --backend-url target"}}}
	w := httptest.NewRecorder()
	GetInternalGatewayConfigHandler(ctx)(w, httptest.NewRequest("GET", "/internal/v1/gateway/config", nil))
	var response struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	command, _ := response.Data["update_command"].(string)
	if command == "" {
		t.Fatalf("missing update command: %s", w.Body.String())
	}
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, ".gate-codriver"), 0700)
	os.WriteFile(filepath.Join(dir, ".gate-codriver/config.json"), []byte(`{}`), 0600)
	command = strings.ReplaceAll(command, "/tmp/codriver-gateway-install.log", filepath.Join(dir, "install.log"))
	stub := `
uname() { case "$1" in -s) echo Darwin;; -m) echo arm64;; esac; }
mktemp() { printf '%s\n' "$FIXTURE"; }
curl() { printf '%s\n' "$@" > "$FIXTURE/download.args"; }
unzip() { :; }
bash() {
  printf '%s\n' "$@" > "$FIXTURE/install.args"
  printf '%s' "${CODRIVER_BACKEND_URL}${CODRIVER_ALLOWED_ORIGINS}${CODRIVER_CONVERSATION_ORIGINS}${CODRIVER_GATEWAY_PORT}" > "$FIXTURE/connection.env"
}
export -f uname mktemp curl unzip bash
`
	env := append(os.Environ(), "FIXTURE="+dir, "HOME="+dir, "BASH_ENV=/dev/null", "CODRIVER_BACKEND_URL=wrong", "CODRIVER_ALLOWED_ORIGINS=wrong", "CODRIVER_CONVERSATION_ORIGINS=wrong", "CODRIVER_GATEWAY_PORT=1234")
	proc := exec.Command("/bin/bash", "-c", stub+command)
	proc.Env = env
	if out, err := proc.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for file, want := range map[string]string{"install.args": "gateway/install.sh\n", "connection.env": "", "download.args": "-fL\n--progress-bar\n--retry\n3\nhttps://release.test/pre/install/codriver-gateway-darwin-arm64.zip\n-o\ngateway.zip\n"} {
		got, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil || string(got) != want {
			t.Fatalf("%s: %q, %v", file, got, err)
		}
	}
	proc = exec.Command("/bin/bash", "-c", stub+"\ncurl() { return 7; }; export -f curl\n"+command)
	proc.Env = env
	if err := proc.Run(); err == nil {
		t.Fatal("download failure hidden")
	}
}

func TestGatewayShortUpdateCommand(t *testing.T) {
	ctx := &svc.ServiceContext{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/v1/gateway/update.sh" {
			http.NotFound(w, r)
			return
		}
		GetGatewayUpdateBootstrapHandler(ctx)(w, r)
	}))
	defer server.Close()
	cfg := config.GatewayConf{ConversationBackendURL: server.URL, S3Root: "https://release.test/test"}
	ctx.SetLiveConfig(&config.Config{Gateway: cfg})
	command := buildGatewayUpdateCommand(cfg)
	if strings.Contains(command, "mktemp") || !strings.Contains(command, server.URL+"/internal/v1/gateway/update.sh") {
		t.Fatalf("unexpected update command: %s", command)
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".gate-codriver"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".gate-codriver/config.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	stub := `
curl() { if [ "$2" = "$SCRIPT_URL" ]; then command curl "$@"; else touch "$FIXTURE/download"; fi; }
mktemp() { echo "$FIXTURE"; }
unzip() { :; }
bash() { test "$#" = 1 && test "$1" = gateway/install.sh && test -z "${CODRIVER_BACKEND_URL}${CODRIVER_ALLOWED_ORIGINS}${CODRIVER_CONVERSATION_ORIGINS}${CODRIVER_GATEWAY_PORT}" && touch "$FIXTURE/updated"; }
tee() { cat; }
export -f curl mktemp unzip bash tee
`
	run := func() error {
		cmd := exec.Command("/bin/bash", "-c", stub+command)
		cmd.Env = append(os.Environ(), "HOME="+dir, "FIXTURE="+dir, "SCRIPT_URL="+server.URL+"/internal/v1/gateway/update.sh", "CODRIVER_BACKEND_URL=wrong", "CODRIVER_ALLOWED_ORIGINS=wrong", "CODRIVER_CONVERSATION_ORIGINS=wrong", "CODRIVER_GATEWAY_PORT=9999")
		return cmd.Run()
	}
	if err := run(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "updated")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, ".gate-codriver/config.json")); err != nil {
		t.Fatal(err)
	}
	if err := run(); err == nil {
		t.Fatal("update succeeded without an existing configuration")
	}
}

func TestGatewayWebUpdateCommand(t *testing.T) {
	cfg := config.GatewayConf{S3Root: "https://release.test", WebInstallScriptURL: "curl -fsSL 'https://inner.test/internal/v1/gateway/install.sh' | bash"}
	if got := buildGatewayWebUpdateCommand(cfg); got != cfg.WebInstallScriptURL {
		t.Fatalf("configured update command changed: %q", got)
	}
	cfg.WebInstallScriptURL = ""
	if got := buildGatewayWebUpdateCommand(cfg); got != buildGatewayUpdateCommand(cfg) {
		t.Fatal("missing legacy update fallback")
	}
}
