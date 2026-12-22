package productacceptance

import (
	"context"
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"testing"
	"time"
)

func testRunIdentityAndFencing(t *testing.T, db *gorm.DB) {
	ctx := context.Background()
	store := NewStore(db)
	scheduled := time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC)
	input := EstablishRunInput{Environment: "integration", PolicyKey: "weekly-v1", ScheduledAt: scheduled, InitialWeekStart: "2026-11-02", ConfigSnapshot: json.RawMessage(`{"Schedule":"17:00","LeaderBusinesses":{}}`), Seed: 123}
	run, created, err := store.EstablishRun(ctx, input)
	if err != nil || !created {
		t.Fatalf("establish %+v %v", run, err)
	}
	input.Seed = 999
	input.ConfigSnapshot = json.RawMessage(`{"Schedule":"18:00"}`)
	resumed, created, err := store.EstablishRun(ctx, input)
	if err != nil || created || resumed.ID != run.ID || string(resumed.RandomState) != string(run.RandomState) || string(resumed.ConfigSnapshot) != string(run.ConfigSnapshot) {
		t.Fatalf("recovery changed frozen inputs %+v %v", resumed, err)
	}
	a, err := store.AcquireRunLease(ctx, run.ID, "instance-a", 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AcquireRunLease(ctx, run.ID, "instance-b", 30*time.Second); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("two live lease holders: %v", err)
	}
	if err := store.Transaction(ctx, func(tx *Store) error {
		_, err := tx.RequireRunFence(ctx, run.ID, "instance-a", a.FencingToken)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`UPDATE product_acceptance_runs SET lease_until=clock_timestamp()-interval '1 second' WHERE id=?`, run.ID).Error; err != nil {
		t.Fatal(err)
	}
	b, err := store.AcquireRunLease(ctx, run.ID, "instance-b", 30*time.Second)
	if err != nil || b.FencingToken <= a.FencingToken {
		t.Fatalf("takeover did not advance fence %+v %v", b, err)
	}
	if err := store.RenewRunLease(ctx, run.ID, "instance-a", a.FencingToken, 30*time.Second); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("stale owner renewed %v", err)
	}
	if err := store.Transaction(ctx, func(tx *Store) error {
		_, err := tx.RequireRunFence(ctx, run.ID, "instance-a", a.FencingToken)
		return err
	}); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("stale owner wrote %v", err)
	}
	if err := store.RenewRunLease(ctx, run.ID, "instance-b", b.FencingToken, 30*time.Second); err != nil {
		t.Fatal(err)
	}
	input.ScheduledAt = scheduled.AddDate(0, 0, 7)
	input.InitialWeekStart = "2026-11-09"
	if _, _, err := store.EstablishRun(ctx, input); !errors.Is(err, ErrConflict) {
		t.Fatalf("global first-week scope reset %v", err)
	}
	input.InitialWeekStart = "2026-11-02"
	next, created, err := store.EstablishRun(ctx, input)
	if err != nil || !created || next.ID == run.ID || next.InitialWeekStart.Format("2006-01-02") != "2026-11-02" {
		t.Fatalf("new week lost original scope %+v %v", next, err)
	}
}

func testRecoverableRunCursor(t *testing.T, db *gorm.DB) {
	ctx := context.Background()
	store := NewStore(db)
	first, err := store.RecoverableRunPage(ctx, "integration", "weekly-v1", nil, 1)
	if err != nil || len(first) != 1 {
		t.Fatalf("first recovery page %+v %v", first, err)
	}
	second, err := store.RecoverableRunPage(ctx, "integration", "weekly-v1", &first[0], 1)
	if err != nil || len(second) != 1 || second[0].ID == first[0].ID {
		t.Fatalf("second recovery page %+v %v", second, err)
	}
	last, err := store.RecoverableRunPage(ctx, "integration", "weekly-v1", &second[0], 1)
	if err != nil || len(last) != 0 {
		t.Fatalf("recovery cursor repeated %+v %v", last, err)
	}
	isolated, err := store.RecoverableRunPage(ctx, "other-environment", "weekly-v1", nil, 10)
	if err != nil || len(isolated) != 0 {
		t.Fatalf("environment crossed %+v %v", isolated, err)
	}
}
