package contextrepo

import (
	"context"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestResolveActivityAttachmentTaskRequirementUsesTextCompatibleUnion(t *testing.T) {
	database, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	mock.ExpectQuery(regexp.QuoteMeta(`SELECT requirement_id FROM (
 SELECT requirement_id::text, 1 AS priority FROM work_items WHERE id::text = $1 AND deleted_at IS NULL
 UNION ALL
 SELECT requirement_id::text, 2 AS priority FROM requirement_tasks WHERE id::text = $1 AND deleted_at IS NULL
) source ORDER BY priority LIMIT 1`)).
		WithArgs("task-1").
		WillReturnRows(sqlmock.NewRows([]string{"requirement_id"}).AddRow("requirement-1"))

	repository := &ActivityAttachmentRepository{database: database}
	requirementID, err := repository.resolveRequirementID(context.Background(), "task", "task-1")
	if err != nil {
		t.Fatal(err)
	}
	if requirementID != "requirement-1" {
		t.Fatalf("requirement ID = %q, want requirement-1", requirementID)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
