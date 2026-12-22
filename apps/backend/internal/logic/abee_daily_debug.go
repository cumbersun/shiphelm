package logic

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

// AbeeDailyDebugRun describes one explicitly bounded test or pre publication.
type AbeeDailyDebugRun struct {
	Environment string
	ChatName    string
	RunID       string
	WindowStart time.Time
	WindowEnd   time.Time
}

func ValidateAbeeDailyDebugRun(run AbeeDailyDebugRun) error {
	if (strings.TrimSpace(run.Environment) != "test" && strings.TrimSpace(run.Environment) != "staging") || strings.TrimSpace(run.ChatName) == "" ||
		strings.TrimSpace(run.RunID) == "" || run.WindowStart.IsZero() || !run.WindowStart.Before(run.WindowEnd) ||
		run.WindowEnd.Sub(run.WindowStart) > 7*24*time.Hour {
		return fmt.Errorf("Abee debug publication requires a named group and bounded test window")
	}
	return nil
}

// BuildRecurringAbeeDailyDebugRun returns the most recently completed fixed window.
// The bucket-derived run ID makes independent worker replicas enqueue one shared job.
func BuildRecurringAbeeDailyDebugRun(now time.Time, environment, chatName, runIDPrefix string, interval, window time.Duration) (AbeeDailyDebugRun, error) {
	prefix := strings.TrimSpace(runIDPrefix)
	if now.IsZero() || interval < 5*time.Minute || interval > 24*time.Hour || window <= 0 || window > interval ||
		len(prefix) == 0 || len(prefix) > 96 || !safeAbeeDailyDebugRunIDPrefix(prefix) {
		return AbeeDailyDebugRun{}, fmt.Errorf("invalid recurring Abee debug schedule")
	}
	windowEnd := now.In(abeeDailyZone).Truncate(interval)
	windowStart := windowEnd.Add(-window)
	run := AbeeDailyDebugRun{
		Environment: strings.TrimSpace(environment), ChatName: strings.TrimSpace(chatName),
		RunID: prefix + "-" + windowStart.Format("20060102-1504"), WindowStart: windowStart, WindowEnd: windowEnd,
	}
	if err := ValidateAbeeDailyDebugRun(run); err != nil {
		return AbeeDailyDebugRun{}, err
	}
	return run, nil
}

func safeAbeeDailyDebugRunIDPrefix(prefix string) bool {
	for _, r := range prefix {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '-' && r != '_' {
			return false
		}
	}
	return true
}

// ResolveAbeeDailyDebugChat fails closed unless exactly one joined chat has the configured name.
func ResolveAbeeDailyDebugChat(chats []larkopenapi.ChatSummary, expectedName string) (larkopenapi.ChatSummary, error) {
	if strings.TrimSpace(expectedName) == "" {
		return larkopenapi.ChatSummary{}, fmt.Errorf("Abee debug chat name is required")
	}
	var match larkopenapi.ChatSummary
	for _, chat := range chats {
		if chat.Name != expectedName {
			continue
		}
		if match.ChatID != "" {
			return larkopenapi.ChatSummary{}, fmt.Errorf("Abee debug chat name is ambiguous")
		}
		match = chat
	}
	if strings.TrimSpace(match.ChatID) == "" {
		return larkopenapi.ChatSummary{}, fmt.Errorf("Abee debug chat was not found among joined chats")
	}
	return match, nil
}

type abeeDailyDebugChatLister interface {
	ListChats(context.Context) ([]larkopenapi.ChatSummary, error)
}

type abeeDailyDebugJobEnqueuer interface {
	Enqueue(context.Context, repo.AbeeDailySummaryJob) (bool, error)
	CreatorForChat(context.Context, string) (string, string, error)
}

type abeeDailyEligibleChats interface {
	EligibleAutoChats(context.Context) ([]string, error)
}

