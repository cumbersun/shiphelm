package productacceptance

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestAssignmentUsesRequirementPMOInsteadOfConfiguredPMO(t *testing.T) {
	for _, tc := range []struct {
		name, leader, resolution, reason string
		role                             Role
	}{
		{"self leader", "pd", "", "leader_is_execution_pd", Leader},
		{"invalid leader", "", "leader_user_missing_inactive_or_ambiguous", "leader_user_missing_inactive_or_ambiguous", Leader},
		{"conflicting mapping", "pd", "leader_mapping_conflict", "leader_mapping_conflict", Leader},
	} {
		t.Run(tc.name, func(t *testing.T) {
			connection, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer connection.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: connection}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			const pmo = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
			facts, _ := json.Marshal(FrozenFacts{RequirementID: "req", BusinessID: "business", ExecutionPDID: "pd"})
			mock.ExpectBegin()
			mock.ExpectQuery(`SELECT "run_id" FROM "product_acceptance_selections"`).WithArgs("selection", 1).WillReturnRows(sqlmock.NewRows([]string{"run_id"}).AddRow(nil))
			mock.ExpectQuery(`SELECT \* FROM "product_acceptance_selections"`).WithArgs("selection", 1).WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "role", "mode", "frozen_facts"}).AddRow("selection", "req", tc.role, "random", facts))
			mock.ExpectExec(`SELECT pg_advisory_xact_lock`).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectQuery(`SELECT DISTINCT rp.user_id.*FROM requirement_participants rp`).WithArgs("req").WillReturnRows(sqlmock.NewRows([]string{"user_id"}).AddRow(pmo))
			mock.ExpectQuery(`SELECT count\(\*\) FROM "users"`).WithArgs(pmo).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
			mock.ExpectExec(`UPDATE product_acceptance_selections SET reviewer_id=`).WithArgs(pmo, "pending_pmo", sqlmock.AnyArg(), sqlmock.AnyArg(), tc.reason, sqlmock.AnyArg(), "selection").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectCommit()
			got, err := NewStore(db).AssignSelection(context.Background(), "selection", ReviewerRoster{PMOUserID: "obsolete-configured-pmo", Leaders: map[string]string{"business": tc.leader}, Errors: map[string]string{"business": tc.resolution}}, "", 0, time.Now())
			if err != nil || got.ReviewerID != pmo || !got.PendingPMO || got.Reason != tc.reason {
				t.Fatalf("assignment=%+v err=%v", got, err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestMissingOwnerDoesNotQueryRequirementPMO(t *testing.T) {
	connection, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: connection}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	facts, _ := json.Marshal(FrozenFacts{RequirementID: "req", BusinessID: "business", ExecutionPDID: "pd"})
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT "run_id" FROM "product_acceptance_selections"`).WithArgs("selection", 1).WillReturnRows(sqlmock.NewRows([]string{"run_id"}).AddRow(nil))
	mock.ExpectQuery(`SELECT \* FROM "product_acceptance_selections"`).WithArgs("selection", 1).WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "role", "mode", "frozen_facts"}).AddRow("selection", "req", Owner, "random", facts))
	mock.ExpectExec(`SELECT pg_advisory_xact_lock`).WillReturnResult(sqlmock.NewResult(0, 1))
	// No PMO lookup, selection assignment, reservation or notification is allowed.
	mock.ExpectRollback()
	got, err := NewStore(db).AssignSelection(context.Background(), "selection", ReviewerRoster{PMOUserID: "configured-pmo"}, "", 0, time.Now())
	if err == nil || !strings.Contains(err.Error(), "no_non_self_owner") || got.ReviewerID != "" || got.PendingPMO {
		t.Fatalf("missing Owner: assignment=%+v err=%v", got, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRequirementPMOFallback(t *testing.T) {
	for _, tc := range []struct {
		name      string
		users     []string
		failure   bool
		wantError bool
	}{
		{"current requirement PMO", []string{"pmo-a"}, false, false},
		{"missing PMO", nil, false, true},
		{"ambiguous PMO", []string{"pmo-a", "pmo-b"}, false, true},
		{"database failure", nil, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			connection, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer connection.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: connection}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			query := mock.ExpectQuery(`SELECT DISTINCT rp.user_id.*FROM requirement_participants rp`).WithArgs("current-requirement")
			failure := errors.New("database unavailable")
			if tc.failure {
				query.WillReturnError(failure)
			} else {
				rows := sqlmock.NewRows([]string{"user_id"})
				for _, user := range tc.users {
					rows.AddRow(user)
				}
				query.WillReturnRows(rows)
			}
			pmo, err := NewStore(db).requirementPMO(context.Background(), "current-requirement")
			if (err != nil) != tc.wantError {
				t.Fatalf("pmo=%q err=%v", pmo, err)
			}
			if !tc.wantError && pmo != "pmo-a" {
				t.Fatalf("wrong PMO %q", pmo)
			}
			if tc.failure && !errors.Is(err, failure) {
				t.Fatalf("lost SQL error: %v", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestInvalidLeaderPMOFailureDoesNotAssign(t *testing.T) {
	for _, tc := range []struct {
		name    string
		users   []string
		failure error
	}{
		{"missing PMO", nil, nil},
		{"ambiguous PMO", []string{"pmo-a", "pmo-b"}, nil},
		{"database failure", nil, errors.New("database unavailable")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			connection, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer connection.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: connection}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			facts, _ := json.Marshal(FrozenFacts{RequirementID: "req", BusinessID: "business", ExecutionPDID: "pd"})
			mock.ExpectBegin()
			mock.ExpectQuery(`SELECT "run_id" FROM "product_acceptance_selections"`).WithArgs("selection", 1).WillReturnRows(sqlmock.NewRows([]string{"run_id"}).AddRow(nil))
			mock.ExpectQuery(`SELECT \* FROM "product_acceptance_selections"`).WithArgs("selection", 1).WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "role", "mode", "frozen_facts"}).AddRow("selection", "req", Leader, "mandatory", facts))
			mock.ExpectExec(`SELECT pg_advisory_xact_lock`).WillReturnResult(sqlmock.NewResult(0, 1))
			query := mock.ExpectQuery(`SELECT DISTINCT rp.user_id.*FROM requirement_participants rp`).WithArgs("req")
			if tc.failure != nil {
				query.WillReturnError(tc.failure)
			} else {
				rows := sqlmock.NewRows([]string{"user_id"})
				for _, user := range tc.users {
					rows.AddRow(user)
				}
				query.WillReturnRows(rows)
			}
			mock.ExpectRollback()
			got, err := NewStore(db).AssignSelection(context.Background(), "selection", ReviewerRoster{PMOUserID: "obsolete-configured-pmo", Errors: map[string]string{"business": "leader_user_missing_inactive_or_ambiguous"}}, "", 0, time.Now())
			if err == nil || got.ReviewerID != "" || (tc.failure != nil && !errors.Is(err, tc.failure)) {
				t.Fatalf("invalid fallback was assigned or SQL error lost: %+v %v", got, err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPMOManagementIsRequirementScoped(t *testing.T) {
	connection, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: connection}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, req := range []string{"own", "other"} {
		mock.ExpectQuery(`SELECT EXISTS`).WithArgs("pmo", req, req).WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(req == "own"))
		got, err := NewStore(db).IsRequirementPMO(context.Background(), "pmo", req)
		if err != nil || got != (req == "own") {
			t.Fatalf("req=%s allowed=%t err=%v", req, got, err)
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestUnconfiguredLeaderDoesNotResolvePMO(t *testing.T) {
	for _, resolution := range []string{"", "leader_mapping_missing"} {
		t.Run(resolution, func(t *testing.T) {
			connection, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer connection.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: connection}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			facts, _ := json.Marshal(FrozenFacts{RequirementID: "req", BusinessID: "business", ExecutionPDID: "pd"})
			mock.ExpectBegin()
			mock.ExpectQuery(`SELECT "run_id" FROM "product_acceptance_selections"`).WithArgs("selection", 1).WillReturnRows(sqlmock.NewRows([]string{"run_id"}).AddRow(nil))
			mock.ExpectQuery(`SELECT \* FROM "product_acceptance_selections"`).WithArgs("selection", 1).WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "role", "mode", "frozen_facts"}).AddRow("selection", "req", Leader, "mandatory", facts))
			// No PMO/user query or allocation lock may occur on this path.
			mock.ExpectExec(`UPDATE product_acceptance_selections SET reservation_active=false`).WithArgs(sqlmock.AnyArg(), "leader_mapping_missing", sqlmock.AnyArg(), "selection").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectCommit()
			got, err := NewStore(db).AssignSelection(context.Background(), "selection", ReviewerRoster{Errors: map[string]string{"business": resolution}}, "", 0, time.Now())
			if err != nil || !got.Skipped || got.PendingPMO || got.ReviewerID != "" {
				t.Fatal(got, err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestMissingLeaderPreservesPublishedAndExplicitAssignments(t *testing.T) {
	for _, scenario := range []string{"published", "explicit"} {
		t.Run(scenario, func(t *testing.T) {
			connection, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer connection.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: connection}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			facts, _ := json.Marshal(FrozenFacts{RequirementID: "req", BusinessID: "business", ExecutionPDID: "pd"})
			var mission, explicit any
			if scenario == "published" {
				mission = "existing-mission"
			} else {
				explicit = "reviewer"
			}
			mock.ExpectBegin()
			mock.ExpectQuery(`SELECT "run_id" FROM "product_acceptance_selections"`).WithArgs("selection", 1).WillReturnRows(sqlmock.NewRows([]string{"run_id"}).AddRow(nil))
			mock.ExpectQuery(`SELECT \* FROM "product_acceptance_selections"`).WithArgs("selection", 1).WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "role", "mode", "frozen_facts", "reviewer_id", "assignment_state", "mission_id", "effective_reviewer_id"}).AddRow("selection", "req", Leader, "mandatory", facts, "reviewer", "assigned", mission, explicit))
			mock.ExpectCommit()
			got, err := NewStore(db).AssignSelection(context.Background(), "selection", ReviewerRoster{Errors: map[string]string{"business": "leader_mapping_missing"}}, "", 0, time.Now())
			if err != nil || got.Skipped || got.ReviewerID != "reviewer" {
				t.Fatal(got, err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
