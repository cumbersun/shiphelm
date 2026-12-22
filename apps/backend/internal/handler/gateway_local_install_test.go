package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/core/conf"
)

// Serve the bootstrap response to the first curl; subsequent downloads use the
// test's package stub. Executing the configured command exercises both stages.
func bootstrapCurlFixture(t *testing.T, cfg config.GatewayConf, dir string) string {
	t.Helper()
	url := cfg.ConversationBackendURL + "/internal/v1/gateway/install.sh"
	req := httptest.NewRequest(http.MethodGet, url, nil)
	rec := httptest.NewRecorder()
	GetGatewayBootstrapHandler(&svc.ServiceContext{Config: config.Config{Gateway: cfg}})(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("bootstrap: %s", rec.Body.String())
	}
	script := filepath.Join(dir, "bootstrap.sh")
	if err := os.WriteFile(script, []byte(strings.ReplaceAll(rec.Body.String(), "/tmp/codriver-gateway-install.log", filepath.Join(dir, "install.log"))), 0600); err != nil {
		t.Fatal(err)
	}
	return `
curl() {
  if [ "$1" = -fsSL ] && [ "$2" = ` + shellQuote(url) + ` ]; then
    cat ` + shellQuote(script) + `
  else
    [ -z "${FAIL_ZIP_DOWNLOAD:-}" ] || return 7
    printf '%s\n' "$@" > "$FIXTURE/download.args"
  fi
}
export -f curl
`
}

// Exercise the real local YAML and the same UseEnv option as backend startup.
// Only external installation commands are faked: no downloads or service changes.
func TestLocalGatewayInstallCommandAfterConfigLoading(t *testing.T) {
	t.Setenv("INNER_PORT", "9580")
	for _, key := range []string{"1", "2", "3", "4"} {
		t.Setenv(key, "")
	}
	var cfg struct{ Gateway config.GatewayConf }
	if err := conf.Load("../../etc/aicp-local.yaml", &cfg, conf.UseEnv()); err != nil {
		t.Fatal(err)
	}
	command, err := buildGatewayWebInstallCommand(cfg.Gateway, PlatformInfo{OS: "darwin", Arch: "arm64"})
	if err != nil {
		t.Fatal(err)
	}
	if command != "curl -fsSL 'http://127.0.0.1:9580/internal/v1/gateway/install.sh' | /bin/bash" {
		t.Fatal("expected configured local short command")
	}
	dir := t.TempDir()

	// Exported functions are inherited by the bash child. The bash function
	// intercepts only the install.sh call; /bin/bash still runs the actual command.
	stub := `
uname() { case "$1" in -s) echo Darwin;; -m) echo arm64;; esac; }
export -f uname
mktemp() { printf '%s\n' "$FIXTURE"; }
unzip() { :; }
bash() { printf '%s\n' "$@" > "$FIXTURE/install.args"; }
export -f mktemp unzip bash
`
	proc := exec.Command("/bin/bash", "-c", stub+bootstrapCurlFixture(t, cfg.Gateway, dir)+strings.ReplaceAll(command, "/tmp/codriver-gateway-install.log", filepath.Join(dir, "install.log")))
	proc.Env = append(os.Environ(), "FIXTURE="+dir, "BASH_ENV=/dev/null")
	if output, err := proc.CombinedOutput(); err != nil {
		t.Fatalf("execute generated command: %v: %s", err, output)
	}
	for file, want := range map[string]string{
		"download.args": "-fL\n--progress-bar\n--retry\n3\n" + cfg.Gateway.S3Root + "/install/codriver-gateway-darwin-arm64.zip\n-o\ngateway.zip\n",
		"install.args":  "gateway/install.sh\n--backend-url\nhttp://127.0.0.1:9580\n--allowed-origins\nhttp://localhost:5173,http://127.0.0.1:5173\n--conversation-allowed-origins\nhttp://localhost:5173,http://127.0.0.1:5173\n",
	} {
		got, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != want {
			t.Errorf("%s after config load and shell execution:\ngot  %q\nwant %q", file, got, want)
		}
	}
	failure := exec.Command("/bin/bash", "-c", stub+bootstrapCurlFixture(t, cfg.Gateway, dir)+command)
	failure.Env = append(os.Environ(), "FAIL_ZIP_DOWNLOAD=1", "FIXTURE="+dir, "BASH_ENV=/dev/null")
	if err := failure.Run(); err == nil {
		t.Fatal("download failure was hidden by logging pipeline")
	}
}

