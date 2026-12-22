package larkabee

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	larkevent "github.com/larksuite/oapi-sdk-go/v3/event"
	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher"
	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher/callback"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
	larktask "github.com/larksuite/oapi-sdk-go/v3/service/task/v1"
)

// ReactionEvent is a notification to reconcile a message's current reaction set.
// It is not a task command. Chat membership must be resolved from the original
// message; reaction events do not include a chat ID or reaction resource ID.
type ReactionEvent struct {
	EventID      string
	AppID        string
	MessageID    string
	OperatorID   string
	OperatorType string
	EmojiType    string
	ActionTime   time.Time
	Removed      bool
}

type ReactionObserver func(context.Context, ReactionEvent) error

type CardActionObserver func(context.Context, *callback.CardActionTriggerEvent) (*callback.CardActionTriggerResponse, error)

func newLarkEventDispatcher(config LarkChannelConfig) *dispatcher.EventDispatcher {
	h := dispatcher.NewEventDispatcher("", "")
	h.OnP2CardActionTrigger(func(ctx context.Context, event *callback.CardActionTriggerEvent) (*callback.CardActionTriggerResponse, error) {
		if config.CardActionObserver == nil {
			return &callback.CardActionTriggerResponse{}, nil
		}
		return config.CardActionObserver(ctx, event)
	})
	// Platform subscriptions outlive feature flags and backend rollbacks.
	// A disabled collector acknowledges known notifications without ingesting.
	h.OnP2MessageRecalledV1(func(ctx context.Context, e *larkim.P2MessageRecalledV1) error {
		return handleAbeeRecallEvent(ctx, e, config.RecallObserver)
	})
	h.OnP2MessageReactionCreatedV1(func(ctx context.Context, e *larkim.P2MessageReactionCreatedV1) error {
		if config.ReactionObserver == nil {
			return nil
		}
		if e == nil || e.Event == nil {
			return errors.New("Lark reaction event is missing payload")
		}
		d := e.Event
		return handleAbeeReactionEvent(ctx, config, e.EventV2Base, d.MessageId, d.OperatorType, d.UserId, d.AppId, d.ReactionType, d.ActionTime, false)
	})
	h.OnP2MessageReactionDeletedV1(func(ctx context.Context, e *larkim.P2MessageReactionDeletedV1) error {
		if config.ReactionObserver == nil {
			return nil
		}
		if e == nil || e.Event == nil {
			return errors.New("Lark reaction event is missing payload")
		}
		d := e.Event
		return handleAbeeReactionEvent(ctx, config, e.EventV2Base, d.MessageId, d.OperatorType, d.UserId, d.AppId, d.ReactionType, d.ActionTime, true)
	})
	h.OnP2TaskUpdatedV1(func(ctx context.Context, e *larktask.P2TaskUpdatedV1) error {
		return handleAbeeTaskUpdateEvent(ctx, config, e)
	})
	return h
}

func handleAbeeReactionEvent(ctx context.Context, c LarkChannelConfig, base *larkevent.EventV2Base, messageID, operatorType *string, userID *larkim.UserId, actorAppID *string, emoji *larkim.Emoji, actionTime *string, removed bool) error {
	value := func(p *string) string {
		if p == nil {
			return ""
		}
		return strings.TrimSpace(*p)
	}
	if base == nil || base.Header == nil || strings.TrimSpace(base.Header.EventID) == "" || c.AppID == "" || base.Header.AppID != c.AppID {
		return errors.New("Lark reaction event has invalid app or event identity")
	}
	e := ReactionEvent{EventID: base.Header.EventID, AppID: c.AppID, MessageID: value(messageID), OperatorType: value(operatorType), Removed: removed}
	if emoji != nil {
		e.EmojiType = value(emoji.EmojiType)
	}
	switch e.OperatorType {
	case "user":
		if userID != nil {
			e.OperatorID = value(userID.OpenId)
		}
	case "app":
		e.OperatorID = value(actorAppID)
	default:
		return errors.New("Lark reaction event has unknown operator type")
	}
	ms, err := strconv.ParseInt(value(actionTime), 10, 64)
	if err != nil || ms <= 0 || e.MessageID == "" || e.OperatorID == "" || e.EmojiType == "" {
		return errors.New("Lark reaction event has incomplete coordinates")
	}
	e.ActionTime = time.UnixMilli(ms)
	if err = ctx.Err(); err != nil {
		return err
	}
	return c.ReactionObserver(ctx, e)
}
