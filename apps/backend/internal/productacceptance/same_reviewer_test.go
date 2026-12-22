package productacceptance

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestSameOwnerLeaderDecision(t *testing.T) {
	for _, tc := range []struct {
		name                                     string
		owner, mission                           any
		missing, queryError, wantError, wantSkip bool
	}{
		{name: "same assigned reviewer", owner: "leader", mission: "mission", wantSkip: true},
		{name: "different assigned reviewer", owner: "another", mission: "mission"},
		{name: "Owner not selected", missing: true},
		{name: "Owner assignment pending", wantError: true},
		{name: "same Owner creation pending", owner: "leader", wantError: true},
		{name: "Owner lookup fails", queryError: true, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conn, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			run := "run"
			query := mock.ExpectQuery(`SELECT se.id,COALESCE`).WithArgs(run, "requirement")
			if tc.queryError {
				query.WillReturnError(errors.New("database unavailable"))
			} else {
				rows := sqlmock.NewRows([]string{"id", "reviewer_id", "mission_id"})
				if !tc.missing {
					rows.AddRow("owner-selection", tc.owner, tc.mission)
				}
				query.WillReturnRows(rows)
			}
			reason, err := NewStore(db).sameOwnerLeaderSkip(context.Background(), SelectionRecord{RunID: &run, RequirementID: "requirement"}, "leader")
			if (err != nil) != tc.wantError || (reason == "leader_same_as_owner") != tc.wantSkip {
				t.Fatal(reason, err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
