package logic

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/repo"
)

func dailyFormalInventoryBudget(c config.LarkAbeeConf) (int, error) {
	n := c.DailySummaryAllChatsMaxGroups
	if n == 0 {
		n = 10000
	}
	if n < 1 || n > 100000 {
		return 0, fmt.Errorf("formal daily inventory budget must be 1..100000")
	}
	return n, nil
}

func validateDailyFormalAllChats(env string, c config.LarkAbeeConf) error {
	if !c.DailySummaryAllChatsEnabled || !c.DailySummaryEnabled || !c.DailySummaryCollectEnabled || !c.DailySummaryOrdinaryEnabled || !c.DailySummaryTodoStatusEnabled || strings.TrimSpace(c.AppID) == "" ||
		(env != "prod" && env != "test") || (env == "test" && !c.DailySummaryTestAllAutoChatsEnabled) || c.DailySummaryTestChatID != "" ||
		c.DailySummaryDebugEnabled || c.DailySummaryDebugAllChatsEnabled || c.DailySummaryManualTriggerEnabled || c.DailySummaryOrdinaryPrefillEnabled || len(c.DailySummaryOrdinaryTestChatIDs) != 0 || strings.TrimSpace(c.DailySummarySendTime) == "" {
		return fmt.Errorf("formal all-chat daily publication requires formal collection, explicit test opt-in or prod, delivery clock and no pinned/debug/manual modes")
	}
	if _, err := dailyFormalInventoryBudget(c); err != nil {
		return err
	}
	_, err := abeeDailyDeliveryTime(time.Now(), c.DailySummarySendTime)
	return err
}

func ordinaryFormalCandidate(c repo.AbeeDailyChatCandidate) bool {
	return c.Scope == "unbound" || c.Scope == "other_binding"
}

// One database inventory read per leader tick, not one full scan per group.
// Side-effect repositories independently recheck membership/generation in SQL.
type dailyFormalInventory struct {
	mu       sync.RWMutex
	env, app string
	at       time.Time
	rows     map[string]repo.AbeeDailyChatCandidate
}

func (s *dailyFormalInventory) replace(rows []repo.AbeeDailyChatCandidate, fresh bool, at time.Time) error {
	next := map[string]repo.AbeeDailyChatCandidate{}
	var err error
	if !fresh {
		err = fmt.Errorf("formal daily inventory is stale or incomplete")
	}
	for _, r := range rows {
		if !strings.HasPrefix(r.ChatID, "oc_") || strings.TrimSpace(r.ChatID) != r.ChatID || len(r.ChatID) <= 3 || r.Generation < 1 || r.JoinedAt.IsZero() || next[r.ChatID].ChatID != "" || (r.Scope != "auto_requirement" && !ordinaryFormalCandidate(r)) {
			err = fmt.Errorf("formal daily inventory contains invalid or duplicate membership")
		}
		next[r.ChatID] = r
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.at, s.rows = at, next
	if err != nil {
		s.at, s.rows = time.Time{}, nil
	}
	return err
}

type dailyFormalGroupInventory struct {
	snapshot *dailyFormalInventory
	chat     string
}

func (v dailyFormalGroupInventory) DailyChatCandidates(ctx context.Context, env, app string, now time.Time, maxAge time.Duration, limit int) ([]repo.AbeeDailyChatCandidate, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	s := v.snapshot
	s.mu.RLock()
	defer s.mu.RUnlock()
	if env != s.env || app != s.app || limit < 1 || s.at.IsZero() || now.Before(s.at) || now.Sub(s.at) > 2*abeeDailyWorkerTick || maxAge < 2*abeeDailyWorkerTick {
		return nil, false, nil
	}
	r, ok := s.rows[v.chat]
	if !ok {
		return nil, true, nil
	}
	return []repo.AbeeDailyChatCandidate{r}, true, nil
}

// Retire departed/reclassified group loops. Restarted/rejoined groups retain
// durable jobs and use the existing generation and unique-intent checks.
func reconcileDailyFormalGroups(ctx context.Context, rows []repo.AbeeDailyChatCandidate, active map[string]context.CancelFunc, start func(context.Context, string)) {
	wanted := map[string]bool{}
	for _, r := range rows {
		if ordinaryFormalCandidate(r) {
			wanted[r.ChatID] = true
		}
	}
	for chat, cancel := range active {
		if !wanted[chat] {
			cancel()
			delete(active, chat)
		}
	}
	for chat := range wanted {
		if _, ok := active[chat]; ok || ctx.Err() != nil {
			continue
		}
		groupCtx, cancel := context.WithCancel(ctx)
		active[chat] = cancel
		start(groupCtx, chat)
	}
}
