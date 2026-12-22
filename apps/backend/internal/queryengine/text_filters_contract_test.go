/*
 * @file internal/queryengine/text_filters_contract_test.go
 * @module query-views
 * @description 普通文本 Schema、名称编号兼容与真实 PostgreSQL 查询契约。
 * @owner hankin
 */
package queryengine_test

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/queryengine"
	"gateai_aicp/apps/backend/internal/queryengine/operator"
	"gateai_aicp/apps/backend/internal/queryengine/sources/bug"
	"gateai_aicp/apps/backend/internal/queryengine/sources/feedback"
	"gateai_aicp/apps/backend/internal/queryengine/sources/mission"
	"gateai_aicp/apps/backend/internal/queryengine/sources/requirement"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func textField(t *testing.T, fields []*queryengine.Field, key string) *queryengine.Field {
	t.Helper()
	for _, f := range fields {
		if f.Key == key {
			return f
		}
	}
	t.Fatalf("missing %s", key)
	return nil
}
func TestWorkItemTextFilterSchema(t *testing.T) {
	cases := []struct {
		entity string
		fields []*queryengine.Field
		keys   []string
	}{
		{"requirement", requirement.RequirementFields, []string{"title", "summary"}},
		{"mission", mission.MissionFields, []string{"title"}},
		{"bug", bug.BugFields, []string{"title", "bug_no", "note"}},
		{"feedback", feedback.FeedbackFields, []string{"title", "feedback_no"}},
	}
	want := []operator.OperatorType{operator.OpContains, operator.OpNotContains, operator.OpEquals, operator.OpNotEquals, operator.OpIsEmpty, operator.OpIsNotEmpty}
	for _, c := range cases {
		for _, key := range c.keys {
			t.Run(c.entity+"/"+key, func(t *testing.T) {
				raw, e := json.Marshal(textField(t, c.fields, key))
				if e != nil {
					t.Fatal(e)
				}
				var field queryengine.Field
				if e = json.Unmarshal(raw, &field); e != nil {
					t.Fatal(e)
				}
				var got []operator.OperatorType
				for _, op := range field.Capability.Operators {
					got = append(got, op.Operator)
				}
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("got %v want %v", got, want)
				}
			})
		}
		idOperators := []operator.OperatorType{operator.OpIn}
		if c.entity == "requirement" {
			idOperators = []operator.OperatorType{operator.OpEquals, operator.OpIn}
			// The number supports explicit filtering while title retains name/number lookup.
			if f := textField(t, c.fields, "requirement_no"); !f.Capability.Columnable || !f.Capability.Filterable {
				t.Fatal("requirement number must support display and filtering")
			}
		}
		var actual []operator.OperatorType
		for _, op := range textField(t, c.fields, "id").Capability.Operators {
			actual = append(actual, op.Operator)
		}
		if !reflect.DeepEqual(actual, idOperators) {
			t.Fatalf("%s UUID operators: %v want %v", c.entity, actual, idOperators)
		}
	}
	if len(textField(t, feedback.FeedbackFields, "business_name").Capability.Operators) != 6 {
		t.Fatal("business selector changed")
	}
	if len(textField(t, feedback.FeedbackFields, "current_assignees").Capability.Operators) != 11 {
		t.Fatal("assignee selector changed")
	}
}

func TestWorkItemTitleFilterPostgres(t *testing.T) {
	dsn := os.Getenv("QUERY_VIEWS_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL")
	}
	db, e := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	var database string
	db.Raw(`SELECT current_database()`).Scan(&database)
	if !strings.HasSuffix(database, "_test") {
		t.Fatal("refusing non-test database")
	}
	sources := []struct {
		entity, alias, number string
		fields                []*queryengine.Field
	}{{"requirement", "r", "requirement_no", requirement.RequirementFields}, {"mission", "m", "mission_no", mission.MissionFields}}
	for _, s := range sources {
		t.Run(s.entity, func(t *testing.T) {
			f := textField(t, s.fields, "title")
			resolver, ok := f.Resolver.(queryengine.FilterSQLResolver)
			if !ok {
				t.Fatal("title needs operator-specific filtering")
			}
			checks := []struct {
				op    operator.OperatorType
				value any
				want  []int
			}{
				{operator.OpEquals, "理财", []int{3}},
				{operator.OpEquals, "理财 REQ-3", []int{3}},
				{operator.OpNotEquals, "理财 REQ-3", []int{2, 4, 5}}, {operator.OpNotEquals, "理财", []int{2, 4, 5}},
				{operator.OpContains, "REQ-3", []int{3}}, {operator.OpNotContains, "REQ-3", []int{2, 4, 5}},
				{operator.OpIsEmpty, nil, []int{1, 2}}, {operator.OpIsNotEmpty, nil, []int{3, 4, 5}},
				{operator.OpContains, "理财", []int{3}}, {operator.OpEquals, "abc", []int{5}},
			}
			for _, c := range checks {
				where, args, e := resolver.BuildFilterSQL(queryengine.ResolveContext{ResourceAlias: s.alias}, c.op, c.value)
				if e != nil {
					t.Fatal(e)
				}
				sql := `SELECT id FROM (VALUES (1,NULL::text,'REQ-1'),(2,'','REQ-2'),(3,'理财','REQ-3'),(4,'其他',NULL),(5,'abc','REQ-5')) AS ` + s.alias + `(id,title,` + s.number + `) WHERE ` + where + ` ORDER BY id`
				var got []int
				if e = db.Raw(sql, args...).Scan(&got).Error; e != nil {
					t.Fatal(e)
				}
				if !reflect.DeepEqual(got, c.want) {
					t.Errorf("%s %v => %v want %v", c.op, c.value, got, c.want)
				}
			}
		})
	}
}

