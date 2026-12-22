package logic

import (
	"testing"
	"time"
)

func TestAbeeTodoExactDeadlineAllowsRepeatedSameDeadline(t *testing.T) {
	sent := time.Date(2026, 10, 23, 20, 55, 0, 0, abeeDailyZone)
	parts := []string{"我负责两项独立交付：一、今天22:00前提交测试夹具清理清单；二、今天22:00前提交临时配置恢复核对表。两项分别验收。"}
	day, at, err := abeeTodoDeadline("今天22:00前", sent, parts)
	if err != nil || day != "2026-10-23" || at == nil || at.Format(time.RFC3339) != "2026-10-23T22:00:00+08:00" {
		t.Fatalf("same explicit deadline must remain unambiguous: day=%s at=%v err=%v", day, at, err)
	}
}

func TestAbeeTodoExactDeadlineStillRejectsDifferentClockOrDay(t *testing.T) {
	sent := time.Date(2026, 10, 23, 20, 55, 0, 0, abeeDailyZone)
	for _, source := range []string{
		"今天22:00前提交清单，今天23:00前提交核对表。",
		"今天22:00前提交清单，明天22:00前提交核对表。",
		"今天22:00前提交清单，22:30提交核对表。",
	} {
		t.Run(source, func(t *testing.T) {
			if _, _, err := abeeTodoDeadline("今天22:00前", sent, []string{source}); err == nil {
				t.Fatal("distinct deadline silently ignored")
			}
		})
	}
}
