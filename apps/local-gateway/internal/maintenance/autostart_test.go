package maintenance

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAutostartDoesNotRespawnExplicitStop(t *testing.T) {
	b := LaunchAgent("/Users/a&b/.local/bin/shiphelm-gateway")
	if strings.Contains(b, "<key>KeepAlive</key><true/>") || !strings.Contains(b, "a&amp;b") || !strings.Contains(b, "<string>start</string>") {
		t.Fatal(b)
	}
}

// systemctl is the dependency boundary; production file writes and rollback run unchanged.
type fakeSystemctl struct {
	enabled bool
	fail    string
	calls   []string
}

func (f *fakeSystemctl) run(args ...string) ([]byte, error) {
	call := strings.Join(args, " ")
	f.calls = append(f.calls, call)
	if args[0] == "is-enabled" {
		if f.fail == "is-enabled" {
			return []byte("Failed to connect to bus"), errors.New("no user bus")
		}
		if f.enabled {
			return []byte("enabled\n"), nil
		}
		return []byte("disabled\n"), errors.New("exit 1")
	}
	if args[0] == f.fail {
		return []byte("test failure"), errors.New("test failure")
	}
	switch args[0] {
	case "enable":
		f.enabled = true
	case "disable":
		f.enabled = false
	case "daemon-reload":
	default:
		return nil, fmt.Errorf("unexpected systemctl mutation: %s", call)
	}
	return nil, nil
}

func TestSystemdLoginUnitKeepsDetachedServer(t *testing.T) {
	body := systemdUnit("/home/a b/100%/gateway")
	for _, want := range []string{"Type=oneshot\n", "RemainAfterExit=yes\n", `ExecStart="/home/a b/100%%/gateway" start`} {
		if !strings.Contains(body, want) {
			t.Errorf("unit missing %q: %s", want, body)
		}
	}
	if strings.Contains(body, "Restart=") || strings.Contains(body, "ExecStop=") {
		t.Fatal("login launcher must not respawn or stop a shared service")
	}
}

func TestSystemdEnabledUsesManagerState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shiphelm-gateway-start.service")
	if err := os.WriteFile(path, []byte("old unit"), 0640); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		enabled bool
		fail    string
		want    bool
	}{
		{"enabled", true, "", true}, {"disabled file exists", false, "", false}, {"user bus unavailable", true, "is-enabled", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeSystemctl{enabled: tc.enabled, fail: tc.fail}
			if got := systemdAutostartEnabled(f.run); got != tc.want {
				t.Fatalf("enabled = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSystemdEnableFailurePreservesExistingInstallation(t *testing.T) {
	for _, failure := range []string{"daemon-reload", "enable"} {
		for _, existing := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/existing=%v", failure, existing), func(t *testing.T) {
				dir := t.TempDir()
				path := filepath.Join(dir, "shiphelm-gateway-start.service")
				old := []byte("# historical unit with custom settings\n")
				if existing {
					if err := os.WriteFile(path, old, 0640); err != nil {
						t.Fatal(err)
					}
				}
				config := filepath.Join(dir, "config.json")
				if err := os.WriteFile(config, []byte("existing config and binding"), 0600); err != nil {
					t.Fatal(err)
				}
				f := &fakeSystemctl{enabled: existing, fail: failure}
				if err := setSystemdAutostart(path, "/home/test/.local/bin/shiphelm-gateway", true, f.run); err == nil {
					t.Fatal("expected enable failure")
				}
				data, err := os.ReadFile(path)
				if existing {
					if err != nil || string(data) != string(old) {
						t.Fatalf("old unit not restored: %q %v", data, err)
					}
					st, _ := os.Stat(path)
					if st.Mode().Perm() != 0640 {
						t.Fatal("old permissions changed")
					}
				} else if !os.IsNotExist(err) {
					t.Fatal("failed first enable left a unit file")
				}
				if got := systemdAutostartEnabled(f.run); got != existing {
					t.Fatalf("enabled = %v, want %v", got, existing)
				}
				data, _ = os.ReadFile(config)
				if string(data) != "existing config and binding" {
					t.Fatal("changed config")
				}
			})
		}
	}
}

func TestSystemdEnableDisableAndEnableAgain(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shiphelm-gateway-start.service")
	f := &fakeSystemctl{}
	for _, enabled := range []bool{false, true, true, false, false, true} {
		if err := setSystemdAutostart(path, "/home/test/.local/bin/shiphelm-gateway", enabled, f.run); err != nil {
			t.Fatalf("set %v: %v", enabled, err)
		}
		if got := systemdAutostartEnabled(f.run); got != enabled {
			t.Fatalf("enabled = %v, want %v", got, enabled)
		}
	}
	for _, call := range f.calls {
		if strings.Contains(call, "--now") || strings.HasPrefix(call, "start ") || strings.HasPrefix(call, "stop ") {
			t.Fatalf("changed running shared service: %s", call)
		}
	}
}

