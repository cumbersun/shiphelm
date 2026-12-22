package productacceptance

import (
	"context"
	"errors"
	"gateai_aicp/apps/backend/internal/model"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"strings"
	"testing"
)

func TestTaskNotificationAfterOuterCommit(t *testing.T) {
	for _, state := range []string{"commit", "rollback", "commit-failure"} {
		t.Run(state, func(t *testing.T) {
			conn, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			committed := false
			store := NewStore(db).WithTaskCreated(func(m *model.Mission, members []model.MissionMember) {
				if !committed || m.ID != "mission" || len(members) != 1 || members[0].UserID != "owner" {
					t.Fatal("notification escaped commit", committed, m, members)
				}
				calls++
			})
			mock.ExpectBegin()
			if state == "rollback" {
				mock.ExpectRollback()
			} else {
				e := mock.ExpectCommit()
				if state == "commit-failure" {
					e.WillReturnError(errors.New("commit unavailable"))
				} else {
					e.WillReturnError(nil)
				}
			}
			err = store.Transaction(context.Background(), func(tx *Store) error {
				return tx.Transaction(context.Background(), func(nested *Store) error {
					nested.taskCreated(&model.Mission{ID: "mission"}, []model.MissionMember{{UserID: "owner"}})
					if calls != 0 {
						t.Fatal("sent inside transaction")
					}
					if state == "rollback" {
						return errors.New("rollback")
					}
					committed = state == "commit"
					return nil
				})
			})
			if (err == nil) != (state == "commit") || calls != map[bool]int{true: 1, false: 0}[state == "commit"] {
				t.Fatal(state, calls, err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestTaskNotificationAfterCommitPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_NOTIFY_TEST_DSN")
	if dsn == "" {
		t.Skip("requires dedicated notification database")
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
	var name string
	if err := db.Raw(`SELECT current_database()`).Scan(&name).Error; err != nil || !strings.HasPrefix(name, "product_acceptance_notify_") {
		t.Fatal("dedicated notification database required", err)
	}
	if err := db.Exec(`CREATE TABLE acceptance_notification_commit_probe(id uuid PRIMARY KEY)`).Error; err != nil {
		t.Fatal(err)
	}
	defer db.Exec(`DROP TABLE acceptance_notification_commit_probe`)
	calls := 0
	store := NewStore(db).WithTaskCreated(func(m *model.Mission, _ []model.MissionMember) {
		var n int64
		if err := db.Table("acceptance_notification_commit_probe").Where("id=?", m.ID).Count(&n).Error; err != nil || n != 1 {
			t.Fatal("notification fired before visible commit", n, err)
		}
		calls++
	})
	for _, fail := range []bool{false, true} {
		id := uuid.NewString()
		err := store.Transaction(context.Background(), func(tx *Store) error {
			if err := tx.db.Exec(`INSERT INTO acceptance_notification_commit_probe VALUES (?)`, id).Error; err != nil {
				return err
			}
			tx.taskCreated(&model.Mission{ID: id}, nil)
			if fail {
				return errors.New("rollback")
			}
			return nil
		})
		if (err != nil) != fail || calls != 1 {
			t.Fatal("transaction/notification mismatch", fail, calls, err)
		}
	}
}
