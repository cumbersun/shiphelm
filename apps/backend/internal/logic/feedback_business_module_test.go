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

func TestFeedbackResourceModuleUsesAuthoritativeNameAndScope(t *testing.T) {
	for _, scenario := range []string{"valid", "foreign-disabled-or-deleted", "database-failure", "malformed-id", "legacy"} {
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
			id, space, business := uuid.NewString(), uuid.NewString(), uuid.NewString()
			attributes := types.FeedbackAttributes{BusinessModuleID: id, BusinessModule: "客户端伪造名称"}
			switch scenario {
			case "valid":
				mock.ExpectQuery("SELECT name FROM business_modules").WithArgs(id, space, business).WillReturnRows(sqlmock.NewRows([]string{"name"}).AddRow("真实模块"))
			case "foreign-disabled-or-deleted":
				mock.ExpectQuery("SELECT name FROM business_modules").WithArgs(id, space, business).WillReturnRows(sqlmock.NewRows([]string{"name"}))
			case "database-failure":
				mock.ExpectQuery("SELECT name FROM business_modules").WithArgs(id, space, business).WillReturnError(errors.New("module store unavailable"))
			case "malformed-id":
				attributes.BusinessModuleID = "invalid"
			case "legacy":
				attributes.BusinessModuleID = ""
			}
			err = l.normalizeFeedbackBusinessModule(space, business, &attributes)
			if scenario == "valid" {
				if err != nil || attributes.BusinessModule != "真实模块" {
					t.Fatal(attributes, err)
				}
			} else if scenario == "legacy" {
				if err != nil || attributes.BusinessModule != "客户端伪造名称" {
					t.Fatal(attributes, err)
				}
			} else if err == nil {
				t.Fatal("invalid module accepted")
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
