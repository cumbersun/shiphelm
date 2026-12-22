package productacceptance

import (
	"errors"
	"time"
)

var ErrMissedSchedule = errors.New("product acceptance scheduled minute was missed; manual handling required")

// Ready means the current Nacos settings and source URL are valid. A
// false-to-true transition only arms a future occurrence; it does not scan sources.
type ScheduleSettings struct {
	Enabled, Ready        bool
	Schedule, Fingerprint string
	InitialWeekStart      string
}
type SchedulePlan struct {
	At       time.Time
	Revision uint64
}
type ScheduleController struct {
	settings    ScheduleSettings
	initialized bool
	plan        SchedulePlan
}

func (s *ScheduleController) Observe(now time.Time, settings ScheduleSettings) (SchedulePlan, error) {
	if s.initialized && s.settings == settings {
		return s.plan, nil
	}
	next := SchedulePlan{Revision: s.plan.Revision + 1}
	if settings.Enabled && settings.Ready {
		var err error
		next.At, err = NextScheduledInScope(now, settings.Schedule, settings.InitialWeekStart)
		if err != nil {
			return SchedulePlan{}, err
		}
	}
	s.settings = settings
	s.initialized = true
	s.plan = next
	return next, nil
}

// Fire receives the token captured by a future timer and the latest published
// configuration. Neither cold starts nor old tokens can create a missed run.
func (s *ScheduleController) Fire(token SchedulePlan, now time.Time, latest ScheduleSettings) (time.Time, bool, error) {
	current, err := s.Observe(now, latest)
	if err != nil {
		return time.Time{}, false, err
	}
	if token.Revision != current.Revision || token.At.IsZero() || !token.At.Equal(current.At) || now.Before(token.At) {
		return time.Time{}, false, nil
	}
	next, err := NextScheduledInScope(now, latest.Schedule, latest.InitialWeekStart)
	if err != nil {
		return time.Time{}, false, err
	}
	s.plan = SchedulePlan{At: next, Revision: current.Revision + 1}
	// One minute is the trigger's precision. An old timer delivered outside that
	// minute (for example after process suspension) is never a catch-up command.
	if !now.Truncate(time.Minute).Equal(token.At) {
		return time.Time{}, false, ErrMissedSchedule
	}
	return token.At, true, nil
}
