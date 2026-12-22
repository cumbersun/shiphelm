package productacceptance

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"testing"
	"time"
)

func testMissedScheduleHandling(t *testing.T, db *gorm.DB) {
	ctx := context.Background()
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	store := NewStore(tx)
	env := "missed-" + uuid.NewString()
	scheduled := time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC)
	input := MissedScheduleInput{Environment: env, PolicyKey: "weekly-v1", ScheduledAt: scheduled, DetectedAt: scheduled.Add(time.Minute), ReasonCode: "timer_late"}
	first, created, err := store.RecordMissedSchedule(ctx, input)
	if err != nil || !created || first.ID == "" || first.State != "pending" {
		t.Fatalf("record: %+v %v %v", first, created, err)
	}
	again, created, err := store.RecordMissedSchedule(ctx, input)
	if err != nil || created || again.ID != first.ID {
		t.Fatalf("dedupe: %+v %v %v", again, created, err)
	}
	var runs int64
	if err := tx.Table("product_acceptance_runs").Where("environment=?", env).Count(&runs).Error; err != nil || runs != 0 {
		t.Fatalf("record created run: %d %v", runs, err)
	}
	actor := ManagementActor{UserID: uuid.NewString(), CanManage: true}
	if _, err := store.MissedSchedules(ctx, ManagementActor{UserID: actor.UserID}, MissedSchedulesQuery{Environment: env, PolicyKey: "weekly-v1"}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("ordinary reader: %v", err)
	}
	page, err := store.MissedSchedules(ctx, actor, MissedSchedulesQuery{Environment: env, PolicyKey: "weekly-v1", PageSize: 1})
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != first.ID || page.HasMore {
		t.Fatalf("list: %+v %v", page, err)
	}
	resolve := ResolveMissedScheduleInput{ID: first.ID, Environment: env, PolicyKey: "weekly-v1", Reason: "人工确认：保留候选进入后续批次", IdempotencyKey: "resolve-missed", ExpectedVersion: 0}
	if _, err := store.ResolveMissedSchedule(ctx, ManagementActor{UserID: actor.UserID}, resolve); !errors.Is(err, ErrForbidden) {
		t.Fatalf("reader resolve: %v", err)
	}
	invalid := resolve
	invalid.Reason = " "
	if _, err := store.ResolveMissedSchedule(ctx, actor, invalid); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("missing reason: %v", err)
	}
	stale := resolve
	stale.ExpectedVersion = 1
	if _, err := store.ResolveMissedSchedule(ctx, actor, stale); !errors.Is(err, ErrConflict) {
		t.Fatalf("version: %v", err)
	}
	outside := resolve
	outside.Environment = "other"
	if _, err := store.ResolveMissedSchedule(ctx, actor, outside); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("environment: %v", err)
	}
	result, err := store.ResolveMissedSchedule(ctx, actor, resolve)
	if err != nil || result.State != "handled" || result.Version != 1 || result.HandledBy == nil || *result.HandledBy != actor.UserID || result.HandlingReason == nil || *result.HandlingReason != resolve.Reason {
		t.Fatalf("resolve: %+v %v", result, err)
	}
	retry, err := store.ResolveMissedSchedule(ctx, actor, resolve)
	if err != nil || retry.ID != result.ID || retry.Version != result.Version {
		t.Fatalf("retry: %+v %v", retry, err)
	}
	changed := resolve
	changed.Reason = "different"
	if _, err := store.ResolveMissedSchedule(ctx, actor, changed); !errors.Is(err, ErrConflict) {
		t.Fatalf("reused key: %v", err)
	}
	other := resolve
	other.IdempotencyKey = "another"
	if _, err := store.ResolveMissedSchedule(ctx, actor, other); !errors.Is(err, ErrConflict) {
		t.Fatalf("second handling: %v", err)
	}
	if err := tx.Table("product_acceptance_runs").Where("environment=?", env).Count(&runs).Error; err != nil || runs != 0 {
		t.Fatalf("handling created run: %d %v", runs, err)
	}
	for _, sql := range []string{
		"UPDATE product_acceptance_missed_schedules SET handling_reason='rewrite' WHERE id=?",
		"UPDATE product_acceptance_missed_schedules SET reason_code='worker_busy' WHERE id=?",
		"DELETE FROM product_acceptance_missed_schedules WHERE id=?",
	} {
		if err := tx.Transaction(func(check *gorm.DB) error { return check.Exec(sql, first.ID).Error }); err == nil {
			t.Fatalf("audit mutation accepted: %s", sql)
		}
	}
	second := input
	second.ScheduledAt = scheduled.AddDate(0, 0, 7)
	second.DetectedAt = second.ScheduledAt.Add(time.Minute)
	next, _, err := store.RecordMissedSchedule(ctx, second)
	if err != nil {
		t.Fatal(err)
	}
	// A receipt key must not silently act on another scheduled occurrence.
	duplicate := resolve
	duplicate.ID = next.ID
	if _, err := store.ResolveMissedSchedule(ctx, actor, duplicate); !errors.Is(err, ErrConflict) {
		t.Fatalf("cross occurrence idempotency: %v", err)
	}
	page, err = store.MissedSchedules(ctx, actor, MissedSchedulesQuery{Environment: env, PolicyKey: "weekly-v1", PageSize: 1})
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != next.ID {
		t.Fatalf("pending only: %+v %v", page, err)
	}
	// A real batch always wins: this records no false missed occurrence.
	runEnv := env + "-established"
	_, _, err = store.EstablishRun(ctx, EstablishRunInput{Environment: runEnv, PolicyKey: "weekly-v1", InitialWeekStart: "2026-11-02", ScheduledAt: scheduled, ConfigSnapshot: []byte(`{}`), Seed: 7})
	if err != nil {
		t.Fatal(err)
	}
	hasRun := input
	hasRun.Environment = runEnv
	if row, created, err := store.RecordMissedSchedule(ctx, hasRun); err != nil || created || row.ID != "" {
		t.Fatalf("established marked missed: %+v %v %v", row, created, err)
	}
}

