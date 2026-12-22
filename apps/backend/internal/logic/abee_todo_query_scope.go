package logic

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/repo"
)

type abeeTodoQueryInventory interface {
	QueryChatCandidates(context.Context, string, string, time.Time, time.Duration, int, string, string) ([]repo.AbeeDailyChatCandidate, bool, error)
}
type abeeTodoQueryLarkScope interface {
	GetChatMode(context.Context, string) (string, error)
	ListChatMemberOpenIDs(context.Context, string) ([]string, error)
}

// Construct only after the transport has authenticated the Lark actor. A
// caller-supplied open ID or source header is not an authenticated actor.
// Fields stay private so the future MCP adapter cannot fabricate this scope.
type abeeTodoQueryScope struct {
	environment, appID, messageID, actor, assignee string
	groups                                         []repo.AbeeDailyChatCandidate
	cutoff                                         time.Time
	createdSince                                   time.Time
	newestFirst                                    bool
}

func resolveAbeeTodoQueryScope(ctx context.Context, messages larkabee.LarkMessageLookup, inventory abeeTodoQueryInventory,
	lark abeeTodoQueryLarkScope, environment, appID, messageID, authenticatedActor, view string, now time.Time, maxAge time.Duration) (abeeTodoQueryScope, error) {
	empty := abeeTodoQueryScope{}
	if messages == nil || inventory == nil || lark == nil || environment == "" || appID == "" || !strings.HasPrefix(messageID, "om_") ||
		!strings.HasPrefix(authenticatedActor, "ou_") || now.IsZero() || maxAge <= 0 || (view != "mine" && view != "current_group") {
		return empty, fmt.Errorf("%w: invalid context", ErrAbeeTodoQueryForbidden)
	}
	msg, err := messages.GetMessage(ctx, messageID)
	if err != nil {
		return empty, fmt.Errorf("%w: message lookup", ErrAbeeTodoQueryUnavailable)
	}
	if msg.Deleted || msg.SenderType != "user" || msg.SenderIDType != "open_id" || msg.SenderID != authenticatedActor || msg.ChatID == "" ||
		msg.CreatedAt.IsZero() || now.Sub(msg.CreatedAt) > 30*time.Minute || msg.CreatedAt.After(now.Add(2*time.Minute)) {
		return empty, fmt.Errorf("%w: message identity mismatch", ErrAbeeTodoQueryForbidden)
	}
	mode, err := lark.GetChatMode(ctx, msg.ChatID)
	if err != nil {
		return empty, fmt.Errorf("%w: conversation lookup", ErrAbeeTodoQueryUnavailable)
	}
	if mode != "group" && mode != "topic" && mode != "p2p" || mode == "p2p" && view != "mine" {
		return empty, fmt.Errorf("%w: conversation view", ErrAbeeTodoQueryForbidden)
	}
	currentChatID := msg.ChatID
	if mode == "p2p" {
		currentChatID = ""
	}
	groups, fresh, err := inventory.QueryChatCandidates(ctx, environment, appID, now, maxAge, 64, currentChatID, authenticatedActor)
	if err != nil {
		return empty, fmt.Errorf("%w: candidate inventory", ErrAbeeTodoQueryUnavailable)
	}
	if !fresh || len(groups) > 64 {
		return empty, fmt.Errorf("%w: stale inventory", ErrAbeeTodoQueryUnavailable)
	}
	scope := abeeTodoQueryScope{environment: environment, appID: appID, messageID: messageID, actor: authenticatedActor, cutoff: now, newestFirst: true, groups: []repo.AbeeDailyChatCandidate{}}
	if view == "mine" {
		scope.assignee = authenticatedActor
	}
	seen := map[string]bool{}
	for _, group := range groups {
		if !strings.HasPrefix(group.ChatID, "oc_") || group.Generation < 1 || seen[group.ChatID] {
			return empty, fmt.Errorf("%w: invalid inventory", ErrAbeeTodoQueryUnavailable)
		}
		seen[group.ChatID] = true
		if mode != "p2p" && group.ChatID != msg.ChatID {
			continue
		}
		ids, err := lark.ListChatMemberOpenIDs(ctx, group.ChatID)
		if err != nil {
			return empty, fmt.Errorf("%w: current membership lookup", ErrAbeeTodoQueryUnavailable)
		}
		for _, id := range ids {
			if id == authenticatedActor {
				scope.groups = append(scope.groups, group)
				break
			}
		}
	}
	if mode != "p2p" && len(scope.groups) != 1 {
		return empty, fmt.Errorf("%w: current group membership", ErrAbeeTodoQueryForbidden)
	}
	return scope, nil
}
