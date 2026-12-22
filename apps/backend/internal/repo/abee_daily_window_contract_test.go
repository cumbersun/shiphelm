package repo

import (
	"fmt"
	"testing"
	"time"

	"gorm.io/gorm"
)

func TestAbeeDailyRecurringWindowAcceptedAcrossStores(t *testing.T) {
	start := time.Now().In(time.FixedZone("UTC8", 28800)).Truncate(20 * time.Minute).Add(-time.Hour)
	joined := start.Add(-time.Hour)
	for _, minutes := range []int{5, 10, 20} {
		t.Run(fmt.Sprint(minutes), func(t *testing.T) {
			job := AbeeDailySummaryJob{Environment: "test", AppID: "app", ChatID: "oc_plain", GroupScope: "unbound", RunKind: "debug", DebugRunID: "qc-daily-" + start.Format("20060102-1504"), WindowStart: start, WindowEnd: start.Add(time.Duration(minutes) * time.Minute), MembershipGeneration: 1, MembershipJoinedAt: &joined}
			ordinary := NewAbeeDailyOrdinaryRecurringJobRepository(&gorm.DB{}, "app", "oc_plain", "qc-daily", "08:30", time.Now().Add(time.Hour))
			delivery := NewAbeeDailyQueuedRecurringDebugDeliveryRepository(&gorm.DB{}, "app", "qc-daily", time.Now().Add(time.Hour)).(*abeeDailyQueuedDeliveryRepository)
			requirement := &abeeDailyRequirementDebugScope{environment: "test", appID: "app", prefix: "qc-daily", start: joined, end: time.Now().Add(time.Hour), stop: time.Now().Add(2 * time.Hour)}
			if err := ordinary.validOrdinaryThreadJob(job); err != nil {
				t.Errorf("ordinary queue rejected configured window: %v", err)
			}
			if !delivery.matchesDebugJob(job) || !requirement.allowsJob(job) {
				t.Error("delivery or requirement store rejected configured window")
			}
			for _, mutate := range []func(*AbeeDailySummaryJob){
				func(j *AbeeDailySummaryJob) { j.Environment = "prod" },
				func(j *AbeeDailySummaryJob) { j.DebugRunID += "-foreign" },
				func(j *AbeeDailySummaryJob) { j.WindowStart = j.WindowStart.Add(time.Second) },
				func(j *AbeeDailySummaryJob) { j.WindowEnd = j.WindowStart.Add(15 * time.Minute) },
			} {
				bad := job
				mutate(&bad)
				if ordinary.validOrdinaryThreadJob(bad) == nil || requirement.allowsJob(bad) {
					t.Error("foreign or malformed job passed queue scope")
				}
			}
		})
	}
}
