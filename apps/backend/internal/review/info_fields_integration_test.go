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

func TestInformationInfoFieldsBaselinePostgreSQLContract(t *testing.T) {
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
		if err := tx.Exec("CREATE TEMP TABLE requirements (id text PRIMARY KEY, status text, info_review_requirement_type text, info_review_complexity text, info_review_client_types text[], deleted_at timestamptz) ON COMMIT DROP").Error; err != nil {
			return err
		}
		if err := tx.Exec("INSERT INTO requirements (id,status) VALUES ('requirement','ACTIVE')").Error; err != nil {
			return err
		}
		service := NewService(tx, nil, nil, 0)
		for _, tc := range []struct {
			name                        string
			requirementType, complexity *string
			clients                     []string
			baseline                    *RequirementInfoFields
			stale                       bool
		}{
			{"unset matching", nil, nil, nil, &RequirementInfoFields{}, false},
			{"explicit empty array versus NULL", nil, nil, []string{}, &RequirementInfoFields{}, true},
			{"NULL versus explicit empty array", nil, nil, nil, &RequirementInfoFields{ClientTypes: []string{}}, true},
			{"matching set reversed", baselineInfoFields("其它", "L2").RequirementType, baselineInfoFields("其它", "L2").Complexity, []string{"web", "BE"}, baselineInfoFields("其它", "L2", "BE", "web"), false},
			{"changed complexity", baselineInfoFields("其它", "L3").RequirementType, baselineInfoFields("其它", "L3").Complexity, []string{"web"}, baselineInfoFields("其它", "L2", "web"), true},
			{"explicit blank string versus NULL", baselineInfoFields("", "").RequirementType, nil, nil, &RequirementInfoFields{}, true},
			{"historical confirming no baseline", baselineInfoFields("其它", "L3").RequirementType, baselineInfoFields("其它", "L3").Complexity, []string{"BE"}, nil, false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				if err := tx.Exec("UPDATE requirements SET info_review_requirement_type=?,info_review_complexity=?,info_review_client_types=? WHERE id='requirement'", tc.requirementType, tc.complexity, pq.Array(tc.clients)).Error; err != nil {
					t.Fatal(err)
				}
				err := service.validateConfirmPreconditions(context.Background(), tx, &workItemRecord{RequirementID: "requirement"}, true, tc.baseline)
				if tc.stale {
					typed, ok := IsReviewError(err)
					if !ok || typed.Code != "REVIEW_INFO_FIELDS_CHANGED" || typed.HTTPStatus != 409 {
						t.Fatalf("missing classification conflict: %v", err)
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
