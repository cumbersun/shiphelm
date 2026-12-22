package repo

import (
	"context"
	"testing"
	"time"
)

func TestAbeeTodoRunRejectsInvalidScopeBeforeDatabase(t *testing.T) {
	db, mock, closeDB := newAbeeDailySendIntentTestDB(t)
	defer closeDB()
	store := NewAbeeTodoRunRepository(db)
	start := time.Date(2026, 10, 20, 10, 0, 0, 0, time.UTC)
	run := AbeeTodoRun{Environment: "test", AppID: "cli_dev", ChatID: "oc_group", MembershipGeneration: 2,
		RunKind: "debug", DebugRunID: "req6493-smoke", WindowStart: start, WindowEnd: start.Add(time.Minute),
		EvidenceDigest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		ContractDigest: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}
	for _, mutate := range []func(*AbeeTodoRun){
		func(in *AbeeTodoRun) { in.MembershipGeneration = 0 },
		func(in *AbeeTodoRun) { in.Environment = "prod" },
		func(in *AbeeTodoRun) { in.WindowEnd = in.WindowStart },
		func(in *AbeeTodoRun) { in.EvidenceDigest = "untrusted" },
	} {
		bad := run
		mutate(&bad)
		if _, err := store.Freeze(context.Background(), bad); err == nil {
			t.Fatal("invalid TODO run was frozen")
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
