package queryviews

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestFolderFavoriteBatchFailureIsReturned(t *testing.T) {
	conn, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	failure := errors.New("database unavailable")
	mock.ExpectExec("WITH target_folders").WithArgs("root", "root", "user").WillReturnError(failure)
	if err := (Store{DB: db}).SetFavorite(context.Background(), "folder", "root", true, Actor{ID: "user"}); !errors.Is(err, failure) {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