func TestBugNumberTextFilterPostgres(t *testing.T) {
	dsn := os.Getenv("QUERY_VIEWS_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL")
	}
	db, e := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	var database string
	db.Raw(`SELECT current_database()`).Scan(&database)
	if !strings.HasSuffix(database, "_test") {
		t.Fatal("refusing non-test database")
	}
	resolver := textField(t, bug.BugFields, "bug_no").Resolver.(queryengine.FilterSQLResolver)
	checks := []struct {
		op    operator.OperatorType
		value any
		want  []int
	}{
		{operator.OpEquals, " 43 ", []int{3}}, {operator.OpNotEquals, "bug-43", []int{2, 4}},
		{operator.OpContains, "43", []int{3}}, {operator.OpNotContains, "43", []int{2, 4}},
		{operator.OpIsEmpty, nil, []int{1, 2}}, {operator.OpIsNotEmpty, nil, []int{3, 4}},
	}
	for _, c := range checks {
		where, args, e := resolver.BuildFilterSQL(queryengine.ResolveContext{ResourceAlias: "b"}, c.op, c.value)
		if e != nil {
			t.Fatal(e)
		}
		var got []int
		e = db.Raw(`SELECT id FROM (VALUES (1,NULL::text),(2,''),(3,'BUG-43'),(4,'BUG-44')) AS b(id,bug_no) WHERE `+where+` ORDER BY id`, args...).Scan(&got).Error
		if e != nil {
			t.Fatal(e)
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Fatalf("%s: got %v want %v", c.op, got, c.want)
		}
	}
}

// mission_no 列只存序号，界面展示 MIS-%04d；名称模糊搜索须按展示编号命中。
func TestMissionTitleMatchesDisplayedNumberPostgres(t *testing.T) {
	dsn := os.Getenv("QUERY_VIEWS_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL")
	}
	db, e := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if e != nil {
		t.Fatal(e)
	}
	var database string
	db.Raw(`SELECT current_database()`).Scan(&database)
	if !strings.HasSuffix(database, "_test") {
		t.Fatal("refusing non-test database")
	}
	resolver := textField(t, mission.MissionFields, "title").Resolver.(queryengine.FilterSQLResolver)
	checks := []struct {
		op    operator.OperatorType
		value any
		want  []int
	}{
		{operator.OpContains, "MIS-0141", []int{1}}, {operator.OpContains, "mis-0141", []int{1}},
		{operator.OpContains, "0141", []int{1}}, {operator.OpContains, "MIS-12345", []int{2}},
		{operator.OpContains, "MIS-0007", []int{3}}, {operator.OpNotContains, "MIS-0141", []int{2, 3, 4}},
		{operator.OpEquals, "任务甲 141", []int{1}}, {operator.OpEquals, "任务甲", []int{1}},
	}
	for _, c := range checks {
		where, args, e := resolver.BuildFilterSQL(queryengine.ResolveContext{ResourceAlias: "m"}, c.op, c.value)
		if e != nil {
			t.Fatal(e)
		}
		var got []int
		e = db.Raw(`SELECT id FROM (VALUES (1,'任务甲','141'),(2,'任务乙','12345'),(3,'任务丙','MIS-0007'),(4,'任务丁',NULL)) AS m(id,title,mission_no) WHERE `+where+` ORDER BY id`, args...).Scan(&got).Error
		if e != nil {
			t.Fatal(e)
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s %v: got %v want %v", c.op, c.value, got, c.want)
		}
	}
}
