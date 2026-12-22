package taskengine

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

type fakeAIPermits struct {
	acquired bool
	err      error
	released int
	deadline time.Time
}

func (f *fakeAIPermits) TryAcquire(ctx context.Context) (func(context.Context) error, bool, error) {
	f.deadline, _ = ctx.Deadline()
	return func(ctx context.Context) error { f.released++; return ctx.Err() }, f.acquired, f.err
}

func TestAIConcurrencyDoesNotClaimWhenFullOrUnavailable(t *testing.T) {
	for _, acquireErr := range []error{nil, errors.New("redis unavailable")} {
		permits := &fakeAIPermits{err: acquireErr}
		service := &Service{aiPermits: permits}
		worked, err := service.RunOneAI(context.Background(), "worker")
		if worked || !errors.Is(err, acquireErr) || permits.released != 0 {
			t.Fatalf("worked=%v err=%v released=%d", worked, err, permits.released)
		}
		if remaining := time.Until(permits.deadline); remaining <= 0 || remaining > 100*time.Second {
			t.Fatalf("deadline remaining=%v", remaining)
		}
	}
}

func TestAIConcurrencyReleasesOnEmptyOrFailedClaim(t *testing.T) {
	for _, fail := range []bool{false, true} {
		service, mock := unavailableTargetService(t)
		permits := &fakeAIPermits{acquired: true}
		service.aiPermits = permits
		query := mock.ExpectExec("UPDATE task_progress_ai_jobs")
		if fail {
			query.WillReturnError(errors.New("db unavailable"))
		} else {
			query.WillReturnResult(sqlmock.NewResult(0, 0))
			mock.ExpectBegin()
			mock.ExpectQuery("SELECT id::text").WillReturnRows(sqlmock.NewRows([]string{"id"}))
			mock.ExpectCommit()
		}
		_, _ = service.RunOneAI(context.Background(), "worker")
		if permits.released != 1 {
			t.Fatalf("released=%d", permits.released)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAIConcurrencyCancellationStopsWorkAndKeepsLeaseUntilExpiry(t *testing.T) {
	service, mock := unavailableTargetService(t)
	permits := &fakeAIPermits{acquired: true}
	service.aiPermits = permits
	mock.ExpectExec("UPDATE task_progress_ai_jobs").WillDelayFor(time.Second).WillReturnResult(sqlmock.NewResult(0, 0))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	start := time.Now()
	worked, err := service.RunOneAI(ctx, "worker")
	if worked || err == nil || ctx.Err() == nil {
		t.Fatalf("worked=%v err=%v ctx=%v", worked, err, ctx.Err())
	}
	if time.Since(start) > 500*time.Millisecond {
		t.Fatal("database work ignored task cancellation")
	}
	if permits.released != 0 {
		t.Fatal("cancelled task must retain permit until fixed lease expires")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAIConcurrencyMissingLimiterFailsClosed(t *testing.T) {
	if worked, err := (&Service{}).RunOneAI(context.Background(), "worker"); worked || err == nil {
		t.Fatal("missing limiter allowed work")
	}
}
