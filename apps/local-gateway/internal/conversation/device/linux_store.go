//go:build unix

package device

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// LinuxCredentialStore stores Gateway device credentials in the Linux Secret
// Service keyring (via secret-tool with stdin transfer, never argv) when
// available, and falls back to an owner-only 0700/0600 file with an explicit
// redacted warning when Secret Service is unavailable.
type LinuxCredentialStore struct {
	BackendURL  string
	FallbackDir string
	Logf        func(string, ...any)

	// Test seams for OS boundaries; never log secrets or command stdin/stdout.
	lookPath      func(string) (string, error)
	hasDBus       func() bool
	runSecretTool func(ctx context.Context, binary string, stdin []byte, args ...string) ([]byte, error)
}

func NewLinuxCredentialStore(backendURL string) *LinuxCredentialStore {
	return &LinuxCredentialStore{BackendURL: backendURL}
}

func (s *LinuxCredentialStore) logf(format string, args ...any) {
	if s.Logf != nil {
		s.Logf(format, args...)
		return
	}
	log.Printf(format, args...)
}

func (s *LinuxCredentialStore) secretToolBinary() (string, bool) {
	hasDBus := s.hasDBus
	if hasDBus == nil {
		hasDBus = func() bool { return strings.TrimSpace(os.Getenv("DBUS_SESSION_BUS_ADDRESS")) != "" }
	}
	if !hasDBus() {
		return "", false
	}
	lookPath := s.lookPath
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	bin, err := lookPath("secret-tool")
	if err != nil || strings.TrimSpace(bin) == "" {
		return "", false
	}
	return bin, true
}

func (s *LinuxCredentialStore) execSecretTool(ctx context.Context, binary string, stdin []byte, args ...string) ([]byte, error) {
	if s.runSecretTool != nil {
		return s.runSecretTool(ctx, binary, stdin, args...)
	}
	cmd := exec.CommandContext(ctx, binary, args...)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func (s *LinuxCredentialStore) fallbackDir() (string, error) {
	if strings.TrimSpace(s.FallbackDir) != "" {
		return s.FallbackDir, nil
	}
	return defaultCredentialsDir()
}

func (s *LinuxCredentialStore) fallbackPath(account string) (string, error) {
	dir, err := s.fallbackDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, account+".json"), nil
}

func (s *LinuxCredentialStore) Save(ctx context.Context, credentials Credentials) error {
	account, err := scopeAccount(s.BackendURL)
	if err != nil {
		return err
	}
	if err := validateScopedCredentials(s.BackendURL, credentials); err != nil {
		return err
	}
	data, err := json.Marshal(credentials)
	if err != nil {
		return errors.New("无法编码 Gateway 凭据")
	}
	defer zeroBytes(data)

	if bin, ok := s.secretToolBinary(); ok {
		_, err := s.execSecretTool(
			ctx,
			bin,
			data,
			"store",
			"--label=ShipHelm Local Gateway",
			"service", credentialServiceName,
			"account", account,
		)
		if err == nil {
			// Clean up any stale fallback file so only keyring holds the secret.
			if p, pErr := s.fallbackPath(account); pErr == nil {
				_ = os.Remove(p)
			}
			return nil
		}
		s.logf("[device-credentials] linux secret-service store unavailable; falling back to 0600 protected file")
	} else {
		s.logf("[device-credentials] linux secret-service unavailable; falling back to 0600 protected file")
	}

	return s.saveFallbackFile(account, data)
}

func (s *LinuxCredentialStore) Load(ctx context.Context) (Credentials, error) {
	account, err := scopeAccount(s.BackendURL)
	if err != nil {
		return Credentials{}, err
	}

	if bin, ok := s.secretToolBinary(); ok {
		out, err := s.execSecretTool(
			ctx,
			bin,
			nil,
			"lookup",
			"service", credentialServiceName,
			"account", account,
		)
		if err == nil {
			defer zeroBytes(out)
			trimmed := bytes.TrimSpace(out)
			if len(trimmed) > 0 {
				var credentials Credentials
				if err := json.Unmarshal(trimmed, &credentials); err != nil {
					return Credentials{}, errors.New("无法解析 Linux Secret Service 中的 Gateway 凭据")
				}
				if err := validateScopedCredentials(s.BackendURL, credentials); err != nil {
					return Credentials{}, err
				}
				return credentials, nil
			}
		} else if !isSecretToolNotFound(err) {
			s.logf("[device-credentials] linux secret-service lookup unavailable; checking 0600 protected fallback file")
		}
	}

	return s.loadFallbackFile(account)
}

