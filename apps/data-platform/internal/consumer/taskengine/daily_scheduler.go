package taskengineconsumer

import (
	"fmt"
	"time"

	"gateai_aicp/apps/data-platform/internal/config"
	"github.com/robfig/cron/v3"
)

const dailyScanRecoverySpec = "@every 1m"

func newDailyScanScheduler(schedule config.TaskEngineScheduleConfig, runDaily, runRecovery func()) (*cron.Cron, error) {
	location, err := time.LoadLocation(schedule.Timezone)
	if err != nil {
		return nil, fmt.Errorf("load TaskEngine schedule timezone: %w", err)
	}
	scheduler := cron.New(
		cron.WithLocation(location),
		// This guard only prevents one process from overlapping dispatch
		// callbacks. The asynchronous workers themselves are protected across
		// all replicas by the renewable Redis scan lock.
		cron.WithChain(cron.Recover(cron.DefaultLogger), cron.SkipIfStillRunning(cron.DefaultLogger)),
	)
	if _, err := scheduler.AddFunc(fmt.Sprintf("%d %d * * *", schedule.Minute, schedule.Hour), runDaily); err != nil {
		return nil, fmt.Errorf("register TaskEngine daily schedule: %w", err)
	}
	if _, err := scheduler.AddFunc(dailyScanRecoverySpec, runRecovery); err != nil {
		return nil, fmt.Errorf("register TaskEngine daily recovery schedule: %w", err)
	}
	return scheduler, nil
}
