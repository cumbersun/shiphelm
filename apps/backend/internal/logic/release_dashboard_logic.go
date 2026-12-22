package logic

import (
	"sort"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/types"
)

const releaseDashboardTimezone = "Asia/Shanghai"

var releaseDashboardLocation = func() *time.Location {
	location, err := time.LoadLocation(releaseDashboardTimezone)
	if err != nil {
		return time.FixedZone(releaseDashboardTimezone, 8*60*60)
	}
	return location
}()

func BuildReleaseDashboardWindow(now time.Time) types.ReleaseDashboardWindow {
	today := now.In(releaseDashboardLocation)
	today = time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, releaseDashboardLocation)
	daysSinceMonday := (int(today.Weekday()) + 6) % 7
	start := today.AddDate(0, 0, -daysSinceMonday)
	currentEnd := start.AddDate(0, 0, 6)
	nextStart := start.AddDate(0, 0, 7)
	end := start.AddDate(0, 0, 13)
	format := func(value time.Time) string { return value.Format("2006-01-02") }

	return types.ReleaseDashboardWindow{
		Today:     format(today),
		StartDate: format(start),
		EndDate:   format(end),
		Weeks: []types.ReleaseDashboardWeek{
			{Key: "CURRENT", Label: "本周", StartDate: format(start), EndDate: format(currentEnd)},
			{Key: "NEXT", Label: "下周", StartDate: format(nextStart), EndDate: format(end)},
		},
	}
}

func ClassifyReleaseStatus(today time.Time, releasedDate *time.Time, requirementStatus string) (types.ReleaseDashboardStatus, *types.ReleaseDashboardAnomalyReason) {
	if releasedDate == nil {
		reason := types.ReleaseDashboardAnomalyReleasedDateMissing
		return "", &reason
	}
	if strings.EqualFold(strings.TrimSpace(requirementStatus), "DONE") {
		return types.ReleaseDashboardStatusCompleted, nil
	}

	date := time.Date(releasedDate.Year(), releasedDate.Month(), releasedDate.Day(), 0, 0, 0, 0, releasedDate.Location())
	normalizedToday := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, today.Location())
	if date.Before(normalizedToday) {
		return types.ReleaseDashboardStatusOverdue, nil
	}
	return types.ReleaseDashboardStatusPending, nil
}

func NormalizeReleaseDashboardClientTypes(values []string) []string {
	seen := make(map[string]struct{}, 3)
	for _, value := range values {
		switch strings.ToUpper(strings.TrimSpace(value)) {
		case "APP", "IOS", "ANDROID", "MOBILE":
			seen["APP"] = struct{}{}
		case "WEB", "PC", "DESKTOP":
			seen["WEB"] = struct{}{}
		case "H5":
			seen["H5"] = struct{}{}
		case "BE":
			seen["BE"] = struct{}{}
		}
	}
	result := make([]string, 0, len(seen))
	for _, clientType := range []string{"APP", "WEB", "H5", "BE"} {
		if _, ok := seen[clientType]; ok {
			result = append(result, clientType)
		}
	}
	sort.SliceStable(result, func(i, j int) bool { return result[i] < result[j] })
	// Keep the product display order instead of lexical order.
	order := map[string]int{"APP": 0, "WEB": 1, "H5": 2, "BE": 3}
	sort.SliceStable(result, func(i, j int) bool { return order[result[i]] < order[result[j]] })
	return result
}