func (s *LinuxCredentialStore) Forget(ctx context.Context) error {
	account, err := scopeAccount(s.BackendURL)
	if err != nil {
		return err
	}
	var firstErr error
	if bin, ok := s.secretToolBinary(); ok {
		if _, err := s.execSecretTool(
			ctx,
			bin,
			nil,
			"clear",
			"service", credentialServiceName,
			"account", account,
		); err != nil && !isSecretToolNotFound(err) {
			firstErr = errors.New("无法清除 Linux Secret Service 中的 Gateway 凭据")
		}
	}
	path, err := s.fallbackPath(account)
	if err != nil {
		if firstErr != nil {
			return firstErr
		}
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.New("无法删除受保护的 Gateway 凭据文件")
	}
	return firstErr
}

func (s *LinuxCredentialStore) saveFallbackFile(account string, data []byte) error {
	dir, err := s.fallbackDir()
	if err != nil {
		return err
	}
	if err := ensurePrivateCredentialDirUnix(dir); err != nil {
		return err
	}
	target := filepath.Join(dir, account+".json")
	if info, err := os.Lstat(target); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return errors.New("受保护凭据路径不安全，拒绝写入")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return errors.New("无法检查受保护凭据路径")
	}

	tmp, err := os.CreateTemp(dir, ".cred-*.tmp")
	if err != nil {
		return errors.New("无法创建受保护凭据临时文件")
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		return errors.New("无法设置受保护凭据文件权限")
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return errors.New("无法写入受保护凭据文件")
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return errors.New("无法落盘受保护凭据文件")
	}
	if err := tmp.Close(); err != nil {
		return errors.New("无法关闭受保护凭据文件")
	}
	if err := os.Rename(tmpPath, target); err != nil {
		return errors.New("无法提交受保护凭据文件")
	}
	cleanup = false
	return nil
}

func (s *LinuxCredentialStore) loadFallbackFile(account string) (Credentials, error) {
	dir, err := s.fallbackDir()
	if err != nil {
		return Credentials{}, err
	}
	target := filepath.Join(dir, account+".json")
	if _, err := os.Lstat(target); errors.Is(err, os.ErrNotExist) {
		return Credentials{}, ErrCredentialsNotFound
	}
	if err := verifyPrivateCredentialDirUnix(dir); err != nil {
		return Credentials{}, err
	}
	f, err := os.OpenFile(target, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Credentials{}, ErrCredentialsNotFound
		}
		return Credentials{}, errors.New("无法读取受保护凭据文件")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return Credentials{}, errors.New("受保护凭据文件类型无效")
	}
	if info.Mode().Perm()&0077 != 0 {
		return Credentials{}, errors.New("受保护凭据文件权限过宽（必须为 0600），拒绝读取")
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != uint32(os.Getuid()) {
		return Credentials{}, errors.New("受保护凭据文件属主无效，拒绝读取")
	}
	raw, err := io.ReadAll(io.LimitReader(f, 64<<10))
	if err != nil {
		return Credentials{}, errors.New("无法读取受保护凭据内容")
	}
	defer zeroBytes(raw)
	var credentials Credentials
	if err := json.Unmarshal(bytes.TrimSpace(raw), &credentials); err != nil {
		return Credentials{}, errors.New("受保护凭据文件已损坏，未新建绑定")
	}
	if err := validateScopedCredentials(s.BackendURL, credentials); err != nil {
		return Credentials{}, err
	}
	return credentials, nil
}

func ensurePrivateCredentialDirUnix(dir string) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return errors.New("无法创建受保护凭据目录")
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("受保护凭据目录不安全")
	}
	if err := os.Chmod(dir, 0700); err != nil {
		return errors.New("无法设置受保护凭据目录权限")
	}
	return verifyPrivateCredentialDirUnix(dir)
}

func verifyPrivateCredentialDirUnix(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("受保护凭据目录不安全")
	}
	if info.Mode().Perm()&0077 != 0 {
		return errors.New("受保护凭据目录权限过宽（必须为 0700），拒绝访问")
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != uint32(os.Getuid()) {
		return errors.New("受保护凭据目录属主无效，拒绝访问")
	}
	return nil
}

func isSecretToolNotFound(err error) bool {
	if errors.Is(err, ErrCredentialsNotFound) {
		return true
	}
	var exit *exec.ExitError
	return errors.As(err, &exit) && exit.ExitCode() == 1
}
