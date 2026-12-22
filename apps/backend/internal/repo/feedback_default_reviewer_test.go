package repo

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestFeedbackDefaultReviewerLookup(t *testing.T) {
	for _, test := range []struct {
		name    string
		ids     []string
		failure error
	}{
		{name: "fixed account", ids: []string{"kina-in-this-environment"}},
		{name: "unavailable"},
		{name: "ambiguous account", ids: []string{"one", "two"}},
		{name: "database failure", failure: errors.New("directory unavailable")},
	} {
		t.Run(test.name, func(t *testing.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer sqlDB.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
			if err != nil {
				t.Fatal(err)
			}
			expect := mock.ExpectQuery("SELECT id::text AS id FROM users").WithArgs("Kina-TS-RDJ")
			if test.failure != nil {
				expect.WillReturnError(test.failure)
			} else {
				rows := sqlmock.NewRows([]string{"id"})
				for _, id := range test.ids {
					rows.AddRow(id)
				}
				expect.WillReturnRows(rows)
			}
			got, err := NewFeedbackResourcePoolPeopleReader(db).DefaultTSCheckUser(context.Background())
			if test.failure != nil {
				if !errors.Is(err, test.failure) {
					t.Fatal(err)
				}
			} else if len(test.ids) != 1 {
				if !errors.Is(err, ErrFeedbackDefaultTSCheckUnavailable) {
					t.Fatal(got, err)
				}
			} else if err != nil || got != test.ids[0] {
				t.Fatal(got, err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestFeedback8929FixedReviewerPostgres(t *testing.T) {
	dsn := os.Getenv("FEEDBACK_8929_TEST_DSN")
	if dsn == "" {
		t.Skip("isolated PostgreSQL required")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	tx := db.Begin()
	defer tx.Rollback()
	if err := tx.Exec("CREATE TEMP TABLE users(id uuid,username text,status text,deleted_at timestamptz)").Error; err != nil {
		t.Fatal(err)
	}
	reader := NewFeedbackResourcePoolPeopleReader(tx)
	if _, err := reader.DefaultTSCheckUser(context.Background()); !errors.Is(err, ErrFeedbackDefaultTSCheckUnavailable) {
		t.Fatal(err)
	}
	kina, other := uuid.NewString(), uuid.NewString()
	if err := tx.Exec("INSERT INTO users VALUES(?,'Kina-TS-RDJ','active',NULL),(?,'Other-TS','active',NULL)", kina, other).Error; err != nil {
		t.Fatal(err)
	}
	if id, err := reader.DefaultTSCheckUser(context.Background()); err != nil || id != kina {
		t.Fatal(id, err)
	}
	for _, statement := range []string{"UPDATE users SET status='inactive' WHERE username='Kina-TS-RDJ'", "UPDATE users SET status='active',deleted_at=now() WHERE username='Kina-TS-RDJ'"} {
		if err := tx.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := reader.DefaultTSCheckUser(context.Background()); !errors.Is(err, ErrFeedbackDefaultTSCheckUnavailable) {
			t.Fatal(err)
		}
	}
	if err := tx.Exec("UPDATE users SET deleted_at=NULL WHERE username='Kina-TS-RDJ'").Error; err != nil {
		t.Fatal(err)
	}
	if err := tx.Exec("INSERT INTO users VALUES(?,'Kina-TS-RDJ','active',NULL)", uuid.NewString()).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := reader.DefaultTSCheckUser(context.Background()); !errors.Is(err, ErrFeedbackDefaultTSCheckUnavailable) {
		t.Fatal(err)
	}
}
