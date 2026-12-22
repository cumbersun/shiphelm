package logic

import (
	"context"
	"errors"
	"os"
	"testing"

	"gateai_aicp/apps/backend/internal/acceptance"
	"gateai_aicp/apps/backend/internal/svc"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Reuses the disposable fixture created by productacceptance.TestMigrationPostgres.
// All schema variants are tested under a rollback-only transaction.
func TestAcceptanceStageSourcePostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_READ_TEST_DSN")
	if dsn == "" {
		t.Skip("disposable product acceptance fixture DSN not configured")
	}
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	var fixture bool
	if err := db.Raw(`SELECT to_regclass('public.acceptance_test_events') IS NOT NULL`).Scan(&fixture).Error; err != nil || !fixture {
		t.Fatal("requires an isolated product acceptance test fixture")
	}
	rollback := errors.New("rollback schema variants")
	err = db.Transaction(func(tx *gorm.DB) error {
		var ids []string
		if err := tx.Table("work_items").Where("title IN ('PD验收','custom PD task')").Order("id").Pluck("id", &ids).Error; err != nil {
			return err
		}
		if len(ids) < 2 {
			return errors.New("missing PD task fixtures")
		}
		report := NewAcceptanceReportLogic(context.Background(), &svc.ServiceContext{DefaultDB: tx})
		for _, variant := range []string{"uuid", "text"} {
			// variant is a closed test constant, never external SQL input.
			if err := tx.Exec("ALTER TABLE work_items ALTER COLUMN requirement_id TYPE " + variant + " USING requirement_id::" + variant + ", ALTER COLUMN requirement_node_id TYPE " + variant + " USING requirement_node_id::" + variant + ", ALTER COLUMN assignee_user_id TYPE " + variant + " USING assignee_user_id::" + variant).Error; err != nil {
				return err
			}
			for _, id := range ids {
				item, stage, err := report.loadWorkItem(id)
				if err != nil {
					return err
				}
				if item == nil || stage != acceptance.StageTest {
					return errors.New("test PD task stage not recognized")
				}
			}
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
}
