package requirement

import (
	"testing"

	"gateai_aicp/apps/backend/internal/queryengine"
	"gateai_aicp/apps/backend/internal/queryengine/fieldtype"
	"gateai_aicp/apps/backend/internal/queryengine/operator"
)

func TestExpectedReleaseDateFieldsSupportColumnAndFilter(t *testing.T) {
	want := []struct {
		key      string
		label    string
		expr     string
		jsonPath string
	}{
		{
			key:      "fe_expected_release_date",
			label:    "FE 期望发布日期",
			expr:     "r.fe_expected_release_date",
			jsonPath: "$.feExpectedReleaseDate",
		},
		{
			key:      "app_expected_release_date",
			label:    "APP 期望发布日期",
			expr:     "r.app_expected_release_date",
			jsonPath: "$.appExpectedReleaseDate",
		},
		{
			key:      "server_expected_release_date",
			label:    "服务端期望发布日期",
			expr:     "r.server_expected_release_date",
			jsonPath: "$.serverExpectedReleaseDate",
		},
	}

	byKey := map[string]*queryengine.Field{}
	for _, field := range RequirementFields {
		if field != nil {
			byKey[field.Key] = field
		}
	}

	requiredOps := map[operator.OperatorType]struct{}{
		operator.OpEquals:     {},
		operator.OpBetween:    {},
		operator.OpGte:        {},
		operator.OpLte:        {},
		operator.OpIsEmpty:    {},
		operator.OpIsNotEmpty: {},
	}

	for _, tt := range want {
		field := byKey[tt.key]
		if field == nil {
			t.Fatalf("missing field %s", tt.key)
		}
		if field.Label != tt.label {
			t.Fatalf("%s label = %q, want %q", tt.key, field.Label, tt.label)
		}
		if field.DataType != fieldtype.FieldDate {
			t.Fatalf("%s dataType = %q, want date", tt.key, field.DataType)
		}
		resolver, ok := field.Resolver.(queryengine.DirectColumnResolver)
		if !ok {
			t.Fatalf("%s resolver type = %T, want DirectColumnResolver", tt.key, field.Resolver)
		}
		if resolver.Expression != tt.expr {
			t.Fatalf("%s expression = %q, want %q", tt.key, resolver.Expression, tt.expr)
		}
		if !field.Capability.Filterable || !field.Capability.Sortable || !field.Capability.Columnable || !field.Capability.Groupable {
			t.Fatalf("%s capability = %+v, want filter/sort/column/group", tt.key, field.Capability)
		}
		gotOps := map[operator.OperatorType]struct{}{}
		for _, op := range field.Capability.Operators {
			gotOps[op.Operator] = struct{}{}
		}
		for op := range requiredOps {
			if _, ok := gotOps[op]; !ok {
				t.Fatalf("%s missing operator %s", tt.key, op)
			}
		}
		if field.ColumnDisplay == nil || field.ColumnDisplay.JsonPath != tt.jsonPath {
			t.Fatalf("%s columnDisplay.jsonPath = %+v, want %q", tt.key, field.ColumnDisplay, tt.jsonPath)
		}
	}
}

func TestRequirementIDFieldSupportsBatchVisibilityFilter(t *testing.T) {
	var field *queryengine.Field
	for _, item := range RequirementFields {
		if item != nil && item.Key == "id" {
			field = item
			break
		}
	}
	if field == nil {
		t.Fatal("missing field id")
	}
	resolver, ok := field.Resolver.(queryengine.DirectColumnResolver)
	if !ok || resolver.Expression != "r.id" {
		t.Fatalf("id resolver = %#v, want r.id", field.Resolver)
	}
	gotOps := map[operator.OperatorType]struct{}{}
	for _, op := range field.Capability.Operators {
		gotOps[op.Operator] = struct{}{}
	}
	if _, ok := gotOps[operator.OpIn]; !ok {
		t.Fatal("id must allow in: schedule visibility filters a batch of requirement UUIDs")
	}
}

