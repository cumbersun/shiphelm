//go:build darwin

package device

func newPlatformCredentialStore(backendURL string) ProtectedCredentialStore {
	return MacKeychain{BackendURL: backendURL}
}
