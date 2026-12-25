package device

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// WindowsCredentialStore persists Gateway device credentials encrypted with
// Windows DPAPI (current-user scope, CRYPTPROTECT_UI_FORBIDDEN) and bound to
// the backend environment via per-scope entropy.
type WindowsCredentialStore struct {
	BackendURL string
	StoreDir   string

	// Test seams for DPAPI and directory boundary checks; never log secrets.
	protect   func(plaintext, entropy []byte) ([]byte, error)
	unprotect func(ciphertext, entropy []byte) ([]byte, error)
	checkPath func(path string) error
}

func NewWindowsCredentialStore(backendURL string) *WindowsCredentialStore {
	return &WindowsCredentialStore{BackendURL: backendURL}
}

func (s *WindowsCredentialStore) storeDir() (string, error) {
	if strings.TrimSpace(s.StoreDir) != "" {
		return s.StoreDir, nil
	}
	return defaultCredentialsDir()
}

func (s *WindowsCredentialStore) entropy(account string) []byte {
	return []byte(credentialServiceName + ":" + account)
}

func (s *WindowsCredentialStore) verifyPath(path string) error {
	if s.checkPath != nil {
		return s.checkPath(path)
	}
	return verifyWindowsCredentialPath(path)
}

func (s *WindowsCredentialStore) Save(_ context.Context, credentials Credentials) error {
	account, err := scopeAccount(s.BackendURL)
	if err != nil {
		return err
	}
	if err := validateScopedCredentials(s.BackendURL, credentials); err != nil {
		return err
	}
	dir, err := s.storeDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return errors.New("无法创建受保护凭据目录")
	}
	if err := s.verifyPath(dir); err != nil {
		return err
	}

	plaintext, err := json.Marshal(credentials)
	if err != nil {
		return errors.New("无法编码 Gateway 凭据")
	}
	defer zeroBytes(plaintext)

	protectFn := s.protect
	if protectFn == nil {
		protectFn = dpapiProtect
	}
	ciphertext, err := protectFn(plaintext, s.entropy(account))
	if err != nil || len(ciphertext) == 0 {
		return errors.New("Windows DPAPI 加密 Gateway 凭据失败")
	}

	target := filepath.Join(dir, account+".dpapi")
	if info, err := os.Lstat(target); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return errors.New("受保护凭据路径不安全，拒绝写入")
		}
		if err := s.verifyPath(target); err != nil {
			return err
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
	if _, err := tmp.Write(ciphertext); err != nil {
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

func (s *WindowsCredentialStore) Load(_ context.Context) (Credentials, error) {
	account, err := scopeAccount(s.BackendURL)
	if err != nil {
		return Credentials{}, err
	}
	dir, err := s.storeDir()
	if err != nil {
		return Credentials{}, err
	}
	target := filepath.Join(dir, account+".dpapi")
	info, err := os.Lstat(target)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Credentials{}, ErrCredentialsNotFound
		}
		return Credentials{}, errors.New("无法读取受保护凭据文件")
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return Credentials{}, errors.New("受保护凭据文件类型无效")
	}
	if err := s.verifyPath(dir); err != nil {
		return Credentials{}, err
	}
	if err := s.verifyPath(target); err != nil {
		return Credentials{}, err
	}
	ciphertext, err := os.ReadFile(target)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Credentials{}, ErrCredentialsNotFound
		}
		return Credentials{}, errors.New("无法读取受保护凭据内容")
	}
	unprotectFn := s.unprotect
	if unprotectFn == nil {
		unprotectFn = dpapiUnprotect
	}
	plaintext, err := unprotectFn(ciphertext, s.entropy(account))
	if err != nil {
		return Credentials{}, errors.New("Windows DPAPI 解密 Gateway 凭据失败")
	}
	defer zeroBytes(plaintext)

	var credentials Credentials
	if err := json.Unmarshal(bytes.TrimSpace(plaintext), &credentials); err != nil {
		return Credentials{}, errors.New("受保护凭据内容已损坏，未新建绑定")
	}
	if err := validateScopedCredentials(s.BackendURL, credentials); err != nil {
		return Credentials{}, err
	}
	return credentials, nil
}

func (s *WindowsCredentialStore) Forget(_ context.Context) error {
	account, err := scopeAccount(s.BackendURL)
	if err != nil {
		return err
	}
	dir, err := s.storeDir()
	if err != nil {
		return err
	}
	target := filepath.Join(dir, account+".dpapi")
	if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.New("无法删除受保护的 Gateway 凭据文件")
	}
	return nil
}
