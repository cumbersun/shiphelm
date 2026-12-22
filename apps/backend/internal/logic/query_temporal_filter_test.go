package logic

import (
	"context"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"reflect"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/queryengine/fieldtype"
	"gateai_aicp/apps/backend/internal/svc"
)

func TestQueryTemporalCapabilitiesAndValidation(t *testing.T) {
	ops := []string{"equals", "not_equals", "gt", "gte", "lt", "lte", "between", "is_empty", "is_not_empty"}
	logic := NewSearchQueryLogic(context.Background(), &svc.ServiceContext{})
	total := 0
	for _, entity := range []string{"project", "requirement", "mission", "bug", "feedback"} {
		resource, err := getQueryResource(entity)
		if err != nil {
			t.Fatal(err)
		}
		for _, field := range resource.Fields {
			if !field.Capability.Filterable || (field.DataType != fieldtype.FieldDate && field.DataType != fieldtype.FieldTimestamptz) {
				continue
			}
			total++
			t.Run(entity+"/"+field.Key, func(t *testing.T) {
				for _, op := range ops {
					var value any = "2026-10-23"
					if op == "between" {
						value = []any{"2026-10-23", "2026-10-23"}
					}
					if op == "is_empty" || op == "is_not_empty" {
						value = nil
					}
					if _, _, err := logic.buildFilterSQL(&QueryFilterNode{Field: field.Key, Operator: op, Value: value}, newQueryBuildState(resource)); err != nil {
						t.Errorf("%s: %v", op, err)
					}
				}
				for _, value := range []any{nil, "", 0, true, "2026-02-30", "2026-10-23T25:00:00+08:00", "2026-10-23T12:00:00+99:00", "2026-10-23 OR 1=1"} {
					if _, _, err := logic.buildFilterSQL(&QueryFilterNode{Field: field.Key, Operator: "gte", Value: value}, newQueryBuildState(resource)); err == nil {
						t.Errorf("accepted invalid date %#v", value)
					}
				}
				for _, value := range []any{[]any{"2026-10-24", "2026-10-23"}, []any{"2026-10-23", nil}, []any{"2026-10-23"}, []any{"2026-10-23", "2026-10-24", "2026-10-25"}} {
					if _, _, err := logic.buildFilterSQL(&QueryFilterNode{Field: field.Key, Operator: "between", Value: value}, newQueryBuildState(resource)); err == nil {
						t.Errorf("accepted invalid range %#v", value)
					}
				}
			})
		}
	}
	if total < 20 {
		t.Fatalf("unexpected temporal field coverage: %d", total)
	}
}

func TestQueryTemporalDayAndInstantBoundaries(t *testing.T) {
	logic := NewSearchQueryLogic(context.Background(), &svc.ServiceContext{})
	cases := []struct {
		entity, key, op string
		value           any
		sql             string
		args            []any
	}{
		{"project", "approval_date", "equals", "2026-10-23", "p.approval_date = ?", []any{"2026-10-23"}},
		{"project", "approval_date", "not_equals", "2026-10-23", "p.approval_date <> ?", []any{"2026-10-23"}},
		{"requirement", "created_at", "equals", "2026-10-23", "(r.created_at >= ? AND r.created_at < ?)", []any{"2026-10-23T00:00:00+08:00", "2026-10-24T00:00:00+08:00"}},
		{"requirement", "created_at", "not_equals", "2026-10-23", "(r.created_at < ? OR r.created_at >= ?)", []any{"2026-10-23T00:00:00+08:00", "2026-10-24T00:00:00+08:00"}},
		{"requirement", "created_at", "equals", "2026-10-23T12:00:00+08:00", "r.created_at = ?", []any{"2026-10-23T12:00:00+08:00"}},
		{"project", "approval_date", "gte", "2026-10-22T16:00:00Z", "p.approval_date >= ?", []any{"2026-10-23"}},
		{"project", "approval_date", "lte", "2026-10-23 23:00:00", "p.approval_date <= ?", []any{"2026-10-23"}},
		{"project", "approval_date", "between", []any{"2026-10-23", "2026-10-23"}, "p.approval_date BETWEEN ? AND ?", []any{"2026-10-23", "2026-10-23"}},
		{"requirement", "released_at", "lte", "2026-10-23", "r.released_at < ?", []any{"2026-10-24T00:00:00+08:00"}},
		{"requirement", "released_at", "gt", "2026-10-23", "r.released_at >= ?", []any{"2026-10-24T00:00:00+08:00"}},
		{"requirement", "released_at", "lt", "2026-10-23", "r.released_at < ?", []any{"2026-10-23T00:00:00+08:00"}},
		{"requirement", "released_at", "gte", "2026-10-23", "r.released_at >= ?", []any{"2026-10-23T00:00:00+08:00"}},
		{"requirement", "released_at", "between", []any{"2026-10-23", "2026-10-23"}, "(r.released_at >= ? AND r.released_at < ?)", []any{"2026-10-23T00:00:00+08:00", "2026-10-24T00:00:00+08:00"}},
		{"requirement", "released_at", "between", []any{"2026-10-23T04:00:00Z", "2026-10-23T12:00:00+08:00"}, "(r.released_at >= ? AND r.released_at <= ?)", []any{"2026-10-23T04:00:00Z", "2026-10-23T12:00:00+08:00"}},
		{"requirement", "released_at", "lte", "2026-10-23 12:00:00", "r.released_at <= ?", []any{"2026-10-23T12:00:00+08:00"}},
	}
	for _, c := range cases {
		t.Run(c.key+"/"+c.op, func(t *testing.T) {
			resource, _ := getQueryResource(c.entity)
			sql, args, err := logic.buildFilterSQL(&QueryFilterNode{Field: c.key, Operator: c.op, Value: c.value}, newQueryBuildState(resource))
			if err != nil || sql != c.sql || !reflect.DeepEqual(args, c.args) {
				t.Fatalf("got %s %v %v; want %s %v", sql, args, err, c.sql, c.args)
			}
		})
	}
}

