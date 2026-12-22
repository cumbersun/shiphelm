package store

import (
	"context"
	"testing"
	"time"

	"gateai_aicp/packages/local-conversation-contract/protocol"
)

func TestOrphanReportSurvivesRepeatedRestartUntilTerminalAck(t *testing.T) {
	s, path := openTestStore(t)
	ctx := context.Background()
	if _, err := s.AcceptDispatch(ctx, testDispatch()); err != nil {
		t.Fatal(err)
	}
	orphan := protocol.OrphanedRun{RunID: "run-1", ExecutionBootID: "boot-1", Reason: "process_identity_unverified"}
	if err := s.RecordOrphan(ctx, orphan); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		var err error
		s, err = Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		pending, err := s.PendingOrphans(ctx)
		if err != nil || len(pending) != 1 || pending[0] != orphan {
			t.Fatalf("lost report: %+v %v", pending, err)
		}
		active, err := s.ActiveRuns(ctx)
		if err != nil || len(active) != 0 {
			t.Fatalf("recovered ledger retained: %+v %v", active, err)
		}
	}
	defer s.Close()
	wrong := orphan
	wrong.ExecutionBootID = "other-boot"
	if err := s.AckOrphan(ctx, wrong, StateInterrupted); err != nil {
		t.Fatal(err)
	}
	if err := s.AckOrphan(ctx, orphan, StateRunning); err != nil {
		t.Fatal(err)
	}
	if pending, _ := s.PendingOrphans(ctx); len(pending) != 1 {
		t.Fatal("unconfirmed report removed")
	}
	if err := s.AckOrphan(ctx, orphan, StateInterrupted); err != nil {
		t.Fatal(err)
	}
	if pending, _ := s.PendingOrphans(ctx); len(pending) != 0 {
		t.Fatal("acknowledged report retained")
	}
}

func TestOrphanRecoveryPreservesCompletedRun(t *testing.T) {
	s, _ := openTestStore(t)
	ctx := context.Background()
	if _, err := s.AcceptDispatch(ctx, testDispatch()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Complete(ctx, "run-1", StateCompleted, protocol.EventRunCompleted, []byte(`{}`), time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordOrphan(ctx, protocol.OrphanedRun{RunID: "run-1", ExecutionBootID: "boot-1"}); err != nil {
		t.Fatal(err)
	}
	if pending, _ := s.PendingOrphans(ctx); len(pending) != 0 {
		t.Fatal("completed run reported as orphan")
	}
	var state string
	if err := s.db.QueryRow(`SELECT local_state FROM local_runs WHERE run_id='run-1'`).Scan(&state); err != nil || state != StateCompleted {
		t.Fatalf("terminal changed: %s %v", state, err)
	}
}

func TestOrphanWriteFailureKeepsRecoveryLedger(t *testing.T) {
	s, _ := openTestStore(t)
	ctx := context.Background()
	if _, err := s.AcceptDispatch(ctx, testDispatch()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`CREATE TRIGGER fail_orphan BEFORE INSERT ON meta BEGIN SELECT RAISE(ABORT,'disk failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordOrphan(ctx, protocol.OrphanedRun{RunID: "run-1", ExecutionBootID: "boot-1"}); err == nil {
		t.Fatal("expected write failure")
	}
	if active, err := s.ActiveRuns(ctx); err != nil || len(active) != 1 {
		t.Fatalf("ledger lost after failed write: %+v %v", active, err)
	}
}
