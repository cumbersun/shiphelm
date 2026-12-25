//go:build windows

package providersetup

import (
	"bufio"
	"context"
	"io"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func runNativeCommand(ctx context.Context, c NativeCommand) (int, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	// Always launch fixed executable + argument array directly (never shell concatenation).
	cmd := exec.CommandContext(ctx, c.Binary, c.Args...)
	cmd.Env = append(os.Environ(), c.Env...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
	cmd.WaitDelay = 2 * time.Second

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return -1, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return -1, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return -1, err
	}

	var jobMu sync.Mutex
	var jobHandle windows.Handle
	terminateTree := func() error {
		jobMu.Lock()
		h := jobHandle
		jobMu.Unlock()
		var killErr error
		if h != 0 {
			killErr = windows.TerminateJobObject(h, 1)
		} else if cmd.Process != nil {
			killErr = cmd.Process.Kill()
		}
		_ = stdout.Close()
		_ = stderr.Close()
		return killErr
	}
	cmd.Cancel = terminateTree

	if err = cmd.Start(); err != nil {
		return -1, err
	}

	// Bind the child process to a Windows Job Object configured with
	// JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE so cancellation or exit reaps the
	// entire descendant process tree.
	if h, jobErr := createKillOnCloseJob(); jobErr == nil {
		if procHandle, openErr := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid)); openErr == nil {
			if assignErr := windows.AssignProcessToJobObject(h, procHandle); assignErr == nil {
				jobMu.Lock()
				jobHandle = h
				jobMu.Unlock()
			} else {
				_ = windows.CloseHandle(h)
			}
			_ = windows.CloseHandle(procHandle)
		} else {
			_ = windows.CloseHandle(h)
		}
	}
	defer func() {
		_ = terminateTree()
		jobMu.Lock()
		h := jobHandle
		jobHandle = 0
		jobMu.Unlock()
		if h != 0 {
			_ = windows.CloseHandle(h)
		}
	}()

	var readers sync.WaitGroup
	var callback sync.Mutex
	read := func(stream io.Reader) {
		defer readers.Done()
		scanner := bufio.NewScanner(stream)
		scanner.Buffer(make([]byte, 4096), 256<<10)
		for scanner.Scan() {
			callback.Lock()
			if c.OnLine != nil && c.OnLine(scanner.Text(), stdin) {
				_ = stdin.Close()
			}
			callback.Unlock()
		}
		if scanner.Err() != nil {
			cancel()
		}
	}
	readers.Add(2)
	go read(stdout)
	go read(stderr)

	if c.Input != "" {
		if _, err = io.WriteString(stdin, c.Input); err != nil {
			cancel()
		}
	} else {
		_ = stdin.Close()
	}

	readers.Wait()
	err = cmd.Wait()
	if ctx.Err() != nil {
		return -1, ctx.Err()
	}
	if cmd.ProcessState == nil {
		return -1, err
	}
	return cmd.ProcessState.ExitCode(), err
}

func createKillOnCloseJob() (windows.Handle, error) {
	h, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	_, err = windows.SetInformationJobObject(
		h,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	)
	if err != nil {
		_ = windows.CloseHandle(h)
		return 0, err
	}
	return h, nil
}
