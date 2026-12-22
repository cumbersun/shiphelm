package repo

import (
	"context"
	"testing"
	"time"
)

func TestDailyFreezeRecordsDatabaseEventTimeAfterIntentInsert(t *testing.T) {
	db, r, job, draft := dailyTwoPhaseFixture(t)
	claim := dailyTwoPhaseClaim(t, r, job, draft)
	// PostgreSQL now() is transaction start, not the later freeze event.
	// Capture an earlier event on the same database clock to prove causality
	// without comparing the application host's wall clock with PostgreSQL.
	for _, statement := range []string{
		`CREATE TABLE freeze_clock_probe (observed_at timestamptz NOT NULL)`,
		`CREATE FUNCTION record_intent_clock() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN INSERT INTO freeze_clock_probe VALUES (clock_timestamp()); PERFORM pg_sleep(0.02); RETURN NEW; END $$`,
		`CREATE TRIGGER intent_clock BEFORE INSERT ON lark_abee_daily_summary_send_intents FOR EACH ROW EXECUTE FUNCTION record_intent_clock()`,
	} {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.FreezeDraft(context.Background(), *claim, `{"final":true}`, []byte(`[]`), time.Now(), ""); err != nil {
		t.Fatal(err)
	}
	var followsIntent bool
	if err := db.Raw(`SELECT j.delivery_frozen_at >= p.observed_at FROM lark_abee_daily_summary_jobs j CROSS JOIN freeze_clock_probe p WHERE j.id=?::uuid`, job.ID).Scan(&followsIntent).Error; err != nil {
		t.Fatal(err)
	}
	if !followsIntent {
		t.Fatal("freeze timestamp precedes the intent insertion on the same database clock")
	}
}
