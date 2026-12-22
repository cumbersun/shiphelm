package queryengine

import (
	"fmt"
	"gateai_aicp/apps/backend/internal/queryengine/fieldtype"
	"gateai_aicp/apps/backend/internal/queryengine/operator"
	"math"
	"reflect"
	"strings"
)

func IsSelectionField(field *Field) bool {
	return field.DataType == fieldtype.FieldEnum || field.DataType == fieldtype.FieldUser || field.DataType == fieldtype.FieldRelation
}

// NormalizeSelectionFilterValue validates cardinality and keeps labels out of
// list predicates. Values stay resource IDs/enum values, not display snapshots.
func NormalizeSelectionFilterValue(dataType fieldtype.FieldType, op operator.OperatorType, value any) (any, error) {
	if op == operator.OpIsEmpty || op == operator.OpIsNotEmpty {
		if value != nil {
			return nil, fmt.Errorf("empty selection checks do not accept a value")
		}
		return nil, nil
	}
	if op != operator.OpEquals && op != operator.OpNotEquals && op != operator.OpIn && op != operator.OpAllNotIn && !operator.IsCollectionOperator(op) {
		return value, nil
	}
	scalar := func(v any) (string, error) {
		if v == nil {
			return "", fmt.Errorf("selection value is required")
		}
		text, ok := v.(string)
		if !ok && dataType == fieldtype.FieldEnum {
			switch reflect.ValueOf(v).Kind() {
			case reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
				text = fmt.Sprint(v)
				ok = true
			case reflect.Float32, reflect.Float64:
				n := reflect.ValueOf(v).Float()
				if !math.IsInf(n, 0) && !math.IsNaN(n) {
					text = fmt.Sprint(v)
					ok = true
				}
			}
		}
		if !ok || strings.TrimSpace(text) == "" {
			return "", fmt.Errorf("expected a non-empty selection value")
		}
		return strings.TrimSpace(text), nil
	}
	if op == operator.OpEquals || op == operator.OpNotEquals {
		return scalar(value)
	}
	if value == nil {
		return nil, fmt.Errorf("selection list is required")
	}
	values := reflect.ValueOf(value)
	if (values.Kind() != reflect.Slice && values.Kind() != reflect.Array) || values.Len() == 0 {
		return nil, fmt.Errorf("selection expects a non-empty list")
	}
	out := []any{}
	seen := map[string]bool{}
	for i := 0; i < values.Len(); i++ {
		token, err := scalar(values.Index(i).Interface())
		if err != nil {
			return nil, err
		}
		if !seen[token] {
			out = append(out, token)
			seen[token] = true
		}
	}
	return out, nil
}
