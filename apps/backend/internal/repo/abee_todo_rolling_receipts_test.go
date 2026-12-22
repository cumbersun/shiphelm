package repo

import (
	"context"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"strings"
	"testing"
	"time"
)

func TestAbeeTodoRollingCompletedWindowsPostgres(t *testing.T) {
	dsn := os.Getenv("ABEE_TODO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable PostgreSQL DSN not configured")
	}
	db, e := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	migration, e := os.ReadFile("../../sql/migrations/add_lark_abee_group_todo_runs.sql")
	if e != nil {
		t.Fatal(e)
	}
	if e = db.Exec(string(migration)).Error; e != nil {
		t.Fatal(e)
	}
	app := "rolling-" + uuid.NewString()
	t.Cleanup(func() { db.Exec("DELETE FROM lark_abee_group_todo_runs WHERE app_id = ?", app) })
	start := time.Date(2026, 10, 27, 1, 0, 0, 0, time.UTC)
	digest := strings.Repeat("a", 64)
	s := NewAbeeTodoRunRepository(db)
	ctx := context.Background()
	for i, kind := range []string{"no_todo", "ready", "deferred", "frozen", "other-campaign", "other-generation", "other-contract", "source-edit"} {
		run := AbeeTodoRun{Environment: "test", AppID: app, ChatID: "oc_group", MembershipGeneration: 1, RunKind: "debug", DebugRunID: "qc", WindowStart: start.Add(time.Duration(i) * 5 * time.Minute), WindowEnd: start.Add(time.Duration(i+1) * 5 * time.Minute), EvidenceDigest: strings.Repeat("b", 64), ContractDigest: digest}
		if kind == "other-campaign" {
			run.DebugRunID = "other"
		}
		if kind == "other-generation" {
			run.MembershipGeneration = 2
		}
		if kind == "other-contract" {
			run.ContractDigest = strings.Repeat("c", 64)
		}
		if kind == "source-edit" {
			run.SourceEditMessageID = "om_edit"
		}
		id, e := s.Freeze(ctx, run)
		if e != nil {
			t.Fatal(e)
		}
		if kind != "frozen" {
			disposition := kind
			if kind != "ready" && kind != "deferred" {
				disposition = "no_todo"
			}
			if e := db.Exec("UPDATE lark_abee_group_todo_runs SET review_disposition=?, review_digest=?, reviewed_at=now(),submitted_at=CASE WHEN ?='ready' THEN now() ELSE NULL END WHERE id=?::uuid", disposition, digest, kind, id).Error; e != nil {
				t.Fatal(e)
			}
		}
	}
	got, e := s.CompletedRollingWindows(ctx, "test", app, "oc_group", 1, "qc", digest, start, start.Add(time.Hour))
	if e != nil || len(got) != 2 || !got[0].Equal(start) || !got[1].Equal(start.Add(5*time.Minute)) {
		t.Fatalf("wrong terminal scope/windows: %v %v", got, e)
	}
	if _, e = s.CompletedRollingWindows(ctx, "prod", app, "oc_group", 1, "qc", digest, start, start.Add(time.Hour)); e == nil {
		t.Fatal("rolling receipt access accepted prod")
	}
	// The extended QC campaign must resume both earlier receipts and windows
	// beyond day two, without accepting an unbounded receipt lookup.
	late := start.Add(60 * time.Hour)
	id, e := s.Freeze(ctx, AbeeTodoRun{Environment: "test", AppID: app, ChatID: "oc_group", MembershipGeneration: 1, RunKind: "debug", DebugRunID: "qc", WindowStart: late, WindowEnd: late.Add(5 * time.Minute), EvidenceDigest: strings.Repeat("b", 64), ContractDigest: digest})
	if e != nil {
		t.Fatal(e)
	}
	if e = db.Exec("UPDATE lark_abee_group_todo_runs SET review_disposition='no_todo', review_digest=?, reviewed_at=now() WHERE id=?::uuid", digest, id).Error; e != nil {
		t.Fatal(e)
	}
	got, e = s.CompletedRollingWindows(ctx, "test", app, "oc_group", 1, "qc", digest, start, start.Add(120*time.Hour))
	if e != nil || len(got) != 3 || !got[0].Equal(start) || !got[2].Equal(late) {
		t.Fatalf("extended campaign lost completed receipts: %v %v", got, e)
	}
	// A restart after the cadence transition must reuse complete ten-minute
	// receipts, but never treat a shorter old receipt as the whole new window.
	transition := start.Add(time.Hour)
	for i, duration := range []time.Duration{10 * time.Minute, 5 * time.Minute, 10 * time.Minute} {
		ws := transition.Add(time.Duration(i) * 10 * time.Minute)
		id, err := s.Freeze(ctx, AbeeTodoRun{Environment: "test", AppID: app, ChatID: "oc_group", MembershipGeneration: 1, RunKind: "debug", DebugRunID: "qc", WindowStart: ws, WindowEnd: ws.Add(duration), EvidenceDigest: strings.Repeat("b", 64), ContractDigest: digest})
		if err != nil {
			t.Fatal(err)
		}
		if err = db.Exec("UPDATE lark_abee_group_todo_runs SET review_disposition='no_todo', review_digest=?, reviewed_at=now() WHERE id=?::uuid", digest, id).Error; err != nil {
			t.Fatal(err)
		}
	}
	got, e = s.CompletedRollingWindows(ctx, "test", app, "oc_group", 1, "qc", digest, start, start.Add(2*time.Hour), AbeeTodoRollingCadence{Start: transition, Interval: 10 * time.Minute})
	if e != nil || len(got) != 4 || !got[2].Equal(transition) || !got[3].Equal(transition.Add(20*time.Minute)) {
		t.Fatalf("restart lost ten-minute receipts or accepted partial window: %v %v", got, e)
	}
	for _, invalid := range []AbeeTodoRollingCadence{
		{Start: transition, Interval: time.Minute},
		{Start: start.Add(-time.Minute), Interval: 10 * time.Minute},
		{Start: transition.Add(time.Minute), Interval: 10 * time.Minute},
		{Start: start.Add(2 * time.Hour), Interval: 10 * time.Minute},
	} {
		if _, err := s.CompletedRollingWindows(ctx, "test", app, "oc_group", 1, "qc", digest, start, start.Add(2*time.Hour), invalid); err == nil {
			t.Fatalf("accepted invalid cadence: %+v", invalid)
		}
	}
	if _, e = s.CompletedRollingWindows(ctx, "test", app, "oc_group", 1, "qc", digest, start, start.Add(120*time.Hour+time.Minute)); e == nil {
		t.Fatal("rolling receipt access accepted over 120 hours")
	}
	// A new membership may begin inside a cadence slot. Only the exact sealed
	// baseline-to-grid-end interval represents that canonical slot on restart.
	baseline := transition.Add(7*time.Minute + 31*time.Second)
	for _, interval := range []struct{ from, to time.Time }{
		{baseline, transition.Add(10 * time.Minute)},
		{baseline.Add(time.Second), transition.Add(10 * time.Minute)},
		{baseline, transition.Add(9 * time.Minute)},
		{baseline.Add(-time.Second), transition.Add(10 * time.Minute)},
		{transition.Add(10 * time.Minute), transition.Add(20 * time.Minute)},
	} {
		id, err := s.Freeze(ctx, AbeeTodoRun{Environment: "test", AppID: app, ChatID: "oc_group", MembershipGeneration: 2, RunKind: "debug", DebugRunID: "qc", WindowStart: interval.from, WindowEnd: interval.to, EvidenceDigest: strings.Repeat("b", 64), ContractDigest: digest})
		if err != nil {
			t.Fatal(err)
		}
		if err = db.Exec("UPDATE lark_abee_group_todo_runs SET review_disposition='no_todo',review_digest=?,reviewed_at=now() WHERE id=?::uuid", digest, id).Error; err != nil {
			t.Fatal(err)
		}
	}
	got, e = s.CompletedRollingWindows(ctx, "test", app, "oc_group", 2, "qc", digest, start, start.Add(2*time.Hour), AbeeTodoRollingCadence{Start: transition, Interval: 10 * time.Minute, MembershipBaseline: baseline})
	if e != nil || len(got) != 2 || !got[0].Equal(transition) || !got[1].Equal(transition.Add(10*time.Minute)) {
		t.Fatalf("partial membership receipt incorrectly restored: %v %v", got, e)
	}

}

