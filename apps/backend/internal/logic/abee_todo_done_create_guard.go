package logic

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

type abeeTodoDoneReactionReader interface {
	ListMessageReactions(context.Context, string, int) ([]larkopenapi.MessageReaction, error)
}

// RequireAbeeTodoNoUnconsumedDone closes the independent-worker race at the
// dispatch boundary. A current owner Done waits for durable consumption rather
// than creating a redundant task. This read never completes or reopens anything.
func RequireAbeeTodoNoUnconsumedDone(ctx context.Context, reader abeeTodoDoneReactionReader, item repo.AbeeTodoItem, evidence AbeeTodoEvidence, maxItems int) error {
	if reader == nil || maxItems < 1 || maxItems > 1000 || item.SourceMessageID == "" || item.AssigneeOpenID == "" {
		return fmt.Errorf("Done pre-create reader unavailable")
	}
	reactions, err := reader.ListMessageReactions(ctx, item.SourceMessageID, maxItems)
	if err != nil {
		return fmt.Errorf("Done pre-create complete set unavailable")
	}
	if len(item.OwnerIDs()) > 1 {
		all, ok := repo.AbeeTodoOwnerDone(item, reactions)
		if !ok {
			return nil
		}
		// Use the earliest declaration: every owner must be done after this version.
		reactions = all[:1]
		item.AssigneeOpenID = all[0].Operator.OperatorID
	}
	for _, reaction := range reactions {
		if reaction.Operator.OperatorType != "user" || reaction.Operator.OperatorID != item.AssigneeOpenID || reaction.ReactionType.EmojiType != "DONE" {
			continue
		}
		ms, err := strconv.ParseInt(reaction.ActionTime, 10, 64)
		if err != nil || ms <= 0 || reaction.ReactionID == "" {
			return fmt.Errorf("Done pre-create timestamp unavailable")
		}
		// An old reaction retained across an edit cannot fulfill the new work.
		found := false
		for _, source := range evidence.Sources {
			if source.Handle != item.SourceMessageID {
				continue
			}
			if found {
				return fmt.Errorf("Done original source is ambiguous")
			}
			found = true
			if source.Version != item.SourceVersion || source.FromOtherChat || source.UpperMessageID != "" {
				return fmt.Errorf("Done original source not verified")
			}
			created, err := time.Parse(time.RFC3339Nano, source.CreatedAt)
			if err != nil {
				return fmt.Errorf("Done source timestamp unavailable")
			}
			latest := created
			if source.UpdatedAt != "" {
				updated, err := time.Parse(time.RFC3339Nano, source.UpdatedAt)
				if err != nil {
					return fmt.Errorf("Done source update timestamp unavailable")
				}
				if updated.After(latest) {
					latest = updated
				}
			}
			if ms >= latest.UnixMilli() {
				return fmt.Errorf("current owner Done awaits durable fulfillment; creation blocked")
			}
		}
		if !found {
			return fmt.Errorf("Done original source missing")
		}
	}
	return nil
}

func abeeTodoDoneCreationInScope(item repo.AbeeTodoItem, c config.LarkAbeeConf) bool {
	if item.Environment == "test" && c.TodoEnabled && !c.TodoDebugEnabled {
		_, _, err := abeeTodoBatchTestBounds("test", c)
		_, scheduleErr := ResolveAbeeTodoBatchSchedule(c)
		return err == nil && scheduleErr == nil && c.TodoDoneDebugRunID == "" && c.TodoDoneWindowEnd == "" && item.RunKind == "daily" && item.DebugRunID == ""
	}
	if item.DebugRunID != c.TodoDoneDebugRunID {
		return false
	}
	if (item.RunKind == "debug") != (c.TodoDoneDebugRunID != "") {
		return false
	}
	if item.Environment == "prod" || item.Environment == "test" {
		return ((item.Environment == "prod" && item.RunKind == "daily") || (item.Environment == "test" && item.RunKind == "debug"))
	}
	for _, id := range c.TodoDoneChatIDs {
		if id == item.ChatID {
			return true
		}
	}
	return false
}

func requireAbeeTodoDoneCreateGate(ctx context.Context, reader abeeTodoDoneReactionReader, item repo.AbeeTodoItem, evidence AbeeTodoEvidence, settings abeeTodoDoneSettings, now func() time.Time) error {
	if now == nil || !settings.writesAllowed(now()) {
		return fmt.Errorf("Done campaign inactive before task creation check")
	}
	if err := RequireAbeeTodoNoUnconsumedDone(ctx, reader, item, evidence, settings.maxItems); err != nil {
		return err
	}
	if !settings.writesAllowed(now()) {
		return fmt.Errorf("Done campaign expired during task creation check")
	}
	return nil
}
