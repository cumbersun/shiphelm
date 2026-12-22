package sqladapter

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	gosql "github.com/zeromicro/go-zero/core/stores/sqlx"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestModelTransactionOnPostgres(t *testing.T) {
	dsn := os.Getenv("SHIPHELM_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set SHIPHELM_TEST_POSTGRES_DSN to use an isolated PostgreSQL test database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	gormDB, err := gorm.Open(postgres.Open(dsn), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := gormDB.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	// Keep the temporary table bound to the same connection across transactions.
	pool.SetMaxOpenConns(1)
	if err := gormDB.WithContext(ctx).Exec("CREATE TEMP TABLE shiphelm_transaction_test (id integer PRIMARY KEY)").Error; err != nil {
		t.Fatal(err)
	}
	model := ModelConnFromDB(pool)
	var missing int
	if err := model.QueryRowCtx(ctx, &missing, "SELECT id FROM shiphelm_transaction_test WHERE id = 1"); !errors.Is(err, gosql.ErrNotFound) {
		t.Fatalf("model missing row: got %v, want ErrNotFound", err)
	}

	callbackFailure := errors.New("abort mutation")
	for _, id := range []int{1, 2} {
		tx, err := pool.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		boundModel := ModelConnFromTransaction(tx)
		err = boundModel.TransactCtx(ctx, func(ctx context.Context, session gosql.Session) error {
			if _, err := session.ExecCtx(ctx, "INSERT INTO shiphelm_transaction_test VALUES ($1)", id); err != nil {
				return err
			}
			var observed int
			if err := tx.QueryRowContext(ctx, "SELECT id FROM shiphelm_transaction_test WHERE id = $1", id).Scan(&observed); err != nil {
				return err
			}
			if id == 2 {
				return callbackFailure
			}
			return nil
		})
		if id == 2 {
			if !errors.Is(err, callbackFailure) {
				t.Fatalf("inner transaction: got %v, want callback error", err)
			}
			err = tx.Rollback()
		} else if err == nil {
			err = tx.Commit()
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	var ids []int
	if err := gormDB.WithContext(ctx).Raw("SELECT id FROM shiphelm_transaction_test ORDER BY id").Scan(&ids).Error; err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 || ids[0] != 1 {
		t.Fatalf("persisted rows: got %v, want [1]", ids)
	}
}
