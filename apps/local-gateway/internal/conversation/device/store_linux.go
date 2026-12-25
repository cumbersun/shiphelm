//go:build linux

package device

func newPlatformCredentialStore(backendURL string) ProtectedCredentialStore {
	return NewLinuxCredentialStore(backendURL)
}