func TestSystemdMissingManagerDoesNotChangeHistoricalUnit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shiphelm-gateway-start.service")
	before := []byte("# existing unit\n")
	if err := os.WriteFile(path, before, 0600); err != nil {
		t.Fatal(err)
	}
	f := &fakeSystemctl{enabled: true, fail: "is-enabled"}
	if err := setSystemdAutostart(path, "/home/test/gateway", true, f.run); err == nil {
		t.Fatal("accepted unavailable manager")
	}
	got, _ := os.ReadFile(path)
	if string(got) != string(before) || len(f.calls) != 1 {
		t.Fatal("changed installation without reading prior state")
	}
}

func TestSystemdDisableFailurePreservesPreference(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shiphelm-gateway-start.service")
	before := []byte("# historical unit\n")
	if err := os.WriteFile(path, before, 0640); err != nil {
		t.Fatal(err)
	}
	f := &fakeSystemctl{enabled: true, fail: "disable"}
	if err := setSystemdAutostart(path, "/home/test/gateway", false, f.run); err == nil {
		t.Fatal("accepted failed disable")
	}
	got, _ := os.ReadFile(path)
	if string(got) != string(before) || !systemdAutostartEnabled(f.run) {
		t.Fatal("lost historical preference")
	}
}

func TestSystemdPartialEnableFailureRollsBackDisabledHistoricalUnit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shiphelm-gateway-start.service")
	before := []byte("# disabled historical unit\n")
	if err := os.WriteFile(path, before, 0640); err != nil {
		t.Fatal(err)
	}
	f := &fakeSystemctl{}
	run := func(args ...string) ([]byte, error) {
		if args[0] == "enable" {
			// systemctl can create some links before reporting an error.
			f.enabled = true
			return []byte("partial enable failed"), errors.New("partial failure")
		}
		return f.run(args...)
	}
	if err := setSystemdAutostart(path, "/home/test/gateway", true, run); err == nil {
		t.Fatal("accepted partial failure")
	}
	got, _ := os.ReadFile(path)
	if string(got) != string(before) || systemdAutostartEnabled(f.run) {
		t.Fatal("did not restore disabled historical installation")
	}
}

func TestSystemdRepairPreservesHistoricalPreference(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(fmt.Sprint(enabled), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "shiphelm-gateway-start.service")
			binary := "/home/test/gateway"
			old := strings.ReplaceAll(systemdUnit(binary), "RemainAfterExit=yes\n", "")
			if err := os.WriteFile(path, []byte(old), 0640); err != nil {
				t.Fatal(err)
			}
			f := &fakeSystemctl{enabled: enabled}
			if err := repairSystemdAutostart(path, binary, f.run); err != nil {
				t.Fatal(err)
			}
			got, _ := os.ReadFile(path)
			if string(got) != systemdUnit(binary) {
				t.Fatal("historical unit not repaired")
			}
			if f.enabled != enabled || strings.Join(f.calls, ",") != "daemon-reload" {
				t.Fatalf("changed preference or running service: %v", f.calls)
			}
			info, _ := os.Stat(path)
			if info.Mode().Perm() != 0640 {
				t.Fatal("permissions changed")
			}
			if err := repairSystemdAutostart(path, binary, f.run); err != nil {
				t.Fatal(err)
			}
			if len(f.calls) != 1 {
				t.Fatal("repeated migration")
			}
		})
	}
}

func TestSystemdRepairFailureAndCustomUnit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shiphelm-gateway-start.service")
	binary := "/home/test/gateway"
	old := strings.ReplaceAll(systemdUnit(binary), "RemainAfterExit=yes\n", "")
	if err := os.WriteFile(path, []byte(old), 0600); err != nil {
		t.Fatal(err)
	}
	f := &fakeSystemctl{enabled: true, fail: "daemon-reload"}
	if err := repairSystemdAutostart(path, binary, f.run); err == nil {
		t.Fatal("accepted failed repair")
	}
	got, _ := os.ReadFile(path)
	if string(got) != old {
		t.Fatal("did not restore old unit")
	}
	custom := old + "# custom user unit\n"
	if err := os.WriteFile(path, []byte(custom), 0600); err != nil {
		t.Fatal(err)
	}
	f.calls = nil
	if err := repairSystemdAutostart(path, binary, f.run); err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(path)
	if string(got) != custom || len(f.calls) != 0 {
		t.Fatal("changed custom unit")
	}
}
