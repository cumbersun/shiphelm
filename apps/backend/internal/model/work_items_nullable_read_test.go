package model

import (
	"context"
	"database/sql/driver"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

// Exercise database/sql + sqlx scanning, including the NULL returned by real
// bug work items, rather than returning an already constructed WorkItems value.
func TestWorkItemsReadNullableNode(t *testing.T) {
	for _, special := range []bool{false, true} {
		for _, batch := range []bool{false, true} {
			for _, node := range []driver.Value{nil, "node-1"} {
				name := "single/"
				if batch {
					name = "batch/"
				}
				name += "null"
				if node != nil {
					name += "-nonempty"
				}
				if special {
					name = "bug-read/" + name
				} else {
					name = "ordinary/" + name
				}
				t.Run(name, func(t *testing.T) {
					db, mock, err := sqlmock.New()
					if err != nil {
						t.Fatal(err)
					}
					defer db.Close()
					columns := strings.Split(strings.ReplaceAll(workItemsRows, `"`, ""), ",")
					values := make([]driver.Value, len(columns))
					for i, column := range columns {
						switch column {
						case "id":
							values[i] = "work-1"
						case "requirement_id":
							values[i] = "req-1"
						case "requirement_node_id":
							values[i] = node
						case "work_item_type":
							values[i] = "bug"
						case "title":
							values[i] = "Fix bug"
						case "description":
							values[i] = ""
						case "status":
							values[i] = "pending"
						case "assignee_user_id":
							values[i] = "user-1"
						case "extra":
							values[i] = "{}"
						case "created_at", "updated_at":
							values[i] = time.Now()
						}
					}
					query := `select .* from "public"\."work_items" where id = \$1 limit 1`
					if batch {
						query = `select .* from "public"\."work_items" where id in \(\$1\) and deleted_at is null order by created_at desc`
					}
					mock.ExpectQuery(query).WithArgs("work-1").WillReturnRows(sqlmock.NewRows(columns).AddRow(values...))
					m := NewWorkItemsModel(sqlx.NewSqlConnFromDB(db))
					ctx := context.Background()
					if special {
						ctx = ctxkey.WithAgentBugReadAll(ctx)
					}
					var got *WorkItems
					if batch {
						var rows []*WorkItems
						rows, err = m.FindByIDs(ctx, []string{"work-1"})
						if err == nil && len(rows) == 1 {
							got = rows[0]
						}
					} else {
						got, err = m.FindOne(ctx, "work-1")
					}
					if err := mock.ExpectationsWereMet(); err != nil {
						t.Fatal(err)
					}
					if err != nil {
						t.Fatal(err)
					}
					wantNode, _ := node.(string)
					if got == nil || got.Id != "work-1" || got.RequirementNodeId != wantNode || got.AssigneeUserId.String != "user-1" || got.Title != "Fix bug" {
						t.Fatalf("work item or assignee lost: %+v", got)
					}
					if err := mock.ExpectationsWereMet(); err != nil {
						t.Fatal(err)
					}
				})
			}
		}
	}
}

func TestWorkItemsReadPreservesMissingRows(t *testing.T) {
	for _, batch := range []bool{false, true} {
		db, mock, err := sqlmock.New()
		if err != nil {
			t.Fatal(err)
		}
		m := NewWorkItemsModel(sqlx.NewSqlConnFromDB(db))
		mock.ExpectQuery(`select .* from "public"\."work_items"`).WithArgs("work-1").
			WillReturnRows(sqlmock.NewRows(strings.Split(workItemsRows, ",")))
		if batch {
			rows, readErr := m.FindByIDs(context.Background(), []string{"work-1"})
			if readErr != nil || rows != nil {
				t.Errorf("missing batch rows changed: %+v %v", rows, readErr)
			}
		} else {
			row, readErr := m.FindOne(context.Background(), "work-1")
			if readErr != ErrNotFound || row != nil {
				t.Errorf("missing single row changed: %+v %v", row, readErr)
			}
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Error(err)
		}
		db.Close()
	}
}
