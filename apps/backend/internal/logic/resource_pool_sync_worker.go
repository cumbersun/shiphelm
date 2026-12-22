package logic

import (
	"context"
	"errors"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
)

var ErrResourcePoolSyncServiceUnavailable = errors.New("resource pool sync service unavailable")

// NextResourcePoolSyncAt returns the next configured wall-clock occurrence in
// the explicit IANA timezone. It never uses the host timezone.
func NextResourcePoolSyncAt(now time.Time, timezone, schedule string) (time.Time, error) {
	loc, err := time.LoadLocation(timezone)
	if err != nil {
		return time.Time{}, err
	}
	scheduled, err := time.ParseInLocation("15:04", schedule, loc)
	if err != nil {
		return time.Time{}, err
	}
	localNow := now.In(loc)
	next := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), scheduled.Hour(), scheduled.Minute(), 0, 0, loc)
	if !next.After(localNow) {
		next = next.AddDate(0, 0, 1)
	}
	return next, nil
}

func StartResourcePoolSyncWorker(ctx context.Context, svcCtx *svc.ServiceContext) {
	if svcCtx == nil || !svcCtx.Conf().ResourcePoolSync.Enabled || svcCtx.ResourcePoolSyncService == nil {
		return
	}
	go func() {
		for {
			next, err := NextResourcePoolSyncAt(time.Now(), svcCtx.Conf().ResourcePoolSync.ResolvedTimezone(), svcCtx.Conf().ResourcePoolSync.ResolvedSchedule())
			if err != nil {
				logx.WithContext(ctx).Errorf("resource pool sync schedule failed: %v", err)
				return
			}
			timer := time.NewTimer(time.Until(next))
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
				if _, err := svcCtx.ResourcePoolSyncService.Trigger(ctx, repo.ResourcePoolSyncTriggerScheduled); err != nil {
					logx.WithContext(ctx).Errorf("resource pool scheduled sync failed: %v", err)
				}
			}
		}
	}()
}