func testMissedScheduleConcurrency(t *testing.T, db *gorm.DB) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	store := NewStore(db)
	scheduled := time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC)
	input := MissedScheduleInput{Environment: "missed-concurrent-" + uuid.NewString(), PolicyKey: "weekly-v1", ScheduledAt: scheduled, DetectedAt: scheduled.Add(time.Minute), ReasonCode: "worker_busy"}
	type outcome struct {
		row     MissedSchedule
		created bool
		err     error
	}
	outcomes := make(chan outcome, 8)
	for i := 0; i < 8; i++ {
		go func() {
			row, created, err := store.RecordMissedSchedule(ctx, input)
			outcomes <- outcome{row, created, err}
		}()
	}
	var id string
	createdCount := 0
	for i := 0; i < 8; i++ {
		got := <-outcomes
		if got.err != nil {
			t.Fatal(got.err)
		}
		if id == "" {
			id = got.row.ID
		}
		if got.row.ID != id {
			t.Fatal("duplicate concurrent occurrence")
		}
		if got.created {
			createdCount++
		}
	}
	if createdCount != 1 {
		t.Fatalf("created %d", createdCount)
	}
	actor := ManagementActor{UserID: uuid.NewString(), CanManage: true}
	handled := make(chan error, 2)
	for _, key := range []string{"first", "second"} {
		go func(key string) {
			_, err := store.ResolveMissedSchedule(ctx, actor, ResolveMissedScheduleInput{ID: id, Environment: input.Environment, PolicyKey: input.PolicyKey, Reason: "manual handling", IdempotencyKey: key, ExpectedVersion: 0})
			handled <- err
		}(key)
	}
	success, conflicts := 0, 0
	for i := 0; i < 2; i++ {
		err := <-handled
		if err == nil {
			success++
		} else if errors.Is(err, ErrConflict) {
			conflicts++
		} else {
			t.Fatal(err)
		}
	}
	if success != 1 || conflicts != 1 {
		t.Fatalf("concurrent handling successes=%d conflicts=%d", success, conflicts)
	}
	// Detection must wait for the same policy lock as establishment and then
	// see the committed run. No sleep-based guess is used for completion.
	concurrent := input
	concurrent.Environment = "missed-vs-run-" + uuid.NewString()
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	locked := NewStore(tx)
	locked.inTx = true
	if err := locked.lockScheduleScope(ctx, concurrent.Environment, concurrent.PolicyKey); err != nil {
		t.Fatal(err)
	}
	marker := "missed-detect-" + uuid.NewString()
	waiting := db.Session(&gorm.Session{NewDB: true})
	raw, err := waiting.DB()
	if err != nil {
		t.Fatal(err)
	}
	finished := make(chan outcome, 1)
	go func() {
		// The application-name marker makes PostgreSQL's actual lock wait visible.
		conn, err := raw.Conn(ctx)
		if err != nil {
			finished <- outcome{err: err}
			return
		}
		defer conn.Close()
		if _, err = conn.ExecContext(ctx, `SELECT set_config('application_name',$1,false)`, marker); err != nil {
			finished <- outcome{err: err}
			return
		}
		other, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{})
		if err != nil {
			finished <- outcome{err: err}
			return
		}
		row, created, err := NewStore(other).RecordMissedSchedule(ctx, concurrent)
		finished <- outcome{row, created, err}
	}()
	poll := time.NewTicker(10 * time.Millisecond)
	defer poll.Stop()
	blocked := false
	for !blocked {
		select {
		case result := <-finished:
			t.Fatalf("detection did not wait: %+v", result)
		case <-ctx.Done():
			t.Fatal("scope lock waiter unavailable")
		case <-poll.C:
			if err := db.WithContext(ctx).Raw(`SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE application_name=? AND wait_event_type='Lock')`, marker).Scan(&blocked).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, _, err := locked.EstablishRun(ctx, EstablishRunInput{Environment: concurrent.Environment, PolicyKey: concurrent.PolicyKey, InitialWeekStart: "2026-11-02", ScheduledAt: scheduled, ConfigSnapshot: []byte(`{}`), Seed: 8}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit().Error; err != nil {
		t.Fatal(err)
	}
	result := <-finished
	if result.err != nil || result.created || result.row.ID != "" {
		t.Fatalf("committed batch reported missed: %+v", result)
	}
}
