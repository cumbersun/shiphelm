//go:build windows

package maintenance

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

func detachJobProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.DETACHED_PROCESS,
	}
}
