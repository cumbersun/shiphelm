package model

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"regexp"
	"testing"
	"time"
)

func TestRequirementLookupsExcludeSoftDeleted(t *testing.T) {
	for _, deleted := range []bool{false, true} {
		for _, byNumber := range []bool{false, true} {
			t.Run(fmt.Sprintf("deleted=%v/byNumber=%v", deleted, byNumber), func(t *testing.T) {
				db, mock, err := sqlmock.New()
				if err != nil {
					t.Fatal(err)
				}
				defer db.Close()
				now := time.Date(2026, 7, 14, 10, 0, 0, 123456000, time.UTC)
				values := make([]driver.Value, len(requirementsFieldNames))
				for i, field := range requirementsFieldNames {
					switch field {
					case "id":
						values[i] = "req-1"
					case "requirement_no":
						values[i] = "REQ-1"
					case "title":
						values[i] = "Title"
					case "description":
						values[i] = "Description"
					case "priority":
						values[i] = "P1"
					case "status":
						values[i] = "ACTIVE"
					case "current_phase_code":
						values[i] = "START"
					case "created_at", "updated_at":
						values[i] = now
					case "deleted_at":
						if deleted {
							values[i] = now
						}
					case "extra":
						values[i] = "{}"
					case "is_urgent", "requires_translation":
						values[i] = false
					case "requirement_type", "source_type":
						values[i] = "PRODUCT"
					default:
						values[i] = nil
					}
				}

				key, value := "id", "req-1"
				if byNumber {
					key, value = "requirement_no", "REQ-1"
				}
				query := fmt.Sprintf("select %s from %s where %s = $1 limit 1", requirementsRows, `"public"."requirements"`, key)
				mock.ExpectQuery(regexp.QuoteMeta(query)).WithArgs(value).WillReturnRows(sqlmock.NewRows(requirementsFieldNames).AddRow(values...))
				m := NewRequirementsModel(sqlx.NewSqlConnFromDB(db))
				var row *Requirements
				if byNumber {
					row, err = m.FindOneByRequirementNo(context.Background(), value)
				} else {
					row, err = m.FindOne(context.Background(), value)
				}
				if deleted {
					if !errors.Is(err, ErrNotFound) || row != nil {
						t.Fatalf("deleted requirement leaked: row=%v err=%v", row, err)
					}
				} else if err != nil || row == nil {
					t.Fatalf("active requirement unavailable: %v", err)
				}
				if err := mock.ExpectationsWereMet(); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
