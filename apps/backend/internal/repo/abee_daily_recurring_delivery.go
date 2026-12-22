package repo

import (
	"context"
	"fmt"
	"gorm.io/gorm"
	"strings"
	"time"
)

// Only the test two-phase queue uses generated window IDs. Formal and one-shot
// repositories keep their exact run-ID scope.
func NewAbeeDailyQueuedRecurringDebugDeliveryRepository(db *gorm.DB, appID, prefix string, until time.Time) AbeeDailyQueuedDeliveryRepository {
	return &abeeDailyQueuedDeliveryRepository{db: db, environment: "test", appID: strings.TrimSpace(appID), debugRunID: strings.TrimSpace(prefix), debugMode: true, debugRecurring: true, debugUntil: until}
}

func (r *abeeDailyQueuedDeliveryRepository) matchesDebugJob(job AbeeDailySummaryJob) bool {
	if !r.debugMode {
		return job.DebugRunID == ""
	}
	if !r.debugRecurring {
		return job.DebugRunID == r.debugRunID
	}
	if r.environment != "test" || !ordinarySafeRunID.MatchString(r.debugRunID) || job.WindowStart.IsZero() || job.WindowStart.Unix()%300 != 0 || !ValidAbeeQCCollectionWindow(job.WindowEnd.Sub(job.WindowStart)) {
		return false
	}
	zone := time.FixedZone("UTC+08:00", 8*3600)
	return job.DebugRunID == r.debugRunID+"-"+job.WindowStart.In(zone).Format("20060102-1504")
}

// Recurring status snapshots share only the exact generated daily campaign;
// one-shot debug runs and ordinary publication retain their prior isolation.
func dailyRecurringDebugPrefix(job AbeeDailySummaryJob) string {
	prefix := abeeDailyDebugStatePrefix(job.DebugRunID)
	if job.Environment != "test" || job.RunKind != "debug" || !strings.HasSuffix(prefix, "-daily") || !ordinarySafeRunID.MatchString(prefix) || job.WindowStart.IsZero() || job.WindowStart.Unix()%300 != 0 || !ValidAbeeQCCollectionWindow(job.WindowEnd.Sub(job.WindowStart)) {
		return ""
	}
	zone := time.FixedZone("UTC+08:00", 8*3600)
	if job.DebugRunID != prefix+"-"+job.WindowStart.In(zone).Format("20060102-1504") {
		return ""
	}
	return prefix
}

func (r *abeeDailySummaryJobRepository) ClaimRecurringDebugPrefix(ctx context.Context, prefix string, limit, leaseSeconds int) ([]AbeeDailySummaryJob, error) {
	if r == nil || r.testEnvironment != "test" || r.testAppID == "" || !ordinarySafeRunID.MatchString(prefix) || !strings.HasSuffix(prefix, "-daily") {
		return nil, fmt.Errorf("recurring daily claim requires exact test app and campaign")
	}
	scoped := *r
	scoped.recurringDebugClaim = true
	return scoped.ClaimDebugPrefix(ctx, prefix, limit, leaseSeconds)
}
