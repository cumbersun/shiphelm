package cmd

import (
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/local-gateway/internal/maintenance"
)

// Only the platform/backend are fake: the real lifecycle CLI, sockets, processes,
// unit file and systemd user manager participate in this opt-in container test.
func TestSystemdCLIHelper(t *testing.T) {
	if os.Getenv("GATEWAY_SYSTEMD_HELPER") != "1" {
		return
	}
	port, _ := strconv.Atoi(os.Getenv("GATEWAY_TEST_PORT"))
	managedExecutable = func() (string, error) { return filepath.Join(homeDir(), ".local/bin/shiphelm-gateway"), nil }
	var err error
	switch os.Args[len(os.Args)-1] {
	case "start":
		err = startManaged(installedConfig(), port, io.Discard)
	case "stop":
		err = stopManaged(installedConfig(), port, io.Discard)
	default:
		t.Fatal("unexpected helper command")
	}
	if err != nil {
		t.Fatal(err)
	}
}

func TestLinuxSystemdLoginStopAndStart(t *testing.T) {
	if os.Getenv("CODRIVER_SYSTEMD_TEST") != "1" {
		t.Skip("requires disposable Linux container with systemd user manager")
	}
	if _, err := os.Stat("/.dockerenv"); err != nil {
		t.Fatal("must run in a disposable container")
	}
	home := homeDir()
	if _, err := os.Stat(managementDir()); !os.IsNotExist(err) {
		t.Fatal("refusing to touch an existing Gateway installation")
	}
	if err := os.MkdirAll(managementDir(), 0700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(managementDir()) })
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	config := fmt.Sprintf(`{"BackendURL":"https://test.example","Port":%d,"WorkingDir":"/keep"}`, port)
	if err = os.WriteFile(installedConfig(), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	bindingPath := filepath.Join(managementDir(), "device.json")
	if err = os.WriteFile(bindingPath, []byte("existing-test-binding"), 0600); err != nil {
		t.Fatal(err)
	}
	wrapper := filepath.Join(home, ".local/bin/shiphelm-gateway")
	if _, err := os.Stat(wrapper); !os.IsNotExist(err) {
		t.Fatal("refusing to replace existing binary")
	}
	if err = os.MkdirAll(filepath.Dir(wrapper), 0700); err != nil {
		t.Fatal(err)
	}
	binary, _ := os.Executable()
	body := fmt.Sprintf(`#!/bin/sh
export HOME=%q GATEWAY_TEST_CHILD=1 GATEWAY_SYSTEMD_HELPER=1 GATEWAY_TEST_PORT=%d GATEWAY_TEST_CONFIG=%q
if [ "$1" = server ]; then
  exec %q -test.run='^TestManagedHelper$' -- "$@"
fi
exec %q -test.run='^TestSystemdCLIHelper$' -- "$@"
`, home, port, installedConfig(), binary, binary)
	if err = os.WriteFile(wrapper, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(wrapper) })
	oldExec := managedExecutable
	managedExecutable = func() (string, error) { return wrapper, nil }
	defer func() { managedExecutable = oldExec }()
	defer stopManaged(installedConfig(), port, io.Discard)
	unitPath := filepath.Join(home, ".config/systemd/user/shiphelm-gateway-start.service")
	ctl := func(args ...string) {
		t.Helper()
		out, err := exec.Command("systemctl", append([]string{"--user"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("systemctl %v: %v\n%s", args, err, out)
		}
	}
	cli := func(action string) {
		t.Helper()
		if out, err := exec.Command(wrapper, action).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", action, err, out)
		}
	}
	check := func(running bool) int {
		t.Helper()
		state, live, err := managedState(installedConfig(), port)
		if err != nil || live != running || (live && !state.Ready) {
			t.Fatalf("running=%v: %+v live=%v err=%v", running, state, live, err)
		}
		return state.PID
	}
	defer func() {
		exec.Command("systemctl", "--user", "disable", "--now", "shiphelm-gateway-start.service").Run()
		os.Remove(unitPath)
		exec.Command("systemctl", "--user", "daemon-reload").Run()
	}()
	if err = maintenance.SetAutostart(true); err != nil {
		t.Fatal(err)
	}
	if !maintenance.AutostartEnabled() {
		t.Fatal("autostart not enabled")
	}
	fixed, err := os.ReadFile(unitPath)
	if err != nil {
		t.Fatal(err)
	}
	// Negative control reproduces the historical unit's process cleanup.
	broken := strings.ReplaceAll(string(fixed), "RemainAfterExit=yes\n", "")
	if err = os.WriteFile(unitPath, []byte(broken), 0600); err != nil {
		t.Fatal(err)
	}
	ctl("daemon-reload")
	ctl("start", "shiphelm-gateway-start.service")
	time.Sleep(time.Second)
	check(false)
	t.Log("historical unit reproduced: detached Gateway exited after oneshot completion")

	// The upgraded server repairs the old unit during startup, without requiring
	// the user to toggle their existing enabled preference.
	body = strings.Replace(body, "export HOME=", "export GATEWAY_TEST_REPAIR_AUTOSTART=1 HOME=", 1)
	if err = os.WriteFile(wrapper, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	ctl("start", "shiphelm-gateway-start.service")
	time.Sleep(time.Second)
	first := check(true)
	ctl("is-active", "shiphelm-gateway-start.service")
	cli("start")
	if check(true) != first {
		t.Fatal("duplicate start spawned another process")
	}
	cli("stop")
	time.Sleep(time.Second)
	check(false)
	if !maintenance.AutostartEnabled() {
		t.Fatal("manual stop lost next-login preference")
	}
	cli("start")
	second := check(true)
	if second == first {
		t.Fatal("start did not create new server")
	}
	if err = maintenance.SetAutostart(false); err != nil {
		t.Fatal(err)
	}
	if maintenance.AutostartEnabled() {
		t.Fatal("existing disabled unit reported enabled")
	}
	if check(true) != second {
		t.Fatal("changing login preference stopped shared server")
	}
	if err = maintenance.SetAutostart(true); err != nil {
		t.Fatal(err)
	}
	if check(true) != second {
		t.Fatal("re-enabling restarted shared server")
	}
	cli("stop")
	check(false)
	// A fresh login starts the launcher again, even after a manual stop.
	ctl("stop", "shiphelm-gateway-start.service")
	ctl("start", "shiphelm-gateway-start.service")
	time.Sleep(time.Second)
	check(true)
	for path, want := range map[string]string{installedConfig(): config, bindingPath: "existing-test-binding"} {
		got, err := os.ReadFile(path)
		if err != nil || string(got) != want {
			t.Fatalf("changed historical configuration %s: %v", path, err)
		}
	}
	t.Log("login startup, idempotent start, manual stop, start again, disabled/enabled preference and next login passed")
}
