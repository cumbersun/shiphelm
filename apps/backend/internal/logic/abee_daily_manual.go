package logic

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/config"
)

func AbeeDailyManualTriggerUserAllowed(userKey string, allowed []string) bool {
	for _, candidate := range allowed {
		if strings.TrimSpace(candidate) != "" && strings.EqualFold(strings.TrimSpace(userKey), strings.TrimSpace(candidate)) {
			return true
		}
	}
	return false
}

// AbeeDailyManualRunPrefix is deliberately disjoint from the recurring prefix.
// Turning the switch off leaves pending manual runs unclaimable by the recurring worker.
func AbeeDailyManualRunPrefix(environment string, conf config.LarkAbeeConf) (string, error) {
	if environment != "test" || !conf.DailySummaryManualTriggerEnabled || !conf.DailySummaryDebugEnabled || conf.DailySummaryDebugAllAutoChatsEnabled ||
		conf.DailySummaryEnabled || conf.DailySummaryCollectEnabled || len(conf.DailySummaryManualTriggerUserKeys) == 0 ||
		conf.DailySummaryDebugChatName == "@abee-test" || !strings.HasPrefix(strings.TrimSpace(conf.DailySummaryTestChatID), "oc_") {
		return "", fmt.Errorf("manual daily trigger requires isolated test debug mode and an allowed user")
	}
	if _, err := BuildRecurringAbeeDailyDebugRun(time.Now(), environment, conf.DailySummaryDebugChatName,
		conf.DailySummaryDebugRunID, time.Duration(conf.DailySummaryDebugIntervalMinutes)*time.Minute,
		abeedailyConfiguredDebugWindow(conf)); err != nil {
		return "", err
	}
	hash := sha256.Sum256([]byte(strings.TrimSpace(conf.DailySummaryDebugRunID) + "|" + strings.TrimSpace(conf.DailySummaryDebugChatName)))
	return "qc-" + hex.EncodeToString(hash[:8]), nil
}

func abeedailyConfiguredDebugWindow(conf config.LarkAbeeConf) time.Duration {
	window := conf.DailySummaryDebugWindowMinutes
	if window == 0 {
		window = conf.DailySummaryDebugIntervalMinutes
	}
	return time.Duration(window) * time.Minute
}

// BuildAbeeDailyManualDebugRun freezes a completed window at request time.
// Empty bounds mean the preceding five minutes; explicit bounds allow QC to replay a case.
func BuildAbeeDailyManualDebugRun(now time.Time, environment string, conf config.LarkAbeeConf, startText, endText string) (AbeeDailyDebugRun, string, error) {
	prefix, err := AbeeDailyManualRunPrefix(environment, conf)
	if err != nil {
		return AbeeDailyDebugRun{}, "", err
	}
	if now.IsZero() {
		return AbeeDailyDebugRun{}, "", fmt.Errorf("current time is required")
	}
	startText, endText = strings.TrimSpace(startText), strings.TrimSpace(endText)
	var start, end time.Time
	var suffix string
	if startText == "" && endText == "" {
		end = now.Truncate(time.Second)
		start = end.Add(-5 * time.Minute)
		suffix = now.In(abeeDailyZone).Format("20060102-1504")
	} else {
		if startText == "" || endText == "" {
			return AbeeDailyDebugRun{}, "", fmt.Errorf("window_start and window_end must be provided together")
		}
		start, err = time.Parse(time.RFC3339, startText)
		if err != nil {
			return AbeeDailyDebugRun{}, "", fmt.Errorf("window_start must be RFC3339")
		}
		end, err = time.Parse(time.RFC3339, endText)
		if err != nil {
			return AbeeDailyDebugRun{}, "", fmt.Errorf("window_end must be RFC3339")
		}
		hash := sha256.Sum256([]byte(start.UTC().Format(time.RFC3339Nano) + "|" + end.UTC().Format(time.RFC3339Nano)))
		suffix = hex.EncodeToString(hash[:8])
	}
	if !end.After(start) || end.After(now) || now.Sub(start) > 24*time.Hour || end.Sub(start) > 24*time.Hour {
		return AbeeDailyDebugRun{}, "", fmt.Errorf("manual daily window must be completed and within the past 24 hours")
	}
	run := AbeeDailyDebugRun{Environment: environment, ChatName: conf.DailySummaryDebugChatName,
		RunID: prefix + "-" + suffix, WindowStart: start, WindowEnd: end}
	if err := ValidateAbeeDailyDebugRun(run); err != nil {
		return AbeeDailyDebugRun{}, "", err
	}
	return run, prefix, nil
}
