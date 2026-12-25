//go:build windows

package supervisor

import (
	"errors"

	"golang.org/x/sys/windows"
)

func lookupProcessGroup(pid int) (int, error) {
	if pid <= 0 {
		return 0, errors.New("invalid pid")
	}
	return pid, nil
}

func terminateProcessGroup(pid int) error {
	return forceKillProcessGroup(pid)
}

func processGroupAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	var exitCode uint32
	if err := windows.GetExitCodeProcess(h, &exitCode); err != nil {
		return false
	}
	return exitCode == 259
}

func forceKillProcessGroup(pid int) error {
	if pid <= 0 {
		return nil
	}
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		if errors.Is(err, windows.ERROR_INVALID_PARAMETER) || errors.Is(err, windows.ERROR_NOT_FOUND) {
			return nil
		}
		return err
	}
	defer windows.CloseHandle(h)
	return windows.TerminateProcess(h, 1)
}
