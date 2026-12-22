package providersetup

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
)

func privateDirectory(path string) error {
	if err := os.MkdirAll(path, 0700); err != nil {
		return setupError("install_failed")
	}
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return setupError("invalid_install_path")
	}
	if err = os.Chmod(path, 0700); err != nil {
		return setupError("install_failed")
	}
	return nil
}

// Identity protects selection and process ownership. Release download and
// extraction policy belongs to the official installers.
func binaryIdentity(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
		return "", setupError("invalid_executable")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", setupError("invalid_executable")
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return "", setupError("invalid_executable")
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
