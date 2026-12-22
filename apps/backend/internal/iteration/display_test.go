package iteration

import (
	"testing"
	"time"
)

func TestFormatGroupDisplayNameAppendsDateRange(t *testing.T) {
	start := time.Date(2026, 8, 3, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 8, 10, 0, 0, 0, 0, time.UTC)
	if got := FormatGroupDisplayName(2026, "Week31", start, end); got != "2026Week31（8.3～8.10）" {
		t.Fatalf("got %q", got)
	}
}

func TestFormatGroupDisplayNameFallsBackWithoutDates(t *testing.T) {
	if got := FormatGroupDisplayName(2026, "Week31", time.Time{}, time.Time{}); got != "2026Week31" {
		t.Fatalf("got %q", got)
	}
}
