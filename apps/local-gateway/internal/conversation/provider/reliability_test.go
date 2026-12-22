package provider

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"
)

func TestReviewCursorHelper(t *testing.T) {
	if os.Getenv("CURSOR_REVIEW_HELPER") != "1" {
		return
	}
	s := bufio.NewScanner(os.Stdin)
	for s.Scan() {
		var m map[string]any
		_ = json.Unmarshal(s.Bytes(), &m)
		r := map[string]any{}
		switch m["method"] {
		case "initialize":
			r["protocolVersion"] = 1
			r["agentCapabilities"] = map[string]any{"loadSession": true}
		case "authenticate":
		case "session/new":
			r["sessionId"] = "review-session"
		case "session/prompt":
			r["stopReason"] = "cancelled"
		default:
			continue
		}
		b, _ := json.Marshal(map[string]any{"id": m["id"], "result": r})
		fmt.Println(string(b))
	}
	os.Exit(0)
}
func TestReviewCancelledIsNotSuccess(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	a := newCursorAdapter(func(in RunInput) (Invocation, []string, error) {
		return Invocation{Binary: os.Args[0], Args: []string{"-test.run=^TestReviewCursorHelper$"}}, []string{"CURSOR_REVIEW_HELPER=1"}, nil
	})
	h, e := a.Start(ctx, RunInput{Workspace: t.TempDir()}, nil)
	if e != nil {
		t.Fatal(e)
	}
	r := <-h.Done
	if !errors.Is(r.Err, context.Canceled) {
		t.Errorf("unsolicited stopReason=cancelled classified as success: Err=%v ExitCode=%d", r.Err, r.ExitCode)
	}
}

type reviewBlockedWrite struct {
	entered chan struct{}
	release chan struct{}
}

func (w *reviewBlockedWrite) Write(p []byte) (int, error) {
	close(w.entered)
	<-w.release
	return 0, errors.New("closed test pipe")
}
func (w *reviewBlockedWrite) Close() error { return nil }
func TestStopHonorsDeadlineWhileTransportBlocked(t *testing.T) {
	for _, name := range []string{"cursor", "codex"} {
		t.Run(name, func(t *testing.T) {
			w := &reviewBlockedWrite{make(chan struct{}), make(chan struct{})}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
			defer cancel()
			cmd := exec.Command("/bin/sleep", "60")
			cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			processDone := make(chan struct{})
			go func() { _ = cmd.Wait(); close(processDone) }()
			defer syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			h := ProcessHandle{PGID: cmd.Process.Pid, state: &processState{stdin: w, cursor: &cursorProcess{session: "session"}, processDone: processDone}}
			done := make(chan error, 1)
			go func() {
				if name == "cursor" {
					done <- (&cursorAdapter{}).Stop(ctx, h)
				} else {
					h.state.threadID = "thread"
					h.state.turnID = "turn"
					done <- (&codexAdapter{}).Stop(ctx, h)
				}
			}()
			<-w.entered
			select {
			case <-done:
				close(w.release)
			case <-time.After(150 * time.Millisecond):
				t.Error("Stop blocked past context deadline before process fallback")
				close(w.release)
				<-done
			}
			select {
			case <-processDone:
			case <-time.After(time.Second):
				t.Error("stopped process was not reaped")
			}
		})
	}
}
