package repo

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestRecommendationRepositoryReadsFullTaskAndBugCandidates(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	r := NewWorkbenchBoardRepository(db).(BoardRecommendationRepository)
	at := time.Date(2026, 10, 22, 7, 30, 0, 0, time.UTC)
	mock.ExpectQuery("SELECT 'task' AS object_type.*task_progress_current.*wi.assignee_user_id =.*tpc.calculation_state.*tpc.action_required").WillReturnRows(sqlmock.NewRows([]string{"object_type", "object_id", "priority", "urgency", "deadline_at", "created_at"}).AddRow("task", "task-1", "P2", "RED", at, at))
	mock.ExpectQuery("SELECT 'bug' AS object_type.*bug_progress_current.*c.source_revision=b.progress_revision.*EXISTS").WillReturnRows(sqlmock.NewRows([]string{"object_type", "object_id", "priority", "urgency", "is_online", "created_at"}).AddRow("bug", "bug-1", "P4", "YELLOW", true, at))
	got, err := r.FindBoardRecommendation(context.Background(), "user-1", at)
	if err != nil {
		t.Fatal(err)
	}
	if got.Ranks["bug:bug-1"] != 1 || got.Ranks["task:task-1"] != 2 {
		t.Fatalf("ranking=%v", got.Ranks)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestBugProjectionHidesStaleBusinessResult(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	r := NewWorkbenchBoardRepository(db).(BoardRecommendationRepository)
	mock.ExpectQuery("SELECT b.id::text.*bug_progress_current").WillReturnRows(sqlmock.NewRows([]string{"bug_id", "status", "progress_revision", "source_revision", "calculation_state", "result_json"}).AddRow("bug-1", "new", 2, 1, "VALID", []byte(`{"calculationState":"VALID","actionRequired":true,"actionText":"旧动作","urgency":"RED"}`)))
	got, err := r.FindBoardBugProgress(context.Background(), []string{"bug-1"})
	if err != nil {
		t.Fatal(err)
	}
	if got["bug-1"].CalculationState != "UPDATING" || got["bug-1"].ActionRequired || got["bug-1"].ActionText != "" {
		t.Fatalf("projection=%+v", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
