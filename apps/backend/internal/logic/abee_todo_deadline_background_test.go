package logic

import (
	"testing"
	"time"
)

func TestAbeeTodoPreciseDeadlineAllowsUnrelatedPastBoundary(t *testing.T) {
	sent := time.Date(2026, 10, 26, 6, 5, 0, 0, abeeDailyZone)
	for _, background := range []string{
		"之前临时截图故障已修复、复核通过，无遗留影响，也无需再跟进。",
		"之前核对的结果仅作背景，本轮交付范围不变。",
		"截止目前没有新增故障。",
	} {
		text := "我负责整理来源核对表，今天10:00前交付。" + background
		day, at, err := abeeTodoDeadline("今天10:00前", sent, []string{text})
		if err != nil || at == nil || day != "2026-10-26" || at.Format(time.RFC3339) != "2026-10-26T10:00:00+08:00" {
			t.Errorf("an unrelated temporal boundary blocked an explicit grounded deadline: day=%s at=%v err=%v", day, at, err)
		}
	}
	for _, other := range []string{"另一个安排明天交付。", "还需今天11:00前复核。", "最终截止为10月27日。"} {
		if _, _, err := abeeTodoDeadline("今天10:00前", sent, []string{"我负责今天10:00前交付。" + other}); err == nil {
			t.Errorf("another actual date or clock was discarded: %s", other)
		}
	}
}
