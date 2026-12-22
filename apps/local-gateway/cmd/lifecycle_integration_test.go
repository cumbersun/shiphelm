package cmd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"gateai_aicp/apps/local-gateway/internal/lifecycle"
	"gateai_aicp/apps/local-gateway/internal/maintenance"
	"io"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// A fake server in an isolated child: no real Keychain, provider or backend.
func TestManagedHelper(t *testing.T) {
	if os.Getenv("GATEWAY_TEST_CHILD") != "1" {
		return
	}
	port, _ := strconv.Atoi(os.Getenv("GATEWAY_TEST_PORT"))
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		os.Exit(2)
	}
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGTERM)
	closeControl, err := lifecycle.Current.Serve(managementDir(), lifecycle.Status{PID: os.Getpid(), Port: port, Config: os.Getenv("GATEWAY_TEST_CONFIG"), Backend: helperBackend(), Version: "test"})
	if err != nil {
		os.Exit(3)
	}
	if os.Getenv("GATEWAY_TEST_REPAIR_AUTOSTART") == "1" {
		if err := maintenance.RepairAutostart(); err != nil {
			os.Exit(4)
		}
	}
	lifecycle.Current.Ready()
	lifecycle.Current.Connection(true, true)
	lifecycle.Current.Guard(func(pause bool) error {
		if _, err := os.Stat(filepath.Join(homeDir(), "busy")); pause && err == nil {
			return errors.New("有任务执行中")
		}
		return nil
	})
	<-quit
	ln.Close()
	closeControl()
	os.Exit(0)
}

func TestManagedStartStopRestartAndForeignPort(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "gw-manager-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	t.Setenv("HOME", dir)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	path := installedConfig()
	t.Setenv("GATEWAY_TEST_CHILD", "1")
	t.Setenv("GATEWAY_TEST_PORT", strconv.Itoa(port))
	t.Setenv("GATEWAY_TEST_CONFIG", path)
	binary, _ := os.Executable()
	wrapper := filepath.Join(dir, "fake-gateway")
	if err = os.WriteFile(wrapper, []byte(fmt.Sprintf("#!/bin/sh\nexec %q -test.run=TestManagedHelper -- \"$@\"\n", binary)), 0700); err != nil {
		t.Fatal(err)
	}
	old := managedExecutable
	managedExecutable = func() (string, error) { return wrapper, nil }
	defer func() { managedExecutable = old }()
	defer stopManaged(path, port, io.Discard)
	if err = startManaged(path, port, io.Discard); err != nil {
		t.Fatal(err)
	}
	first, _, err := managedState(path, port)
	if err != nil {
		t.Fatal(err)
	}
	if err = startManaged(path, port, io.Discard); err != nil {
		t.Fatal(err)
	}
	same, _, _ := managedState(path, port)
	if first.PID != same.PID {
		t.Fatal("duplicate start")
	}
	// Exercise the real bind command orchestration, mocking only token exchange.
	before := fmt.Sprintf(`{"BackendURL":"https://test.example","Port":%d,"AllowedOrigins":["https://front.example"],"ConversationAllowedOrigins":["https://front.example"],"WorkingDir":"/keep"}`, port)
	if err = os.WriteFile(path, []byte(before), 0600); err != nil {
		t.Fatal(err)
	}
	oldPath, oldURL, oldToken, oldExchange := cfgPath, serviceBackendURL, serviceBindToken, exchangeBinding
	defer func() {
		cfgPath, serviceBackendURL, serviceBindToken, exchangeBinding = oldPath, oldURL, oldToken, oldExchange
	}()
	cfgPath, serviceBackendURL, serviceBindToken = "", "https://test.example", "fake-token"
	calls := 0
	exchangeBinding = func(context.Context, string, string, string) error {
		calls++
		return errors.New("fake backend unavailable")
	}
	bindCommand, _, _ := rootCmd.Find([]string{"service", "bind"})
	if err = bindCommand.RunE(bindCommand, nil); err == nil {
		t.Fatal("accepted failed exchange")
	}
	still, _, _ := managedState(path, port)
	if still.PID != first.PID || calls != 1 {
		t.Fatal("failed bind restarted server")
	}
	if err = os.WriteFile(filepath.Join(dir, "busy"), []byte("1"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = bindCommand.RunE(bindCommand, nil); err == nil || calls != 1 {
		t.Fatal("busy binding consumed token")
	}
	if err = os.Remove(filepath.Join(dir, "busy")); err != nil {
		t.Fatal(err)
	}
	exchangeBinding = func(context.Context, string, string, string) error { calls++; return nil }
	if err = bindCommand.RunE(bindCommand, nil); err != nil {
		t.Fatal(err)
	}
	rebound, _, _ := managedState(path, port)
	if rebound.PID == first.PID || calls != 2 {
		t.Fatal("binding did not restart")
	}
	data, _ := os.ReadFile(path)
	if string(data) != before {
		t.Fatal("binding changed installation config")
	}
	// Explicit -f saves credentials but leaves a running developer server intact.
	cfgPath = path
	var output bytes.Buffer
	bindCommand.SetOut(&output)
	defer bindCommand.SetOut(nil)
	if err = bindCommand.RunE(bindCommand, nil); err != nil {
		t.Fatal(err)
	}
	developer, running, err := managedState(path, port)
	if err != nil || !running || developer.PID != rebound.PID || calls != 3 {
		t.Fatal("development binding must save credentials without restarting")
	}
	if !strings.Contains(output.String(), "手动重启") || strings.Contains(output.String(), "正在自动重启") {
		t.Fatal("development binding must explain manual restart")
	}
	if err = stopManaged(path+".other", port, io.Discard); err == nil {
		t.Fatal("stopped different configuration")
	}
	if err = stopManaged(path, port, io.Discard); err != nil {
		t.Fatal(err)
	}
	// Binding while stopped must not start a developer server either.
	if err = bindCommand.RunE(bindCommand, nil); err != nil {
		t.Fatal(err)
	}
	if _, running, err := managedState(path, port); err != nil || running || calls != 4 {
		t.Fatal("development binding unexpectedly started a server")
	}
	data, _ = os.ReadFile(path)
	if string(data) != before {
		t.Fatal("development binding changed configuration")
	}
	if err = startManaged(path, port, io.Discard); err != nil {
		t.Fatal(err)
	}
	second, _, _ := managedState(path, port)
	if second.PID == first.PID {
		t.Fatal("restart reused process")
	}
	if err = stopManaged(path, port, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err = stopManaged(path, port, io.Discard); err != nil {
		t.Fatal(err)
	}
	foreign, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatal(err)
	}
	defer foreign.Close()
	if err = startManaged(path, port, io.Discard); err == nil {
		t.Fatal("foreign port accepted")
	}
	if err = stopManaged(path, port, io.Discard); err == nil {
		t.Fatal("foreign service stopped")
	}
}

func helperBackend() string {
	if v := os.Getenv("GATEWAY_TEST_BACKEND"); v != "" {
		return v
	}
	return "https://test.example"
}
