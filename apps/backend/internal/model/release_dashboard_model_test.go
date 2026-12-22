package model

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/types"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestEscapeDashboardLike(t *testing.T) {
	t.Parallel()

	if got, want := escapeDashboardLike(`  50%_off~today  `), `50~%~_off~~today`; got != want {
		t.Fatalf("escapeDashboardLike() = %q, want %q", got, want)
	}
}

func TestReleaseDashboardRowsUseReleasedDateWithoutQueryingReleaseNodesOrMappings(t *testing.T) {
	matcher := sqlmock.QueryMatcherFunc(func(expectedSQL, actualSQL string) error {
		lowerSQL := strings.ToLower(actualSQL)
		for _, forbidden := range []string{"requirement_release_gate_mappings", "requirement_nodes", "r.expected_release_at"} {
			if strings.Contains(lowerSQL, forbidden) {
				return fmt.Errorf("release dashboard query must not depend on %s", forbidden)
			}
		}
		if !strings.Contains(lowerSQL, "when upper(trim(raw.client_type)) = 'be' then 'be'") {
			return fmt.Errorf("release dashboard query must normalize BE client types")
		}
		return sqlmock.QueryMatcherRegexp.Match(expectedSQL, actualSQL)
	})
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(matcher))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}

	mock.ExpectQuery(`(?is)SELECT.*r\.released_date.*FROM public\.requirements r`).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "requirement_no", "title", "priority", "requirement_status", "released_date",
			"business_id", "business_name", "template_name", "template_version", "client_types_json", "product_managers_json",
		}).AddRow(
			"requirement-1", "REQ-1", "发布需求", "P1", "DONE", time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC),
			"business-1", "业务", "默认模板", 1, `["APP"]`, `[]`,
		))

	rows, err := NewReleaseDashboardModel(db).LoadRows(context.Background(), []string{"space-1"}, types.ReleaseDashboardFilters{})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].RequirementStatus != "DONE" || !rows[0].ReleasedDate.Valid {
		t.Fatalf("unexpected rows: %#v", rows)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
