//go:build unix

package cmd

import (
	"os/exec"
	"syscall"
)

func detachChildProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}
