//go:build !darwin

package providersetup

import "context"

// macOS BSD `ps -o comm=` process identity inspection is excluded on non-Darwin
// targets. Native Linux/Windows process ownership support is tracked in Stage 3 (S3-5).
func inspectProcess(_ context.Context, _ int) (processIdentity, error) {
	return processIdentity{}, setupError("process_identity_unavailable")
}
