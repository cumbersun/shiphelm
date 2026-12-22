package taskengine

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"
)

type DailyScannerConfig struct {
	Timezone      string
	Hour          int
	Minute        int
	PageSize      int
	TriggerSource string
	WorkerID      string
}

// RunDailyScan performs one idempotent Asia/Shanghai business-day scan. The
// durable run lease lets another replica resume after a crashed scanner.
func (service *Service) RunDailyScan(ctx context.Context, config DailyScannerConfig) (bool, error) {
	return service.runDailyScan(ctx, config, false, false)
}

// RunCronDailyScan is invoked by the cron executor at the configured wall-clock
// time. It uses the regular daily lease and never reopens a completed run.
func (service *Service) RunCronDailyScan(ctx context.Context, config DailyScannerConfig) (bool, error) {
	return service.runDailyScan(ctx, config, true, false)
}

// RunDailyScanNow bypasses the clock gate and permits rescanning a completed
// business day. It shares the scheduled scanner's lease and job deduplication.
func (service *Service) RunDailyScanNow(ctx context.Context, config DailyScannerConfig) (bool, error) {
	return service.runDailyScan(ctx, config, true, true)
}

func (service *Service) runDailyScan(ctx context.Context, config DailyScannerConfig, bypassClock, manual bool) (bool, error) {
	location, err := time.LoadLocation(config.Timezone)
	if err != nil {
		return false, fmt.Errorf("load daily scan timezone: %w", err)
	}
	if config.PageSize <= 0 {
		config.PageSize = 100
	}
	localNow := service.now().In(location)
	if !bypassClock && !dailyScanDue(localNow, config.Hour, config.Minute) {
		return false, nil
	}
	localDate := localNow.Format("2006-01-02")
	source := strings.TrimSpace(config.TriggerSource)
	if source == "" {
		source = "unspecified"
	}
	workerID := strings.TrimSpace(config.WorkerID)
	if workerID == "" {
		workerID = "unspecified"
	}
	begin := service.store.BeginDailyRun
	if manual {
		begin = service.store.BeginManualDailyRun
	}
	acquired, cursor, err := begin(ctx, localDate)
	if err != nil {
		return false, fmt.Errorf("begin daily scan date=%s: %w", localDate, err)
	}
	if !acquired {
		log.Printf("TaskEngine daily scan database lease not acquired: source=%q worker_id=%q local_date=%q", source, workerID, localDate)
		return false, nil
	}
	totalQueued := 0
	totalDuplicates := 0
	totalSkipped := 0
	for {
		pageCursor := cursor
		page, err := service.backend.GetDailyRefresh(ctx, localDate, cursor, config.PageSize, nil)
		if err != nil {
			return true, fmt.Errorf("fetch daily scan date=%s cursor=%q: %w", localDate, cursor, err)
		}
		batchQueued := 0
		batchDuplicates := 0
		batchSkipped := 0
		for _, item := range page.Items {
			if strings.TrimSpace(item.WorkspaceID) == "" || strings.TrimSpace(item.WorkItemID) == "" {
				batchSkipped++
				log.Printf("TaskEngine daily scan item skipped: source=%q worker_id=%q local_date=%q cursor=%q workspace_id=%q work_item_id=%q reason=missing_required_id", source, workerID, localDate, cursor, item.WorkspaceID, item.WorkItemID)
				continue
			}
			result, err := service.store.CreateDailyJob(ctx, item.WorkspaceID, item.WorkItemID, item.RequirementID, localDate)
			if err != nil {
				return true, fmt.Errorf("create daily scan job date=%s workspaceId=%q workItemId=%q: %w", localDate, item.WorkspaceID, item.WorkItemID, err)
			}
			if result.Duplicate {
				batchDuplicates++
			} else {
				batchQueued++
			}
		}
		cursor = page.NextCursor
		if err := service.store.UpdateDailyRun(ctx, localDate, cursor, !page.HasMore); err != nil {
			return true, fmt.Errorf("update daily scan date=%s cursor=%q: %w", localDate, cursor, err)
		}
		totalQueued += batchQueued
		totalDuplicates += batchDuplicates
		totalSkipped += batchSkipped
		log.Printf("TaskEngine daily scan batch completed: source=%q worker_id=%q local_date=%q cursor=%q next_cursor=%q fetched=%d queued=%d duplicates=%d skipped=%d total_queued=%d total_duplicates=%d total_skipped=%d has_more=%t", source, workerID, localDate, pageCursor, cursor, len(page.Items), batchQueued, batchDuplicates, batchSkipped, totalQueued, totalDuplicates, totalSkipped, page.HasMore)
		if !page.HasMore {
			return true, nil
		}
	}
}

func dailyScanDue(localNow time.Time, hour, minute int) bool {
	return localNow.Hour() > hour || (localNow.Hour() == hour && localNow.Minute() >= minute)
}
