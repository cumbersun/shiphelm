package logic

import (
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

// Lark's history query accepts seconds, while returned messages have
// millisecond timestamps. The API may include the whole requested end second.
// Ignore only that rounding envelope; identity and genuinely out-of-range
// results still fail closed. The next half-open window retains its own edge.
func abeeHistoryMessageInWindow(message larkopenapi.ChatMessage, chatID string, start, end time.Time) (bool, error) {
	if strings.TrimSpace(message.MessageID) == "" || (message.ChatID != "" && message.ChatID != chatID) || start.IsZero() || !start.Before(end) {
		return false, fmt.Errorf("invalid Abee history identity or window")
	}
	created, err := parseAbeeMessageTime(message.CreateTime)
	if err != nil {
		return false, err
	}
	if !created.Before(start) && created.Before(end) {
		return true, nil
	}
	if !created.Before(start.Truncate(time.Second)) && created.Before(end.Truncate(time.Second).Add(time.Second)) {
		return false, nil
	}
	return false, fmt.Errorf("Abee history message outside requested window")
}
