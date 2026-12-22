package productacceptance

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestRetiredQueuesAreNotReadByActiveDiagnosticsOrAlerts(t *testing.T) {
	for _, operation := range []string{"diagnostics", "alerts"} {
		t.Run(operation, func(t *testing.T) {
			database, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherFunc(func(_, actual string) error {
				for _, table := range []string{"product_acceptance_source_changes", "product_acceptance_identity_changes"} {
					if strings.Contains(actual, table) {
						return fmt.Errorf("active query still depends on retired table %s", table)
					}
				}
				return nil
			})))
			if err != nil {
				t.Fatal(err)
			}
			defer database.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: database}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			mock.ExpectQuery(operation).WillReturnRows(sqlmock.NewRows([]string{"kind"}))
			store := NewStore(db)
			if operation == "alerts" {
				_, err = store.activeAlertIssues(context.Background(), AlertScope{Environment: "test", PolicyKey: "weekly-v1"})
			} else {
				_, err = store.Diagnostics(context.Background(), ManagementActor{UserID: "operator", CanManage: true}, DiagnosticsQuery{})
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
