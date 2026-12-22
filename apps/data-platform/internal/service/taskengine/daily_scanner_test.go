package taskengine

import (
	"testing"
	"time"
)

func TestDailyBusinessDateUsesConfiguredTimezone(t *testing.T) {
	t.Parallel()
	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	utc := time.Date(2026, 9, 3, 23, 59, 0, 0, time.UTC)
	if got := utc.In(location).Format("2006-01-02"); got != "2026-09-04" {
		t.Fatalf("local date = %q", got)
	}
}

func TestDailyScanDueUsesConfiguredHourAndMinute(t *testing.T) {
	t.Parallel()
	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	before := time.Date(2026, 9, 4, 8, 29, 59, 0, location)
	at := time.Date(2026, 9, 4, 8, 30, 0, 0, location)
	if dailyScanDue(before, 8, 30) {
		t.Fatal("scan must not start before configured minute")
	}
	if !dailyScanDue(at, 8, 30) {
		t.Fatal("scan must start at configured hour and minute")
	}
}

func TestDefaultDailyScanIsEightAMShanghai(t *testing.T) {
	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	// 00:00 UTC = 北京时间早上 08:00，不是晚上 20:00。
	at := time.Date(2026, 9, 11, 0, 0, 0, 0, time.UTC).In(location)
	if dailyScanDue(at.Add(-time.Second), 8, 0) || !dailyScanDue(at, 8, 0) {
		t.Fatal("default scan must become due at 08:00 Shanghai")
	}
}
