package maintenance

import (
	"context"
	"errors"
	"fmt"
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// RunAtLoad calls the same idempotent start command used by the desktop.
// No KeepAlive: an explicit stop must stay stopped until start or next login.
func LaunchAgent(binary string) string {
	return `<?xml version="1.0" encoding="UTF-8"?><!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd"><plist version="1.0"><dict><key>Label</key><string>io.shiphelm.gateway-start</string><key>ProgramArguments</key><array><string>` + html.EscapeString(binary) + `</string><string>start</string></array><key>RunAtLoad</key><true/><key>KeepAlive</key><false/></dict></plist>`
}
func AutostartSupported() bool { return runtime.GOOS == "darwin" || runtime.GOOS == "linux" }
func autostartPath() string {
	home, _ := os.UserHomeDir()
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library/LaunchAgents/io.shiphelm.gateway-start.plist")
	}
	return filepath.Join(home, ".config/systemd/user/shiphelm-gateway-start.service")
}
func AutostartEnabled() bool {
	if runtime.GOOS == "linux" {
		return systemdAutostartEnabled(runSystemctl)
	}
	_, err := os.Stat(autostartPath())
	return err == nil
}

type systemctlRunner func(...string) ([]byte, error)

func runSystemctl(args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "systemctl", append([]string{"--user"}, args...)...).CombinedOutput()
}

func systemdEnabled(run systemctlRunner) (bool, error) {
	out, err := run("is-enabled", "shiphelm-gateway-start.service")
	switch strings.TrimSpace(string(out)) {
	case "enabled":
		return err == nil, err
	case "disabled", "not-found", "masked", "static", "indirect", "linked", "linked-runtime", "enabled-runtime", "masked-runtime", "alias", "generated", "transient":
		// Runtime-only registration does not survive the next login.
		return false, nil
	default:
		if err == nil {
			err = errors.New("unexpected systemd state")
		}
		return false, fmt.Errorf("无法读取登录启动状态：%s: %w", strings.TrimSpace(string(out)), err)
	}
}

func systemdAutostartEnabled(run systemctlRunner) bool {
	enabled, err := systemdEnabled(run)
	return err == nil && enabled
}

// Keep the login launcher active after start exits so systemd does not clean up
// its detached Gateway child. No restart policy: an explicit CLI stop stays stopped.
func systemdUnit(binary string) string {
	return fmt.Sprintf("[Unit]\nDescription=ShipHelm local connection\n[Service]\nType=oneshot\nRemainAfterExit=yes\nExecStart=\"%s\" start\n[Install]\nWantedBy=default.target\n", systemdPath(binary))
}
func SetAutostart(enabled bool) error {
	if !AutostartSupported() {
		return fmt.Errorf("当前系统暂不支持登录启动")
	}
	path := autostartPath()
	home, _ := os.UserHomeDir()
	binary := filepath.Join(home, ".local/bin/shiphelm-gateway")
	if runtime.GOOS == "darwin" {
		// Registration applies at next login. Avoid bootstrapping a second start during maintenance.
		if !enabled {
			err := os.Remove(path)
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		return os.WriteFile(path, []byte(LaunchAgent(binary)), 0600)
	}
	return setSystemdAutostart(path, binary, enabled, runSystemctl)
}

func setSystemdAutostart(path, binary string, enabled bool, run systemctlRunner) error {
	previous, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	existed := err == nil
	if !enabled && !existed {
		return nil
	}
	wasEnabled := false
	if existed {
		wasEnabled, err = systemdEnabled(run)
		if err != nil {
			return err
		}
	}
	if !enabled {
		// Keep the unit file (and any historical settings). Disabling login startup
		// must not stop the shared server or affect a running task.
		if !wasEnabled {
			return nil
		}
		if out, err := run("disable", "shiphelm-gateway-start.service"); err != nil {
			return fmt.Errorf("关闭登录启动失败：%s: %w", out, err)
		}
		return nil
	}
	mode := os.FileMode(0600)
	if existed {
		stat, err := os.Stat(path)
		if err != nil {
			return err
		}
		mode = stat.Mode().Perm()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	if err := writeAutostartFile(path, []byte(systemdUnit(binary)), mode); err != nil {
		return err
	}
	rollback := func(cause error, enableAttempted bool) error {
		var restoreErr error
		if enableAttempted && !wasEnabled {
			if out, err := run("disable", "shiphelm-gateway-start.service"); err != nil {
				restoreErr = fmt.Errorf("恢复登录启动状态失败：%s: %w", out, err)
			}
		}
		if existed {
			restoreErr = errors.Join(restoreErr, writeAutostartFile(path, previous, mode))
		} else {
			restoreErr = errors.Join(restoreErr, os.Remove(path))
		}
		if out, err := run("daemon-reload"); err != nil {
			restoreErr = errors.Join(restoreErr, fmt.Errorf("重新加载原登录启动配置失败：%s: %w", out, err))
		}
		return errors.Join(cause, restoreErr)
	}
	if out, err := run("daemon-reload"); err != nil {
		return rollback(fmt.Errorf("加载登录启动失败：%s: %w", out, err), false)
	}
	if out, err := run("enable", "shiphelm-gateway-start.service"); err != nil {
		return rollback(fmt.Errorf("开启登录启动失败：%s: %w", out, err), true)
	}
	return nil
}

func writeAutostartFile(path string, data []byte, mode os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".shiphelm-gateway-start-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if err = f.Chmod(mode); err != nil {
		return err
	}
	if _, err = f.Write(data); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func systemdPath(p string) string {
	return strings.NewReplacer("%", "%%", "\\", "\\\\", "\"", "\\\"").Replace(p)
}

// RepairAutostart migrates only our exact historical generated unit. It neither
// enables a disabled preference nor rewrites user-customized/legacy system units.
func RepairAutostart() error {
	if runtime.GOOS != "linux" {
		return nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	return repairSystemdAutostart(autostartPath(), filepath.Join(home, ".local/bin/shiphelm-gateway"), runSystemctl)
}

func repairSystemdAutostart(path, binary string, run systemctlRunner) error {
	previous, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	fixed := systemdUnit(binary)
	if string(previous) != strings.ReplaceAll(fixed, "RemainAfterExit=yes\n", "") {
		return nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if err = writeAutostartFile(path, []byte(fixed), info.Mode().Perm()); err != nil {
		return err
	}
	if out, err := run("daemon-reload"); err != nil {
		restoreErr := writeAutostartFile(path, previous, info.Mode().Perm())
		_, reloadErr := run("daemon-reload")
		return errors.Join(fmt.Errorf("修复登录启动失败：%s: %w", out, err), restoreErr, reloadErr)
	}
	return nil
}
