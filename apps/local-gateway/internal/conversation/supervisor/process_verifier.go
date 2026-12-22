/**
 * @file apps/local-gateway/internal/conversation/supervisor/process_verifier.go
 * @module local-gateway/conversation/supervisor
 * @description 以 PID、PGID、启动时间和可执行文件 SHA-256 四元组核验旧 boot 进程归属后清理进程组。
 * @owner Snow-Web3-BE
 */
package supervisor

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"gateai_aicp/apps/local-gateway/internal/conversation/store"
)

type OSProcessVerifier struct{}

func (OSProcessVerifier) Matches(ctx context.Context, run store.ActiveRun) bool {
	if run.PID == nil || run.PGID == nil || run.ProcessStartedAt == nil || run.ExecutableIdentity == nil || *run.PID <= 0 || *run.PGID <= 0 {
		return false
	}
	pgid, err := syscall.Getpgid(*run.PID)
	if err != nil || pgid != *run.PGID {
		return false
	}
	command, err := exec.CommandContext(ctx, "ps", "-p", strconv.Itoa(*run.PID), "-o", "comm=").Output()
	if err != nil {
		return false
	}
	path := strings.TrimSpace(string(command))
	if !strings.HasPrefix(path, "/") {
		path, err = exec.LookPath(path)
		if err != nil {
			return false
		}
	}
	identity, err := hashExecutable(path)
	if err != nil || identity != *run.ExecutableIdentity {
		return false
	}
	startedOutput, err := exec.CommandContext(ctx, "ps", "-p", strconv.Itoa(*run.PID), "-o", "lstart=").Output()
	if err != nil {
		return false
	}
	started, err := time.ParseInLocation("Mon Jan 2 15:04:05 2006", strings.TrimSpace(string(startedOutput)), time.Local)
	if err != nil {
		return false
	}
	delta := started.Sub(run.ProcessStartedAt.Local())
	if delta < 0 {
		delta = -delta
	}
	return delta <= 2*time.Second
}

func hashExecutable(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	digest := sha256.New()
	if _, err := io.Copy(digest, file); err != nil {
		return "", err
	}
	return "sha256:" + hex.EncodeToString(digest.Sum(nil)), nil
}

func (OSProcessVerifier) KillGroup(ctx context.Context, run store.ActiveRun) error {
	if run.PGID == nil || *run.PGID <= 0 {
		return errors.New("invalid process group")
	}
	if err := syscall.Kill(-*run.PGID, syscall.SIGTERM); err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		if err := syscall.Kill(-*run.PGID, 0); errors.Is(err, syscall.ESRCH) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			if err := syscall.Kill(-*run.PGID, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
				return err
			}
			return nil
		case <-ticker.C:
		}
	}
}
