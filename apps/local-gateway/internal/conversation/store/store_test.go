/**
 * @file apps/local-gateway/internal/conversation/store/store_test.go
 * @module local-gateway/conversation/store
 * @description TDD 验证 SQLite WAL Store 的 dispatch 幂等、Outbox、terminal 原子性、累计 ACK 与重启恢复。
 * @owner Snow-Web3-BE
 */
package store

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gateai_aicp/packages/local-conversation-contract/protocol"
)

func openTestStore(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "conversation-v1.db")
	s, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, path
}

func testDispatch() DispatchRecord {
	return DispatchRecord{
		RunID: "run-1", ConversationID: "conversation-1", DispatchVersion: 1,
		PayloadSHA256: bytes.Repeat([]byte{1}, 32), ExecutionBootID: "boot-1", Provider: "codex",
	}
}

func TestOpenConfiguresWALAndPrivatePermissions(t *testing.T) {
	s, path := openTestStore(t)
	var journal, synchronous string
	if err := s.db.QueryRow(`PRAGMA journal_mode`).Scan(&journal); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow(`PRAGMA synchronous`).Scan(&synchronous); err != nil {
		t.Fatal(err)
	}
	if journal != "wal" || synchronous != "2" {
		t.Fatalf("journal=%q synchronous=%q", journal, synchronous)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("database permissions=%o", info.Mode().Perm())
	}
	var version, foreignKeys, busyTimeout, autoCheckpoint int
	for query, target := range map[string]*int{
		`PRAGMA user_version`:       &version,
		`PRAGMA foreign_keys`:       &foreignKeys,
		`PRAGMA busy_timeout`:       &busyTimeout,
		`PRAGMA wal_autocheckpoint`: &autoCheckpoint,
	} {
		if err := s.db.QueryRow(query).Scan(target); err != nil {
			t.Fatal(err)
		}
	}
	if version != schemaVersion || foreignKeys != 1 || busyTimeout != 5000 || autoCheckpoint != 1000 {
		t.Fatalf("version=%d foreign_keys=%d busy_timeout=%d wal_autocheckpoint=%d", version, foreignKeys, busyTimeout, autoCheckpoint)
	}
	for _, table := range []string{"meta", "workspace_bindings", "local_runs", "active_run_ledger", "event_outbox", "skill_cache"} {
		var count int
		if err := s.db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?`, table).Scan(&count); err != nil || count != 1 {
			t.Fatalf("table %s count=%d err=%v", table, count, err)
		}
	}
}

func TestEventWriteFailureRollsBackSequence(t *testing.T) {
	s, _ := openTestStore(t)
	ctx := context.Background()
	if _, err := s.AcceptDispatch(ctx, testDispatch()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AppendEvent(ctx, "run-1", protocol.EventText, protocol.EventTextDelta, []byte("invalid-json"), time.Now()); err == nil {
		t.Fatal("expected invalid payload to fail")
	}
	event, err := s.AppendEvent(ctx, "run-1", protocol.EventText, protocol.EventTextDelta, []byte(`{"text":"ok"}`), time.Now())
	if err != nil || event.Seq != 1 {
		t.Fatalf("event=%+v err=%v", event, err)
	}
}

func TestAcceptDispatchIsIdempotentAndRejectsHashConflict(t *testing.T) {
	s, _ := openTestStore(t)
	ctx := context.Background()
	accepted, err := s.AcceptDispatch(ctx, testDispatch())
	if err != nil || accepted.Duplicate || accepted.State != StateStarting {
		t.Fatalf("accepted=%+v err=%v", accepted, err)
	}
	duplicate, err := s.AcceptDispatch(ctx, testDispatch())
	if err != nil || !duplicate.Duplicate {
		t.Fatalf("duplicate=%+v err=%v", duplicate, err)
	}
	conflict := testDispatch()
	conflict.PayloadSHA256 = bytes.Repeat([]byte{2}, 32)
	if _, err := s.AcceptDispatch(ctx, conflict); err != ErrDuplicateConflict {
		t.Fatalf("expected duplicate conflict, got %v", err)
	}
	active, err := s.ActiveRuns(ctx)
	if err != nil || len(active) != 1 || active[0].LedgerState != StateStarting {
		t.Fatalf("active=%+v err=%v", active, err)
	}
}

func TestOutboxTerminalAndCumulativeACKSurviveRestart(t *testing.T) {
	s, path := openTestStore(t)
	ctx := context.Background()
	if _, err := s.AcceptDispatch(ctx, testDispatch()); err != nil {
		t.Fatal(err)
	}
	started, err := s.MarkStarted(ctx, "run-1", ProcessIdentity{PID: 101, PGID: 101, StartedAt: time.Now().UTC(), ExecutableIdentity: "sha256:cli"}, []byte(`{"provider":"codex"}`))
	if err != nil || started.Seq != 1 || started.Name != protocol.EventRunStarted {
		t.Fatalf("started=%+v err=%v", started, err)
	}
	textEvent, err := s.AppendEvent(ctx, "run-1", protocol.EventText, protocol.EventTextDelta, []byte(`{"text":"hello"}`), time.Now().UTC())
	if err != nil || textEvent.Seq != 2 {
		t.Fatalf("event=%+v err=%v", textEvent, err)
	}
	terminal, err := s.Complete(ctx, "run-1", StateCompleted, protocol.EventRunCompleted, []byte(`{"text":"hello"}`), time.Now().UTC())
	if err != nil || terminal.Seq != 3 {
		t.Fatalf("terminal=%+v err=%v", terminal, err)
	}
	active, err := s.ActiveRuns(ctx)
	if err != nil || len(active) != 0 {
		t.Fatalf("terminal must delete ledger atomically: active=%+v err=%v", active, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	outbox, err := s.PendingOutbox(ctx, "run-1", 0, 10)
	if err != nil || len(outbox) != 3 || outbox[2].Seq != 3 {
		t.Fatalf("outbox=%+v err=%v", outbox, err)
	}
	if err := s.Ack(ctx, "run-1", 2); err != nil {
		t.Fatal(err)
	}
	if err := s.Ack(ctx, "run-1", 1); err != nil {
		t.Fatal(err)
	}
	outbox, err = s.PendingOutbox(ctx, "run-1", 0, 10)
	if err != nil || len(outbox) != 1 || outbox[0].Seq != 3 {
		t.Fatalf("outbox after ack=%+v err=%v", outbox, err)
	}
	run, err := s.Run(ctx, "run-1")
	if err != nil || run.LastAckedSeq != 2 || run.LocalState != StateCompleted {
		t.Fatalf("run=%+v err=%v", run, err)
	}
}

func TestWorkspaceBindingKeepsAbsolutePathLocal(t *testing.T) {
	s, _ := openTestStore(t)
	dir := t.TempDir()
	binding, err := s.BindWorkspace(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if binding.WorkspaceRef == "" || binding.Path != dir || !filepath.IsAbs(binding.RealPath) {
		t.Fatalf("binding=%+v", binding)
	}
	again, err := s.BindWorkspace(context.Background(), dir)
	if err != nil || again.WorkspaceRef != binding.WorkspaceRef {
		t.Fatalf("again=%+v err=%v", again, err)
	}
}

func TestOpenRefusesCorruptDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "conversation-v1.db")
	if err := os.WriteFile(path, []byte("not a sqlite database"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(context.Background(), path); err == nil {
		t.Fatal("expected corrupt database to be rejected")
	}
}

func TestCompleteRetryDoesNotDuplicateTerminalOrChangeOutcome(t *testing.T) {
	s, _ := openTestStore(t)
	ctx := context.Background()
	d := testDispatch()
	_, err := s.AcceptDispatch(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err = s.Complete(ctx, d.RunID, StateCompleted, protocol.EventRunCompleted, []byte(`{"final_text":"done"}`), time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	events, err := s.PendingOutbox(ctx, d.RunID, 0, 100)
	if err != nil || len(events) != 1 {
		t.Fatalf("events=%d err=%v", len(events), err)
	}
	if _, err = s.Complete(ctx, d.RunID, StateStopped, protocol.EventRunStopped, []byte(`{}`), time.Now()); err == nil {
		t.Fatal("overwrote a terminal outcome")
	}
}
