package handler

import (
	"strings"
	"testing"
	"time"
)

func TestWeeklyTrendWhereExpandsPartialRangeToCompleteShanghaiWeeks(t *testing.T) {
	location := time.FixedZone("Asia/Shanghai", 8*60*60)
	from := time.Date(2026, time.September, 5, 0, 0, 0, 0, location)
	to := time.Date(2026, time.September, 19, 0, 0, 0, 0, location)

	where, args := (metricsFilter{From: &from, To: &to}).weeklyTrendWhere(1)

	if !strings.Contains(where, "r.completed_at >= $2") || !strings.Contains(where, "r.completed_at < $3") {
		t.Fatalf("weekly trend where should retain completion bounds, got %q", where)
	}
	if len(args) != 3 {
		t.Fatalf("weekly trend args = %#v, want test-space id plus two time bounds", args)
	}
	if got, want := args[1].(time.Time), time.Date(2026, time.August, 31, 0, 0, 0, 0, location); !got.Equal(want) {
		t.Fatalf("weekly trend start = %s, want %s", got, want)
	}
	if got, want := args[2].(time.Time), time.Date(2026, time.September, 21, 0, 0, 0, 0, location); !got.Equal(want) {
		t.Fatalf("weekly trend end = %s, want %s", got, want)
	}
}

func TestWeeklyTrendWhereKeepsAlreadyAlignedBounds(t *testing.T) {
	location := time.FixedZone("Asia/Shanghai", 8*60*60)
	from := time.Date(2026, time.August, 31, 0, 0, 0, 0, location)
	to := time.Date(2026, time.September, 21, 0, 0, 0, 0, location)

	_, args := (metricsFilter{From: &from, To: &to}).weeklyTrendWhere(1)

	if !args[1].(time.Time).Equal(from) || !args[2].(time.Time).Equal(to) {
		t.Fatalf("aligned weekly bounds changed: %#v", args)
	}
}
