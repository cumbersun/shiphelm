package logic

import (
	"fmt"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/repo"
)

const abeeTodoFormalWindowSize = 5 * time.Minute

// AbeeTodoFormalBaseline starts a new membership generation at its observed
// join, never at an invented earlier midnight. A first-time rollout therefore
// does not silently create historical tasks. Rounding forward to whole seconds
// matches the frozen evidence timestamp format without reading pre-join data.
func AbeeTodoFormalBaseline(status repo.AbeeGroupMembershipStatus, now time.Time) (time.Time, error) {
	if status.State != repo.AbeeGroupJoined || status.Generation < 1 || status.JoinedAt.IsZero() ||
		now.IsZero() || status.JoinedAt.After(now) {
		return time.Time{}, fmt.Errorf("Abee TODO formal baseline requires a witnessed active membership")
	}
	baseline := status.JoinedAt.UTC().Truncate(time.Second)
	if baseline.Before(status.JoinedAt) {
		baseline = baseline.Add(time.Second)
	}
	return baseline, nil
}

// NextAbeeTodoFormalWindow returns one contiguous, fully closed collection
// batch. No history/model work is eligible before the next configured cutoff.
// The durable cursor advances only after a terminal reviewed run.
func NextAbeeTodoFormalWindow(cursor, now time.Time, schedules ...AbeeTodoBatchSchedule) (time.Time, time.Time, bool, error) {
	if cursor.IsZero() || now.IsZero() || cursor.After(now) {
		return time.Time{}, time.Time{}, false, fmt.Errorf("Abee TODO formal window requires a nonfuture cursor and clock")
	}
	start := cursor.UTC()
	schedule, _ := ResolveAbeeTodoBatchSchedule(config.LarkAbeeConf{})
	if len(schedules) > 1 {
		return time.Time{}, time.Time{}, false, fmt.Errorf("expected one TODO batch schedule")
	}
	if len(schedules) == 1 {
		schedule = schedules[0]
	}
	end, _ := schedule.cutoffAfter(start, false)
	if now.UTC().Before(end) {
		return start, time.Time{}, false, nil
	}
	return start, end, true, nil
}