func TestQueryTemporalFiltersPostgres(t *testing.T) {
	dsn := os.Getenv("QUERY_VIEWS_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL test database")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	var database string
	if err = db.Raw("SELECT current_database()").Scan(&database).Error; err != nil || !strings.HasSuffix(database, "_test") {
		t.Fatal("refusing non-test database")
	}
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	timestampFixture := `(VALUES ('a',TIMESTAMPTZ '2026-10-22 15:59:59.999999+00'),('b',TIMESTAMPTZ '2026-10-22 16:00:00+00'),('c',TIMESTAMPTZ '2026-10-23 04:00:00+00'),('d',TIMESTAMPTZ '2026-10-23 15:59:59.999999+00'),('e',TIMESTAMPTZ '2026-10-23 16:00:00+00'),('f',NULL::timestamptz)) AS r(id,released_at)`
	dateFixture := `(VALUES ('a',DATE '2026-10-22'),('b',DATE '2026-10-23'),('c',DATE '2026-10-24'),('d',NULL::date)) AS p(id,approval_date)`
	cases := []struct {
		entity, key, op string
		value           any
		ids             string
	}{
		{"requirement", "released_at", "equals", "2026-10-23", "b,c,d"},
		{"requirement", "released_at", "not_equals", "2026-10-23", "a,e"},
		{"requirement", "released_at", "between", []any{"2026-10-23", "2026-10-23"}, "b,c,d"},
		{"requirement", "released_at", "gte", "2026-10-23", "b,c,d,e"},
		{"requirement", "released_at", "gt", "2026-10-23", "e"},
		{"requirement", "released_at", "lte", "2026-10-23", "a,b,c,d"},
		{"requirement", "released_at", "lt", "2026-10-23", "a"},
		{"requirement", "released_at", "is_empty", nil, "f"},
		{"requirement", "released_at", "is_not_empty", nil, "a,b,c,d,e"},
		{"requirement", "released_at", "between", []any{"2026-10-23T00:00:00+08:00", "2026-10-23T00:00:00+08:00"}, "b"},
		{"requirement", "released_at", "between", []any{"2026-10-23T04:00:00Z", "2026-10-23T12:00:00+08:00"}, "c"},
		{"requirement", "released_at", "between", []any{"2026-10-23T12:00:00+08:00", "2026-10-23"}, "c,d"},
		{"project", "approval_date", "between", []any{"2026-10-23", "2026-10-23"}, "b"},
		{"project", "approval_date", "gte", "2026-10-22T16:00:00Z", "b,c"},
		{"project", "approval_date", "gt", "2026-10-23", "c"},
		{"project", "approval_date", "lte", "2026-10-23", "a,b"},
		{"project", "approval_date", "lt", "2026-10-23", "a"},
		{"project", "approval_date", "equals", "2026-10-23", "b"},
		{"project", "approval_date", "is_empty", nil, "d"},
		{"project", "approval_date", "is_not_empty", nil, "a,b,c"},
	}
	logic := NewSearchQueryLogic(context.Background(), &svc.ServiceContext{})
	for _, zone := range []string{"UTC", "America/Los_Angeles"} {
		if err = tx.Exec("SET LOCAL TIME ZONE '" + zone + "'").Error; err != nil {
			t.Fatal(err)
		}
		for _, c := range cases {
			t.Run(zone+"/"+c.key+"/"+c.op, func(t *testing.T) {
				resource, _ := getQueryResource(c.entity)
				fixture := timestampFixture
				if c.entity == "project" {
					fixture = dateFixture
				}
				where, args, e := logic.buildFilterSQL(&QueryFilterNode{Field: c.key, Operator: c.op, Value: c.value}, newQueryBuildState(resource))
				if e != nil {
					t.Fatal(e)
				}
				var ids []string
				if e = tx.Raw("SELECT "+resource.Alias+".id FROM "+fixture+" WHERE "+where+" ORDER BY "+resource.Alias+".id", args...).Scan(&ids).Error; e != nil {
					t.Fatal(e)
				}
				if strings.Join(ids, ",") != c.ids {
					t.Fatalf("got %v want %s", ids, c.ids)
				}
			})
		}
	}
}
