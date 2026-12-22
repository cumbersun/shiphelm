package logic

import (
	"context"
	"fmt"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/repo"
	"gorm.io/gorm"
	"strings"
	"time"
)

func newAbeeDailyAllRequirementDebugStores(db *gorm.DB, environment string, c config.LarkAbeeConf) (*repo.AbeeDailyRequirementDebugStores, error) {
	if !c.DailySummaryDebugAllChatsEnabled {
		return nil, nil
	}
	_, end, stop, err := validateAbeeDailyRecurringStatus(environment, c)
	if err != nil {
		return nil, err
	}
	return repo.NewAbeeDailyAllRequirementDebugStores(db, environment, strings.TrimSpace(c.AppID), c.DailySummaryDebugRunID, abeeDailyAllChatsExpansionStart(c), end, stop)
}

func abeeDailyAllChatsExpansionStart(c config.LarkAbeeConf) time.Time {
	at, _ := time.Parse(time.RFC3339, c.DailySummaryDebugAllChatsStart)
	return at
}

// Preserve the original pinned campaign before expansion. New groups are never
// replayed into earlier windows; durable pre-existing jobs remain untouched.
func (p *abeeDailySummaryProcessor) recurringTargetChats(windowStart time.Time) []string {
	if p.debugAllChats && !windowStart.Before(p.debugAllChatsStart) {
		return nil
	}
	return p.debugChatIDs
}
func startDiscoveredAbeeOrdinaryGroups(ctx context.Context, rows []repo.AbeeDailyChatCandidate, fresh bool, started map[string]bool, start func(string)) error {
	if !fresh || started == nil || start == nil {
		return fmt.Errorf("fresh complete membership inventory required")
	}
	// Validate the complete inventory before expanding any scope.
	for _, r := range rows {
		if !strings.HasPrefix(r.ChatID, "oc_") || len(r.ChatID) <= 3 || r.Generation < 1 || r.JoinedAt.IsZero() {
			return fmt.Errorf("invalid membership inventory")
		}
	}
	for _, r := range rows {
		if err := ctx.Err(); err != nil {
			return err
		}
		if r.Scope != "unbound" || started[r.ChatID] {
			continue
		}
		started[r.ChatID] = true
		start(r.ChatID)
	}
	return nil
}
