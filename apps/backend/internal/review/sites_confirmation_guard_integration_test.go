package review

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"

	"github.com/lib/pq"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestInformationSitesBaselinePostgreSQLContract(t *testing.T) {
	dsn := os.Getenv("REQ5821_TEST_DSN")
	if dsn == "" {
		t.Skip("REQ5821_TEST_DSN not configured")
	}
	sqlDB, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	rollback := errors.New("rollback temporary fixtures")
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("CREATE TEMP TABLE requirements (id text PRIMARY KEY, info_review_sites text[], deleted_at timestamptz) ON COMMIT DROP").Error; err != nil {
			return err
		}
		if err := tx.Exec("INSERT INTO requirements (id) VALUES ('requirement')").Error; err != nil {
			return err
		}
		for _, tc := range []struct {
			name    string
			current []string
			base    *[]string
			stale   bool
		}{
			{"historical NULL and [] baseline", nil, sitesBaseline(), false},
			{"explicit empty and [] baseline", []string{}, sitesBaseline(), false},
			{"matching multi selection in another order", []string{"MAIN", "AU"}, sitesBaseline("AU", "MAIN"), false},
			{"changed after form loaded", []string{"AU"}, sitesBaseline("MAIN"), true},
			{"selection added to historic empty", []string{"AU"}, sitesBaseline(), true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				if err := tx.Exec("UPDATE requirements SET info_review_sites = ? WHERE id = 'requirement'", pq.Array(tc.current)).Error; err != nil {
					t.Fatal(err)
				}
				var id string
				if err := tx.Raw("SELECT id FROM requirements WHERE id='requirement' FOR UPDATE").Scan(&id).Error; err != nil {
					t.Fatal(err)
				}
				err := validateRequirementSitesBaseline(context.Background(), tx, id, tc.base)
				if tc.stale {
					typed, ok := IsReviewError(err)
					if !ok || typed.HTTPStatus != 409 || typed.Code != "REVIEW_SITES_CHANGED" {
						t.Fatalf("expected sites conflict, error=%v", err)
					}
				} else if err != nil {
					t.Fatal(err)
				}
			})
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
}
