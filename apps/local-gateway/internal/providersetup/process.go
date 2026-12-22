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
)

type NativeCommand struct {
	Binary string
	Args   []string
	Env    []string
	Input  string
	// Called serially. Returning true closes stdin after a protocol result.
	OnLine func(string, io.Writer) bool
}
type CommandRunner func(context.Context, NativeCommand) (int, error)

func runNativeCommand(ctx context.Context, c NativeCommand) (int, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, c.Binary, c.Args...)
	journal, journaled := ctx.Value(processJournalKey{}).(processJournal)
	var launchRead, launchWrite *os.File
	if journaled {
		var err error
		launchRead, launchWrite, err = os.Pipe()
		if err != nil {
			return -1, err
		}
		defer launchRead.Close()
		defer launchWrite.Close()
		// Keep a stable group leader while provider scripts exec env/bash/node.
		// The gate prevents even a short CLI from running before ownership is
		// durable; EOF after a Gateway crash exits without starting the CLI.
		args := append([]string{"-c", `IFS= read -r launch_signal <&3 || exit 125
exec 3<&-
"$@" <&0 &
wait "$!"`, "gateway-provider", c.Binary}, c.Args...)
		cmd = exec.CommandContext(ctx, "/bin/sh", args...)
		cmd.ExtraFiles = []*os.File{launchRead}
	}
	cmd.Env = append(os.Environ(), c.Env...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = 2 * time.Second
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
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
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		// A child forked concurrently with the signal may retain these pipes.
		// Closing them lets Wait reap the leader before the final group cleanup.
		_ = stdout.Close()
		_ = stderr.Close()
		return err
	}
	if err = cmd.Start(); err != nil {
		return -1, err
	}
	if launchRead != nil {
		_ = launchRead.Close()
	}
	if journaled {
		identity, identityErr := inspectProcess(ctx, cmd.Process.Pid)
		if identityErr == nil {
			if err = journal.store.recordProcess(journal.scope, journal.job, journal.provider, identity); err != nil {
				cancel()
				_ = cmd.Wait()
				return -1, setupError("local_store_unhealthy")
			}
			defer journal.store.clearProcess(journal.scope, journal.job)
		} else if syscall.Kill(cmd.Process.Pid, 0) == nil {
			cancel()
			_ = cmd.Wait()
			return -1, setupError("process_identity_unavailable")
		}
	}
	// Runs before journal cleanup, so a crash never erases ownership while a
	// child from this process group could still be running.
	defer syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	if launchWrite != nil {
		_, err = io.WriteString(launchWrite, "\n")
		_ = launchWrite.Close()
		if err != nil {
			cancel()
			_ = cmd.Wait()
			return -1, err
		}
	}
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
