package productacceptance

import (
	"context"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"testing"
	"time"
)

func TestAlertConcurrentRefreshAndClaimPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_READ_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated acceptance fixture")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var marker bool
	if err := db.Raw(`SELECT to_regclass('public.acceptance_test_events') IS NOT NULL`).Scan(&marker).Error; err != nil || !marker {
		t.Fatal("isolated fixture missing")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	store := NewStore(db)
	pmo := uuid.NewString()
	if err := db.Exec(`INSERT INTO users(id,status) VALUES (?,'ACTIVE')`, pmo).Error; err != nil {
		t.Fatal(err)
	}
	scope := AlertScope{Environment: "alert-concurrent-" + uuid.NewString(), PolicyKey: "weekly-v1", PMOUserID: pmo}
	at := time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC)
	if _, _, err := store.RecordMissedSchedule(ctx, MissedScheduleInput{Environment: scope.Environment, PolicyKey: scope.PolicyKey, ScheduledAt: at, DetectedAt: at.Add(time.Minute), ReasonCode: "timer_late"}); err != nil {
		t.Fatal(err)
	}
	type result struct {
		value AlertRefreshResult
		err   error
	}
	results := make(chan result, 8)
	for i := 0; i < 8; i++ {
		go func() { value, err := store.RefreshAlerts(ctx, scope); results <- result{value, err} }()
	}
	queued := 0
	for i := 0; i < 8; i++ {
		got := <-results
		if got.err != nil {
			t.Fatal(got.err)
		}
		queued += got.value.Queued
	}
	if queued != 1 {
		t.Fatalf("concurrent duplicate digests: %d", queued)
	}
	var state AlertState
	if err := db.Where("environment=? AND recipient_id=?", scope.Environment, pmo).Take(&state).Error; err != nil || state.Version != 1 {
		t.Fatalf("state %+v %v", state, err)
	}
	type claim struct {
		delivery *AlertDelivery
		err      error
	}
	claimed := make(chan claim, 8)
	for i := 0; i < 8; i++ {
		go func() {
			delivery, err := store.ClaimAlertDelivery(ctx, scope, "worker-"+uuid.NewString(), time.Minute)
			claimed <- claim{delivery, err}
		}()
	}
	var winner *AlertDelivery
	count := 0
	for i := 0; i < 8; i++ {
		got := <-claimed
		if got.err != nil {
			t.Fatal(got.err)
		}
		if got.delivery != nil {
			count++
			winner = got.delivery
		}
	}
	if count != 1 {
		t.Fatalf("concurrent live claims: %d", count)
	}
	if err := store.FinishAlertDelivery(ctx, *winner, "skipped", "", "fixture cleanup without sending"); err != nil {
		t.Fatal(err)
	}
}
