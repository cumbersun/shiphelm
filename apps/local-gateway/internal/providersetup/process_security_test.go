//go:build unix

package providersetup

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"
)

func TestRunNativeCommandUsesArgvWithoutShellConcatenation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// If arguments were concatenated into a shell string, "; echo INJECTED"
	// would execute as a second command and emit a separate line.
	injection := "safe-arg; echo INJECTED"
	var lines []string
	code, err := runNativeCommand(ctx, NativeCommand{
		Binary: "/bin/echo",
		Args:   []string{injection},
		OnLine: func(line string, _ io.Writer) bool {
			lines = append(lines, line)
			return false
		},
	})
	if err != nil || code != 0 {
		t.Fatalf("runNativeCommand failed: code=%d err=%v", code, err)
	}
	if len(lines) != 1 || strings.TrimSpace(lines[0]) != injection {
		t.Fatalf("expected literal argv output %q, got %v", injection, lines)
	}
}
