package cmd

import (
	"fmt"
	"io"
	"strings"
)

// Human-readable output only. Do not use for version, JSON, or install --check.
func notice(out io.Writer, state, format string, args ...any) {
	message := strings.ReplaceAll(fmt.Sprintf(format, args...), "\r", "")
	lines := strings.Split(strings.TrimSpace(message), "\n")
	fmt.Fprintf(out, "[%s] %s\n", state, lines[0])
	for _, line := range lines[1:] {
		fmt.Fprintf(out, "  %s\n", line)
	}
}
func detail(out io.Writer, label string, value any) {
	lines := strings.Split(strings.ReplaceAll(fmt.Sprint(value), "\r", ""), "\n")
	fmt.Fprintf(out, "  %s：%s\n", label, lines[0])
	for _, line := range lines[1:] {
		fmt.Fprintf(out, "    %s\n", line)
	}
}
