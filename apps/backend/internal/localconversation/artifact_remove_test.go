package localconversation

import (
	"context"
	"errors"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"testing"
)

func TestArtifactRemoveOwnedRecord(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	orm, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	service := NewArtifactRegistry(orm)
	for _, affected := range []int64{1, 0} {
		mock.ExpectExec(`UPDATE local_conversation_artifacts SET deleted_at`).WithArgs("id", "owner", "task").WillReturnResult(sqlmock.NewResult(0, affected))
		err := service.Remove(context.Background(), "owner", "task", "id")
		if affected == 1 && err != nil {
			t.Fatal(err)
		}
		if affected == 0 && !errors.Is(err, ErrArtifactNotFound) {
			t.Fatal(err)
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
