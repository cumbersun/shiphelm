package logic

import (
	"context"
	"errors"
	"github.com/DATA-DOG/go-sqlmock"
	"testing"
)

func TestEffectiveRequirementStatusesBatch(t *testing.T) {
	svc, mock, closeDB := newRequirementReviewHotfixTestDB(t)
	defer closeDB()
	mock.ExpectQuery(`(?s)SELECT r.id, .*REQUIREMENT_INFO_REVIEW.*REQUIREMENT_QUALITY_REVIEW.*WHERE r.id IN`).WithArgs("old", "new", "done").WillReturnRows(sqlmock.NewRows([]string{"id", "status_text"}).AddRow("old", "设计中").AddRow("new", "设计中").AddRow("done", "completed"))
	got, err := loadEffectiveRequirementStatuses(context.Background(), svc, []string{"old", "new", "done"})
	if err != nil || got["old"] != "设计中" || got["new"] != "设计中" || got["done"] != "已完成" {
		t.Fatalf("got=%v err=%v", got, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
func TestEffectiveRequirementStatusesPropagatesDatabaseError(t *testing.T) {
	svc, mock, closeDB := newRequirementReviewHotfixTestDB(t)
	defer closeDB()
	mock.ExpectQuery(`SELECT r.id,`).WillReturnError(errors.New("unavailable"))
	if _, err := loadEffectiveRequirementStatuses(context.Background(), svc, []string{"req"}); err == nil {
		t.Fatal("must not return stale status on error")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestEffectiveRequirementStatusesModelOnlyCaller(t *testing.T) {
	statuses, err := loadEffectiveRequirementStatuses(context.Background(), nil, []string{"req"})
	if err != nil || len(statuses) != 0 {
		t.Fatalf("model-only fallback statuses=%v err=%v", statuses, err)
	}
}