// EnqueueAbeeDailyAllAutoDebugJobs targets only active one-click requirement groups
// that the configured bot still belongs to. Enqueue's unique key makes replicas safe.
func EnqueueAbeeDailyAllAutoDebugJobs(ctx context.Context, lister abeeDailyDebugChatLister, eligible abeeDailyEligibleChats, jobs interface {
	Enqueue(context.Context, repo.AbeeDailySummaryJob) (bool, error)
}, run AbeeDailyDebugRun, appID string, targetChatIDs ...string) (int, error) {
	if err := ValidateAbeeDailyDebugRun(run); err != nil {
		return 0, err
	}
	if run.Environment != "test" {
		return 0, fmt.Errorf("all-auto debug requires test environment")
	}
	if lister == nil || eligible == nil || jobs == nil || strings.TrimSpace(appID) == "" {
		return 0, fmt.Errorf("all-auto debug run requires chat lookup, eligible groups, job repository, and app id")
	}
	ids, err := eligible.EligibleAutoChats(ctx)
	if err != nil {
		return 0, fmt.Errorf("list auto-bound groups: %w", err)
	}
	if len(ids) == 0 {
		if len(targetChatIDs) > 0 {
			return 0, fmt.Errorf("debug target groups are not eligible")
		}
		return 0, nil
	}
	chats, err := lister.ListChats(ctx)
	if err != nil {
		return 0, fmt.Errorf("list joined Lark chats: %w", err)
	}
	joined := make(map[string]bool, len(chats))
	for _, chat := range chats {
		joined[chat.ChatID] = true
	}
	targets := make(map[string]bool, len(targetChatIDs))
	if len(targetChatIDs) > 16 {
		return 0, fmt.Errorf("too many debug target groups")
	}
	if len(targetChatIDs) > 0 {
		eligible := make(map[string]bool, len(ids))
		for _, id := range ids {
			eligible[id] = true
		}
		for _, id := range targetChatIDs {
			id = strings.TrimSpace(id)
			if !strings.HasPrefix(id, "oc_") || targets[id] || !eligible[id] || !joined[id] {
				return 0, fmt.Errorf("debug target group is duplicate, unbound, or not joined")
			}
			targets[id] = true
		}
	}
	localStart := run.WindowStart.In(abeeDailyZone)
	day := time.Date(localStart.Year(), localStart.Month(), localStart.Day(), 0, 0, 0, 0, abeeDailyZone)
	count := 0
	seen := make(map[string]bool, len(ids))
	for _, chatID := range ids {
		if !joined[chatID] || seen[chatID] || (len(targets) > 0 && !targets[chatID]) {
			continue
		}
		seen[chatID] = true
		created, err := jobs.Enqueue(ctx, repo.AbeeDailySummaryJob{Environment: run.Environment, AppID: strings.TrimSpace(appID), ChatID: chatID,
			LocalDate: day, RunKind: "debug", DebugRunID: strings.TrimSpace(run.RunID), WindowStart: run.WindowStart, WindowEnd: run.WindowEnd})
		if err != nil {
			return count, fmt.Errorf("enqueue auto-bound group %s: %w", chatID, err)
		}
		if created {
			count++
		}
	}
	return count, nil
}

// EnqueueAbeeDailyDebugJob resolves one joined group; custom targets must be auto-bound requirement groups.
func EnqueueAbeeDailyDebugJob(ctx context.Context, lister abeeDailyDebugChatLister, jobs abeeDailyDebugJobEnqueuer, run AbeeDailyDebugRun, appID string, expectedChatID ...string) (bool, error) {
	if err := ValidateAbeeDailyDebugRun(run); err != nil {
		return false, err
	}
	if run.Environment == "staging" && (len(expectedChatID) != 1 || !strings.HasPrefix(strings.TrimSpace(expectedChatID[0]), "oc_") || run.ChatName == "@abee-test") {
		return false, fmt.Errorf("pre debug requires one pinned chat id")
	}
	if lister == nil || jobs == nil || strings.TrimSpace(appID) == "" {
		return false, fmt.Errorf("Abee debug run requires chat lookup, job repository, and app id")
	}
	chats, err := lister.ListChats(ctx)
	if err != nil {
		return false, fmt.Errorf("list joined Lark chats: %w", err)
	}
	chat, err := ResolveAbeeDailyDebugChat(chats, run.ChatName)
	if err != nil {
		return false, err
	}
	if len(expectedChatID) > 0 && chat.ChatID != strings.TrimSpace(expectedChatID[0]) {
		return false, fmt.Errorf("Abee debug target does not match the allowed test chat")
	}
	if run.ChatName != "@abee-test" {
		if _, _, err := jobs.CreatorForChat(ctx, chat.ChatID); err != nil {
			return false, fmt.Errorf("Abee debug target is not an auto-bound requirement group: %w", err)
		}
	}
	localStart := run.WindowStart.In(abeeDailyZone)
	day := time.Date(localStart.Year(), localStart.Month(), localStart.Day(), 0, 0, 0, 0, abeeDailyZone)
	return jobs.Enqueue(ctx, repo.AbeeDailySummaryJob{Environment: run.Environment, AppID: strings.TrimSpace(appID), ChatID: chat.ChatID,
		LocalDate: day, RunKind: "debug", DebugRunID: strings.TrimSpace(run.RunID), WindowStart: run.WindowStart, WindowEnd: run.WindowEnd})
}
