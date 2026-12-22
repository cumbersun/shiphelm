package logic

import (
	"context"
	"encoding/json"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"math"
	"os"
	"reflect"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/svc"
)

var numericFilterTargets = []struct{ entity, key string }{{"project", "requirement_count"}, {"project", "project_cycle_days"}, {"mission", "estimate_days"}}

func TestQueryNumericFilterCapabilitiesAndValidation(t *testing.T) {
	valid := []struct {
		op    string
		value any
	}{
		{"equals", 0.0}, {"not_equals", 0.0}, {"gt", -0.5}, {"gte", 0}, {"lt", 1}, {"lte", "2.5"},
		{"between", []any{-0.5, 2.5}}, {"between", []any{0, 0}}, {"between", []string{"0.50", "2.5"}},
		{"is_empty", nil}, {"is_not_empty", nil},
	}
	invalid := []struct {
		op    string
		value any
	}{
		{"equals", nil}, {"equals", ""}, {"equals", " "}, {"equals", "abc"}, {"equals", true}, {"gt", math.NaN()}, {"lte", math.Inf(1)},
		{"equals", []any{1}}, {"between", 2}, {"between", []any{1}}, {"between", []any{1, nil}},
		{"between", []any{1, ""}}, {"between", []any{2, 1}}, {"between", []any{1, 2, 3}},
		{"between", []any{"9007199254740993", "9007199254740992"}},
		{"between", []any{0, "1 OR 1=1"}}, {"is_empty", 0}, {"contains", "1"},
	}
	for _, target := range numericFilterTargets {
		t.Run(target.entity+"/"+target.key, func(t *testing.T) {
			resource, err := getQueryResource(target.entity)
			if err != nil {
				t.Fatal(err)
			}
			logic := NewSearchQueryLogic(context.Background(), &svc.ServiceContext{})
			for _, c := range valid {
				sql, args, err := logic.buildFilterSQL(&QueryFilterNode{Field: target.key, Operator: c.op, Value: c.value}, newQueryBuildState(resource))
				if err != nil {
					t.Errorf("%s %v: %v", c.op, c.value, err)
					continue
				}
				if strings.HasPrefix(c.op, "is_") && (strings.Contains(sql, "''") || len(args) != 0) {
					t.Errorf("numeric empty predicate: %s %v", sql, args)
				}
			}
			for _, c := range invalid {
				if _, _, err := logic.buildFilterSQL(&QueryFilterNode{Field: target.key, Operator: c.op, Value: c.value}, newQueryBuildState(resource)); err == nil {
					t.Errorf("accepted %s %#v", c.op, c.value)
				}
			}
			var node QueryFilterNode
			if err := json.Unmarshal([]byte(`{"field":"`+target.key+`","operator":"between","value":[0,0.5]}`), &node); err != nil {
				t.Fatal(err)
			}
			_, args, err := logic.buildFilterSQL(&node, newQueryBuildState(resource))
			if err != nil || len(args) != 2 || args[0] != float64(0) || args[1] != 0.5 {
				t.Fatalf("JSON numeric range: %v %v", args, err)
			}
		})
	}
}

func TestQueryNumericFiltersPostgres(t *testing.T) {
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
	// A temporary relation shadows any real table; the whole fixture rolls back.
	if err = tx.Exec(`CREATE TEMP TABLE requirements (project_id text, deleted_at timestamptz) ON COMMIT DROP`).Error; err != nil {
		t.Fatal(err)
	}
	if err = tx.Exec(`INSERT INTO requirements VALUES ('b',NULL),('c',NULL),('c',NULL),('a',now())`).Error; err != nil {
		t.Fatal(err)
	}
	fixtures := []struct {
		entity, key, from                                  string
		zero, notZero, empty, notEmpty, rangeIDs, negative []string
	}{
		{"project", "requirement_count", `(VALUES ('a'),('b'),('c')) AS p(id)`, []string{"a"}, []string{"b", "c"}, nil, []string{"a", "b", "c"}, []string{"a", "b"}, nil},
		{"project", "project_cycle_days", `(VALUES ('a',DATE '2026-10-10',DATE '2026-10-09'),('b',DATE '2026-10-10',DATE '2026-10-10'),('c',DATE '2026-10-10',NULL::date),('d',DATE '2026-10-10',DATE '2026-10-08')) AS p(id,approval_date,planned_delivery_date)`, []string{"a"}, []string{"b", "d"}, []string{"c"}, []string{"a", "b", "d"}, []string{"a", "b"}, []string{"d"}},
		{"mission", "estimate_days", `(VALUES ('a',0::numeric),('b',0.5),('c',NULL::numeric),('d',-1),('e',2)) AS m(id,estimate_days)`, []string{"a"}, []string{"b", "d", "e"}, []string{"c"}, []string{"a", "b", "d", "e"}, []string{"a", "b"}, []string{"d"}},
	}
	for _, fixture := range fixtures {
		t.Run(fixture.entity+"/"+fixture.key, func(t *testing.T) {
			resource, _ := getQueryResource(fixture.entity)
			logic := NewSearchQueryLogic(context.Background(), &svc.ServiceContext{})
			cases := []struct {
				op    string
				value any
				want  []string
			}{
				{"equals", 0, fixture.zero}, {"not_equals", 0, fixture.notZero}, {"is_empty", nil, fixture.empty}, {"is_not_empty", nil, fixture.notEmpty},
				{"between", []any{0, 1}, fixture.rangeIDs}, {"between", []any{0, 0}, fixture.zero}, {"lt", 0, fixture.negative},
			}
			if fixture.key == "estimate_days" {
				cases[4].value = []any{0, 0.5}
				cases = append(cases, struct {
					op    string
					value any
					want  []string
				}{"equals", 0.5, []string{"b"}})
			}
			positive := []string{"b"}
			nonnegative := []string{"a", "b"}
			nonpositive := []string{"a", "d"}
			if fixture.key == "requirement_count" {
				positive = []string{"b", "c"}
				nonnegative = []string{"a", "b", "c"}
				nonpositive = []string{"a"}
			}
			if fixture.key == "estimate_days" {
				positive = []string{"b", "e"}
				nonnegative = []string{"a", "b", "e"}
			}
			cases = append(cases, struct {
				op    string
				value any
				want  []string
			}{"gt", 0, positive}, struct {
				op    string
				value any
				want  []string
			}{"gte", 0, nonnegative}, struct {
				op    string
				value any
				want  []string
			}{"lte", 0, nonpositive})
			for _, c := range cases {
				where, args, e := logic.buildFilterSQL(&QueryFilterNode{Field: fixture.key, Operator: c.op, Value: c.value}, newQueryBuildState(resource))
				if e != nil {
					t.Fatal(e)
				}
				var ids []string
				if e = tx.Raw("SELECT "+resource.Alias+".id FROM "+fixture.from+" WHERE "+where+" ORDER BY "+resource.Alias+".id", args...).Scan(&ids).Error; e != nil {
					t.Fatal(e)
				}
				if !reflect.DeepEqual(ids, c.want) {
					t.Errorf("%s %v: got %v want %v", c.op, c.value, ids, c.want)
				}
			}
		})
	}
}
