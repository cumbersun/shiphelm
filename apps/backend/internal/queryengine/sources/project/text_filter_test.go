/*
 * @file internal/queryengine/sources/project/text_filter_test.go
 * @module query-views
 * @description 项目文本筛选的 Schema 与 PostgreSQL 结果契约。
 * @owner hankin
 */
package project

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/queryengine"
	"gateai_aicp/apps/backend/internal/queryengine/fieldtype"
	"gateai_aicp/apps/backend/internal/queryengine/operator"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

var projectTextKeys = []string{"name", "positioning", "benefit_achievement", "business_goal", "background", "scope"}
var projectTextOperators = []operator.OperatorType{operator.OpContains, operator.OpNotContains, operator.OpEquals, operator.OpNotEquals, operator.OpIsEmpty, operator.OpIsNotEmpty}

func TestProjectTextFilterSchema(t *testing.T) {
	raw, err := json.Marshal(ProjectResource)
	if err != nil {
		t.Fatal(err)
	}
	var schema queryengine.Resource
	if err = json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	for _, key := range projectTextKeys {
		t.Run(key, func(t *testing.T) {
			for _, field := range schema.Fields {
				if field.Key != key {
					continue
				}
				if field.DataType != fieldtype.FieldText || !field.Capability.Filterable {
					t.Fatal("text field not filterable")
				}
				var got []operator.OperatorType
				for _, op := range field.Capability.Operators {
					got = append(got, op.Operator)
				}
				if !reflect.DeepEqual(got, projectTextOperators) {
					t.Fatalf("operators=%v want %v", got, projectTextOperators)
				}
				return
			}
			t.Fatal("missing field")
		})
	}
	for _, field := range ProjectFields {
		if field.Key == "id" && (len(field.Capability.Operators) != 1 || field.Capability.Operators[0].Operator != operator.OpIn) {
			t.Fatal("UUID membership operators changed")
		}
	}
}

func TestProjectTextFilterPostgres(t *testing.T) {
	dsn := os.Getenv("QUERY_VIEWS_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL test database")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	var database string
	db.Raw(`SELECT current_database()`).Scan(&database)
	if !strings.HasSuffix(database, "_test") {
		t.Fatal("refusing non-test database")
	}
	cases := []struct {
		name  string
		op    operator.OperatorType
		value any
		ids   []int
	}{
		{"contains", operator.OpContains, "理财", []int{3}},
		{"not contains", operator.OpNotContains, "理财", []int{2, 4, 5, 6}},
		{"equals", operator.OpEquals, "理财项目", []int{3}},
		{"not equals", operator.OpNotEquals, "理财项目", []int{2, 4, 5, 6}},
		{"empty", operator.OpIsEmpty, nil, []int{1, 2}},
		{"not empty", operator.OpIsNotEmpty, nil, []int{3, 4, 5, 6}},
		{"case insensitive", operator.OpContains, "ABC", []int{5, 6}},
		{"parameterized", operator.OpContains, "' OR TRUE --", nil},
	}
	for _, field := range ProjectFields {
		if !containsProjectTextKey(field.Key) {
			continue
		}
		for _, tc := range cases {
			t.Run(field.Key+"/"+tc.name, func(t *testing.T) {
				resolved, err := field.Resolver.Resolve(queryengine.ResolveContext{ResourceAlias: "p"})
				if err != nil {
					t.Fatal(err)
				}
				op, _ := operator.GetOperator(tc.op)
				where, args, err := op.Build(resolved.Expression, tc.value)
				if err != nil {
					t.Fatal(err)
				}
				// A table expression uses the real configured column name, with isolated NULL/blank/Chinese fixtures.
				sql := fmt.Sprintf(`SELECT id FROM (VALUES (1,NULL::text),(2,''),(3,'理财项目'),(4,'其他项目'),(5,'abc'),(6,'ABC')) AS p(id,%s) WHERE %s ORDER BY id`, strings.TrimPrefix(resolved.Expression, "p."), where)
				var ids []int
				if err = db.Raw(sql, args...).Scan(&ids).Error; err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(ids, tc.ids) {
					t.Fatalf("got %v want %v", ids, tc.ids)
				}
			})
		}
	}
}
func containsProjectTextKey(key string) bool {
	for _, allowed := range projectTextKeys {
		if key == allowed {
			return true
		}
	}
	return false
}
