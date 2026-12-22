package logic

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/svc"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Exercise the same field catalog, capability checks and SQL construction used by
// search and groups. Isolated VALUES fixtures cover false vs NULL and date boundaries.
func TestGroupFieldFiltersPostgres(t *testing.T) {
	dsn := os.Getenv("QUERY_VIEWS_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	var database string
	db.Raw("SELECT current_database()").Scan(&database)
	if !strings.HasSuffix(database, "_test") {
		t.Fatal("refusing non-test database")
	}
	tx := db.Begin()
	defer tx.Rollback()
	if err := tx.Exec(`CREATE TEMP TABLE business(id text,name text,parent_id text,deleted_at timestamptz) ON COMMIT DROP;
        INSERT INTO business VALUES ('a','Alpha',NULL,NULL),('b','Beta',NULL,NULL);`).Error; err != nil {
		t.Fatal(err)
	}
	type check struct {
		op    string
		value any
		want  []int
	}
	cases := []struct {
		entity, key, from string
		checks            []check
	}{
		{"requirement", "requires_translation", `(VALUES(1,true),(2,false),(3,NULL::boolean)) r(id,requires_translation)`, []check{
			{"equals", true, []int{1}}, {"equals", false, []int{2}}, {"equals", "false", []int{2}}, {"not_equals", true, []int{2}},
			{"is_empty", nil, []int{3}}, {"is_not_empty", nil, []int{1, 2}},
		}},
		{"requirement", "actual_proposer", `(VALUES(1,'{"lifecycle":{"actualProposer":"Alice"}}'::jsonb),(2,'{"lifecycle":{"actualProposer":""}}'),(3,'{}'),(4,'{"lifecycle":{"actualProposer":"Bob"}}')) r(id,extra)`, []check{
			{"contains", "lic", []int{1}}, {"equals", "Alice", []int{1}}, {"not_equals", "Alice", []int{2, 4}},
			{"is_empty", nil, []int{2, 3}}, {"is_not_empty", nil, []int{1, 4}},
		}},
		{"requirement", "requirement_no", `(VALUES(1,'REQ-10093'),(2,'REQ-10094'),(3,NULL::text),(4,'')) r(id,requirement_no)`, []check{
			{"contains", "1009", []int{1, 2}}, {"not_contains", "10093", []int{2, 4}}, {"equals", "REQ-10093", []int{1}},
			{"not_equals", "REQ-10093", []int{2, 4}}, {"is_empty", nil, []int{3, 4}}, {"is_not_empty", nil, []int{1, 2}},
		}},
		{"requirement", "expected_release_at", `(VALUES(1,'2026-11-16 15:59:59+00'::timestamptz),(2,'2026-11-16 16:00:00+00'),(3,'2026-11-17 16:00:00+00'),(4,NULL)) r(id,expected_release_at)`, []check{
			{"equals", "2026-11-17", []int{2}}, {"between", []any{"2026-11-16", "2026-11-17"}, []int{1, 2}},
			{"gte", "2026-11-17", []int{2, 3}}, {"lte", "2026-11-17", []int{1, 2}},
			{"is_empty", nil, []int{4}}, {"is_not_empty", nil, []int{1, 2, 3}},
		}},
	}
	for _, entity := range []string{"requirement", "project"} {
		alias := "r"
		if entity == "project" {
			alias = "p"
		}
		cases = append(cases, struct {
			entity, key, from string
			checks            []check
		}{entity, "initiator_business", `(VALUES(1,'a'),(2,'b'),(3,NULL::text)) ` + alias + `(id,business_id)`, []check{
			{"equals", "a", []int{1}}, {"not_equals", "a", []int{2, 3}}, {"in", []any{"a", "b"}, []int{1, 2}},
			{"all_not_in", []any{"a"}, []int{2, 3}}, {"is_empty", nil, []int{3}}, {"is_not_empty", nil, []int{1, 2}},
		}})
	}
	for _, tc := range cases {
		t.Run(tc.entity+"/"+tc.key, func(t *testing.T) {
			resource, err := getQueryResource(tc.entity)
			if err != nil {
				t.Fatal(err)
			}
			l := NewSearchQueryLogic(context.Background(), &svc.ServiceContext{})
			for _, c := range tc.checks {
				t.Run(c.op+fmt.Sprint(c.value), func(t *testing.T) {
					state := newQueryBuildState(resource)
					where, args, err := l.buildFilterSQL(&QueryFilterNode{Field: tc.key, Operator: c.op, Value: c.value}, state)
					if err != nil {
						t.Fatal(err)
					}
					from := tc.from
					for _, j := range state.joinList() {
						from += " " + j.Type + " JOIN " + j.Table + " " + j.Alias + " ON " + j.On
					}
					var got []int
					if err := tx.Raw("SELECT "+resource.Alias+".id FROM "+from+" WHERE "+where+" ORDER BY "+resource.Alias+".id", args...).Scan(&got).Error; err != nil {
						t.Fatal(err)
					}
					if !reflect.DeepEqual(got, c.want) {
						t.Fatalf("got %v want %v", got, c.want)
					}
				})
			}
		})
	}
}
