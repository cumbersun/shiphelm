package handler

import (
	"context"
	"net/http"
	"slices"
	"time"

	"gateai_aicp/apps/backend/internal/announcements"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/notifications"
	"gateai_aicp/apps/backend/internal/svc"
)

func NotificationUnreadIndicatorHandler(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		ctx, user, err := notificationContext(r, s)
		if err != nil {
			notificationError(r, w, err)
			return
		}
		ctx = context.WithValue(ctx, includeAnnouncementsKey{}, r.URL.Query().Get("includeAnnouncements") == "true")
		ctx = notifications.WithWindowStart(ctx, notifications.IndicatorWindowStart(ctx))
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()

		unread, err := notificationHasUnread(ctx, s, user)
		if err != nil {
			notificationError(r, w, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]bool{"hasUnread": unread})
	}
}

func notificationHasUnread(ctx context.Context, s *svc.ServiceContext, user string) (bool, error) {
	if s.MongoDB == nil || s.DefaultDB == nil {
		return false, logic.ErrActivityStoreNotConfigured
	}
	legacy, err := notificationLegacyRowsForTargets(ctx, s, user, "", true, nil)
	if err != nil {
		return false, err
	}
	groups, err := logic.NewActivityLogic(ctx, s).NotificationIndicatorGroups(user, notificationLegacyReadIDs(legacy))
	if err != nil {
		return false, err
	}
	groups, _, err = notificationMergeLegacyGroups(ctx, s, groups, legacy)
	if err != nil {
		return false, err
	}
	urges, err := notificationTaskUrgeCandidates(ctx, s, user, nil, true)
	if err != nil {
		return false, err
	}

	// Read personal state before live object permissions. An all-read inbox
	// needs no permission reads, regardless of how many objects it contains.
	states, err := (notifications.Store{DB: s.MongoDB}).IndicatorStates(ctx, user, append(groups, urges...))
	if err != nil {
		return false, err
	}
	candidates := notificationUnreadObjects(groups, states, func(g notifications.Group) string {
		return activityMentionObjectKey(g.ObjectType, g.ObjectID)
	})
	for batch := range slices.Chunk(candidates, 128) {
		visible, err := notificationVisibleForSummary(ctx, s, batch)
		if err != nil || len(visible) > 0 {
			return len(visible) > 0, err
		}
	}
	candidates = notificationUnreadObjects(urges, states, func(g notifications.Group) string { return g.RequirementID })
	for batch := range slices.Chunk(candidates, 128) {
		visible, err := notificationVisibleUrges(ctx, s, batch)
		if err != nil || len(visible) > 0 {
			return len(visible) > 0, err
		}
	}
	return notificationHasUnreadAnnouncements(ctx, s, user)
}

// Announcements have receipt-based visibility instead of activity object permissions.
func notificationHasUnreadAnnouncements(ctx context.Context, s *svc.ServiceContext, user string) (bool, error) {
	include, _ := ctx.Value(includeAnnouncementsKey{}).(bool)
	if !include {
		return false, nil
	}
	groups, _, err := (&announcements.Store{DB: s.DefaultDB}).Groups(ctx, user, nil, "", true)
	if err != nil {
		return false, err
	}
	// The HTTP handler already narrowed this request to the indicator window.
	cutoff := notifications.Version(notifications.WindowStart(ctx), 0, "")
	groups = slices.DeleteFunc(groups, func(g notifications.Group) bool {
		return g.Version < cutoff || g.AnnouncementStatus == "withdrawn"
	})
	states, err := (notifications.Store{DB: s.MongoDB}).IndicatorStates(ctx, user, groups)
	if err != nil {
		return false, err
	}
	for _, group := range groups {
		if group.WithState(states[group.ID]).HasUnreadSince(cutoff) {
			return true, nil
		}
	}
	return false, nil
}

func notificationUnreadObjects(groups []notifications.Group, states map[string]notifications.State, objectKey func(notifications.Group) string) []notifications.Group {
	seen := map[string]bool{}
	candidates := groups[:0]
	for _, group := range groups {
		group = group.WithState(notificationStateWithLegacyRead(group, states[group.ID]))
		if group.Unread && !group.Archived {
			key := objectKey(group)
			if !seen[key] {
				candidates = append(candidates, group)
				seen[key] = true
			}
		}
	}
	return candidates
}
