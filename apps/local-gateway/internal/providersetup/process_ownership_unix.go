//go:build unix

package providersetup

import (
	"errors"
	"syscall"
)

func processAndGroupMissing(pid, pgid int) bool {
	return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) && errors.Is(syscall.Kill(-pgid, 0), syscall.ESRCH)
}

func killProcessGroup(pgid int) error {
	err := syscall.Kill(-pgid, syscall.SIGKILL)
	if errors.Is(err, syscall.ESRCH) {
		return nil
	}
	return err
}
