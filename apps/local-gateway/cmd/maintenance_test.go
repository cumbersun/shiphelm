package cmd

import (
	"bytes"
	"fmt"
	"gateai_aicp/apps/local-gateway/internal/maintenance"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestAtomicBinaryReplacement(t *testing.T) {
	dir := t.TempDir()
	s, d := filepath.Join(dir, "new"), filepath.Join(dir, "installed")
	os.WriteFile(s, []byte("new"), 0700)
	os.WriteFile(d, []byte("old"), 0700)
	if err := copyMaintenanceFile("missing", d); err == nil {
		t.Fatal("missing accepted")
	}
	b, _ := os.ReadFile(d)
	if string(b) != "old" {
		t.Fatal("destroyed old")
	}
	if err := copyMaintenanceFile(s, d); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(d)
	if string(b) != "new" {
		t.Fatal("not replaced")
	}
}

func TestMaintenanceWorkerRestartAndRollback(t *testing.T) {
	for _, rollback := range []bool{false, true} {
		t.Run(fmt.Sprint(rollback), func(t *testing.T) {
			dir, e := os.MkdirTemp("/tmp", "gw-worker-")
			if e != nil {
				t.Fatal(e)
			}
			defer os.RemoveAll(dir)
			t.Setenv("HOME", dir)
			listener, e := net.Listen("tcp", "127.0.0.1:0")
			if e != nil {
				t.Fatal(e)
			}
			port := listener.Addr().(*net.TCPAddr).Port
			listener.Close()
			backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprint(w, `{"code":200,"data":{"latest_version":"test","download_dir":"https://release.test"}}`)
			}))
			defer backend.Close()
			t.Setenv("GATEWAY_TEST_CHILD", "1")
			t.Setenv("GATEWAY_TEST_PORT", strconv.Itoa(port))
			t.Setenv("GATEWAY_TEST_CONFIG", installedConfig())
			t.Setenv("GATEWAY_TEST_BACKEND", backend.URL)
			os.MkdirAll(managementDir(), 0700)
			os.MkdirAll(filepath.Join(dir, ".local/bin"), 0700)
			binary, _ := os.Executable()
			wrapper := filepath.Join(dir, ".local/bin/shiphelm-gateway")
			oldBody := []byte(fmt.Sprintf("#!/bin/sh\nexec %q -test.run=TestManagedHelper -- \"$@\"\n", binary))
			os.WriteFile(wrapper, oldBody, 0700)
			config := fmt.Sprintf(`{"BackendURL":%q,"Port":%d,"WorkingDir":"/keep"}`, backend.URL, port)
			os.WriteFile(installedConfig(), []byte(config), 0600)
			oldExec, oldFetch, oldPath := managedExecutable, fetchMaintenanceRelease, cfgPath
			defer func() { managedExecutable = oldExec; fetchMaintenanceRelease = oldFetch; cfgPath = oldPath }()
			cfgPath = ""
			managedExecutable = func() (string, error) { return wrapper, nil }
			if e = startManaged(installedConfig(), port, io.Discard); e != nil {
				t.Fatal(e)
			}
			defer stopManaged(installedConfig(), port, io.Discard)
			before, _, _ := managedState(installedConfig(), port)
			work, _ := os.MkdirTemp(managementDir(), "maintenance-")
			action := "restart"
			if rollback {
				action = "update"
			}
			maintenance.Save(managementDir(), maintenance.Job{ID: filepath.Base(work), Action: action, Status: "running", StartedAt: time.Now()})
			os.WriteFile(filepath.Join(work, "request.json"), []byte(fmt.Sprintf(`{"action":%q}`, action)), 0600)
			fetchMaintenanceRelease = func(base, target, dest string) error { return os.WriteFile(dest, []byte("#!/bin/sh\nexit 1\n"), 0700) }
			e = runMaintenance(work)
			if (e != nil) != rollback {
				t.Fatalf("rollback=%v error=%v", rollback, e)
			}
			after, live, e := managedState(installedConfig(), port)
			if e != nil || !live || !after.Ready || after.PID == before.PID {
				t.Fatalf("service not recovered: %+v %v", after, e)
			}
			body, _ := os.ReadFile(installedConfig())
			if string(body) != config {
				t.Fatal("changed user configuration")
			}
			body, _ = os.ReadFile(wrapper)
			if !bytes.Equal(body, oldBody) {
				t.Fatal("original binary not preserved")
			}
			job := maintenance.Load(managementDir())
			if job == nil || (job.Status == "failed") != rollback {
				t.Fatalf("incorrect durable result %+v", job)
			}
			if _, e = os.Stat(filepath.Join(work, "request.json")); !os.IsNotExist(e) {
				t.Fatal("request credential file retained")
			}
		})
	}
}
