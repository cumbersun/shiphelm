package model

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestTaskArtifactsRequirementDocumentInsertAndFindScope(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	artifacts := NewTaskArtifactsModel(sqlx.NewSqlConnFromDB(db)).(*defaultTaskArtifactsModel)
	mock.ExpectExec(`insert into .*task_artifacts`).WithArgs(
		"artifact-1", "", "", "storage-1", "markdown", "text/markdown",
		sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), "ACTIVE",
		sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), "", "FINAL", "FILE", sqlmock.AnyArg(), "req-1",
	).WillReturnResult(sqlmock.NewResult(0, 1))
	if err := artifacts.Insert(context.Background(), &TaskArtifact{
		Id: "artifact-1", RequirementId: "req-1", StorageObjectId: "storage-1",
		Format: "markdown", MimeType: "text/markdown", ArtifactType: "FINAL",
	}); err != nil {
		t.Fatalf("insert requirement document: %v", err)
	}
	mock.ExpectQuery(`(?s)select ta.id, coalesce\(ta.requirement_id.*where ta.requirement_id = \$1 and ta.requirement_node_id is null and ta.work_item_id is null and ta.task_id is null and ta.artifact_type = 'FINAL'`).
		WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	if _, err := artifacts.FindActiveRequirementDocuments(context.Background(), "req-1"); err != nil {
		t.Fatalf("find requirement documents: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRequirementDocumentMigrationMatchesLocalSetup(t *testing.T) {
	canonical, err := os.ReadFile("../../sql/migrations/add_requirement_level_artifacts.sql")
	if err != nil {
		t.Fatal(err)
	}
	local, err := os.ReadFile("../../../../scripts/sql/V034__requirement_level_artifacts.sql")
	if err != nil {
		t.Fatal(err)
	}
	if string(canonical) != string(local) {
		t.Fatal("requirement document migrations differ")
	}
	setup, err := os.ReadFile("../../../../scripts/setup-local-dev.sh")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(setup), "V034__requirement_level_artifacts.sql") {
		t.Fatal("local setup does not apply requirement document migration")
	}
}
