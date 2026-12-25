//go:build unix

package maintenance

import (
	"os/exec"
	"syscall"
)

func detachJobProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}
