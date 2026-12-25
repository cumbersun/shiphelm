//go:build unix

package browserws

import "syscall"

const openNonBlockFlag = syscall.O_NONBLOCK
