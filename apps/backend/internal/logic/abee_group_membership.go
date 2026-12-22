package logic

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

type abeeJoinedChatLister interface {
	ListChats(context.Context) ([]larkopenapi.ChatSummary, error)
}

type abeeGroupMembershipWriter interface {
	ApplyCompleteSnapshot(context.Context, string, string, []string, time.Time) (bool, error)
}

// RefreshAbeeGroupMembership only persists after Lark has returned the entire
// app-visible chat list. A partial-page error is unknown membership, not exit.
func RefreshAbeeGroupMembership(ctx context.Context, lister abeeJoinedChatLister, writer abeeGroupMembershipWriter, environment, appID string, observedAt time.Time) (int, error) {
	if lister == nil || writer == nil || strings.TrimSpace(environment) == "" || strings.TrimSpace(appID) == "" || observedAt.IsZero() {
		return 0, fmt.Errorf("Abee group membership requires app scope, observer and time")
	}
	chats, err := lister.ListChats(ctx)
	if err != nil {
		return 0, fmt.Errorf("read complete Abee joined-chat list: %w", err)
	}
	ids := make([]string, 0, len(chats))
	seen := make(map[string]bool, len(chats))
	for _, chat := range chats {
		id := strings.TrimSpace(chat.ChatID)
		if id == "" || id != chat.ChatID || seen[id] {
			return 0, fmt.Errorf("Abee joined-chat list has invalid or duplicate identity")
		}
		seen[id] = true
		ids = append(ids, id)
	}
	sort.Strings(ids)
	applied, err := writer.ApplyCompleteSnapshot(ctx, strings.TrimSpace(environment), strings.TrimSpace(appID), ids, observedAt.UTC())
	if err != nil {
		return 0, fmt.Errorf("persist Abee joined-chat snapshot: %w", err)
	}
	if !applied {
		return 0, nil
	}
	return len(ids), nil
}
