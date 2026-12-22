package repo

import (
	"gorm.io/gorm"
	"strings"
	"time"
)

func NewAbeeDailyOrdinaryRecurringJobRepository(db *gorm.DB, appID, chatID, prefix, sendTime string, until time.Time) *abeeDailySummaryJobRepository {
	r := NewAbeeDailyOrdinaryScopedJobRepository(db, "test", appID, chatID, prefix, sendTime)
	r.ordinaryRecurring = true
	r.ordinaryDebugUntil = until
	return r
}

func (r *abeeDailySummaryJobRepository) ordinaryDebugMatches(job AbeeDailySummaryJob) bool {
	if !r.ordinaryRecurring {
		return job.DebugRunID == r.ordinaryDebugRunID
	}
	return dailyRecurringDebugPrefix(job) == r.ordinaryDebugRunID
}

func NewAbeeDailyOrdinaryRecurringDeliveryRepository(db *gorm.DB, appID, chatID, prefix string, until time.Time, maxAge time.Duration) AbeeDailyQueuedDeliveryRepository {
	r := NewAbeeDailyOrdinaryDeliveryRepository(db, "test", appID, chatID, prefix, maxAge).(*abeeDailyQueuedDeliveryRepository)
	r.debugRecurring = true
	r.debugUntil = until
	return r
}

func (r *abeeDailySummaryJobRepository) validOrdinaryRecurring() bool {
	return !r.ordinaryRecurring || r.ordinaryScoped && r.testEnvironment == "test" && strings.HasSuffix(r.ordinaryDebugRunID, "-daily") && !r.ordinaryDebugUntil.IsZero()
}
