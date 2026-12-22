package mission

import (
	"gateai_aicp/apps/backend/internal/queryengine"
	"gateai_aicp/apps/backend/internal/queryengine/enums"
	"testing"
)

func TestAcceptanceFieldsHaveMatchingOptionsAndProjection(t *testing.T) {
	for _, key := range []string{"task_type", "acceptance_result"} {
		var field *queryengine.Field
		for _, f := range MissionFields {
			if f.Key == key {
				field = f
			}
		}
		if field == nil || !field.Capability.Filterable || !field.Capability.Columnable || !field.Capability.Groupable || field.ValueProvider == nil {
			t.Fatalf("missing acceptance query field %s", key)
		}
		if values, ok := enums.GetStaticFieldOptions("mission", key); !ok || len(values) < 2 {
			t.Fatalf("missing options %s", key)
		}
	}
}
