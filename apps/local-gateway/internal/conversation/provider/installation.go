package provider

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

// Version is optional metadata for permission support, not an execution gate.
func probeInstallation(ctx context.Context, name Name, protocol string) (Capability, error) {
	path, err := resolveProviderExecutable(ctx, name)
	if err != nil {
		return Capability{}, err
	}
	cap := Capability{Installed: true, Protocol: protocol}
	if out, err := exec.CommandContext(ctx, path, "--version").Output(); err == nil {
		cap.Version = strings.TrimSpace(string(out))
	}
	return cap, nil
}

// IsInstalled shares execution's executable resolution without launching the CLI,
// checking login, or fetching models. Bound shell discovery for status polling.
func IsInstalled(ctx context.Context, name Name) bool {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	_, err := resolveProviderExecutable(ctx, name)
	return err == nil
}
