package taskengine

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestUnavailableTargetPersistenceFailureIsNotSwallowed(t *testing.T) {
	for _, withAI := range []bool{false, true} {
		t.Run(map[bool]string{false: "calculation", true: "AI transaction"}[withAI], func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			store, err := NewStore(db, time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			cause := errors.New("database unavailable")
			if withAI {
				mock.ExpectBegin()
				mock.ExpectExec(`UPDATE task_progress_ai_jobs`).WithArgs("ai-1").WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectExec(`UPDATE task_progress_ai_job_targets`).WithArgs("ai-1").WillReturnError(cause)
				mock.ExpectRollback()
				err = store.SkipUnavailableAIJob(context.Background(), "ai-1")
			} else {
				mock.ExpectExec(`WITH skipped AS`).WithArgs("job-1").WillReturnError(cause)
				err = store.SkipUnavailableCalculation(context.Background(), "job-1")
			}
			if !errors.Is(err, cause) {
				t.Fatalf("error=%v", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