// A source retry can finish while other sources from the original window have
// never completed review. Restart must not promote that subset into a window
// receipt, or the remaining independent assignments disappear from collection.
func TestAbeeTodoRollingRestartDoesNotPromotePartitionReceipt(t *testing.T) {
	dsn := os.Getenv("ABEE_TODO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable PostgreSQL DSN not configured")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB.Close() })
	migration, err := os.ReadFile("../../sql/migrations/add_lark_abee_group_todo_runs.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Exec(string(migration)).Error; err != nil {
		t.Fatal(err)
	}
	app := "partition-restart-" + uuid.NewString()
	t.Cleanup(func() { db.Exec("DELETE FROM lark_abee_group_todo_runs WHERE app_id=?", app) })
	start := time.Date(2026, 11, 4, 1, 50, 0, 0, time.UTC)
	digest := strings.Repeat("a", 64)
	store := NewAbeeTodoRunRepository(db)
	for i, tc := range []struct{ partition, disposition string }{
		{`{"retry_source_handles":["om_one"],"read_only_source_handles":["om_other"]}`, "ready"},
		{`{"retry_source_handles":["om_one"]}`, "no_todo"},
		{`{"unavailable_sources":{"om_one":"EXTRACT_SOURCE_CONTRACT_INVALID"},"read_only_source_handles":["om_one"]}`, "no_todo"},
		{`{}`, "ready"},
	} {
		ws := start.Add(time.Duration(i) * 10 * time.Minute)
		id, e := store.Freeze(context.Background(), AbeeTodoRun{Environment: "test", AppID: app, ChatID: "oc_group", MembershipGeneration: 1, RunKind: "debug", DebugRunID: "qc", WindowStart: ws, WindowEnd: ws.Add(10 * time.Minute), EvidenceDigest: digest, ContractDigest: digest, ResourcePartition: tc.partition})
		if e != nil {
			t.Fatal(e)
		}
		if e = db.Exec(`UPDATE lark_abee_group_todo_runs SET review_disposition=?,review_digest=?,reviewed_at=now(),submitted_at=CASE WHEN ?='ready' THEN now() ELSE NULL END WHERE id=?::uuid`, tc.disposition, digest, tc.disposition, id).Error; e != nil {
			t.Fatal(e)
		}
	}
	got, err := store.CompletedRollingWindows(context.Background(), "test", app, "oc_group", 1, "qc", digest, start, start.Add(time.Hour), AbeeTodoRollingCadence{Start: start, Interval: 10 * time.Minute})
	if err != nil || len(got) != 1 || !got[0].Equal(start.Add(30*time.Minute)) {
		t.Fatalf("subset receipt hid unreviewed sources on restart: windows=%v error=%v", got, err)
	}
}