func TestRequirementSitesFieldSupportsFilterSortGroupAndColumn(t *testing.T) {
	var field *queryengine.Field
	for _, item := range RequirementFields {
		if item != nil && item.Key == "info_review_sites" {
			field = item
			break
		}
	}
	if field == nil {
		t.Fatal("missing field info_review_sites")
	}
	if field.Label != "所属站点" {
		t.Fatalf("label = %q", field.Label)
	}
	if field.DataType != fieldtype.FieldEnum {
		t.Fatalf("dataType = %q", field.DataType)
	}
	if !field.Capability.Filterable || !field.Capability.Sortable || !field.Capability.Groupable || !field.Capability.Columnable {
		t.Fatalf("capability = %+v", field.Capability)
	}
	if _, ok := field.Resolver.(queryengine.TextArrayResolver); !ok {
		t.Fatalf("resolver = %T", field.Resolver)
	}
	requiredOps := []operator.OperatorType{
		operator.OpEquals,
		operator.OpNotEquals,
		operator.OpIn,
		operator.OpAllNotIn,
		operator.OpIsEmpty,
		operator.OpIsNotEmpty,
	}
	gotOps := map[operator.OperatorType]struct{}{}
	for _, op := range field.Capability.Operators {
		gotOps[op.Operator] = struct{}{}
	}
	for _, op := range requiredOps {
		if _, ok := gotOps[op]; !ok {
			t.Fatalf("missing operator %s", op)
		}
	}
	if field.ColumnDisplay == nil || field.ColumnDisplay.JsonPath != "$.infoReviewSites" {
		t.Fatalf("columnDisplay = %+v", field.ColumnDisplay)
	}
	if field.ColumnDisplay.DictKey != "info_review_sites" || field.ColumnDisplay.Resolver == nil || field.ColumnDisplay.Resolver.Type != queryengine.DictResolverTypeEnum {
		t.Fatalf("dict = %+v", field.ColumnDisplay)
	}
	if field.ValueProvider == nil || field.ValueProvider.Endpoint != "/api/query/options?entity=requirement&fieldKey=info_review_sites" {
		t.Fatalf("valueProvider = %+v", field.ValueProvider)
	}
}

func TestRequirementVisibleStatusSupportsSorting(t *testing.T) {
	for _, field := range RequirementFields {
		if field.Key != "current_visible_node" {
			continue
		}
		if field.Label != "需求状态" || !field.Capability.Sortable {
			t.Fatalf("requirement status is not available for sorting: %+v", field.Capability)
		}
		resolved, err := field.Resolver.Resolve(queryengine.ResolveContext{ResourceAlias: "r"})
		if err != nil || resolved.Expression == "" {
			t.Fatalf("status sort expression unavailable: %v", err)
		}
		return
	}
	t.Fatal("requirement status field missing")
}

func TestRequirementInformationFieldsQueryContract(t *testing.T) {
	cases := []struct{ key, label, path string }{
		{"info_review_requirement_type", "分类", "$.infoReviewRequirementType"},
		{"info_review_complexity", "复杂度", "$.infoReviewComplexity"},
		{"info_review_client_types", "所属端", "$.infoReviewClientTypes"},
		{"review_result", "评审结果", "$.reviewResult"},
	}
	for _, tt := range cases {
		t.Run(tt.key, func(t *testing.T) {
			var field *queryengine.Field
			for _, f := range RequirementFields {
				if f.Key == tt.key {
					field = f
				}
			}
			if field == nil {
				t.Fatalf("missing field %s", tt.key)
			}
			if field.Label != tt.label || field.DataType != fieldtype.FieldEnum ||
				!field.Capability.Filterable || !field.Capability.Sortable ||
				!field.Capability.Groupable || !field.Capability.Columnable {
				t.Fatalf("incomplete query capability: %+v", field)
			}
			if field.ColumnDisplay == nil || field.ColumnDisplay.JsonPath != tt.path || field.ColumnDisplay.DictKey != tt.key {
				t.Fatalf("column contract: %+v", field.ColumnDisplay)
			}
			if field.ValueProvider == nil || field.ValueProvider.Endpoint != "/api/query/options?entity=requirement&fieldKey="+tt.key {
				t.Fatalf("options contract: %+v", field.ValueProvider)
			}
			ops := map[operator.OperatorType]bool{}
			for _, op := range field.Capability.Operators {
				ops[op.Operator] = true
			}
			for _, op := range []operator.OperatorType{operator.OpEquals, operator.OpNotEquals, operator.OpIn, operator.OpAllNotIn, operator.OpIsEmpty, operator.OpIsNotEmpty} {
				if !ops[op] {
					t.Errorf("missing operator %s", op)
				}
			}
		})
	}
}
