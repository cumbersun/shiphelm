package queryengine

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/queryengine/fieldtype"
	"gateai_aicp/apps/backend/internal/queryengine/operator"
)

func TestRelativeTemporalFilter(t *testing.T) {
	now := time.Date(2026, 1, 1, 16, 0, 0, 0, time.UTC)
	cases := []struct{ key, start, end string }{
		{"today", "2026-01-02", "2026-01-03"}, {"yesterday", "2026-01-01", "2026-01-02"}, {"tomorrow", "2026-01-03", "2026-01-04"},
		{"this_week", "2025-12-29", "2026-01-05"}, {"last_week", "2025-12-22", "2025-12-29"}, {"next_week", "2026-01-05", "2026-01-12"},
		{"this_month", "2026-01-01", "2026-02-01"}, {"last_month", "2025-12-01", "2026-01-01"}, {"next_month", "2026-02-01", "2026-03-01"},
		{"past_days", "2025-12-27", "2026-01-03"}, {"next_days", "2026-01-02", "2026-01-09"},
	}
	for _, c := range cases {
		for _, typ := range []fieldtype.FieldType{fieldtype.FieldDate, fieldtype.FieldTimestamptz} {
			value := map[string]any{"relative": c.key, "days": float64(7)}
			sql, args, err := buildTemporalFilterSQLAt("d", typ, operator.OpEquals, value, now)
			want := []any{c.start, c.end}
			if typ == fieldtype.FieldTimestamptz {
				want = []any{c.start + "T00:00:00+08:00", c.end + "T00:00:00+08:00"}
			}
			if err != nil || sql != "(d >= ? AND d < ?)" || !reflect.DeepEqual(args, want) {
				t.Fatalf("%s %s %#v %v; want %#v", c.key, sql, args, err, want)
			}
		}
	}
	for _, value := range []any{map[string]any{"relative": "unknown"}, map[string]any{"relative": "past_days"}, map[string]any{"relative": "past_days", "days": 0.0}, map[string]any{"relative": "next_days", "days": 1.5}, map[string]any{"relative": "next_days", "days": "7"}} {
		if _, _, err := buildTemporalFilterSQLAt("d", fieldtype.FieldDate, operator.OpEquals, value, now); err == nil {
			t.Fatalf("accepted %#v", value)
		}
	}
	for op, want := range map[operator.OperatorType]string{operator.OpNotEquals: "(d < ? OR d >= ?)", operator.OpGt: "d >= ?", operator.OpGte: "d >= ?", operator.OpLt: "d < ?", operator.OpLte: "d < ?", operator.OpBetween: "(d >= ? AND d < ?)"} {
		sql, _, err := buildTemporalFilterSQLAt("d", fieldtype.FieldDate, op, map[string]any{"relative": "this_week"}, now)
		if err != nil || sql != want {
			t.Fatalf("%s: %s %v", op, sql, err)
		}
	}
	_, first, _ := buildTemporalFilterSQLAt("d", fieldtype.FieldDate, operator.OpEquals, map[string]any{"relative": "today"}, now)
	_, next, _ := buildTemporalFilterSQLAt("d", fieldtype.FieldDate, operator.OpEquals, map[string]any{"relative": "today"}, now.AddDate(0, 0, 1))
	if reflect.DeepEqual(first, next) {
		t.Fatal("saved relative date froze")
	}
}

func TestRelativeTemporalLeapMonthAndJSON(t *testing.T) {
	var value any
	if err := json.Unmarshal([]byte(`{"relative":"this_month"}`), &value); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2024, 2, 29, 23, 59, 59, 0, queryCalendarLocation)
	sql, args, err := buildTemporalFilterSQLAt("d", fieldtype.FieldDate, operator.OpEquals, value, now)
	if err != nil || sql != "(d >= ? AND d < ?)" || !reflect.DeepEqual(args, []any{"2024-02-01", "2024-03-01"}) {
		t.Fatalf("%s %v %v", sql, args, err)
	}
}
