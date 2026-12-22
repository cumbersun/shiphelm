package logic

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"reflect"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/review"

	"github.com/lib/pq"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestInformationReviewConfirmationPersistsSitesIntegration(t *testing.T) {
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
	rollback := errors.New("rollback test fixtures")
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`CREATE TEMP TABLE requirements (
            id uuid, title text, description text, priority text, project_id uuid, iteration_id uuid,
            business_id uuid, lead_business_id uuid, extra jsonb, info_review_client_types text[],
            info_review_complexity text, info_review_requirement_type text, info_review_sites text[],
            updated_at timestamptz, updated_by uuid, deleted_at timestamptz
        ) ON COMMIT DROP`).Error; err != nil {
			return err
		}
		id := "00000000-0000-4000-8000-000000005821"
		actor := "00000000-0000-4000-8000-000000000001"
		if err := tx.Exec("INSERT INTO requirements (id) VALUES (?)", id).Error; err != nil {
			return err
		}
		values := review.RequirementInfoValues{Title: "Confirmed", Description: "Description", Priority: "P1", ProjectID: actor, LeadBusinessID: actor, ClientTypes: []string{"web", "BE"}, Complexity: "L3", RequirementType: "其它", Sites: []string{"MAIN", "TR"}}
		if err := updateRequirementFromInformationReview(context.Background(), tx, id, values, "{}", time.Now(), actor); err != nil {
			return err
		}
		var got struct {
			Sites      pq.StringArray `gorm:"column:info_review_sites;type:text[]"`
			Clients    pq.StringArray `gorm:"column:info_review_client_types;type:text[]"`
			Complexity string         `gorm:"column:info_review_complexity"`
		}
		if err := tx.Raw("SELECT info_review_sites, info_review_client_types, info_review_complexity FROM requirements WHERE id=?", id).Scan(&got).Error; err != nil {
			return err
		}
		if !reflect.DeepEqual([]string(got.Sites), values.Sites) || !reflect.DeepEqual([]string(got.Clients), values.ClientTypes) || got.Complexity != values.Complexity {
			t.Fatalf("confirmed PostgreSQL values=%+v", got)
		}

		// A confirmation request persisted before this field existed omits sites.
		// It must preserve any selection subsequently saved on the requirement.
		values.Sites = nil
		values = review.NormalizeRequirementInfoValues(values)
		if err := updateRequirementFromInformationReview(context.Background(), tx, id, values, "{}", time.Now(), actor); err != nil {
			return err
		}
		if err := tx.Raw("SELECT info_review_sites FROM requirements WHERE id=?", id).Scan(&got).Error; err != nil {
			return err
		}
		if !reflect.DeepEqual([]string(got.Sites), []string{"MAIN", "TR"}) {
			t.Fatalf("legacy omitted sites cleared selection: %#v", got.Sites)
		}
		// Explicit [] retains its meaning as an empty selection.
		values.Sites = []string{}
		if err := updateRequirementFromInformationReview(context.Background(), tx, id, values, "{}", time.Now(), actor); err != nil {
			return err
		}
		if err := tx.Raw("SELECT info_review_sites FROM requirements WHERE id=?", id).Scan(&got).Error; err != nil {
			return err
		}
		if got.Sites == nil || len(got.Sites) != 0 {
			t.Fatalf("explicit empty sites=%#v", got.Sites)
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
}
