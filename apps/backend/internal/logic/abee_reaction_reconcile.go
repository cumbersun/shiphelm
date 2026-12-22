package logic

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

type abeeReactionAPI interface {
	GetMessageContents(context.Context, string) ([]larkopenapi.ChatMessage, error)
	ListMessageReactions(context.Context, string, int) ([]larkopenapi.MessageReaction, error)
}

var errAbeeReactionOutsideScope = errors.New("reaction source outside configured groups")
var errAbeeReactionSourceRecalled = errors.New("reaction original message recalled")

type abeeReactionStore interface {
	Observe(context.Context, repo.AbeeReactionReceipt) (bool, error)
	Complete(context.Context, repo.AbeeReactionClaim, []byte) (bool, error)
	Retry(context.Context, repo.AbeeReactionClaim, time.Duration, string) (bool, error)
	CompleteRecalled(context.Context, repo.AbeeReactionClaim) (bool, error)
}

// This reconciler persists evidence only. Neither notifications nor snapshots
// authorize Task writes. Runtime wiring and active-source compensation are
// separate from this per-message boundary.
type abeeReactionReconciler struct {
	allChats           bool
	environment, appID string
	chatIDs            []string
	maxItems           int
	api                abeeReactionAPI
	store              abeeReactionStore
	authorize          func(context.Context, string) (int, error)
}

func (r *abeeReactionReconciler) allows(chat string) bool {
	for _, id := range r.chatIDs {
		if id == chat {
			return true
		}
	}
	return (r.environment == "prod" || (r.environment == "test" && r.allChats)) && len(r.chatIDs) == 0
}
func (r *abeeReactionReconciler) ready() bool {
	return r != nil && r.environment != "" && r.appID != "" && r.api != nil && r.store != nil && r.authorize != nil && r.maxItems >= 1 && r.maxItems <= 1000 && (r.environment == "prod" || (r.environment == "test" && r.allChats) || len(r.chatIDs) > 0)
}
func (r *abeeReactionReconciler) source(ctx context.Context, messageID, expectedChat string) (string, int, error) {
	items, err := r.api.GetMessageContents(ctx, messageID)
	if err != nil {
		return "", 0, fmt.Errorf("reaction original message unavailable")
	}
	var chat string
	var recalled bool
	for _, m := range items {
		if m.MessageID != messageID {
			continue
		}
		if m.ChatID != "" && !r.allows(m.ChatID) {
			return "", 0, errAbeeReactionOutsideScope
		}
		if chat != "" || m.ChatID == "" || !r.allows(m.ChatID) || (expectedChat != "" && m.ChatID != expectedChat) {
			return "", 0, fmt.Errorf("reaction original message is invalid or outside scope")
		}
		chat = m.ChatID
		recalled = m.Deleted
	}
	if chat == "" {
		return "", 0, fmt.Errorf("reaction original message missing")
	}
	generation, err := r.authorize(ctx, chat)
	if err != nil || generation < 1 {
		return "", 0, fmt.Errorf("reaction group eligibility unavailable")
	}
	if recalled {
		return chat, generation, errAbeeReactionSourceRecalled
	}
	return chat, generation, nil
}

func (r *abeeReactionReconciler) observe(ctx context.Context, e larkabee.ReactionEvent) error {
	if !r.ready() || e.AppID != r.appID || e.MessageID == "" {
		return fmt.Errorf("invalid reaction observer scope")
	}
	chat, _, err := r.source(ctx, e.MessageID, "")
	if errors.Is(err, errAbeeReactionOutsideScope) || errors.Is(err, errAbeeReactionSourceRecalled) {
		// Lark subscriptions are app-wide. A test allowlist must not produce
		// retries or retain evidence for unrelated groups.
		return nil
	}
	if err != nil {
		return err
	}
	_, err = r.store.Observe(ctx, repo.AbeeReactionReceipt{EventID: e.EventID, ChatID: chat, MessageID: e.MessageID, OperatorID: e.OperatorID, OperatorType: e.OperatorType, EmojiType: e.EmojiType, ActionTime: e.ActionTime, Removed: e.Removed})
	return err
}

func (r *abeeReactionReconciler) refresh(ctx context.Context, c repo.AbeeReactionClaim) error {
	if !r.ready() || c.Environment != r.environment || c.AppID != r.appID || !r.allows(c.ChatID) || c.MessageID == "" || c.LeaseID == "" || c.Generation < 1 {
		return fmt.Errorf("invalid reaction refresh scope")
	}
	retry := func(code string) error {
		// A shutdown must not turn an incomplete read into an empty authoritative
		// set. Release only the fenced claim; a failed release expires normally.
		release, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		_, err := r.store.Retry(release, c, 30*time.Second, code)
		if err != nil {
			return fmt.Errorf("reaction retry persistence failed: %w", err)
		}
		return fmt.Errorf("reaction snapshot not applied: %s", code)
	}
	recalled := func() error {
		applied, err := r.store.CompleteRecalled(ctx, c)
		if err != nil {
			return err
		}
		if !applied {
			return fmt.Errorf("reaction recall superseded or lease expired")
		}
		return errAbeeReactionSourceRecalled
	}
	_, generation, err := r.source(ctx, c.MessageID, c.ChatID)
	if errors.Is(err, errAbeeReactionSourceRecalled) {
		return recalled()
	}
	if err != nil {
		return retry("SOURCE_UNVERIFIED")
	}
	items, err := r.api.ListMessageReactions(ctx, c.MessageID, r.maxItems)
	if err != nil {
		return retry("REACTION_READ_FAILED")
	}
	snapshot, err := larkopenapi.CanonicalMessageReactions(items)
	if err != nil {
		return retry("REACTION_SET_INVALID")
	}
	_, currentGeneration, err := r.source(ctx, c.MessageID, c.ChatID)
	if currentGeneration == generation && errors.Is(err, errAbeeReactionSourceRecalled) {
		return recalled()
	}
	if err != nil || currentGeneration != generation {
		return retry("SOURCE_UNVERIFIED")
	}
	if err = ctx.Err(); err != nil {
		return retry("WORKER_INTERRUPTED")
	}
	applied, err := r.store.Complete(ctx, c, snapshot)
	if err != nil {
		return err
	}
	if !applied {
		return fmt.Errorf("reaction snapshot superseded or lease expired")
	}
	return nil
}
