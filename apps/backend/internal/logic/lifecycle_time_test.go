package logic

import "testing"

func TestParseScheduleDateTime_UnixSeconds(t *testing.T) {
	got, err := parseScheduleDateTime("plannedStartAt", "1776873600")
	if err != nil {
		t.Fatalf("parseScheduleDateTime() error = %v", err)
	}
	if got.UTC().Unix() != 1776873600 {
		t.Fatalf("unexpected unix timestamp: %d", got.UTC().Unix())
	}
}
