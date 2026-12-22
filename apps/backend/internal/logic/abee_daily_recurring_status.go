package logic

import (
	"fmt"
	"gateai_aicp/apps/backend/internal/config"
	"time"
)

// The quick publication schedule is isolated to the existing TODO QC campaign.
func validateAbeeDailyRecurringStatus(environment string, c config.LarkAbeeConf) (time.Time, time.Time, time.Time, error) {
	reject := func() (time.Time, time.Time, time.Time, error) {
		return time.Time{}, time.Time{}, time.Time{}, fmt.Errorf("recurring daily status requires five-minute isolated test windows, pinned TODO chats and an explicit campaign expiry")
	}
	if environment != "test" || !c.DailySummaryDebugEnabled || !c.DailySummaryTodoStatusEnabled || c.DailySummaryEnabled || c.DailySummaryCollectEnabled || c.DailySummaryManualTriggerEnabled || !c.DailySummaryDebugAllAutoChatsEnabled || !validAbeeQCWindow(time.Duration(c.DailySummaryDebugIntervalMinutes)*time.Minute) || c.DailySummaryDebugWindowMinutes != c.DailySummaryDebugIntervalMinutes || !validAbeeQCDuration(abeeDailyQCBuffer(c)) || c.DailySummaryDebugRunID != c.TodoDebugRunID+"-daily" || len(c.DailySummaryDebugChatIDs) == 0 || len(c.DailySummaryDebugChatIDs) > 16 {
		return reject()
	}
	clock, clockErr := time.Parse("15:04", c.DailySummarySendTime)
	if clockErr != nil || clock.Format("15:04") != c.DailySummarySendTime {
		return reject()
	}
	campaign, err := buildAbeeTodoRollingCampaign(environment, c, c.TodoDebugChatIDs)
	if err != nil {
		return reject()
	}
	start, e1 := time.Parse(time.RFC3339, c.DailySummaryDebugWindowStart)
	end, e2 := time.Parse(time.RFC3339, c.DailySummaryDebugWindowEnd)
	if e1 != nil || e2 != nil || !start.Before(end) || start.Before(campaign.start) || end.After(campaign.end) || !end.Add(abeeDailyQCBuffer(c)).Before(campaign.dispatchEnd) || start.Unix()%300 != 0 || end.Unix()%300 != 0 {
		return reject()
	}
	if c.DailySummaryDebugAllChatsEnabled {
		expand, err := time.Parse(time.RFC3339, c.DailySummaryDebugAllChatsStart)
		interval := time.Duration(c.DailySummaryDebugIntervalMinutes) * time.Minute
		if expand.Before(campaign.cadenceStart) {
			interval = campaign.previousInterval
		}
		if err != nil || expand.Before(start) || !expand.Before(end) || expand.Unix()%int64(interval/time.Second) != 0 || !c.DailySummaryOrdinaryEnabled {
			return reject()
		}
	}
	allowed := map[string]bool{}
	for _, id := range campaign.chats {
		allowed[id] = true
	}
	seen := map[string]bool{}
	for _, id := range c.DailySummaryDebugChatIDs {
		if !allowed[id] || seen[id] {
			return reject()
		}
		seen[id] = true
	}
	if c.DailySummaryOrdinaryEnabled {
		if len(c.DailySummaryOrdinaryTestChatIDs) == 0 || len(c.DailySummaryOrdinaryTestChatIDs) > 16 {
			return reject()
		}
		for _, id := range c.DailySummaryOrdinaryTestChatIDs {
			if !allowed[id] || seen[id] {
				return reject()
			}
			seen[id] = true
		}
	}
	return start, end, campaign.dispatchEnd, nil
}

func abeeDailyQCBuffer(c config.LarkAbeeConf) time.Duration {
	if c.DailySummaryDebugBufferMinutes == 0 {
		return 5 * time.Minute
	}
	return time.Duration(c.DailySummaryDebugBufferMinutes) * time.Minute
}
func abeeDailyQCPreviousInterval(c config.LarkAbeeConf) time.Duration {
	i, _ := abeeQCPreviousDurations(c)
	return i
}
func abeeDailyQCCadenceStart(c config.LarkAbeeConf) time.Time {
	at, _ := time.Parse(time.RFC3339, c.TodoDebugCadenceStart)
	return at
}
