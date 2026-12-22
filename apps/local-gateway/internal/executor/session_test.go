package executor

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestSessionManagerReservesOneLaunchPerTaskAndPlatform(t *testing.T) {
	sessions := newSessionManager()

	first, reserved := sessions.Reserve("task-1", "codex-gui")
	if !reserved || first.State != SessionLaunching {
		t.Fatalf("first reserve = (%+v, %v), want launching reservation", first, reserved)
	}

	second, reserved := sessions.Reserve("task-1", "codex-gui")
	if reserved || second.State != SessionLaunching {
		t.Fatalf("duplicate reserve = (%+v, %v), want existing launching binding", second, reserved)
	}

	sessions.MarkAvailable("task-1", "codex-gui")
	sessions.SetSessionID("task-1", "codex-gui", "thread-1")
	sessions.SetPrompt("task-1", "codex-gui", "first complete prompt")
	sessions.SetWorkingDir("task-1", "codex-gui", "/tmp/task-1")
	available, reserved := sessions.Reserve("task-1", "codex-gui")
	if reserved || available.State != SessionAvailable || available.SessionID != "thread-1" || available.LastPrompt != "first complete prompt" || available.WorkingDir != "/tmp/task-1" {
		t.Fatalf("available reserve = (%+v, %v), want reusable binding", available, reserved)
	}

	if _, reserved := sessions.Reserve("task-1", "claude-gui"); !reserved {
		t.Fatal("same task on a different platform should have an independent binding")
	}
	if !sessions.Restart(available) {
		t.Fatal("observed available binding should win the first restart")
	}
	if sessions.Restart(available) {
		t.Fatal("stale binding must not win a second concurrent restart")
	}

	sessions.Release("task-1", "codex-gui")
	if _, reserved := sessions.Reserve("task-1", "codex-gui"); !reserved {
		t.Fatal("released binding should be launchable again")
	}
}

func TestSessionManagerPrunesExpiredAndExcessBindings(t *testing.T) {
	sessions := newSessionManager()
	now := time.Now()
	sessions.sessions[sessionKey("expired", "codex-gui")] = SessionBinding{
		TaskID: "expired", Platform: "codex-gui", UpdatedAt: now.Add(-sessionBindingMaxAge - time.Hour),
	}
	for i := 0; i < sessionBindingMaxEntries+5; i++ {
		taskID := fmt.Sprintf("task-%03d", i)
		sessions.sessions[sessionKey(taskID, "codex-gui")] = SessionBinding{
			TaskID: taskID, Platform: "codex-gui", UpdatedAt: now.Add(time.Duration(i) * time.Second),
		}
	}
	sessions.pruneLocked(now)
	if _, ok := sessions.sessions[sessionKey("expired", "codex-gui")]; ok {
		t.Fatal("expired binding was not pruned")
	}
	if len(sessions.sessions) != sessionBindingMaxEntries {
		t.Fatalf("binding count = %d, want %d", len(sessions.sessions), sessionBindingMaxEntries)
	}
	if _, ok := sessions.sessions[sessionKey("task-000", "codex-gui")]; ok {
		t.Fatal("oldest excess binding was not pruned")
	}
}

func TestSessionManagerRestoresPersistedBindingAfterRestart(t *testing.T) {
	storagePath := filepath.Join(t.TempDir(), "session-bindings.json")
	first := newSessionManager()
	if err := first.EnablePersistence(storagePath); err != nil {
		t.Fatal(err)
	}
	if _, reserved := first.Reserve("task-persisted", "claude-gui"); !reserved {
		t.Fatal("first launch should reserve a session")
	}
	first.MarkAvailable("task-persisted", "claude-gui")
	first.SetSessionID("task-persisted", "claude-gui", "session-persisted")
	first.SetPrompt("task-persisted", "claude-gui", "persisted complete prompt")
	first.SetWorkingDir("task-persisted", "claude-gui", "/tmp/persisted")

	restarted := newSessionManager()
	if err := restarted.EnablePersistence(storagePath); err != nil {
		t.Fatal(err)
	}
	binding, reserved := restarted.Reserve("task-persisted", "claude-gui")
	if reserved || binding.State != SessionAvailable || binding.SessionID != "session-persisted" || binding.LastPrompt != "persisted complete prompt" || binding.WorkingDir != "/tmp/persisted" {
		t.Fatalf("restored reserve = (%+v, %v), want available binding", binding, reserved)
	}
}

func TestSessionManagerReservesNewTaskFromExistingSession(t *testing.T) {
	sessions := newSessionManager()
	if _, reserved := sessions.Reserve("task-old", "codex-gui"); !reserved {
		t.Fatal("source session should be reserved")
	}
	sessions.SetSessionID("task-old", "codex-gui", "thread-1")
	sessions.SetPrompt("task-old", "codex-gui", "prompt for task-old")
	sessions.SetWorkingDir("task-old", "codex-gui", "/tmp/work")
	sessions.MarkAvailable("task-old", "codex-gui")

	binding, reserved, found := sessions.ReserveFrom("task-new", "task-old", "codex-gui")
	if !found || !reserved {
		t.Fatalf("ReserveFrom() = (%+v, %v, %v), want copied reservation", binding, reserved, found)
	}
	if binding.TaskID != "task-new" || binding.SessionID != "thread-1" || binding.LastPrompt != "prompt for task-old" || binding.WorkingDir != "/tmp/work" || binding.State != SessionLaunching {
		t.Fatalf("copied binding = %+v", binding)
	}
	if _, reserved, found := sessions.ReserveFrom("task-new", "task-old", "codex-gui"); !found || reserved {
		t.Fatal("duplicate continuation must reuse the new task reservation")
	}
	if _, reserved, found := sessions.ReserveFrom("task-missing", "unknown", "codex-gui"); found || reserved {
		t.Fatal("missing source must be reported without reserving a binding")
	}
}
