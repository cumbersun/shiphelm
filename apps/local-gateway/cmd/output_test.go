package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/local-gateway/pkg/version"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestCLIOutputHelper(t *testing.T) {
	if os.Getenv("GATEWAY_CLI_OUTPUT_HELPER") != "1" {
		return
	}
	var args []string
	if err := json.Unmarshal([]byte(os.Getenv("GATEWAY_CLI_OUTPUT_ARGS")), &args); err != nil {
		os.Exit(2)
	}
	rootCmd.SetArgs(args)
	Execute()
	os.Exit(0)
}

func TestCLIUserOutput(t *testing.T) {
	for _, tc := range []struct {
		name      string
		args      []string
		badConfig bool
		fail      bool
		want      string
	}{
		{name: "version stays machine-readable", args: []string{"version"}, want: version.LocalVersion()},
		{name: "unknown command once", args: []string{"not-a-command"}, fail: true, want: "[失败]"},
		{name: "invalid status config", args: []string{"status"}, badConfig: true, fail: true, want: "[失败]"},
		{name: "stopped status", args: []string{"status"}, want: "本机服务：未运行"},
		{name: "idempotent stop", args: []string{"stop"}, want: "[完成] 本机服务已停止"},
		{name: "autostart feedback", args: []string{"service", "autostart", "--enable=false"}, want: "[完成] 已关闭登录启动"},
		{name: "unsupported update", args: []string{"upgrade", "--resource-type=skill", "--resource-id=example"}, fail: true, want: "[失败]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			dir := filepath.Join(home, ".shiphelm-gateway")
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			port := listener.Addr().(*net.TCPAddr).Port
			listener.Close()
			config, _ := json.Marshal(map[string]any{"Port": port, "BackendURL": "https://example.test"})
			if tc.badConfig {
				config = []byte("invalid json")
			}
			if err := os.WriteFile(filepath.Join(dir, "config.json"), config, 0600); err != nil {
				t.Fatal(err)
			}
			args, _ := json.Marshal(tc.args)
			binary, _ := os.Executable()
			command := exec.Command(binary, "-test.run=^TestCLIOutputHelper$")
			command.Env = append(os.Environ(), "HOME="+home, "GATEWAY_CLI_OUTPUT_HELPER=1", "GATEWAY_CLI_OUTPUT_ARGS="+string(args))
			var stdout, stderr bytes.Buffer
			command.Stdout = &stdout
			command.Stderr = &stderr
			err = command.Run()
			if (err != nil) != tc.fail {
				t.Fatalf("exit %v stdout=%s stderr=%s", err, &stdout, &stderr)
			}
			output := stdout.String()
			if tc.fail {
				output = stderr.String()
			}
			if !strings.Contains(output, tc.want) {
				t.Fatalf("missing %q: %s", tc.want, output)
			}
			if tc.fail && (strings.Count(output, "[失败]") != 1 || strings.Contains(output, "Usage:")) {
				t.Fatalf("duplicate/noisy error: %s", output)
			}
		})
	}
}

func TestProxyCommandResultOutput(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		config bool
		fail   bool
	}{
		{"enable success", 200, `{"code":200,"data":{"enabled":true}}`, false, false},
		{"enable rejected", 503, `{"message":"unavailable"}`, false, true},
		{"enable malformed response", 200, `not-json`, false, true},
		{"enable business failure", 200, `{"code":500,"message":"failed"}`, false, true},
		{"enable mismatched state", 200, `{"code":200,"data":{"enabled":false}}`, false, true},
		{"config success", 200, `{"code":200}`, true, false},
		{"config rejected", 503, `{"message":"unavailable"}`, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPut {
					t.Errorf("method %s", r.Method)
				}
				if !tc.config && r.Header.Get("Authorization") != "Bearer output-test-capability" {
					t.Error("enable command omitted its local capability")
				}
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			port, _ := strconv.Atoi(strings.TrimPrefix(server.URL, "http://127.0.0.1:"))
			home := t.TempDir()
			t.Setenv("HOME", home)
			dir := filepath.Join(home, ".shiphelm-gateway")
			os.MkdirAll(dir, 0700)
			data, _ := json.Marshal(map[string]any{"Host": "127.0.0.1", "Port": port, "BackendURL": "https://example.test"})
			os.WriteFile(filepath.Join(dir, "config.json"), data, 0600)
			if !tc.config {
				if err := os.WriteFile(filepath.Join(dir, "bridge-token"), []byte("output-test-capability"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			var out bytes.Buffer
			var err error
			if tc.config {
				err = runConfigSet(&out, "https://proxy.test")
			} else {
				err = runToggleAgent(&out, true)
			}
			if (err != nil) != tc.fail {
				t.Fatalf("err=%v output=%s", err, &out)
			}
			if tc.fail && strings.Contains(out.String(), "[完成]") {
				t.Fatal("reported success on failure")
			}
			if !tc.fail && !strings.Contains(out.String(), "[完成]") {
				t.Fatalf("missing completion: %s", &out)
			}
		})
	}
}
