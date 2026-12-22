/**
 * @file apps/backend/internal/model/missions_board_test.go
 * @module backend/model
 * @description FindBoardMissions 必须按 OWNER + 快捷筛选全量查出看板 missions，不翻页、不要求 spaceId。
 * @owner totoro-wbe
 */
package model

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestFindBoardMissionsSQLUsesOwnerAndCompletedWindow(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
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
	since := time.Date(2026, 9, 12, 16, 0, 0, 0, time.UTC)
	mock.ExpectQuery(`(?s)SELECT .*has_materials.*FROM "missions".*INNER JOIN mission_members mm ON .*member_type = \$1 AND mm\.user_id = \$2.*LEFT JOIN users u ON u\.id = mm\.user_id AND u\.deleted_at IS NULL.*ORDER BY missions\.created_at DESC, missions\.id DESC$`).
		WithArgs("OWNER", "user-1", "canceled", "completed", since).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "mission_no", "title", "priority", "status",
			"planned_start_at", "planned_end_at", "completed_at",
			"created_at", "updated_at", "assignee_user_id", "assignee_name", "assignee_avatar_url",
			"has_materials",
		}))

	rows, err := NewMissionModel(db).FindBoardMissions(context.Background(), "user-1", since, BoardMissionFilter{})
	if err != nil {
		t.Fatalf("FindBoardMissions() error = %v", err)
	}
	if rows == nil {
		t.Fatal("FindBoardMissions() rows = nil, want empty slice")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("sql expectations: %v", err)
	}
}

func TestFindBoardMissionsSQLJoinsOwnerIDAsUUID(t *testing.T) {
	var captured string
	model := newBoardMissionModel(t, func(expectedSQL, actualSQL string) error {
		if expectedSQL == "BEGIN" || expectedSQL == "COMMIT" || expectedSQL == "ROLLBACK" {
			return nil
		}
		captured = actualSQL
		return nil
	})
	if _, err := model.FindBoardMissions(context.Background(), "user-1", time.Time{}, BoardMissionFilter{}); err != nil {
		t.Fatalf("FindBoardMissions() error = %v", err)
	}
	if strings.Contains(captured, "owner_id = missions.id::text") {
		t.Fatalf("owner_id and missions.id are uuid; got uuid=text: %s", captured)
	}
	if !strings.Contains(captured, "aob.owner_id = missions.id") || !strings.Contains(captured, "tob.owner_id = missions.id") {
		t.Fatalf("SQL missing uuid owner_id join: %s", captured)
	}
}

func TestFindBoardMissionsAppliesQuickFilters(t *testing.T) {
	cases := []struct {
		filter      BoardMissionFilter
		predicate   string
		alsoContain []string
		forbid      []string
	}{
		{
			filter:    BoardMissionFilter{QuickFilter: "unscheduled"},
			predicate: "missions.planned_start_at IS NULL AND missions.planned_end_at IS NULL",
		},
		{
			filter:      BoardMissionFilter{QuickFilter: "overdue", ReferenceDay: time.Date(2026, 9, 18, 0, 0, 0, 0, time.UTC)},
			predicate:   "COALESCE(missions.planned_end_at, missions.planned_start_at) AT TIME ZONE 'UTC'",
			alsoContain: []string{"missions.status <>", "END) <", "AT TIME ZONE 'Asia/Shanghai'"},
		},
		{
			filter:      BoardMissionFilter{QuickFilter: "due_today", ReferenceDay: time.Date(2026, 9, 18, 0, 0, 0, 0, time.UTC)},
			predicate:   "missions.planned_end_at AT TIME ZONE 'UTC'",
			alsoContain: []string{"END) =", "AT TIME ZONE 'Asia/Shanghai'"},
			forbid:      []string{"COALESCE(missions.planned_end_at, missions.planned_start_at)", "missions.planned_start_at AT TIME ZONE"},
		},
		{
			filter:      BoardMissionFilter{QuickFilter: "starts_today", ReferenceDay: time.Date(2026, 9, 18, 0, 0, 0, 0, time.UTC)},
			predicate:   "missions.planned_start_at AT TIME ZONE 'UTC'",
			alsoContain: []string{"END) =", "AT TIME ZONE 'Asia/Shanghai'"},
			forbid:      []string{"COALESCE(missions.planned_end_at, missions.planned_start_at)", "missions.planned_end_at AT TIME ZONE"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.filter.QuickFilter, func(t *testing.T) {
			var captured string
			model := newBoardMissionModel(t, func(expectedSQL, actualSQL string) error {
				if expectedSQL == "BEGIN" || expectedSQL == "COMMIT" || expectedSQL == "ROLLBACK" {
					return nil
				}
				captured = actualSQL
				return nil
			})
			if _, err := model.FindBoardMissions(context.Background(), "user-1", time.Time{}, tc.filter); err != nil {
				t.Fatalf("FindBoardMissions() error = %v", err)
			}
			if strings.Contains(strings.ToLower(captured), "u.id::text") {
				t.Fatalf("users.id and mission_members.user_id are uuid; got text=uuid join: %s", captured)
			}
			if strings.Contains(captured, "owner_id = missions.id::text") {
				t.Fatalf("owner_id and missions.id are uuid; got uuid=text: %s", captured)
			}
			if !strings.Contains(captured, "aob.owner_id = missions.id") || !strings.Contains(captured, "tob.owner_id = missions.id") {
				t.Fatalf("SQL missing uuid owner_id join: %s", captured)
			}
			if !strings.Contains(captured, "artifact_type = 'FINAL'") {
				t.Fatalf("SQL missing FINAL material probe: %s", captured)
			}
			if !strings.Contains(captured, tc.predicate) {
				t.Fatalf("SQL missing %q: %s", tc.predicate, captured)
			}
			for _, fragment := range tc.alsoContain {
				if !strings.Contains(captured, fragment) {
					t.Fatalf("SQL missing %q: %s", fragment, captured)
				}
			}
			for _, fragment := range tc.forbid {
				if strings.Contains(captured, fragment) {
					t.Fatalf("SQL for %s must not contain %q: %s", tc.filter.QuickFilter, fragment, captured)
				}
			}
		})
	}
}

func newBoardMissionModel(t *testing.T, matcher func(expectedSQL, actualSQL string) error) *MissionModel {
	t.Helper()
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherFunc(matcher)))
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
	columns := []string{
		"id", "mission_no", "title", "priority", "status",
		"planned_start_at", "planned_end_at", "completed_at",
		"created_at", "updated_at", "assignee_user_id", "assignee_name", "assignee_avatar_url",
		"has_materials",
	}
	mock.ExpectQuery(".").WillReturnRows(sqlmock.NewRows(columns))
	return NewMissionModel(db)
}
