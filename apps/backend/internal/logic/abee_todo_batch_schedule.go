package logic

import (
	"fmt"
	"time"

	"gateai_aicp/apps/backend/internal/config"
)

// The schedule is deliberately independent of model completion time. A delayed
// review belongs to the same closed message batch, never tomorrow's batch.
type AbeeTodoBatchSchedule struct{ collect, delay [2]time.Duration }

func ResolveAbeeTodoBatchSchedule(conf config.LarkAbeeConf) (AbeeTodoBatchSchedule, error) {
	collect, send := conf.TodoBatchCollectAt, conf.TodoBatchSendAt
	if len(collect) == 0 && len(send) == 0 {
		collect = []string{"00:00", "12:00"}
		send = []string{"08:40", "13:00"}
	}
	var out AbeeTodoBatchSchedule
	if len(collect) != 2 || len(send) != 2 {
		return out, fmt.Errorf("TODO batch schedule requires exactly two collection and send clocks")
	}
	parse := func(s string) (time.Duration, error) {
		t, e := time.Parse("15:04", s)
		if e != nil || t.Format("15:04") != s {
			return 0, fmt.Errorf("TODO batch clock must be HH:MM: %q", s)
		}
		return time.Duration(t.Hour())*time.Hour + time.Duration(t.Minute())*time.Minute, nil
	}
	for i := 0; i < 2; i++ {
		c, e := parse(collect[i])
		if e != nil {
			return out, e
		}
		v, e := parse(send[i])
		if e != nil {
			return out, e
		}
		out.collect[i] = c
		out.delay[i] = (v - c + 24*time.Hour) % (24 * time.Hour)
	}
	if out.collect[0] >= out.collect[1] {
		return out, fmt.Errorf("TODO collection clocks must be distinct and ascending")
	}
	for i := 0; i < 2; i++ {
		gap := (out.collect[1-i] - out.collect[i] + 24*time.Hour) % (24 * time.Hour)
		if out.delay[i] <= 0 || out.delay[i] >= gap {
			return out, fmt.Errorf("TODO send clock must follow its cutoff and precede the next cutoff")
		}
	}
	return out, nil
}

func abeeTodoLocalDay(t time.Time) time.Time {
	t = t.In(abeeDailyZone)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, abeeDailyZone)
}

func (s AbeeTodoBatchSchedule) cutoffAfter(t time.Time, inclusive bool) (time.Time, int) {
	day := abeeTodoLocalDay(t)
	for i, c := range s.collect {
		v := day.Add(c)
		if v.After(t) || (inclusive && v.Equal(t)) {
			return v, i
		}
	}
	return day.AddDate(0, 0, 1).Add(s.collect[0]), 0
}
func (s AbeeTodoBatchSchedule) SendAfter(windowEnd time.Time) time.Time {
	end, i := s.cutoffAfter(windowEnd, true)
	return end.Add(s.delay[i])
}

// No new claim/model preflight runs while a batch is collecting/processing
// ahead of its send clock. This also protects legacy frozen 06:00 intents.
func (s AbeeTodoBatchSchedule) DispatchOpen(now time.Time) bool {
	day := abeeTodoLocalDay(now)
	for d := 0; d >= -1; d-- {
		for i := 1; i >= 0; i-- {
			cut := day.AddDate(0, 0, d).Add(s.collect[i])
			if !cut.After(now) {
				return !now.Before(cut.Add(s.delay[i]))
			}
		}
	}
	return false
}

func abeeTodoBatchTestBounds(environment string, conf config.LarkAbeeConf) (time.Time, time.Time, error) {
	if environment != "test" {
		if conf.TodoBatchTestStart != "" || conf.TodoBatchTestEnd != "" {
			return time.Time{}, time.Time{}, fmt.Errorf("TODO batch test bounds are test-only")
		}
		return time.Time{}, time.Time{}, nil
	}
	start, e1 := time.Parse(time.RFC3339, conf.TodoBatchTestStart)
	end, e2 := time.Parse(time.RFC3339, conf.TodoBatchTestEnd)
	if e1 != nil || e2 != nil || !end.After(start) || end.Sub(start) > 120*time.Hour {
		return time.Time{}, time.Time{}, fmt.Errorf("TODO formal test requires explicit start/end within 120 hours")
	}
	schedule, err := ResolveAbeeTodoBatchSchedule(conf)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	clock := end.Sub(abeeTodoLocalDay(end))
	if clock != schedule.collect[0] && clock != schedule.collect[1] {
		return time.Time{}, time.Time{}, fmt.Errorf("TODO test end must equal a configured collection cutoff")
	}
	return start, end, nil
}

// SendAfterStart keeps a batch stable if freshness reads extend its evidence
// beyond the cutoff. A source exactly at a cutoff belongs to the next batch.
func (s AbeeTodoBatchSchedule) SendAfterStart(start time.Time) time.Time {
	end, i := s.cutoffAfter(start, false)
	return end.Add(s.delay[i])
}

func abeeTodoReviewedBatchCreateAfter(evidence AbeeTodoEvidence, input AbeeTodoAgentRunInput, recognized time.Time) (time.Time, error) {
	batch := input.BatchSchedule
	if batch == nil {
		defaults, _ := ResolveAbeeTodoBatchSchedule(config.LarkAbeeConf{})
		batch = &defaults
	}
	start, err := time.Parse(time.RFC3339, evidence.WindowStart)
	if err != nil {
		return time.Time{}, err
	}
	after := batch.SendAfterStart(start)
	if !after.After(recognized) {
		after = recognized.Add(time.Second)
	}
	return after, nil
}
