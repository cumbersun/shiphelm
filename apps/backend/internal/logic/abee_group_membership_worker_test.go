package logic

import (
	"testing"
	"time"
)

func TestAbeeTodoMembershipRefreshIntervalRejectsUnsafeConfiguration(t *testing.T) {
	for _, tc := range []struct {
		minutes int
		want    time.Duration
		bad     bool
	}{
		{0, 5 * time.Minute, false},
		{1, time.Minute, false},
		{60, time.Hour, false},
		{-1, 0, true},
		{61, 0, true},
	} {
		got, err := abeeTodoMembershipRefreshInterval(tc.minutes)
		if (err != nil) != tc.bad || (!tc.bad && got != tc.want) {
			t.Fatalf("minutes=%d interval=%s err=%v", tc.minutes, got, err)
		}
	}
}
