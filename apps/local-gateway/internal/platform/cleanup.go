package platform

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"gateai_aicp/apps/local-gateway/internal/logger"
)

// DeprecatedPathMover moves deprecated directories to a trash location.
type DeprecatedPathMover struct {
	TrashBase string
}

// NewDeprecatedPathMover creates a mover with default trash base.
func NewDeprecatedPathMover() *DeprecatedPathMover {
	home, err := os.UserHomeDir()
	if err != nil {
		home = ""
	}
	return &DeprecatedPathMover{
		TrashBase: filepath.Join(home, ".shiphelm-gateway", "trash"),
	}
}

// Move moves a single deprecated directory to trash.
// Returns a log message describing the outcome.
// If the source does not exist, returns a skip message and nil error.
// If the path fails safety checks, returns an error.
func (m *DeprecatedPathMover) Move(ctx context.Context, rawPath string) (string, error) {
	src := expandTildeSafe(rawPath)
	logger.Info(ctx, "[cleanup] expanding path %q -> %q", rawPath, src)

	if err := validateCleanupPath(src); err != nil {
		return "", fmt.Errorf("rejected: unsafe path %s: %w", rawPath, err)
	}

	info, err := os.Stat(src)
	if os.IsNotExist(err) {
		return fmt.Sprintf("[cleanup] deprecated path: %s (not found, skip)", rawPath), nil
	}
	if err != nil {
		return "", fmt.Errorf("stat %s: %w", rawPath, err)
	}
	if !info.IsDir() {
		return fmt.Sprintf("[cleanup] deprecated path: %s (not a directory, skip)", rawPath), nil
	}

	basename := filepath.Base(src)
	timestamp := time.Now().Format("20060102-150405")
	dest := filepath.Join(m.TrashBase, basename+"-"+timestamp)

	if _, err := os.Stat(dest); err == nil {
		dest = filepath.Join(m.TrashBase, basename+"-"+timestamp+fmt.Sprintf("-%d", time.Now().Nanosecond()))
	}

	if err := os.MkdirAll(m.TrashBase, 0755); err != nil {
		return "", fmt.Errorf("create trash dir %s: %w", m.TrashBase, err)
	}
	logger.Info(ctx, "[cleanup] trash directory ready: %s", m.TrashBase)

	if err := os.Rename(src, dest); err != nil {
		// Extract errno for more detailed diagnostics
		if pathErr, ok := err.(*os.LinkError); ok {
			if errno, ok := pathErr.Err.(syscall.Errno); ok {
				return "", fmt.Errorf("rename failed (errno=%d): %s -> %s: %w", int(errno), pathErr.Old, pathErr.New, err)
			}
		}
		return "", fmt.Errorf("move %s -> %s: %w", rawPath, dest, err)
	}

	return fmt.Sprintf("[cleanup] deprecated path: %s -> %s", rawPath, dest), nil
}

func validateCleanupPath(path string) error {
	if path == "" {
		return fmt.Errorf("empty path")
	}
	if strings.Contains(path, "..") {
		return fmt.Errorf("contains '..' traversal")
	}
	if !filepath.IsAbs(path) {
		return fmt.Errorf("not an absolute path")
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("cannot determine home directory")
	}
	if !strings.HasPrefix(path, home) {
		return fmt.Errorf("path %q is outside home %q", path, home)
	}

	return nil
}

func expandTildeSafe(path string) string {
	if path == "~" {
		home, err := os.UserHomeDir()
		if err != nil {
			return path
		}
		return home
	}
	if strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return path
		}
		return filepath.Join(home, path[2:])
	}
	return path
}
