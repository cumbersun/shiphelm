package model

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestRequirementGeneralUpdateProtectsIndependentInfoFieldsAndSites(t *testing.T) {
	matcher := sqlmock.QueryMatcherFunc(func(_ string, actual string) error {
		for _, column := range []string{"info_review_sites", "info_review_requirement_type", "info_review_complexity", "info_review_client_types"} {
			if strings.Contains(actual, column) {
				return fmt.Errorf("stale generic Update still writes protected column %s", column)
			}
		}
		if !strings.Contains(actual, "title") || !strings.Contains(actual, "status") {
			return fmt.Errorf("ordinary update fields were removed")
		}
		return nil
	})
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(matcher))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectExec("general update protects classification").WillReturnResult(sqlmock.NewResult(0, 1))
	m := NewRequirementsModel(sqlx.NewSqlConnFromDB(db))
	if err := m.Update(context.Background(), &Requirements{Id: "req", InfoReviewSites: []string{"MAIN"}}); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRequirementSitesUpdateOnlyWritesSites(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	m := NewRequirementsModel(sqlx.NewSqlConnFromDB(db))
	sites := []string{"AU", "JP"}
	mock.ExpectExec(`update "public"."requirements" set info_review_sites = $2::text[], updated_at = now() where id = $1 and deleted_at is null`).WithArgs("req", pq.Array(sites)).WillReturnResult(sqlmock.NewResult(0, 1))
	if err := m.UpdateInfoReviewSites(context.Background(), "req", sites); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRequirementSitesUpdatePropagatesStorageFailure(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	m := NewRequirementsModel(sqlx.NewSqlConnFromDB(db))
	sites := []string{"AU"}
	want := errors.New("sites storage unavailable")
	mock.ExpectExec("update .*info_review_sites").WithArgs("req", pq.Array(sites)).WillReturnError(want)
	if err := m.UpdateInfoReviewSites(context.Background(), "req", sites); !errors.Is(err, want) {
		t.Fatalf("storage error=%v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
