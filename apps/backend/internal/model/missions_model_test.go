/**
 * @file apps/backend/internal/model/missions_model_test.go
 * @module backend/model
 * @description 创建 mission 时空编号走 SELECT nextval('mission_no_seq')，再写入 mission_no。
 * @owner totoro-wbe
 */
package model

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestMissionCreateAllocatesMissionNoFromSequence(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherFunc(func(expectedSQL, actualSQL string) error {
		if expectedSQL == "BEGIN" || expectedSQL == "COMMIT" || expectedSQL == "ROLLBACK" {
			if actualSQL != expectedSQL {
				return fmt.Errorf("sql mismatch: expected %s, got %s", expectedSQL, actualSQL)
			}
			return nil
		}
		normalized := strings.ToLower(actualSQL)
		if strings.Contains(normalized, "nextval") {
			if !strings.Contains(normalized, "mission_no_seq") {
				return fmt.Errorf("nextval must use mission_no_seq, got %s", actualSQL)
			}
			return nil
		}
		if !strings.Contains(normalized, `insert into "missions"`) && !strings.Contains(normalized, "insert into missions") {
			return fmt.Errorf("expected INSERT INTO missions, got %s", actualSQL)
		}
		if !strings.Contains(normalized, "mission_no") {
			return fmt.Errorf("INSERT must write mission_no from nextval, got %s", actualSQL)
		}
		return nil
	})))
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{
		DisableAutomaticPing: true,
	})
	if err != nil {
		t.Fatalf("gorm.Open() error = %v", err)
	}

	now := time.Date(2026, 9, 17, 8, 0, 0, 0, time.UTC)
	mission := &Mission{
		ID:        "6d22a6e1-2ff4-4fc6-b1ad-8c0584bcaa3f",
		SpaceID:   "3c1c0d2a-7b4e-4d5f-9a21-8f6e2c1b0a99",
		Title:     "完善任务中心筛选体验",
		Priority:  "P1",
		Status:    "pending",
		Extra:     "{}",
		CreatedAt: now,
		UpdatedAt: now,
	}

	mock.ExpectBegin()
	mock.ExpectQuery("nextval").
		WillReturnRows(sqlmock.NewRows([]string{"nextval"}).AddRow(int64(1)))
	mock.ExpectExec("INSERT INTO missions").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	if err := NewMissionModel(db).Create(context.Background(), mission, nil, nil); err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if mission.MissionNo != "1" {
		t.Fatalf("MissionNo = %q, want 1 from nextval", mission.MissionNo)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sqlmock expectations: %v", err)
	}
}
