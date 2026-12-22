package taskprogress

import (
	"context"
	"encoding/json"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestWorkItemContextPreservesTaskKind(t *testing.T) {
	for _, kind := range []string{"operation", "delivery", ""} {
		t.Run(kind, func(t *testing.T) {
			db, mock := taskProgressTestDB(t)
			mock.ExpectQuery(regexp.QuoteMeta("COALESCE(wi.task_kind, '') AS task_kind")).
				WithArgs("work-1").WillReturnRows(sqlmock.NewRows([]string{"work_item_id", "task_kind"}).AddRow("work-1", kind))
			result, err := NewService(db, nil).GetWorkItemContext(context.Background(), "work-1", "")
			if err != nil {
				t.Fatal(err)
			}
			data, err := json.Marshal(result)
			if err != nil {
				t.Fatal(err)
			}
			var response map[string]any
			if err := json.Unmarshal(data, &response); err != nil {
				t.Fatal(err)
			}
			if kind != "" && response["taskKind"] != kind {
				t.Fatalf("taskKind=%v, want %s", response["taskKind"], kind)
			}
			if kind == "" && response["taskKind"] != nil {
				t.Fatalf("legacy task must omit taskKind: %v", response["taskKind"])
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
