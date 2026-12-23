package providersetup

import (
	"context"
	"errors"
	"io"
	"strconv"
	"syscall"
	"testing"
	"time"
)

func TestNativeCancellationReapsProcessGroup(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan int, 1)
	done := make(chan error, 1)
	go func() {
		_, err := runNativeCommand(ctx, NativeCommand{Binary: "/bin/sh", Args: []string{"-c", "echo $$; sleep 30 & wait"}, OnLine: func(line string, _ io.Writer) bool { pid, _ := strconv.Atoi(line); started <- pid; return false }})
		done <- err
	}()
	var pid int
	select {
	case pid = <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("CLI did not start")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("CLI cancellation did not finish")
	}
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("CLI still alive: %v", err)
	}
}
