package queryengine

import (
	"fmt"
	"math"
	"math/big"
	"reflect"
	"strconv"
	"strings"

	"gateai_aicp/apps/backend/internal/queryengine/fieldtype"
	"gateai_aicp/apps/backend/internal/queryengine/operator"
)

// IsNumericFilterField also recognizes legacy computed fields exposed as other.
func IsNumericFilterField(field *Field) bool {
	if field.DataType == fieldtype.FieldType("number") {
		return true
	}
	if field.DataType != fieldtype.FieldOther {
		return false
	}
	for _, op := range field.Capability.Operators {
		switch op.Operator {
		case operator.OpGt, operator.OpGte, operator.OpLt, operator.OpLte, operator.OpBetween:
			return true
		}
	}
	return false
}

// ValidateNumericFilterValue keeps legacy numeric strings valid without allowing
// blank targets, non-finite numbers or reversed bounds to reach PostgreSQL.
func ValidateNumericFilterValue(op operator.OperatorType, value any) error {
	if op == operator.OpIsEmpty || op == operator.OpIsNotEmpty {
		if value != nil {
			return fmt.Errorf("numeric empty checks do not accept a value")
		}
		return nil
	}
	if op != operator.OpBetween {
		_, err := numericFilterNumber(value)
		return err
	}
	if value == nil {
		return fmt.Errorf("numeric between expects two bounds")
	}
	values := reflect.ValueOf(value)
	if (values.Kind() != reflect.Slice && values.Kind() != reflect.Array) || values.Len() != 2 {
		return fmt.Errorf("numeric between expects two bounds")
	}
	min, err := numericFilterNumber(values.Index(0).Interface())
	if err != nil {
		return err
	}
	max, err := numericFilterNumber(values.Index(1).Interface())
	if err != nil {
		return err
	}
	if min.Cmp(max) > 0 {
		return fmt.Errorf("numeric minimum exceeds maximum")
	}
	return nil
}

func numericFilterNumber(value any) (*big.Float, error) {
	if value == nil {
		return nil, fmt.Errorf("numeric value is required")
	}
	switch reflect.ValueOf(value).Kind() {
	case reflect.String, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Float32, reflect.Float64:
	default:
		return nil, fmt.Errorf("expected numeric value")
	}
	text := strings.TrimSpace(fmt.Sprint(value))
	number, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsNaN(number) || math.IsInf(number, 0) {
		return nil, fmt.Errorf("expected finite numeric value")
	}
	// Compare decimal strings without rounding large integral bounds to float64.
	precise, _, err := big.ParseFloat(text, 10, uint(len(text)*4+64), big.ToNearestEven)
	if err != nil {
		return nil, fmt.Errorf("expected decimal numeric value")
	}
	return precise, nil
}
