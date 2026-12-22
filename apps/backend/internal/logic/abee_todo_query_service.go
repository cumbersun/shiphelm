package logic

import (
	"context"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"strings"
	"time"
)

var ErrAbeeTodoQueryUnavailable = errors.New("Lark TODO query verification is temporarily unavailable")

type AbeeTodoQueryOptions struct {
	TaskCreatedSince time.Time
}

// A lower bound only narrows verified task facts. It never grants a group or
// identity, and never substitutes recognition or queue clocks for Lark time.
func ParseAbeeTodoQueryCreatedSince(raw string, now time.Time) (time.Time, error) {
	if raw == "" {
		return time.Time{}, nil
	}
	since, err := time.Parse(time.RFC3339, raw)
	_, offset := since.Zone()
	if err != nil || offset != 8*3600 || now.IsZero() || since.After(now) {
		return time.Time{}, fmt.Errorf("task_created_since requires a non-future RFC3339 UTC+8 time")
	}
	return since, nil
}

// ReadAbeeTodos is the platform-session MCP entry. It resolves the Lark actor
// from a real message and matches that actor to the authenticated backend user;
// neither a source header nor a model-provided actor is authorization.
// Lark-only actors require the separate restricted capability path, never a
// fabricated Codrive account or the scheduler's job owner.
func ReadAbeeTodos(ctx context.Context, s *svc.ServiceContext, userID, messageID, view, cursor string, limit int, options ...AbeeTodoQueryOptions) (AbeeTodoQueryResult, error) {
	if len(options) > 1 {
		return AbeeTodoQueryResult{}, ErrAbeeTodoQueryForbidden
	}
	var since time.Time
	if len(options) == 1 {
		since = options[0].TaskCreatedSince
		if since.After(time.Now()) {
			return AbeeTodoQueryResult{}, ErrAbeeTodoQueryForbidden
		}
	}
	if s == nil || s.DefaultDB == nil || s.UsersModel == nil || s.LarkAbeeOpenAPIClient == nil || !s.LarkAbeeOpenAPIClient.Ready() || strings.TrimSpace(userID) == "" || len(s.Config.LarkAbee.AppSecret) < 16 {
		return AbeeTodoQueryResult{}, ErrAbeeTodoQueryForbidden
	}
	cfg := larkabee.LarkChannelConfig{AppID: s.Config.LarkAbee.AppID, AppSecret: s.Config.LarkAbee.AppSecret, OpenBaseURL: s.Config.LarkAbee.OpenBaseURL}
	messages, err := larkabee.NewLarkMessageLookup(cfg)
	if err != nil {
		return AbeeTodoQueryResult{}, ErrAbeeTodoQueryUnavailable
	}
	profiles, err := larkabee.NewLarkUserProfileLookup(cfg)
	if err != nil {
		return AbeeTodoQueryResult{}, ErrAbeeTodoQueryUnavailable
	}
	resolver := larkabee.NewUserIdentityResolver(profiles, s.UsersModel)
	lark := s.LarkAbeeOpenAPIClient
	interval, err := abeeTodoMembershipRefreshInterval(s.Config.LarkAbee.TodoMembershipRefreshMinutes)
	if err != nil {
		return AbeeTodoQueryResult{}, ErrAbeeTodoQueryUnavailable
	}
	inventory := repo.NewAbeeTodoRepository(s.DefaultDB)
	resolve := func(ctx context.Context) (abeeTodoQueryScope, error) {
		scope, err := resolveAuthenticatedAbeeTodoQueryScope(ctx, webhookEnvironment(s), cfg.AppID, userID, messageID, view, time.Now(), messages, resolver, inventory, lark, 2*interval)
		scope.createdSince = since
		return scope, err
	}
	return runAbeeTodoQuerySession(ctx, resolve, repo.NewAbeeTodoRepository(s.DefaultDB), lark, cursor, limit, []byte(cfg.AppSecret), time.Now(), profiles)
}

func resolveAuthenticatedAbeeTodoQueryScope(ctx context.Context, environment, appID, userID, messageID, view string, now time.Time, messages larkabee.LarkMessageLookup, resolver larkabee.UserIdentityResolver, inventory abeeTodoQueryInventory, lark abeeTodoQueryLarkScope, maxAge time.Duration) (abeeTodoQueryScope, error) {
	empty := abeeTodoQueryScope{}
	if userID == "" || !strings.HasPrefix(messageID, "om_") || messages == nil || resolver == nil {
		return empty, ErrAbeeTodoQueryForbidden
	}
	msg, err := messages.GetMessage(ctx, messageID)
	if err != nil {
		return empty, ErrAbeeTodoQueryUnavailable
	}
	if msg.Deleted || msg.SenderType != "user" || msg.SenderIDType != "open_id" || !strings.HasPrefix(msg.SenderID, "ou_") {
		return empty, ErrAbeeTodoQueryForbidden
	}
	identity, err := resolver.Resolve(ctx, msg.SenderID)
	if errors.Is(err, larkabee.ErrLarkUserNotMapped) {
		return empty, ErrAbeeTodoQueryForbidden
	}
	if err != nil {
		return empty, ErrAbeeTodoQueryUnavailable
	}
	if identity.UserID != userID {
		return empty, ErrAbeeTodoQueryForbidden
	}
	scope, err := resolveAbeeTodoQueryScope(ctx, messages, inventory, lark, environment, appID, messageID, msg.SenderID, view, now, maxAge)
	if err != nil {
		return empty, fmt.Errorf("verify current Lark TODO context: %w", err)
	}
	return scope, nil
}
