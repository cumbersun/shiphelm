package logic

import (
	"context"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/taskprogress"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type transactionProgressPublisher struct{ sent chan []byte }

func (publisher transactionProgressPublisher) Publish(_ context.Context, _ []byte, payload []byte, _ string) error {
	publisher.sent <- append([]byte(nil), payload...)
	return nil
}
func (transactionProgressPublisher) Close() error { return nil }

func TestTaskProgressSharedTransactionDispatchAfterCommit(t *testing.T) {
	for _, commit := range []bool{true, false} {
		t.Run(map[bool]string{true: "commit", false: "rollback"}[commit], func(t *testing.T) {
			database, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer database.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: database}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			publisher := transactionProgressPublisher{sent: make(chan []byte, 1)}
			worker := taskprogress.NewTriggerWorker(db, publisher, time.Second)
			service := taskprogress.NewService(db, nil)
			service.EnableTriggers()
			service.SetWorkers(worker, nil)
			logic := NewLifecycleAPILogic(context.Background(), &svc.ServiceContext{DefaultDB: db, TaskProgress: service})
			mock.ExpectBegin()
			mock.ExpectQuery(`(?s)SELECT p.space_id::text.*FROM work_items wi`).WithArgs("work-1").WillReturnRows(sqlmock.NewRows([]string{"workspace_id", "work_item_id", "requirement_id"}).AddRow("space-1", "work-1", "req-1"))
			if commit {
				mock.ExpectCommit()
			} else {
				mock.ExpectRollback()
			}
			committed := make(chan struct{})
			err = logic.withSharedWebhookTransaction(func(tx *LifecycleAPILogic) error {
				if err := tx.svcCtx.TaskProgress.EnqueueTrigger(tx.ctx, taskprogress.TriggerInput{WorkItemID: "work-1", TriggerType: taskprogress.TriggerWorkItemFieldChanged, ChangedFields: []string{"STATUS"}}); err != nil {
					return err
				}
				tx.afterCommitOrRun(func(*LifecycleAPILogic) { close(committed) })
				if !commit {
					return errors.New("rollback")
				}
				return nil
			})
			if commit {
				if err != nil {
					t.Fatal(err)
				}
				select {
				case <-committed:
				case <-time.After(time.Second):
					t.Fatal("commit callbacks did not run")
				}
			} else if err == nil {
				t.Fatal("missing rollback error")
			}
			// Starting after the transaction makes any mistakenly submitted
			// rollback event observable, without allowing a real Kafka connection.
			mock.ExpectBegin()
			mock.ExpectQuery(`(?s)SELECT.*FROM task_progress_trigger_outbox`).WillReturnRows(sqlmock.NewRows([]string{"id"}))
			mock.ExpectCommit()
			worker.Start()
			if commit {
				select {
				case <-publisher.sent:
				case <-time.After(time.Second):
					t.Fatal("committed event was not delivered")
				}
			} else {
				select {
				case <-publisher.sent:
					t.Fatal("rollback delivered an event")
				case <-time.After(30 * time.Millisecond):
				}
			}
			deadline := time.Now().Add(time.Second)
			for mock.ExpectationsWereMet() != nil && time.Now().Before(deadline) {
				time.Sleep(time.Millisecond)
			}
			if err := worker.Stop(context.Background()); err != nil {
				t.Fatal(err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestGormWebhookTransactionKeepsBaseServiceContextForAsyncPublish(t *testing.T) {
	db, _, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}

	svcCtx := &svc.ServiceContext{DefaultDB: gormDB}
	logic := NewLifecycleAPILogic(context.Background(), svcCtx)

	if err := logic.withGormWebhookTransaction(func(tx *LifecycleAPILogic) error {
		if tx.svcCtx != svcCtx {
			t.Fatal("deprecated-route fallback must retain the base service context")
		}
		if tx.svcCtx.DefaultDB != gormDB {
			t.Fatal("async publishers must not inherit a transaction-bound database handle")
		}
		return nil
	}); err != nil {
		t.Fatalf("withGormWebhookTransaction: %v", err)
	}

}

func TestSharedWebhookTransactionRunsRollbackCallbacks(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	logic := NewLifecycleAPILogic(context.Background(), &svc.ServiceContext{DefaultDB: gormDB})
	mock.ExpectBegin()
	mock.ExpectRollback()
	called := 0
	wantErr := errors.New("force rollback")
	err = logic.withSharedWebhookTransaction(func(tx *LifecycleAPILogic) error {
		tx.afterRollbackOnly(func(base *LifecycleAPILogic) {
			if base != logic {
				t.Fatalf("rollback callback logic=%p want=%p", base, logic)
			}
			called++
		})
		return wantErr
	})
	if !errors.Is(err, wantErr) || called != 1 {
		t.Fatalf("err=%v called=%d", err, called)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSharedWebhookTransactionDoesNotCommitWhenOutboxIsUnavailable(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	logic := NewLifecycleAPILogic(context.Background(), &svc.ServiceContext{DefaultDB: gormDB})
	mock.ExpectBegin()
	mock.ExpectRollback()
	outboxErr := errors.New(`ERROR: relation "webhook_events" does not exist (SQLSTATE 42P01)`)
	err = logic.withSharedWebhookTransaction(func(*LifecycleAPILogic) error {
		return outboxErr
	})
	if !errors.Is(err, outboxErr) {
		t.Fatalf("err=%v, want outbox error", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSharedWebhookTransactionStaysAtomicWhenLegacyWebhookIsBypassed(t *testing.T) {
	tests := []struct {
		name           string
		webhookEnabled bool
		deprecated     bool
	}{
		{name: "publishing disabled", webhookEnabled: false},
		{name: "route deprecated", webhookEnabled: true, deprecated: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			previous := repo.WebhookPublishEnabled()
			repo.SetWebhookPublishEnabled(test.webhookEnabled)
			defer repo.SetWebhookPublishEnabled(previous)

			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}

			ctx := context.Background()
			cfg := config.Config{}
			if test.deprecated {
				ctx = context.WithValue(ctx, ctxkey.HTTPMethodKey, "PATCH")
				ctx = context.WithValue(ctx, ctxkey.HTTPPathKey, "/api/work-items/work-item-1")
				cfg.Webhook.DeprecatedRoutes = []config.WebhookDeprecatedRoute{{Method: "PATCH", Path: "/api/work-items/*"}}
			}
			logic := NewLifecycleAPILogic(ctx, &svc.ServiceContext{Config: cfg, DefaultDB: gormDB})
			mock.ExpectBegin()
			mock.ExpectRollback()
			wantErr := errors.New("projection write failed")
			transactionBound := false
			err = logic.withSharedWebhookTransaction(func(tx *LifecycleAPILogic) error {
				transactionBound = tx != logic && tx.svcCtx != logic.svcCtx && tx.svcCtx.DefaultDB != gormDB
				return wantErr
			})
			if !errors.Is(err, wantErr) {
				t.Fatalf("err=%v want=%v", err, wantErr)
			}
			if !transactionBound {
				t.Fatal("shared mutation must use a transaction-bound service context")
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestAtomicModelTransactionRollsBackIndependentOfWebhookRouting(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	logic := NewLifecycleAPILogic(context.Background(), &svc.ServiceContext{DefaultDB: gormDB})
	mock.ExpectBegin()
	mock.ExpectRollback()
	wantErr := errors.New("second source-table update failed")
	err = logic.withAtomicModelTransaction(func(tx *LifecycleAPILogic) error {
		if tx == logic || tx.svcCtx == logic.svcCtx || tx.svcCtx.DefaultDB == gormDB {
			t.Fatal("atomic mutation must use a transaction-bound service context")
		}
		return wantErr
	})
	if !errors.Is(err, wantErr) {
		t.Fatalf("err=%v want=%v", err, wantErr)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