// Browser UA (including "Intel Mac OS X") must not choose the downloaded binary.
// Execute the fully rendered command with host probes and external effects faked.
func TestLocalGatewayInstallDetectsExecutionHost(t *testing.T) {
	t.Setenv("INNER_PORT", "9580")
	var cfg struct{ Gateway config.GatewayConf }
	if err := conf.Load("../../etc/aicp-local.yaml", &cfg, conf.UseEnv()); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, os, machine, arm, reportedArch, want string
	}{
		{"AppleSiliconIntelUA", "Darwin", "arm64", "1", "", "darwin-arm64"},
		{"IntelWithWrongHeader", "Darwin", "x86_64", "0", "arm64", "darwin-amd64"},
		{"Rosetta", "Darwin", "x86_64", "1", "", "darwin-arm64"},
		{"IntelWithoutSysctl", "Darwin", "x86_64", "", "", "darwin-amd64"},
		{"LinuxARM", "Linux", "aarch64", "", "", "linux-arm64"},
		{"UnknownArch", "Darwin", "ppc", "", "", ""},
		{"UnknownOS", "FreeBSD", "x86_64", "", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			platform := detectPlatform("Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)", tc.reportedArch)
			command, err := buildGatewayWebInstallCommand(cfg.Gateway, platform)
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()

			stub := `
uname() { case "$1" in -s) printf '%s\n' "$TEST_OS";; -m) printf '%s\n' "$TEST_MACHINE";; *) return 1;; esac; }
sysctl() { [ "$*" = '-n hw.optional.arm64' ] || return 1; [ -n "$TEST_ARM" ] || return 1; printf '%s\n' "$TEST_ARM"; }
mktemp() { printf '%s\n' "$FIXTURE"; }
unzip() { :; }
bash() { printf '%s\n' "$@" > "$FIXTURE/install.args"; }
export -f uname sysctl mktemp unzip bash
`
			proc := exec.Command("/bin/bash", "-c", stub+bootstrapCurlFixture(t, cfg.Gateway, dir)+strings.ReplaceAll(command, "/tmp/codriver-gateway-install.log", filepath.Join(dir, "install.log")))
			proc.Env = append(os.Environ(), "FIXTURE="+dir, "BASH_ENV=/dev/null", "TEST_OS="+tc.os, "TEST_MACHINE="+tc.machine, "TEST_ARM="+tc.arm)
			output, runErr := proc.CombinedOutput()
			if tc.want == "" {
				if runErr == nil {
					t.Fatalf("unsupported host succeeded: %s", output)
				}
				for _, name := range []string{"download.args", "install.args"} {
					if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
						t.Fatalf("unsupported host invoked %s", name)
					}
				}
				return
			}
			if runErr != nil {
				t.Fatalf("execute: %v: %s", runErr, output)
			}
			args, err := os.ReadFile(filepath.Join(dir, "download.args"))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(args), "/codriver-gateway-"+tc.want+".zip\n") {
				t.Fatalf("wrong download for %s: %s", tc.name, args)
			}
			if _, err := os.Stat(filepath.Join(dir, "install.args")); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// Exercise the HTTP response and full shell command using real host probes.
// Only download, extraction and installation are replaced, protecting local services.
func TestGatewayNativeInstallAPIOnAppleSilicon(t *testing.T) {
	if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		t.Skip("requires native Apple Silicon; simulated host matrix runs everywhere")
	}
	t.Setenv("INNER_PORT", "9580")
	for _, path := range []string{"../../etc/aicp-local.yaml", "../../../../docs/deployment/gateway-test-install-command.yaml"} {
		t.Run(filepath.Base(path), func(t *testing.T) {
			var cfg struct{ Gateway config.GatewayConf }
			if err := conf.Load(path, &cfg, conf.UseEnv()); err != nil {
				t.Fatal(err)
			}
			ctx := &svc.ServiceContext{Config: config.Config{Gateway: cfg.Gateway}}
			req := httptest.NewRequest(http.MethodGet, "/internal/v1/gateway/config", nil)
			req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)")
			req.Header.Set("X-Client-Arch", "amd64")
			rec := httptest.NewRecorder()
			GetInternalGatewayConfigHandler(ctx)(rec, req)
			var resp struct {
				Data struct {
					InstallCommand string `json:"install_command"`
				} `json:"data"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
				t.Fatal(err)
			}
			command := resp.Data.InstallCommand
			if rec.Code != http.StatusOK || command == "" || strings.Contains(command, "{{.") {
				t.Fatalf("invalid installation response: %s", rec.Body.String())
			}
			dir := t.TempDir()

			stub := `
mktemp() { printf '%s\n' "$FIXTURE"; }
unzip() { :; }
bash() { printf '%s\n' "$@" > "$FIXTURE/install.args"; }
export -f mktemp unzip bash
`
			proc := exec.Command("/bin/bash", "-c", stub+bootstrapCurlFixture(t, cfg.Gateway, dir)+strings.ReplaceAll(command, "/tmp/codriver-gateway-install.log", filepath.Join(dir, "install.log")))
			proc.Env = append(os.Environ(), "FIXTURE="+dir, "BASH_ENV=/dev/null")
			output, err := proc.CombinedOutput()
			if err != nil {
				t.Fatalf("execute native command: %v: %s", err, output)
			}
			args, err := os.ReadFile(filepath.Join(dir, "download.args"))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(args), "/codriver-gateway-darwin-arm64.zip\n") {
				t.Fatalf("wrong package for native Apple Silicon: %s", args)
			}
			if _, err := os.Stat(filepath.Join(dir, "install.args")); err != nil {
				t.Fatal(err)
			}
			t.Logf("real host probe: %s", output)
		})
	}
}
