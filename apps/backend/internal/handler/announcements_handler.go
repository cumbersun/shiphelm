// @description Announcement source dispatch for notifications and independently persisted global banners.
package handler

import (
	"context"
	"gateai_aicp/apps/backend/internal/announcements"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/notifications"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"net/http"
	"sort"
	"time"
)

type includeAnnouncementsKey struct{}

func notificationLoadTargetScopes(ctx context.Context, s *svc.ServiceContext, user, q string, summary bool, targets []notifications.Target, trusted []notifications.Group) ([]notifications.Group, map[string]bool, map[string]notifications.State, error) {
	include, _ := ctx.Value(includeAnnouncementsKey{}).(bool)
	if targets == nil && !include {
		return notificationLoadActivityScopes(ctx, s, user, q, summary, targets, trusted)
	}
	activityTargets := targets
	announcementTargets := targets
	if targets != nil {
		activityTargets = []notifications.Target{}
		announcementTargets = []notifications.Target{}
		for _, t := range targets {
			if _, ok := announcements.ID(t.ID); ok {
				announcementTargets = append(announcementTargets, t)
			} else {
				activityTargets = append(activityTargets, t)
			}
		}
	}
	activityTrusted := trusted
	if trusted != nil {
		activityTrusted = []notifications.Group{}
		for _, g := range trusted {
			if g.Kind != "announcement" {
				activityTrusted = append(activityTrusted, g)
			}
		}
	}
	groups := []notifications.Group{}
	matches := map[string]bool{}
	states := map[string]notifications.State{}
	var e error
	if activityTargets == nil || len(activityTargets) > 0 {
		groups, matches, states, e = notificationLoadActivityScopes(ctx, s, user, q, summary, activityTargets, activityTrusted)
		if e != nil {
			return nil, nil, nil, e
		}
	}
	if announcementTargets == nil || len(announcementTargets) > 0 {
		if s.DefaultDB == nil || s.MongoDB == nil {
			return nil, nil, nil, logic.ErrActivityStoreNotConfigured
		}
		ag, am, e := (&announcements.Store{DB: s.DefaultDB}).Groups(ctx, user, announcementTargets, q, summary)
		if e != nil {
			return nil, nil, nil, e
		}
		ast, e := (notifications.Store{DB: s.MongoDB}).States(ctx, user, ag)
		if e != nil {
			return nil, nil, nil, e
		}
		for _, g := range ag {
			groups = append(groups, g.WithState(ast[g.ID]))
		}
		for id, m := range am {
			matches[id] = m
		}
		for id, st := range ast {
			states[id] = st
		}
	}
	sort.Slice(groups, func(i, j int) bool { return groups[i].Version > groups[j].Version })
	return groups, matches, states, nil
}
func AnnouncementBannerHandler(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		ctx, user, e := notificationContext(r, s)
		if e != nil {
			notificationError(r, w, e)
			return
		}
		if s.DefaultDB == nil {
			notificationError(r, w, logic.ErrActivityStoreNotConfigured)
			return
		}
		b, e := (&announcements.Store{DB: s.DefaultDB}).Banner(ctx, user)
		if e != nil {
			announcements.WriteError(w, r, e)
			return
		}
		writeLifecycleSuccess(r, w, 200, map[string]any{"banner": b, "serverNow": time.Now().UTC()})
	}
}
func DismissAnnouncementBannerHandler(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		ctx, user, e := notificationContext(r, s)
		if e != nil {
			notificationError(r, w, e)
			return
		}
		if s.DefaultDB == nil {
			notificationError(r, w, logic.ErrActivityStoreNotConfigured)
			return
		}
		e = (&announcements.Store{DB: s.DefaultDB}).Dismiss(ctx, user, pathvar.Vars(r)["id"])
		if e != nil {
			announcements.WriteError(w, r, e)
			return
		}
		writeLifecycleSuccess(r, w, 200, map[string]bool{"dismissed": true})
	}
}
func announcementNotificationDetail(w http.ResponseWriter, r *http.Request, ctx context.Context, s *svc.ServiceContext, user string, g notifications.Group) {
	a, e := (&announcements.Store{DB: s.DefaultDB}).ReaderDetail(ctx, user, g.AnnouncementID)
	if e != nil {
		announcements.WriteError(w, r, e)
		return
	}
	live := a.Group()
	states, e := (notifications.Store{DB: s.MongoDB}).States(ctx, user, []notifications.Group{live})
	if e != nil {
		notificationError(r, w, e)
		return
	}
	writeLifecycleSuccess(r, w, 200, map[string]any{"kind": "announcement", "group": notificationPublicGroup(live.WithState(states[live.ID])), "announcement": a, "canReply": false, "items": []any{}, "replies": []any{}})
}
