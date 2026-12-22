package repo

import (
	"context"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/sqladapter"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestLocalArtifactPublicationRollsBackDocumentOnStatusFailure(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectBegin()
	mock.ExpectQuery(`insert into "public"\."storage_objects"`).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("storage-1"))
	mock.ExpectExec(`insert into "public"\."task_artifacts"`).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec(`UPDATE local_conversation_artifacts SET status='published'`).WillReturnError(errors.New("status write failed"))
	mock.ExpectRollback()
	_, err = NewModelTaskArtifactRepository(sqladapter.ModelConnFromDB(db), nil, nil).Create(context.Background(), CreateArtifactInput{LocalArtifactID: "association", CreatedBy: "owner", WorkItemID: "task", RequirementID: "req", ArtifactType: "FINAL", FileName: "a.md"})
	if err == nil {
		t.Fatal("failed publication must fail document transaction")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestLocalArtifactPublicationRequiresOwnedMatchingTask(t *testing.T) {
	for _, affected := range []int64{0, 1} {
		db, mock, err := sqlmock.New()
		if err != nil {
			t.Fatal(err)
		}
		input := CreateArtifactInput{LocalArtifactID: "association", CreatedBy: "owner", WorkItemID: "task", RequirementID: "req"}
		mock.ExpectExec(`UPDATE local_conversation_artifacts SET status='published'.*deleted_at IS NULL`).WithArgs("document", "association", "owner", "task", "req").WillReturnResult(sqlmock.NewResult(0, affected))
		err = markLocalArtifactPublished(context.Background(), sqladapter.ModelConnFromDB(db), input, "document")
		if (err == nil) != (affected == 1) {
			t.Fatalf("rows=%d err=%v", affected, err)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
		db.Close()
	}
}
