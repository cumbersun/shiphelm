package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
)

// The trace ID alone grants nothing. Only Backend can register a short-lived
// scope, and reads still require the same authenticated creator and environment.
type abeeDailyScopeCache interface {
	GetCtx(context.Context, string) (string, error)
	SetexCtx(context.Context, string, string, int) error
	DelCtx(context.Context, ...string) (int, error)
}
type abeeDailyReadScope struct {
	UserID      string
	Environment string
	AppID       string
	ChatID      string
	Before      time.Time
	ExpiresAt   time.Time
}

func dailyReadScopeKey(turnID string) string { return "abee:daily:read-scope:" + turnID }

func registerDailyReadScope(ctx context.Context, cache abeeDailyScopeCache, turnID string, scope abeeDailyReadScope, ttl time.Duration) (func(), error) {
	if cache == nil || turnID == "" || scope.UserID == "" || scope.ChatID == "" || ttl < time.Second {
		return nil, fmt.Errorf("daily history task scope unavailable")
	}
	scope.ExpiresAt = time.Now().Add(ttl)
	data, err := json.Marshal(scope)
	if err != nil {
		return nil, err
	}
	key := dailyReadScopeKey(turnID)
	if err = cache.SetexCtx(ctx, key, string(data), int(ttl.Seconds())); err != nil {
		return nil, fmt.Errorf("register daily history task scope: %w", err)
	}
	return func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = cache.DelCtx(cleanup, key)
	}, nil
}

func readDailySummariesForTask(ctx context.Context, cache abeeDailyScopeCache, cards repo.AbeeDailyPublishedCardReader, userID, turnID, environment, appID, startDate, endDate string, now time.Time, exact *repo.AbeeDailyTimeRange) ([]AbeeDailyReadItem, error) {
	if cache == nil || cards == nil || strings.TrimSpace(userID) == "" || strings.TrimSpace(turnID) == "" {
		return nil, dailyReadForbidden("task_context_missing")
	}
	raw, err := cache.GetCtx(ctx, dailyReadScopeKey(turnID))
	if err != nil {
		return nil, fmt.Errorf("read daily history task scope: %w", err)
	}
	var scope abeeDailyReadScope
	if json.Unmarshal([]byte(raw), &scope) != nil || scope.UserID != userID || scope.Environment != environment || scope.AppID != appID || scope.ChatID == "" || scope.Before.IsZero() || !now.Before(scope.ExpiresAt) {
		return nil, dailyReadForbidden("task_scope_invalid")
	}
	rows, err := cards.PublishedCards(ctx, environment, appID, scope.ChatID, startDate, endDate, exact)
	if err != nil {
		return nil, err
	}
	outcomes, err := cards.ProcessingOutcomes(ctx, environment, appID, scope.ChatID, startDate, endDate, scope.Before, exact)
	if err != nil {
		return nil, err
	}
	prior := rows[:0]
	for _, row := range rows {
		if !row.WindowEnd.IsZero() && !row.WindowEnd.After(scope.Before) {
			prior = append(prior, row)
		}
	}
	return append(dailyReadItems(prior), dailyProcessingItems(outcomes)...), nil
}
