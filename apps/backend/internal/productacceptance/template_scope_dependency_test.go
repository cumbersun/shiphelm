package productacceptance

import (
	"context"
	"errors"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"testing"
	"time"
)

func TestTemplateKeyLookupFailureIsNotAnEmptyPool(t *testing.T) {
	conn, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	id := uuid.NewString()
	unavailable := errors.New("template lookup unavailable")
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT r.id,r.requirement_no`).WithArgs(id).WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_type", "template_name"}).AddRow(id, "PRODUCT", "新产品需求"))
	mock.ExpectQuery(`SELECT t.template_key AS key`).WithArgs(id).WillReturnError(unavailable)
	mock.ExpectRollback()
	_, err = NewStore(db).RefreshRequirement(context.Background(), id, time.Now(), SourceOptions{TemplateKeys: []string{"new_prd"}})
	if !errors.Is(err, unavailable) {
		t.Fatal("lookup failure swallowed", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
