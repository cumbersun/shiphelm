package logic

import (
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

const abeeTodoDebugMaxChats = 64

// AbeeTodoDebugRun is a single bounded test campaign. Business workers must
// persist RunID and apply ChatIDs as an exact allowlist on every side effect.
type AbeeTodoDebugRun struct {
	RunID       string
	ChatIDs     []string
	WindowStart time.Time
	WindowEnd   time.Time
	CreateAfter time.Time
}

// BuildAbeeTodoDebugRun fails closed until the full joined-chat list is read.
// It does not enqueue, create or send anything by itself.
func BuildAbeeTodoDebugRun(environment string, conf config.LarkAbeeConf, joinedChats []larkopenapi.ChatSummary) (AbeeTodoDebugRun, error) {
	if environment != "test" || !conf.TodoDebugEnabled || conf.TodoEnabled {
		return AbeeTodoDebugRun{}, fmt.Errorf("Abee TODO debug requires isolated test mode")
	}
	runID := strings.TrimSpace(conf.TodoDebugRunID)
	if len(runID) == 0 || len(runID) > 96 || !safeAbeeDailyDebugRunIDPrefix(runID) {
		return AbeeTodoDebugRun{}, fmt.Errorf("Abee TODO debug requires a safe run ID")
	}
	start, err := time.Parse(time.RFC3339, strings.TrimSpace(conf.TodoDebugWindowStart))
	if err != nil {
		return AbeeTodoDebugRun{}, fmt.Errorf("Abee TODO debug window start: %w", err)
	}
	end, err := time.Parse(time.RFC3339, strings.TrimSpace(conf.TodoDebugWindowEnd))
	if err != nil {
		return AbeeTodoDebugRun{}, fmt.Errorf("Abee TODO debug window end: %w", err)
	}
	createAfter, err := time.Parse(time.RFC3339, strings.TrimSpace(conf.TodoDebugCreateAfter))
	if err != nil {
		return AbeeTodoDebugRun{}, fmt.Errorf("Abee TODO debug creation time: %w", err)
	}
	if !start.Before(end) || end.Sub(start) > 30*time.Minute || !end.Before(createAfter) || createAfter.Sub(end) > time.Hour {
		return AbeeTodoDebugRun{}, fmt.Errorf("Abee TODO debug requires a bounded collection and later creation window")
	}
	if len(conf.TodoDebugChatIDs) == 0 || len(conf.TodoDebugChatIDs) > abeeTodoDebugMaxChats {
		return AbeeTodoDebugRun{}, fmt.Errorf("Abee TODO debug requires 1–%d target groups", abeeTodoDebugMaxChats)
	}
	joined := make(map[string]bool, len(joinedChats))
	for _, chat := range joinedChats {
		joined[chat.ChatID] = true
	}
	seen := make(map[string]bool, len(conf.TodoDebugChatIDs))
	ids := make([]string, 0, len(conf.TodoDebugChatIDs))
	for _, raw := range conf.TodoDebugChatIDs {
		id := strings.TrimSpace(raw)
		if !strings.HasPrefix(id, "oc_") || len(id) <= len("oc_") || seen[id] || !joined[id] {
			return AbeeTodoDebugRun{}, fmt.Errorf("Abee TODO debug target is duplicate, invalid, or not joined")
		}
		seen[id] = true
		ids = append(ids, id)
	}
	return AbeeTodoDebugRun{RunID: runID, ChatIDs: ids, WindowStart: start, WindowEnd: end, CreateAfter: createAfter}, nil
}
