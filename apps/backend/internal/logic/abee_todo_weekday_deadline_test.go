package logic

import (
	"testing"
	"time"
)

func TestAbeeTodoWeekdayDeadlineUsesSourceDayInUTC8(t *testing.T) {
	for _, tc := range []struct{ source, raw, want string }{
		{"2026-10-23T21:01:00+08:00", "周五", "2026-10-23"},
		{"2026-10-24T00:01:00+08:00", "周五", "2026-10-30"},
		{"2026-10-23T16:30:00Z", "周五", "2026-10-30"},
		{"2026-10-24T00:01:00+08:00", "本周五", "2026-10-23"},
		{"2026-10-24T00:01:00+08:00", "这周五", "2026-10-23"},
		{"2026-10-24T00:01:00+08:00", "下星期五", "2026-10-30"},
		{"2026-10-23T21:01:00+08:00", "下周五", "2026-10-30"},
		{"2026-10-25T12:00:00+08:00", "下周一", "2026-10-26"},
		{"2026-10-25T12:00:00+08:00", "星期天", "2026-10-25"},
		{"2026-10-26T00:00:00+08:00", "周日", "2026-11-01"},
		{"2026-12-31T23:00:00+08:00", "星期五", "2027-01-01"},
	} {
		t.Run(tc.source+tc.raw, func(t *testing.T) {
			sent, err := time.Parse(time.RFC3339, tc.source)
			if err != nil {
				t.Fatal(err)
			}
			date, at, err := abeeTodoDeadline(tc.raw, sent, []string{"我负责提交记录，" + tc.raw + "完成测试并提交。"})
			if err != nil || date != tc.want || at != nil {
				t.Fatalf("date=%s at=%v err=%v", date, at, err)
			}
		})
	}
}
func TestAbeeTodoWeekdayDeadlineDoesNotDiscardOtherTimeConstraints(t *testing.T) {
	sent := time.Date(2026, 10, 23, 21, 0, 0, 0, abeeDailyZone)
	for _, tc := range []struct{ raw, source string }{{"周五", "下周五提交"}, {"周五", "周五或下周一提交"}, {"周五", "周五下午提交"}, {"周五", "周五15:00提交"}, {"周五前", "周五前或周六提交"}, {"下周", "下周提交"}, {"周五", "明天提交"}, {"周五", "我负责周五前提交"}, {"周五", "每周五提交"}, {"下周五", "下下周五提交"}, {"周五", "上周五提交"}} {
		t.Run(tc.source, func(t *testing.T) {
			if _, _, err := abeeTodoDeadline(tc.raw, sent, []string{tc.source}); err == nil {
				t.Fatal("ambiguous or ungrounded deadline accepted")
			}
		})
	}
}