func TestAbeeTodoRollingTwentyMinuteReceiptsPreservePreviousTenPostgres(t *testing.T) {
	dsn := os.Getenv("ABEE_TODO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable PostgreSQL DSN not configured")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	migration, err := os.ReadFile("../../sql/migrations/add_lark_abee_group_todo_runs.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Exec(string(migration)).Error; err != nil {
		t.Fatal(err)
	}
	app := "twenty-" + uuid.NewString()
	t.Cleanup(func() { db.Exec("DELETE FROM lark_abee_group_todo_runs WHERE app_id = ?", app) })
	start := time.Date(2026, 11, 5, 6, 40, 0, 0, time.UTC)
	cut := start.Add(20 * time.Minute)
	digest := strings.Repeat("a", 64)
	r := NewAbeeTodoRunRepository(db)
	for _, v := range [][2]int{{0, 10}, {10, 10}, {20, 20}, {40, 20}, {20, 10}} {
		ws := start.Add(time.Duration(v[0]) * time.Minute)
		id, e := r.Freeze(context.Background(), AbeeTodoRun{Environment: "test", AppID: app, ChatID: "oc_group", MembershipGeneration: 1, RunKind: "debug", DebugRunID: "qc", WindowStart: ws, WindowEnd: ws.Add(time.Duration(v[1]) * time.Minute), EvidenceDigest: strings.Repeat("b", 64), ContractDigest: digest})
		if e != nil {
			t.Fatal(e)
		}
		if e = db.Exec("UPDATE lark_abee_group_todo_runs SET review_disposition='no_todo', review_digest=?, reviewed_at=now() WHERE id=?::uuid", digest, id).Error; e != nil {
			t.Fatal(e)
		}
	}
	got, err := r.CompletedRollingWindows(context.Background(), "test", app, "oc_group", 1, "qc", digest, start, start.Add(time.Hour), AbeeTodoRollingCadence{Start: cut, Interval: 20 * time.Minute, PreviousInterval: 10 * time.Minute})
	if err != nil || len(got) != 4 {
		t.Fatalf("lost old receipts or accepted half new slot: %v %v", got, err)
	}
}
