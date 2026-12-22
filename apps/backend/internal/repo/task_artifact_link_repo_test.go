package repo

import (
	"context"
	"database/sql/driver"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"github.com/DATA-DOG/go-sqlmock"
	"testing"
)

func TestCreateRequirementLinkPersistsOwnershipWithoutFileStorage(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectBegin()
	args := make([]driver.Value, 20)
	for i := range args {
		args[i] = sqlmock.AnyArg()
	}
	args[1], args[2], args[3] = "", "", ""
	args[15], args[16], args[17], args[18], args[19] = "", "FINAL", "LINK", "https://example.com/doc", "req-1"
	mock.ExpectExec(`insert into "public"\."task_artifacts"`).WithArgs(args...).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()
	record, err := NewModelTaskArtifactRepository(sqladapter.ModelConnFromDB(db), nil, nil).(TaskArtifactLinkCreator).CreateLink(context.Background(), CreateLinkArtifactInput{RequirementID: "req-1", ArtifactType: "FINAL", Title: "Doc", SourceURL: "https://example.com/doc"})
	if err != nil {
		t.Fatal(err)
	}
	if record.RequirementID != "req-1" || record.StorageObjectID != "" || record.ArtifactKind != "LINK" {
		t.Fatalf("unexpected link: %#v", record)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
