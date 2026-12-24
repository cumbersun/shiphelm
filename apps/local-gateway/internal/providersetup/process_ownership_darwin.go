//go:build darwin

package providersetup

import (
	"context"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

func inspectProcess(ctx context.Context, pid int) (processIdentity, error) {
	pgid, err := syscall.Getpgid(pid)
	if err != nil {
		return processIdentity{}, err
	}
	comm, err := exec.CommandContext(ctx, "ps", "-p", strconv.Itoa(pid), "-o", "comm=").Output()
	if err != nil {
		return processIdentity{}, err
	}
	path := strings.TrimSpace(string(comm))
	if !filepath.IsAbs(path) {
		return processIdentity{}, setupError("process_identity_unavailable")
	}
	identity, err := binaryIdentity(path)
	if err != nil {
		return processIdentity{}, err
	}
	started, err := exec.CommandContext(ctx, "ps", "-p", strconv.Itoa(pid), "-o", "lstart=").Output()
	if err != nil || len(strings.TrimSpace(string(started))) == 0 {
		return processIdentity{}, setupError("process_identity_unavailable")
	}
	return processIdentity{PID: pid, PGID: pgid, Started: strings.TrimSpace(string(started)), Identity: identity}, nil
}
