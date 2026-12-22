package queryengine

import (
	"fmt"
	"math"
	"time"

	"gateai_aicp/apps/backend/internal/queryengine/fieldtype"
	"gateai_aicp/apps/backend/internal/queryengine/operator"
)

// Relative values remain symbolic in saved views and resolve per query in UTC+8.
func buildRelativeTemporalFilterSQL(expr string, dataType fieldtype.FieldType, op operator.OperatorType, value map[string]any, now time.Time) (string, []any, error) {
	local := now.In(queryCalendarLocation)
	start := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, queryCalendarLocation)
	end := start.AddDate(0, 0, 1)
	switch value["relative"] {
	case "today":
	case "yesterday":
		start = start.AddDate(0, 0, -1)
		end = end.AddDate(0, 0, -1)
	case "tomorrow":
		start = start.AddDate(0, 0, 1)
		end = end.AddDate(0, 0, 1)
	case "this_week", "last_week", "next_week":
		offset := 0
		if value["relative"] == "last_week" {
			offset = -7
		}
		if value["relative"] == "next_week" {
			offset = 7
		}
		start = start.AddDate(0, 0, -((int(start.Weekday())+6)%7)+offset)
		end = start.AddDate(0, 0, 7)
	case "this_month", "last_month", "next_month":
		offset := 0
		if value["relative"] == "last_month" {
			offset = -1
		}
		if value["relative"] == "next_month" {
			offset = 1
		}
		start = time.Date(local.Year(), local.Month(), 1, 0, 0, 0, 0, queryCalendarLocation).AddDate(0, offset, 0)
		end = start.AddDate(0, 1, 0)
	case "past_days", "next_days":
		days, ok := value["days"].(float64)
		if !ok || math.IsNaN(days) || days < 1 || days > 36500 || days != math.Trunc(days) {
			return "", nil, fmt.Errorf("relative days must be an integer between 1 and 36500")
		}
		// Both rolling windows include today and contain exactly N calendar days.
		if value["relative"] == "past_days" {
			start = start.AddDate(0, 0, 1-int(days))
		} else {
			end = start.AddDate(0, 0, int(days))
		}
	default:
		return "", nil, fmt.Errorf("unsupported relative date")
	}
	format := "2006-01-02"
	if dataType == fieldtype.FieldTimestamptz {
		format = time.RFC3339Nano
	}
	lower, upper := start.Format(format), end.Format(format)
	switch op {
	case operator.OpEquals, operator.OpBetween:
		return "(" + expr + " >= ? AND " + expr + " < ?)", []any{lower, upper}, nil
	case operator.OpNotEquals:
		return "(" + expr + " < ? OR " + expr + " >= ?)", []any{lower, upper}, nil
	case operator.OpGt:
		return expr + " >= ?", []any{upper}, nil
	case operator.OpGte:
		return expr + " >= ?", []any{lower}, nil
	case operator.OpLt:
		return expr + " < ?", []any{lower}, nil
	case operator.OpLte:
		return expr + " < ?", []any{upper}, nil
	default:
		return "", nil, fmt.Errorf("unsupported relative date operator")
	}
}
