package queryengine

import (
	"fmt"
	"gateai_aicp/apps/backend/internal/queryengine/fieldtype"
	"gateai_aicp/apps/backend/internal/queryengine/operator"
	"strings"
)

// BuildCollectionFilterSQL receives a correlated SELECT whose single text column
// is named value. COUNT DISTINCT makes binding duplicates and order irrelevant.
func BuildCollectionFilterSQL(selectValues string, op operator.OperatorType, value any) (string, []any, error) {
	normalized, err := NormalizeSelectionFilterValue(fieldtype.FieldUser, operator.OpIn, value)
	if err != nil {
		return "", nil, err
	}
	values := normalized.([]any)
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(values)), ",")
	count := fmt.Sprintf("(SELECT COUNT(DISTINCT collection_value.value) FROM (%s) collection_value WHERE collection_value.value IN (%s))", selectValues, placeholders)
	args := append(values, len(values))
	switch op {
	case operator.OpContainsAll:
		return count + " = ?", args, nil
	case operator.OpNotContainsAll:
		return count + " < ?", args, nil
	case operator.OpSetEquals:
		total := fmt.Sprintf("(SELECT COUNT(DISTINCT collection_value.value) FROM (%s) collection_value)", selectValues)
		return "(" + count + " = ? AND " + total + " = ?)", append(args, len(values)), nil
	default:
		return "", nil, fmt.Errorf("unsupported collection operator %s", op)
	}
}

func CollectionOperators() []operator.OperatorMeta {
	return []operator.OperatorMeta{operator.OpContainsAllMeta, operator.OpNotContainsAllMeta, operator.OpSetEqualsMeta}
}
