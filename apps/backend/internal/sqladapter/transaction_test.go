package sqladapter

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	gosql "github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestRepositoryTransactionParticipatesInOuterTransaction(t *testing.T) {
	for _, rollback := range []bool{false, true} {
		t.Run(map[bool]string{false: "commit", true: "rollback"}[rollback], func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			mock.ExpectBegin()
			tx, err := db.Begin()
			if err != nil {
				t.Fatal(err)
			}
			conn := ModelConnFromTransaction(tx)
			mock.ExpectExec("UPDATE task_artifacts").WillReturnResult(sqlmock.NewResult(0, 1))
			failure := errors.New("publication update failed")
			err = conn.TransactCtx(context.Background(), func(ctx context.Context, session gosql.Session) error {
				if _, err := session.ExecCtx(ctx, "UPDATE task_artifacts SET deleted_at = now()"); err != nil {
					return err
				}
				if rollback {
					return failure
				}
				return nil
			})
			if rollback {
				if !errors.Is(err, failure) {
					t.Fatalf("inner transaction: %v", err)
				}
				mock.ExpectRollback()
				err = tx.Rollback()
			} else {
				if err != nil {
					t.Fatal(err)
				}
				mock.ExpectCommit()
				err = tx.Commit()
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
