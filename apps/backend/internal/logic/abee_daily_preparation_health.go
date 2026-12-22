package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/repo"
	"github.com/zeromicro/go-zero/core/logx"
	"time"
)

type abeeDailyPreparationHealthReader interface {
	AutoFailures(context.Context, time.Time, time.Time, time.Time) ([]repo.AbeeDailyPreparationFailure, error)
	OrdinaryFailures(context.Context, repo.AbeeDailyChatCandidate, time.Time, time.Time, time.Time) ([]repo.AbeeDailyPreparationFailure, error)
}

// The agreed preparation checkpoint is 15 minutes before configured publication
// (08:15 for 08:30). This observer has no enqueue or lifecycle-write capability.
func (p *abeeDailySummaryProcessor) observePreparationDeadline(ctx context.Context, now time.Time, candidate *repo.AbeeDailyChatCandidate) {
	if p.preparationHealth == nil || p.todoStatus == nil || p.deliveryClock == "" || p.debugRun != nil || p.queuedDebug {
		return
	}
	start, end := PreviousAbeeDailyWindow(now)
	due, err := abeeDailyDeliveryTime(end, p.deliveryClock)
	if err != nil {
		return
	}
	deadline := due.Add(-15 * time.Minute)
	if deadline.Before(end) || now.Before(deadline) {
		return
	}
	var rows []repo.AbeeDailyPreparationFailure
	if candidate == nil {
		rows, err = p.preparationHealth.AutoFailures(ctx, start, end, deadline)
	} else {
		rows, err = p.preparationHealth.OrdinaryFailures(ctx, *candidate, start, end, deadline)
	}
	if err != nil {
		logx.Errorf("[abee-daily-summary] preparation health unavailable: environment=%s app_id=%s error_type=%T", p.environment, p.appID, err)
		return
	}
	day := end.In(abeeDailyZone).Format(time.DateOnly)
	if p.preparationReportDay != day {
		p.preparationReportDay = day
		p.preparationReports = map[string]bool{}
	}
	for _, row := range rows {
		key := row.ChatID + "/" + row.Code
		if p.preparationReports[key] {
			continue
		}
		p.preparationReports[key] = true
		logx.Errorf("[abee-daily-summary] preparation stage failed: environment=%s app_id=%s chat_id=%s job_id=%s code=%s deadline=%s", p.environment, p.appID, row.ChatID, row.JobID, row.Code, deadline.Format(time.RFC3339))
	}
}
