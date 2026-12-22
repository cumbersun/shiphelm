package feedback

import (
	"gateai_aicp/apps/backend/internal/queryengine"
	"gateai_aicp/apps/backend/internal/queryengine/fieldtype"
	"testing"
)

func TestFeedbackBusinessFilterUsesScopedDropdownWithLegacyNameValues(t *testing.T) {
	for _, field := range FeedbackFields {
		if field.Key != "business_name" {
			continue
		}
		if field.DataType != fieldtype.FieldText || field.ValueProvider == nil {
			t.Fatalf("business filter must expose dropdown metadata: %+v", field)
		}
		provider := field.ValueProvider
		if provider.Endpoint != "/api/businesses?spaceId={spaceId}&includeInactiveChildren=true" || provider.OptionMapping.ValuePath != "name" || provider.OptionMapping.DisplayNamePath != "name" || provider.OptionMapping.Children == nil || provider.OptionMapping.Children.ValuePath != "name" {
			t.Fatalf("scoped names contract: %+v", provider)
		}
		resolver, ok := field.Resolver.(queryengine.DirectColumnResolver)
		if !ok || resolver.Expression != BusinessNameExpression || field.ColumnDisplay.JsonPath != "$.businessName" {
			t.Fatal("changed existing name query/column contract")
		}
		if len(field.Capability.Operators) != 6 {
			t.Fatal("existing name operators must remain compatible")
		}
		return
	}
	t.Fatal("missing business filter")
}

func TestFeedbackPhaseAndStateAreIndependentQueryFields(t *testing.T) {
	for _, want := range []struct{ key, label, path string }{
		{"stage", "当前阶段", "$.stage"},
		{"list_state", "状态", "$.listState"},
	} {
		found := false
		for _, field := range FeedbackFields {
			if field.Key != want.key {
				continue
			}
			found = true
			if field.Label != want.label || field.ColumnDisplay == nil || field.ColumnDisplay.JsonPath != want.path {
				t.Fatalf("%s must expose %s from %s: %+v", want.key, want.label, want.path, field)
			}
			if !field.Capability.Filterable || !field.Capability.Groupable || !field.Capability.Columnable {
				t.Fatalf("%s must support independent filtering, grouping and display", want.key)
			}
		}
		if !found {
			t.Fatalf("missing query field %s", want.key)
		}
	}
}

func TestFeedbackPRDListColumns(t *testing.T) {
	for _, key := range []string{"business_name", "current_assignees"} {
		found := false
		for _, field := range FeedbackFields {
			if field.Key == key && field.Capability.Columnable {
				found = true
			}
		}
		if !found {
			t.Errorf("missing list column %s", key)
		}
	}
}

func TestFeedbackCurrentAssigneesUseUserFilter(t *testing.T) {
	for _, f := range FeedbackFields {
		if f.Key == "current_assignees" {
			if f.DataType != fieldtype.FieldUser {
				t.Fatalf("current assignee must use user picker, got %s", f.DataType)
			}
			return
		}
	}
	t.Fatal("missing field")
}
