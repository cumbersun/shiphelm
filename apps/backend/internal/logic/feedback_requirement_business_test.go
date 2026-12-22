package logic

import (
	"context"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestFeedbackRequirementBusinessScope(t *testing.T) {
	for _, scenario := range []string{"same-space-other-business", "foreign-lead", "foreign-collaboration", "malformed", "database-failure", "empty"} {
		t.Run(scenario, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{})
			if err != nil {
				t.Fatal(err)
			}
			l := NewLifecycleAPILogic(context.Background(), &svc.ServiceContext{DefaultDB: gdb})
			space, business, collaboration := uuid.NewString(), uuid.NewString(), uuid.NewString()
			req := &types.LifecycleCreateRequirementRequest{LeadBusinessID: business}
			field := "leadBusinessId"
			query := `SELECT count\(\*\) FROM business b JOIN space_business sb ON sb.business_id=b.id AND sb.deleted_at IS NULL WHERE .*b.id=.*b.deleted_at IS NULL.*UPPER\(b.status\)=.*sb.space_id=`
			switch scenario {
			case "same-space-other-business":
				req.BusinessIDs = []string{collaboration}
				for _, id := range []string{business, collaboration} {
					mock.ExpectQuery(query).WithArgs(id, "ACTIVE", space).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
				}
			case "foreign-lead":
				mock.ExpectQuery(query).WithArgs(business, "ACTIVE", space).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
			case "foreign-collaboration":
				req.BusinessIDs = []string{collaboration}
				field = "businessIds"
				mock.ExpectQuery(query).WithArgs(business, "ACTIVE", space).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
				mock.ExpectQuery(query).WithArgs(collaboration, "ACTIVE", space).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
			case "malformed":
				req.LeadBusinessID = "not-a-uuid"
			case "database-failure":
				mock.ExpectQuery(query).WithArgs(business, "ACTIVE", space).WillReturnError(errors.New("business store unavailable"))
			case "empty":
				req.LeadBusinessID = ""
			}
			err = l.validateFeedbackRequirementBusinesses(space, req)
			switch scenario {
			case "same-space-other-business", "empty":
				if err != nil {
					t.Fatal(err)
				}
			case "database-failure":
				if err == nil || err.Error() != "business store unavailable" {
					t.Fatal(err)
				}
			default:
				var validation *FeedbackFieldValidationError
				if !errors.As(err, &validation) || validation.Fields[field] != "请选择当前空间内的有效业务线" {
					t.Fatalf("%s: %#v", field, err)
				}
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
