package queryengine

import (
	"fmt"
	"reflect"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/queryengine/fieldtype"
	"gateai_aicp/apps/backend/internal/queryengine/operator"
)

// Keep the query platform's existing fixed UTC+8 calendar contract.
var queryCalendarLocation = time.FixedZone("UTC+8", 8*3600)

type temporalFilterValue struct {
	time    time.Time
	dayOnly bool
}

func parseTemporalFilterValue(value any) (temporalFilterValue, error) {
	if instant, ok := value.(time.Time); ok {
		return temporalFilterValue{time: instant}, nil
	}
	raw, ok := value.(string)
	if !ok {
		return temporalFilterValue{}, fmt.Errorf("expected date or timestamp string")
	}
	raw = strings.TrimSpace(raw)
	if len(raw) == 10 {
		day, err := time.ParseInLocation("2006-01-02", raw, queryCalendarLocation)
		if err == nil && day.Year() > 0 {
			return temporalFilterValue{time: day, dayOnly: true}, nil
		}
	}
	// RFC3339 values are instants; timezone-free legacy timestamps use the
	// product calendar zone, never the process/database session timezone.
	if len(raw) >= 6 && (raw[len(raw)-6] == '+' || raw[len(raw)-6] == '-') {
		offset := raw[len(raw)-5:]
		if offset[0:2] > "23" || offset[3:5] > "59" {
			return temporalFilterValue{}, fmt.Errorf("invalid timestamp offset")
		}
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05Z07:00"} {
		if instant, err := time.Parse(layout, raw); err == nil && instant.Year() > 0 {
			return temporalFilterValue{time: instant}, nil
		}
	}
	for _, layout := range []string{"2006-01-02T15:04:05.999999999", "2006-01-02 15:04:05.999999999"} {
		if instant, err := time.ParseInLocation(layout, raw, queryCalendarLocation); err == nil && instant.Year() > 0 {
			return temporalFilterValue{time: instant}, nil
		}
	}
	return temporalFilterValue{}, fmt.Errorf("invalid date or timestamp")
}

// BuildTemporalFilterSQL separates natural dates from precise instants. Date-only
// timestamp upper bounds include the whole final calendar day using < next day.
// Existing ISO timestamp bounds remain precise and inclusive.
func BuildTemporalFilterSQL(expr string, dataType fieldtype.FieldType, op operator.OperatorType, value any) (string, []any, error) {
	return buildTemporalFilterSQLAt(expr, dataType, op, value, time.Now())
}

func buildTemporalFilterSQLAt(expr string, dataType fieldtype.FieldType, op operator.OperatorType, value any, now time.Time) (string, []any, error) {
	if op == operator.OpIsEmpty || op == operator.OpIsNotEmpty {
		return operator.BuildEmptyCheck(expr, op, value, false)
	}
	if relative, ok := value.(map[string]any); ok {
		return buildRelativeTemporalFilterSQL(expr, dataType, op, relative, now)
	}
	var raw []any
	if op == operator.OpBetween {
		if value == nil {
			return "", nil, fmt.Errorf("date range requires two bounds")
		}
		pair := reflect.ValueOf(value)
		if (pair.Kind() != reflect.Slice && pair.Kind() != reflect.Array) || pair.Len() != 2 {
			return "", nil, fmt.Errorf("date range requires two bounds")
		}
		raw = []any{pair.Index(0).Interface(), pair.Index(1).Interface()}
	} else {
		raw = []any{value}
	}
	parsed := make([]temporalFilterValue, len(raw))
	for i, item := range raw {
		var err error
		parsed[i], err = parseTemporalFilterValue(item)
		if err != nil {
			return "", nil, err
		}
	}
	if dataType == fieldtype.FieldDate {
		values := make([]any, len(parsed))
		for i, item := range parsed {
			values[i] = item.time.In(queryCalendarLocation).Format("2006-01-02")
		}
		if len(values) == 2 && values[0].(string) > values[1].(string) {
			return "", nil, fmt.Errorf("date range starts after its end")
		}
		impl, ok := operator.GetOperator(op)
		if !ok {
			return "", nil, fmt.Errorf("unsupported date operator")
		}
		if len(values) == 2 {
			return impl.Build(expr, values)
		}
		return impl.Build(expr, values[0])
	}
	if len(parsed) == 2 {
		start, end := parsed[0].time, parsed[1].time
		comparison := "<="
		if parsed[1].dayOnly {
			end = end.AddDate(0, 0, 1)
			comparison = "<"
		}
		if start.After(end) || (comparison == "<" && start.Equal(end)) {
			return "", nil, fmt.Errorf("timestamp range starts after its end")
		}
		return "(" + expr + " >= ? AND " + expr + " " + comparison + " ?)", []any{start.Format(time.RFC3339Nano), end.Format(time.RFC3339Nano)}, nil
	}
	target := parsed[0].time
	if parsed[0].dayOnly {
		if op == operator.OpEquals || op == operator.OpNotEquals {
			end := target.AddDate(0, 0, 1)
			predicate := "(" + expr + " >= ? AND " + expr + " < ?)"
			if op == operator.OpNotEquals {
				predicate = "(" + expr + " < ? OR " + expr + " >= ?)"
			}
			return predicate, []any{target.Format(time.RFC3339Nano), end.Format(time.RFC3339Nano)}, nil
		}
		switch op {
		case operator.OpGt:
			target = target.AddDate(0, 0, 1)
			op = operator.OpGte
		case operator.OpLte:
			target = target.AddDate(0, 0, 1)
			op = operator.OpLt
		}
	}
	impl, ok := operator.GetOperator(op)
	if !ok {
		return "", nil, fmt.Errorf("unsupported timestamp operator")
	}
	return impl.Build(expr, target.Format(time.RFC3339Nano))
}
