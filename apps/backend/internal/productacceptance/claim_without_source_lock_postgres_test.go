package productacceptance

import (
	"os"
	"strings"
	"testing"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestParticipationClaimSingleWinnerWithoutSourceLockPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_RETIRE_TEST_DSN")
	if dsn == "" {
		t.Skip("requires empty disposable PostgreSQL database")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var name string
	if err := db.Raw(`SELECT current_database()`).Scan(&name).Error; err != nil || !strings.HasPrefix(name, "product_acceptance_retire_") {
		t.Fatal("disposable participation database required", err)
	}
	if err := db.Exec(`CREATE TABLE product_acceptance_claims(requirement_id uuid PRIMARY KEY,source text,run_id uuid,state text)`).Error; err != nil {
		t.Fatal(err)
	}
	defer db.Exec(`DROP TABLE product_acceptance_claims`)
	// Real concurrent transactions: a rollback releases the participation, and
	// eight racing requests still produce exactly one durable winning claim.
	testClaimsAndRollback(t, db)
}
