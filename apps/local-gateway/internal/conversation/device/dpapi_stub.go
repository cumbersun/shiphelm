//go:build !windows

package device

import "errors"

func dpapiProtect(_, _ []byte) ([]byte, error) {
	return nil, errors.New("Windows DPAPI is only available on Windows")
}

func dpapiUnprotect(_, _ []byte) ([]byte, error) {
	return nil, errors.New("Windows DPAPI is only available on Windows")
}

func verifyWindowsCredentialPath(_ string) error {
	return nil
}
