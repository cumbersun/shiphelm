//go:build windows

package device

func newPlatformCredentialStore(backendURL string) ProtectedCredentialStore {
	return NewWindowsCredentialStore(backendURL)
}
